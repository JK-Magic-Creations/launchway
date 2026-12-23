package container_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

type ended struct {
	out    agent.Outcome
	stderr string
	err    error
}

// fakeRoom is a disk with plenty of room, but for the reads it is told to answer short.
type fakeRoom struct {
	mu    sync.Mutex
	short container.Room
	below int
}

const plenty = 1 << 40

func (d *fakeRoom) read(string) (container.Room, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.below > 0 {
		d.below--
		return d.short, nil
	}
	return container.Room{Bytes: plenty, Files: plenty, Counted: true}, nil
}

func (d *fakeRoom) shortOnce() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.below = 1
}

// running starts a step whose workspace holds that many files, and gives how it ended.
func running(ctx context.Context, t *testing.T, f *fakeEngine, e *container.Executor, files int) <-chan ended {
	t.Helper()
	s := step(t, 0)
	for i := range files {
		if err := os.WriteFile(filepath.Join(s.Workspace, strings.Repeat("f", i+1)), make([]byte, 4096), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan ended, 1)
	go func() {
		var stderr bytes.Buffer
		out, err := e.Run(ctx, &bytes.Buffer{}, &stderr, s)
		done <- ended{out, stderr.String(), err}
	}()
	waitForStart(t, f)
	return done
}

func wantEndedForRoom(t *testing.T, r ended, short string) {
	t.Helper()
	if r.err != nil || r.out.Exit == 0 || r.out.Canceled || r.out.TimedOut || r.out.OOM || !strings.Contains(r.stderr, "--disk-floor-mib") || !strings.Contains(r.stderr, short+" free") {
		t.Fatalf("the step ended for room: %+v, %v, %q", r.out, r.err, r.stderr)
	}
}

// When a disk is below the floor the step that uses the most is ended and says why; the other goes on until the disk is below it again.
func TestAFullDiskEndsTheStepThatUsesTheMost(t *testing.T) {
	for name, short := range map[string]container.Room{
		"bytes": {Bytes: 1 << 20, Files: plenty, Counted: true},
		"files": {Bytes: plenty, Files: 5, Counted: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeEngine(t)
			f.hang = true
			pacer := wait.NewFakePacer()
			e, err := container.New(container.Config{Runtime: "podman", Socket: f.socket, MemoryBytes: 64 << 20, CPUs: 0.5, MaxTimeout: time.Minute,
				StopGrace: 100 * time.Millisecond, DiskFloorBytes: 1 << 30, Pacer: pacer})
			if err != nil {
				t.Fatal(err)
			}
			disk := &fakeRoom{short: short}
			container.SetRoom(e, disk.read)
			within, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			small, big := running(within, t, f, e, 1), running(within, t, f, e, 3)
			for pacer.Beats() < 2 && within.Err() == nil {
				runtime.Gosched()
			}
			end := func(done, other <-chan ended) {
				t.Helper()
				disk.shortOnce()
				pacer.Advance(5 * time.Second)
				select {
				case r := <-done:
					wantEndedForRoom(t, r, name)
				case r := <-other:
					t.Fatalf("the other step ended: %+v %q", r.out, r.stderr)
				case <-within.Done():
					t.Fatal("no step was ended")
				}
			}
			end(big, small)
			end(small, nil)
		})
	}
}
