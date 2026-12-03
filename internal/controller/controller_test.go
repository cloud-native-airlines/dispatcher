package controller

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/cloud-native-airlines/dispatcher/internal/config"
	"github.com/cloud-native-airlines/dispatcher/internal/launcher"
	"github.com/cloud-native-airlines/dispatcher/internal/operations"
)

type fakeLauncher struct {
	mu    sync.Mutex
	specs []launcher.Spec
}

func (f *fakeLauncher) Launch(_ context.Context, s launcher.Spec) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.specs = append(f.specs, s)
	return "containerid123456", nil
}

func (f *fakeLauncher) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.specs)
}

func testController(l legLauncher) *Controller {
	c := New(config.Config{FlightImage: "img"}, nil, l,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.runID = "run-1"
	return c
}

func testLegs() []leg {
	rst := operations.Airport{Code: "RST", Latitude: 43.9083, Longitude: -92.5}
	msp := operations.Airport{Code: "MSP", Latitude: 44.8848, Longitude: -93.2223}
	sfo := operations.Airport{Code: "SFO", Latitude: 37.6213, Longitude: -122.379}
	return []leg{
		{instanceID: "run-1-0000", flightNumber: "CNA1000", aircraftID: "N100CA", origin: rst, destination: msp,
			departure: tm("12:00"), arrival: tm("12:40")},
		{instanceID: "run-1-0001", flightNumber: "CNA0101", aircraftID: "N100CA", origin: msp, destination: sfo,
			departure: tm("13:40"), arrival: tm("17:00")},
	}
}

func tm(hhmm string) time.Time {
	t, _ := time.Parse(time.RFC3339, "2026-01-01T"+hhmm+":00Z")
	return t
}

func TestDrive_LaunchesWhenDueAndOnlyOnce(t *testing.T) {
	f := &fakeLauncher{}
	c := testController(f)
	c.legs = testLegs()

	c.drive(context.Background(), tm("11:00")) // before any departure
	if f.count() != 0 {
		t.Fatalf("expected no launches before first departure, got %d", f.count())
	}

	c.drive(context.Background(), tm("12:10")) // leg 1 is airborne
	if f.count() != 1 {
		t.Fatalf("expected leg 1 launched, got %d", f.count())
	}
	c.drive(context.Background(), tm("12:20")) // still leg 1's window
	if f.count() != 1 {
		t.Fatalf("expected no re-launch of leg 1, got %d", f.count())
	}

	c.drive(context.Background(), tm("14:00")) // leg 2 is airborne
	if f.count() != 2 {
		t.Fatalf("expected leg 2 launched, got %d", f.count())
	}

	spec := f.specs[0]
	if spec.Env["FLIGHT_INSTANCE_ID"] != "run-1-0000" || spec.Env["FLIGHT_RUN_ID"] != "run-1" {
		t.Errorf("leg 1 env wrong: %+v", spec.Env)
	}
	if spec.Labels["cna.flight"] != "CNA1000" {
		t.Errorf("leg 1 labels wrong: %+v", spec.Labels)
	}
}

func TestDrive_SkipsLegsAlreadyPastArrival(t *testing.T) {
	f := &fakeLauncher{}
	c := testController(f)
	c.legs = testLegs()

	// Dispatcher wakes up after both legs are over.
	c.drive(context.Background(), tm("18:00"))
	if f.count() != 0 {
		t.Fatalf("expected no launches for past legs, got %d", f.count())
	}
}

func TestBuildPlanJSON(t *testing.T) {
	l := testLegs()[0]
	raw, err := buildPlanJSON(l)
	if err != nil {
		t.Fatalf("buildPlanJSON: %v", err)
	}
	var pf planFile
	if err := json.Unmarshal([]byte(raw), &pf); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if pf.FlightID != "CNA1000" || pf.AircraftID != "N100CA" {
		t.Errorf("identity wrong: %+v", pf)
	}
	if pf.Origin.IATA != "RST" || pf.Origin.LatitudeDeg != 43.9083 {
		t.Errorf("origin wrong: %+v", pf.Origin)
	}
	if pf.Destination.IATA != "MSP" || pf.Destination.LongitudeDeg != -93.2223 {
		t.Errorf("destination wrong: %+v", pf.Destination)
	}
	if pf.DepartureTime != "2026-01-01T12:00:00Z" || pf.ArrivalTime != "2026-01-01T12:40:00Z" {
		t.Errorf("times wrong: dep=%s arr=%s", pf.DepartureTime, pf.ArrivalTime)
	}
}

// fakeOperations serves a fixed airport list and a mutable flight list.
func fakeOperations(t *testing.T, flights *[]map[string]any) *operations.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/airports":
			_ = json.NewEncoder(w).Encode(map[string]any{"airports": []map[string]any{
				{"code": "RST", "latitude": 43.9083, "longitude": -92.5},
				{"code": "MSP", "latitude": 44.8848, "longitude": -93.2223},
			}})
		case "/api/v1/flights":
			if r.URL.Query().Get("run_id") != "run-1" {
				t.Errorf("flights requested for wrong run: %s", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"flights": *flights})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return operations.New(srv.URL)
}

