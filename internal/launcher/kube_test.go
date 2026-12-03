package launcher

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestKubeLaunch_CreatesJob(t *testing.T) {
	cs := fake.NewSimpleClientset()
	k := &Kube{clientset: cs, namespace: "cna", ttlSeconds: 300}

	name, err := k.Launch(context.Background(), Spec{
		Name:  "flight-CNA0101-abc123",
		Image: "ghcr.io/cloud-native-airlines/flight:latest",
		Env:   map[string]string{"FLIGHT_RUN_ID": "sim-1", "NATS_URL": "nats://nats:4222"},
		Labels: map[string]string{
			"app":        "flight",
			"cna.flight": "CNA0101",
		},
	})
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	if name != "flight-cna0101-abc123" {
		t.Errorf("job name = %q, want sanitized flight-cna0101-abc123", name)
	}

	job, err := cs.BatchV1().Jobs("cna").Get(context.Background(), name, metav1.GetOptions{})
	if err != nil {
		t.Fatalf("Get job: %v", err)
	}
	if job.Spec.TTLSecondsAfterFinished == nil || *job.Spec.TTLSecondsAfterFinished != 300 {
		t.Errorf("ttl = %v, want 300", job.Spec.TTLSecondsAfterFinished)
	}
	if job.Spec.BackoffLimit == nil || *job.Spec.BackoffLimit != 0 {
		t.Errorf("backoffLimit = %v, want 0", job.Spec.BackoffLimit)
	}
	c := job.Spec.Template.Spec.Containers
	if len(c) != 1 || c[0].Image != "ghcr.io/cloud-native-airlines/flight:latest" {
		t.Fatalf("container spec = %+v", c)
	}
	if got := envValue(c[0].Env, "FLIGHT_RUN_ID"); got != "sim-1" {
		t.Errorf("FLIGHT_RUN_ID = %q, want sim-1", got)
	}
	// Flight number labels are lower-cased so "CNA0101" is a legal label value.
	if job.Labels["cna.flight"] != "cna0101" {
		t.Errorf("cna.flight label = %q, want cna0101", job.Labels["cna.flight"])
	}
}

func TestKubeLaunch_NoTTLWhenZero(t *testing.T) {
	cs := fake.NewSimpleClientset()
	k := &Kube{clientset: cs, namespace: "cna", ttlSeconds: 0}
	name, err := k.Launch(context.Background(), Spec{Name: "flight-x", Image: "img"})
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	job, _ := cs.BatchV1().Jobs("cna").Get(context.Background(), name, metav1.GetOptions{})
	if job.Spec.TTLSecondsAfterFinished != nil {
		t.Errorf("ttl = %v, want nil (kept)", *job.Spec.TTLSecondsAfterFinished)
	}
}

func TestSanitizeDNS1123(t *testing.T) {
	cases := map[string]string{
		"flight-CNA0101-abc": "flight-cna0101-abc",
		"flight-CNA_0101":    "flight-cna-0101",
		"--Trim--":           "trim",
		"":                   "flight",
	}
	for in, want := range cases {
		if got := sanitizeDNS1123(in); got != want {
			t.Errorf("sanitizeDNS1123(%q) = %q, want %q", in, got, want)
		}
	}
}

func envValue(env []corev1.EnvVar, name string) string {
	for _, e := range env {
		if e.Name == name {
			return e.Value
		}
	}
	return ""
}
