//go:build runtime

package container_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

// The runtime that answers says what it is: an executor set to Docker is refused where that is Podman, and only there.
func TestRealPodmanIsNotTakenForDocker(t *testing.T) {
	rt, sock := runtimeSocket(t)
	e, err := container.New(container.Config{Runtime: "docker", Socket: sock, MemoryBytes: 64 << 20, CPUs: 1, MaxTimeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]error{"docker": nil, "podman": container.ErrPodman}[rt]
	if err = e.CheckEngine(t.Context()); !errors.Is(err, want) {
		t.Errorf("%s: %v", rt, err)
	}
}
