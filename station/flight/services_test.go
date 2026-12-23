package flight

import (
	"slices"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

// withServices is a change of the step the server gives: the services and a size.
func withServices(services ...serviceWork) func(*stepWork) {
	return func(w *stepWork) {
		w.Services = services
		w.Resources = resourcesWork{CPUMillis: 500, CPULimitMillis: 1000, MemoryBytes: 1 << 30, MemoryLimitBytes: 2 << 30}
	}
}

// ready is a service with the check given.
func ready(kind, run string, port int, path string) serviceWork {
	s := serviceWork{Name: "db", Image: "registry.example.invalid/postgres:17"}
	s.Ready = &readyWork{Kind: kind, Run: run, Port: port, Path: path, EverySeconds: 2, WithinSeconds: 60}
	return s
}

// The services and the size the server gives reach the executor as they were written.
func TestTheServicesAndTheSizeOfAStepReachItsExecutor(t *testing.T) {
	db := ready("tcp", "", 5432, "")
	db.Env, db.Command, db.CPUMillis, db.MemoryBytes = []envWork{{Name: "PGDATA", Value: "/data"}}, []string{"postgres", "-c", "fsync=off"}, 250, 1<<29
	web := ready("http", "", 8080, "/health")
	web.Name = "web"
	job := ready("run", "check", 0, "")
	job.Name = "job"
	r := newRig(t, withServices(db, web, job, serviceWork{Name: "plain", Image: "x"}), nil)
	if _, sent, err := r.handle(work(t, 1)); err != nil || sent.Outcome != outcomeSucceeded {
		t.Fatalf("%+v, %v", sent, err)
	}
	s := r.e.steps[0]
	if s.Size != (agent.Size{CPUMillis: 500, CPULimitMillis: 1000, MemoryBytes: 1 << 30, MemoryLimitBytes: 2 << 30}) {
		t.Errorf("size %+v", s.Size)
	}
	if len(s.Services) != 4 {
		t.Fatalf("%d services", len(s.Services))
	}
	got := s.Services[0]
	if got.Name != "db" || got.CPUMillis != 250 || got.MemoryBytes != 1<<29 || !slices.Equal(got.Env, []string{"PGDATA=/data"}) || !slices.Equal(got.Command, []string{"postgres", "-c", "fsync=off"}) {
		t.Errorf("db: %+v", got)
	}
	for i, want := range []agent.Ready{{TCP: 5432}, {HTTP: 8080, Path: "/health"}, {Run: "check"}} {
		want.Every, want.Within = 2*time.Second, time.Minute
		if *s.Services[i].Ready != want {
			t.Errorf("%s: %+v, want %+v", s.Services[i].Name, *s.Services[i].Ready, want)
		}
	}
	if s.Services[3].Ready != nil {
		t.Error("a service with no check was given one")
	}
}

// A service that is not well formed fails the step before anything runs: a step never runs without a service it asked for.
func TestAStepWithAServiceThatIsNotWellFormedDoesNotRun(t *testing.T) {
	named := func(name string) serviceWork { return serviceWork{Name: name, Image: "x"} }
	for name, s := range map[string]serviceWork{
		"no name":          named(""),
		"a name of a path": named("../x"),
		"no image":         {Name: "db"},
		"an odd variable":  {Name: "db", Image: "x", Env: []envWork{{Name: "A B", Value: "1"}}},
		"no such check":    ready("ping", "", 80, ""),
		"no port":          ready("tcp", "", 0, ""),
		"no command":       ready("run", "", 0, ""),
	} {
		r := newRig(t, withServices(s), nil)
		if _, sent, err := r.handle(work(t, 1)); err != nil || sent.Code != stepCouldNotRun || len(r.e.steps) != 0 || r.e.pulls != 0 {
			t.Errorf("%s: %+v, %v, %d steps and %d pulls", name, sent, err, len(r.e.steps), r.e.pulls)
		}
	}
}
