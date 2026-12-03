// Package launcher runs one Flight workload per leg — the "a pod/Job per leg"
// heart of the demo. It has two backends behind a single interface: Docker (the
// compose stand-in, one container per leg) and Kubernetes (one Job per leg).
package launcher

import (
	"context"
	"regexp"
	"strings"
)

// Spec describes one leg's workload. Network and AutoRemove are Docker-only; the
// Kubernetes backend ignores them (DNS and Job TTL cover the same ground).
type Spec struct {
	Name       string
	Image      string
	Env        map[string]string
	Labels     map[string]string
	Network    string // docker network to attach to; "" leaves the default
	AutoRemove bool   // remove the container/Job when the leg finishes
}

// Launcher launches one leg and reports a handle (container id or Job name) for
// logging. Close releases any backend client.
type Launcher interface {
	Launch(ctx context.Context, s Spec) (string, error)
	Close() error
}

var nameInvalid = regexp.MustCompile(`[^a-zA-Z0-9_.-]+`)

// sanitizeName keeps a Docker-legal container name.
func sanitizeName(name string) string {
	return strings.Trim(nameInvalid.ReplaceAllString(name, "-"), "-")
}

var dns1123Invalid = regexp.MustCompile(`[^a-z0-9-]+`)

// sanitizeDNS1123 produces a valid Kubernetes object name: lowercase
// alphanumerics and '-', no leading/trailing '-', at most 63 characters.
func sanitizeDNS1123(name string) string {
	s := dns1123Invalid.ReplaceAllString(strings.ToLower(name), "-")
	s = strings.Trim(s, "-")
	if len(s) > 63 {
		s = strings.Trim(s[:63], "-")
	}
	if s == "" {
		s = "flight"
	}
	return s
}