func flightJSON(id, number, aircraft, dep, arr string) map[string]any {
	f := map[string]any{
		"id": id, "run_id": "run-1", "flight_number": number,
		"origin_code": "RST", "destination_code": "MSP",
		"scheduled_departure": "2026-01-01T" + dep + ":00Z",
		"scheduled_arrival":   "2026-01-01T" + arr + ":00Z",
		"status":              "scheduled",
	}
	if aircraft != "" {
		f["aircraft_id"] = aircraft
	} else {
		f["status"] = "unassigned"
	}
	return f
}

func TestSyncLegs_FliesEveryAircraftAndSkipsUnassigned(t *testing.T) {
	flights := []map[string]any{
		flightJSON("run-1-0000", "CNA100", "N101CA", "12:00", "12:40"),
		flightJSON("run-1-0001", "CNA300", "N100CA", "12:00", "14:05"),
		flightJSON("run-1-0002", "CNA200", "", "12:00", "17:00"),
	}
	f := &fakeLauncher{}
	c := New(config.Config{FlightImage: "img"}, fakeOperations(t, &flights), f,
		slog.New(slog.NewTextHandler(io.Discard, nil)))

	if err := c.syncLegs(context.Background(), "run-1"); err != nil {
		t.Fatalf("syncLegs: %v", err)
	}
	c.runID = "run-1"
	c.drive(context.Background(), tm("12:10"))

	if f.count() != 2 {
		t.Fatalf("expected both assigned legs launched and the unassigned one skipped, got %d", f.count())
	}
	got := map[string]bool{}
	for _, s := range f.specs {
		got[s.Labels["cna.aircraft_id"]] = true
	}
	if !got["N101CA"] || !got["N100CA"] {
		t.Errorf("expected legs for both aircraft, got %v", got)
	}
}

func TestSyncLegs_PicksUpLaterAssignmentsWithoutRelaunching(t *testing.T) {
	flights := []map[string]any{
		flightJSON("run-1-0000", "CNA100", "N101CA", "12:00", "12:40"),
		flightJSON("run-1-0001", "CNA200", "", "13:00", "18:00"),
	}
	f := &fakeLauncher{}
	c := New(config.Config{FlightImage: "img"}, fakeOperations(t, &flights), f,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx := context.Background()

	if err := c.syncLegs(ctx, "run-1"); err != nil {
		t.Fatalf("syncLegs: %v", err)
	}
	c.runID = "run-1"
	c.drive(ctx, tm("12:10"))
	if f.count() != 1 {
		t.Fatalf("expected the assigned leg launched, got %d", f.count())
	}

	// An aircraft is bought and picks up the open flight before it departs.
	flights[1] = flightJSON("run-1-0001", "CNA200", "N106CA", "13:00", "18:00")
	if err := c.syncLegs(ctx, "run-1"); err != nil {
		t.Fatalf("syncLegs (refresh): %v", err)
	}
	c.drive(ctx, tm("12:20"))
	if f.count() != 1 {
		t.Fatalf("refresh must not relaunch CNA100 or launch CNA200 early, got %d", f.count())
	}
	c.drive(ctx, tm("13:10"))
	if f.count() != 2 || f.specs[1].Labels["cna.aircraft_id"] != "N106CA" {
		t.Fatalf("expected CNA200 launched with the new aircraft, got %d launches", f.count())
	}
}
