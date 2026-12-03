package launcher

import (
	"context"
	"fmt"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/client"
)

// Docker launches each leg as a container through the Docker API, attaching it to
// the configured network so it resolves nats/adsb/operations by name.
type Docker struct {
	cli *client.Client
}

// NewDocker creates a launcher using the ambient Docker environment (DOCKER_HOST,
// or the mounted /var/run/docker.sock).
func NewDocker() (*Docker, error) {
	cli, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	if err != nil {
		return nil, fmt.Errorf("docker client: %w", err)
	}
	return &Docker{cli: cli}, nil
}

// Launch creates and starts the container, returning its id.
func (l *Docker) Launch(ctx context.Context, s Spec) (string, error) {
	cfg := &container.Config{
		Image:  s.Image,
		Env:    envSlice(s.Env),
		Labels: s.Labels,
	}
	hostCfg := &container.HostConfig{AutoRemove: s.AutoRemove}
	if s.Network != "" {
		hostCfg.NetworkMode = container.NetworkMode(s.Network)
	}
	resp, err := l.cli.ContainerCreate(ctx, cfg, hostCfg, nil, nil, sanitizeName(s.Name))
	if err != nil {
		return "", fmt.Errorf("create container: %w", err)
	}
	if err := l.cli.ContainerStart(ctx, resp.ID, container.StartOptions{}); err != nil {
		return resp.ID, fmt.Errorf("start container: %w", err)
	}
	return resp.ID, nil
}

// Close releases the Docker client.
func (l *Docker) Close() error { return l.cli.Close() }

func envSlice(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k, v := range m {
		out = append(out, k+"="+v)
	}
	return out
}
