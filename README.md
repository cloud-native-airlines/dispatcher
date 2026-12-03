# Dispatcher

The dispatcher flies the Cloud Native Airlines timetable. It is a long-running controller
that keeps a run's schedule in sync with **Operations** and launches **one
ephemeral Flight container per leg** as simulated time reaches each leg's
scheduled departure — the Docker Compose stand-in for "a pod (or Kubernetes Job)
per leg", which is the point of the demo: lots of short-lived jobs starting and
stopping against a durable control plane.

## What it does

1. On startup (and on every Simulator run reset), reads the Simulator clock,
   initializes the run's schedule in Operations (`POST /api/v1/runs/{runId}`), and
   loads the run's flight instances (every aircraft's) plus airport coordinates.
   Flights Operations hasn't found an aircraft for are skipped; the schedule is
   re-read every `SCHEDULE_REFRESH_SECONDS`, so a flight that later gets an aircraft
   (for example after one is bought) is picked up before it departs.
2. Tracks simulated time via NATS ticks (with a fallback `/clock` poll).
3. When sim time reaches a leg's scheduled departure, launches a Flight container
   for that leg via the Docker API, passing the per-leg plan inline
   (`FLIGHT_PLAN_JSON`) plus the run/instance ids and the ADS-B/Operations URLs.
   The Flight flies the leg, reports positions to ADS-B and departure/arrival
   events to Operations, then exits on landing.

Operations decides which aircraft flies which flight and spaces each aircraft's
legs by block + turnaround, so launching each at its departure naturally
sequences every aircraft's day.

## Configuration (environment)

| Var | Default | Purpose |
| --- | --- | --- |
| `NATS_URL` | — | subscribe to Simulator ticks (empty = poll only) |
| `SIM_TICK_SUBJECT` | `cna.sim.tick` | tick subject |
| `SIM_URL` | `http://simulator:8000` | clock fetch |
| `OPERATIONS_URL` | `http://operations:8080` | init run + read schedule |
| `ADSB_URL` | `http://adsb:8080` | passed to launched Flights |
| `FLIGHT_IMAGE` | `cloud-native-airlines/flight:local` | image to launch per leg |
| `FLIGHT_NETWORK` | — | docker network to attach legs to (so names resolve) |
| `FLIGHT_AUTOREMOVE` | `false` | remove a leg's container when it exits |
| `HORIZON_DAYS` | `0` | schedule horizon to request (0 = Operations default) |
| `CLOCK_POLL_SECONDS` | `10` | fallback `/clock` poll interval |
| `SCHEDULE_REFRESH_SECONDS` | `15` | how often to re-read the run's schedule from Operations |
| `LISTEN_ADDR` | `0.0.0.0:8080` | health endpoint (`/healthz`, `/readyz`) |

The dispatcher needs access to the Docker socket (`/var/run/docker.sock`) to
launch Flight containers.

## Develop

```sh
make test        # go vet + go test
make build-image # build the container image
```
