package projects_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// A resource placed in a Project while that Project is renamed waits for the rename, and writes the Project's node as it is then:
// not as it was read before the wait.
func TestAPlacementBesideARenameWritesTheNameTheProjectHasAfterIt(t *testing.T) {
	w := newGraphWorld(t)
	folder := w.create(w.a, uuid.Nil, "folder")
	renamed, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
			name := "renamed"
			_, err := w.svc.Update(ctx, tx, w.a, folder.ID, projects.Change{Name: &name}, nil)
			close(renamed)
			<-release
			return err
		})
	}()
	<-renamed
	placed := make(chan error, 1)
	go func() { placed <- w.placeThing(uuid.New(), folder.ID, true, nil) }()
	watch := testlib.Watch(t, w.cell.appURL)
	for i := 0; !watch.LockWaiting(t.Context()); i++ {
		if i > 500 {
			t.Fatal("the placement did not come to wait for the rename")
		}
		if err := wait.For(t.Context(), "the placement to wait for a lock", 10*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	close(release)
	if err := errors.Join(<-done, <-placed); err != nil {
		t.Fatal(err)
	}
	n, err := w.node(projectRef(folder.ID))
	if err != nil || !strings.Contains(string(n.Props), `"renamed"`) || strings.Contains(string(n.Props), "folder") {
		t.Fatalf("the node of the Project after both: %s (%v)", n.Props, err)
	}
}

// Where a resource was and when is kept whatever gap is set: an edge that says which Project holds a resource is never reopened, so
// a move there and back does not say the resource was in both.
func TestAMoveThereAndBackNeverSaysAResourceWasInBoth(t *testing.T) {
	w := newGraphWorldWith(t, graph.Settings{ReopenGap: graph.Gap(time.Minute)})
	home := projects.DefaultID(w.a.Organization().ID())
	folder := w.create(w.a, uuid.Nil, "folder")
	id := uuid.New()
	if err := w.placeThing(id, home, true, nil); err != nil {
		t.Fatal(err)
	}
	move := func(from, to uuid.UUID) {
		w.must(w.a, func(ctx context.Context, tx tenancy.Tx) error {
			_, err := w.svc.MoveResourceOf(ctx, tx, w.a, from, id, to)
			return err
		})
	}
	move(home, folder.ID)
	between := time.Now()
	move(folder.ID, home)
	if got := w.holds(home, &between); len(got) != 0 {
		t.Errorf("the home it had left is said to hold it: %v", got)
	}
	if got := w.holds(folder.ID, &between); !slices.Equal(got, []string{id.String()}) {
		t.Errorf("the home it was in: %v", got)
	}
}

// filled runs the job until it stops its schedule, letting the settle delay pass between runs.
func (w *graphWorld) filled(svc *projects.Service) {
	w.t.Helper()
	for range 20 {
		if _, err := w.backfillAll(w.t.Context(), svc); errors.Is(err, projects.ErrStopSchedule) {
			return
		} else if err != nil {
			w.t.Fatal(err)
		}
		w.clock.Advance(time.Hour)
	}
	w.t.Fatal("the job did not stop its schedule")
}

func (w *graphWorld) resweep(svc *projects.Service) {
	w.t.Helper()
	w.must(w.a, func(ctx context.Context, tx tenancy.Tx) error { return svc.Resweep(ctx, tx, w.a) })
}

// without is the part as a build from before the graph is: it changes the Projects and tells the graph nothing.
func (w *graphWorld) without() *projects.Service {
	w.t.Helper()
	cfg := w.cfg
	cfg.Graph = nil
	svc, err := projects.New(cfg)
	if err != nil {
		w.t.Fatal(err)
	}
	return svc
}

func (w *graphWorld) rename(svc *projects.Service, id uuid.UUID, name string) {
	w.t.Helper()
	w.must(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := svc.Update(ctx, tx, w.a, id, projects.Change{Name: &name}, nil)
		return err
	})
}

