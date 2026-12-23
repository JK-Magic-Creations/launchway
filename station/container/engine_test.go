package container_test

import (
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

// Only a Podman that is taken for Docker is refused. An engine that does not answer the question is neither.
func TestPodmanIsNotTakenForDocker(t *testing.T) {
	for name, c := range map[string]struct {
		executor   func(*testing.T, *fakeEngine) *container.Executor
		components []string
		podman     bool
		fails      bool
	}{
		"Docker":                 {executor: docker, components: []string{"Engine", "containerd", "runc"}},
		"Podman for Docker":      {executor: docker, components: []string{"Podman Engine", "Conmon"}, podman: true, fails: true},
		"Podman set as Podman":   {executor: executor, components: []string{"Podman Engine", "Conmon"}},
		"Docker does not answer": {executor: docker, fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeEngine(t)
			f.components = c.components
			err := c.executor(t, f).CheckEngine(t.Context())
			if errors.Is(err, container.ErrPodman) != c.podman || (err != nil) != c.fails {
				t.Errorf("the check: %v", err)
			}
		})
	}
}
