package container_test

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

// sized is an executor on the fake engine whose operator allows a step more than it is given by default.
func sized(t *testing.T, f *fakeEngine) *container.Executor {
	t.Helper()
	e, err := container.New(container.Config{Runtime: "podman", Socket: f.socket, MemoryBytes: 64 << 20, CPUs: 0.5, MaxTimeout: time.Minute,
		MaxMemoryBytes: 256 << 20, MaxCPUs: 2, StopGrace: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// hostOf is the host settings of a container that was made.
func hostOf(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	host, ok := body["HostConfig"].(map[string]any)
	if !ok {
		t.Fatalf("no host config in %v", body)
	}
	return host
}

// The services are made before the step, on one network that the step joins, and each has its own environment and size and nothing of the
// step's: no workspace, no variable. All are removed.
func TestAStepsServicesShareItsNetworkAndNothingElse(t *testing.T) {
	f := newFakeEngine(t)
	s := step(t, 0)
	s.Services = []agent.Service{
		{Name: "db", Image: "registry.example/postgres@sha256:2222", Env: []string{"POSTGRES_PASSWORD=test"}, MemoryBytes: 128 << 20, CPUMillis: 250},
		{Name: "queue", Image: "registry.example/queue@sha256:3333", Command: []string{"serve", "--port", "1"}},
	}
	if _, err := executorWith(t, f, s); err != nil {
		t.Fatal(err)
	}
	f.locked(func() {
		if len(f.creates) != 3 || len(f.deletes) != 3 {
			t.Fatalf("%d made and %d removed, want 3 and 3", len(f.creates), len(f.deletes))
		}
		checkBeside(t, hostOf(t, f.creates[0]), hostOf(t, f.creates[1]), hostOf(t, f.creates[2]))
		if got := anyStrings(f.creates[0]["Env"]); !slices.Equal(got, []string{"POSTGRES_PASSWORD=test"}) {
			t.Errorf("the environment of db is %v", got)
		}
		if f.creates[0]["Cmd"] != nil || !slices.Equal(anyStrings(f.creates[1]["Cmd"]), []string{"serve", "--port", "1"}) || f.creates[1]["Entrypoint"] != nil {
			t.Errorf("commands %v and %v", f.creates[0]["Cmd"], f.creates[1]["Cmd"])
		}
		if got := anyStrings(f.creates[2]["Env"]); !slices.Equal(got, []string{"STEP=one"}) {
			t.Errorf("the environment of the step is %v", got)
		}
	})
}

// checkBeside checks the networks and sizes of two services and their step, and that a service has no more rights than it needs.
func checkBeside(t *testing.T, db, queue, step map[string]any) {
	t.Helper()
	if db["NetworkMode"] != "bridge" || queue["NetworkMode"] != "container:c1" || step["NetworkMode"] != "container:c1" {
		t.Errorf("networks %v, %v, %v: want the first one's for all", db["NetworkMode"], queue["NetworkMode"], step["NetworkMode"])
	}
	if db["Memory"] != float64(128<<20) || db["NanoCpus"] != float64(250_000_000) || queue["Memory"] != float64(512<<20) || queue["NanoCpus"] != float64(500_000_000) {
		t.Errorf("sizes: db %v %v, queue %v %v", db["Memory"], db["NanoCpus"], queue["Memory"], queue["NanoCpus"])
	}
	for i, host := range []map[string]any{db, queue} {
		if host["Binds"] != nil || host["Privileged"] != any(false) || !slices.Equal(anyStrings(host["CapDrop"]), []string{"ALL"}) || !slices.Equal(anyStrings(host["SecurityOpt"]), []string{"no-new-privileges"}) ||
			!slices.Equal(anyStrings(host["CapAdd"]), []string{"CHOWN", "DAC_OVERRIDE", "FOWNER", "SETGID", "SETUID"}) {
			t.Errorf("service %d: %v", i, host)
		}
	}
}

// Beside a service that names no CPU a step that names none has what is left of the Station's most, not all of it again.
func TestAStepLeavesItsServicesTheirPartOfTheCPUs(t *testing.T) {
	f := newFakeEngine(t)
	e, err := container.New(container.Config{Runtime: "podman", Socket: f.socket, MemoryBytes: 64 << 20, CPUs: 0.5, MaxTimeout: time.Minute, StopGrace: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	s := step(t, 0)
	s.Services = []agent.Service{{Name: "db", Image: "registry.example/postgres@sha256:2222"}}
	if _, err = e.Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, s); err != nil {
		t.Fatal(err)
	}
	f.locked(func() {
		if db, own := hostOf(t, f.creates[0])["NanoCpus"], hostOf(t, f.creates[1])["NanoCpus"]; db != float64(250_000_000) || own != float64(250_000_000) {
			t.Errorf("the service has %v and the step %v of 0.5 CPUs", db, own)
		}
	})
}

// executorWith runs a step on an executor of the fake engine and returns its outcome.
func executorWith(t *testing.T, f *fakeEngine, s agent.Step) (agent.Outcome, error) {
	t.Helper()
	return sized(t, f).Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, s)
}

// A step has the size it asks for, up to the operator's most, and one that asks for more makes no container.
func TestAStepHasTheSizeItAsksFor(t *testing.T) {
	f := newFakeEngine(t)
	s := step(t, 0)
	s.Size = agent.Size{CPUMillis: 1000, CPULimitMillis: 1500, MemoryBytes: 128 << 20, MemoryLimitBytes: 256 << 20}
	if _, err := executorWith(t, f, s); err != nil {
		t.Fatal(err)
	}
	f.locked(func() {
		if host := hostOf(t, f.creates[0]); host["Memory"] != float64(256<<20) || host["NanoCpus"] != float64(1_500_000_000) {
			t.Errorf("memory %v and CPUs %v: want the limits", host["Memory"], host["NanoCpus"])
		}
	})
	s.Size.MemoryLimitBytes++
	if _, err := executorWith(t, f, s); !errors.Is(err, agent.ErrTooLarge) {
		t.Errorf("%v: want the refusal of a step above the most", err)
	}
	f.locked(func() {
		if len(f.creates) != 1 {
			t.Errorf("a step that was refused made a container")
		}
	})
}

// Without a most of its own the Station gives a step no more than what it gives every step.
func TestByDefaultAStepMayNotAskForMoreThanEveryStepHas(t *testing.T) {
	f := newFakeEngine(t)
	s := step(t, 0)
	s.Size.MemoryBytes = 65 << 20
	if _, err := executor(t, f).Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, s); !errors.Is(err, agent.ErrTooLarge) {
		t.Errorf("%v: want ErrTooLarge", err)
	}
}

// A service that ended before the step starts fails the step with its exit status, its output is in the log, and nothing is left.
func TestAServiceThatEndedFailsTheStep(t *testing.T) {
	f := newFakeEngine(t)
	three := 3
	f.endsUnasked, f.stdout = &three, "no space left\n"
	s := step(t, 0)
	s.Services = []agent.Service{{Name: "db", Image: "registry.example/postgres@sha256:2222"}}
	var stderr bytes.Buffer
	_, err := sized(t, f).Run(t.Context(), &bytes.Buffer{}, &stderr, s)
	if not := (*agent.ServiceError)(nil); !errors.As(err, &not) || not.Service != "db" || !strings.Contains(not.Why, "ended before it was ready (exit 3)") {
		t.Fatalf("%v", err)
	}
	if !strings.Contains(stderr.String(), "db | ") || !strings.Contains(stderr.String(), "no space left") {
		t.Errorf("the log lacks what the service wrote: %q", stderr.String())
	}
	f.locked(func() {
		if len(f.creates) != 1 || len(f.deletes) != 1 {
			t.Errorf("%d made and %d removed: want the service alone, removed", len(f.creates), len(f.deletes))
		}
	})
}

// A step whose Stop closes while its services start is canceled, and they are removed.
func TestAStopWhileServicesStartIsACancel(t *testing.T) {
	f := newFakeEngine(t)
	stop := make(chan struct{})
	s := step(t, 0)
	s.Stop = stop
	s.Services = []agent.Service{{Name: "db", Image: "registry.example/postgres@sha256:2222", Ready: &agent.Ready{TCP: 1, Every: time.Minute, Within: time.Hour}}}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	go func() {
		<-f.started
		close(stop)
	}()
	if _, err := sized(t, f).Run(ctx, &bytes.Buffer{}, &bytes.Buffer{}, s); !errors.Is(err, container.ErrCancelled) {
		t.Fatalf("%v: want ErrCancelled", err)
	}
	f.locked(func() {
		if len(f.deletes) != 1 {
			t.Errorf("%d containers removed, want the service", len(f.deletes))
		}
	})
}

// The log of a step that failed says what its services wrote; that of a step that succeeded does not.
func TestAFailedStepSaysWhatItsServicesWrote(t *testing.T) {
	for exit, want := range map[int]bool{0: false, 4: true} {
		f := newFakeEngine(t)
		f.exit, f.stdout = exit, "duplicate key\n"
		s := step(t, 0)
		s.Services = []agent.Service{{Name: "db", Image: "registry.example/postgres@sha256:2222"}}
		var stderr bytes.Buffer
		out, err := sized(t, f).Run(t.Context(), &bytes.Buffer{}, &stderr, s)
		if err != nil || out.Exit != exit {
			t.Fatalf("%+v, %v", out, err)
		}
		if got := strings.Contains(stderr.String(), "service db still ran when the step failed\ndb | "); got != want {
			t.Errorf("exit %d: the log %q", exit, stderr.String())
		}
	}
}