func (w *graphWorld) named(id uuid.UUID, name string) {
	w.t.Helper()
	n, err := w.node(projectRef(id))
	if err != nil || !strings.Contains(string(n.Props), `"`+name+`"`) {
		w.t.Errorf("the node of the Project holds %s (%v), want the name %s", n.Props, err, name)
	}
}

// An older build that serves during a rollout renames a Project the walk has already passed: the second look finds it, by when it
// was changed, not only by when it was made.
func TestAProjectAnOlderBuildRenamesWhileTheGraphIsFilledIsFound(t *testing.T) {
	w := newGraphWorld(t)
	old := w.without()
	p := w.create(w.a, uuid.Nil, "first")
	w.clock.Set(time.Now().Add(time.Hour))
	if err := w.backfill(t.Context(), w.svc); err != nil { // the walk: every Project, in one page
		t.Fatal(err)
	}
	w.clock.Advance(time.Minute)
	w.rename(old, p.ID, "second")
	w.filled(w.svc)
	w.named(p.ID, "second")
}

// After a rollback to an older build and a roll forward, the server that starts looks again: what changed is written and the nodes
// of the Projects that were deleted meanwhile are ended. An Organization where nothing changed is left alone.
func TestAServerThatStartsFindsWhatAnOlderBuildChangedSinceTheGraphWasFilled(t *testing.T) {
	w := newGraphWorld(t)
	w.clock.Set(time.Now().Add(time.Hour))
	kept := w.create(w.a, uuid.Nil, "kept")
	gone := w.create(w.a, uuid.Nil, "gone")
	w.filled(w.svc)
	sub := &subscriber{}
	w.svc.UseQueue(sub)

	w.clock.Advance(24 * time.Hour)
	w.resweep(w.svc)
	if sub.asked != 0 {
		t.Fatalf("nothing changed and the job was asked for %d times", sub.asked)
	}

	for _, change := range []struct {
		name string
		make func(old *projects.Service)
		ok   func()
	}{
		{"a rename", func(old *projects.Service) { w.rename(old, kept.ID, "again") }, func() { w.named(kept.ID, "again") }},
		{"a deletion", func(old *projects.Service) {
			w.must(w.a, func(ctx context.Context, tx tenancy.Tx) error {
				_, err := old.Delete(ctx, tx, w.a, gone.ID, false, nil)
				return err
			})
		}, func() {
			if _, err := w.node(projectRef(gone.ID)); !errors.Is(err, graph.ErrNotFound) {
				t.Errorf("the node of a deleted Project: %v", err)
			}
		}},
	} {
		w.clock.Advance(24 * time.Hour)
		change.make(w.without())
		asked := sub.asked
		w.resweep(w.svc)
		if sub.asked != asked+1 {
			t.Fatalf("%s by an older build: the job was asked for %d times", change.name, sub.asked-asked)
		}
		w.filled(w.svc)
		change.ok()
	}
}

// An Organization nobody changes is filled when a server starts, and one where resources are only placed is filled too.
func TestAnOrganizationNobodyChangesIsFilled(t *testing.T) {
	w := newGraphWorld(t)
	w.clock.Set(time.Now().Add(time.Hour))
	old := w.without()
	var p projects.Project
	w.must(w.a, func(ctx context.Context, tx tenancy.Tx) (err error) {
		p, err = old.Create(ctx, tx, w.a, uuid.Nil, "quiet")
		return err
	})
	sub := &subscriber{}
	w.svc.UseQueue(sub)
	w.resweep(w.svc)
	if sub.asked != 1 {
		t.Fatalf("a server that starts asked for the job %d times", sub.asked)
	}
	if err := w.placeThing(uuid.New(), p.ID, true, nil); err != nil {
		t.Fatal(err)
	}
	if sub.asked != 2 {
		t.Errorf("a placement asked for the job %d times", sub.asked-1)
	}
	w.filled(w.svc)
	w.named(p.ID, "quiet")
}
