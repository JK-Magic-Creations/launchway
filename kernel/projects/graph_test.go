package projects_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// everyone lets a test read the graph.
type everyone struct{}

func (everyone) MayReadGraph(context.Context, tenancy.Scope) error { return nil }

// errHook is what a hook of the tests refuses with.
var errHook = errors.New("the hook refused")

// hookLog is what the hooks of the tests were told, in order, with the module that was told.
type hookLog struct{ calls []string }

// hook is the hooks of a module of the tests: it logs each call and refuses the call named by fail.
type hook struct {
	module string
	log    *hookLog
	fail   string
}

func (h hook) say(call string, n int) error {
	h.log.calls = append(h.log.calls, fmt.Sprintf("%s:%s:%d", h.module, call, n))
	if h.fail == call {
		return errHook
	}
	return nil
}

func (h hook) Created(_ context.Context, _ tenancy.Tx, _, _ uuid.UUID, path string) error {
	h.log.calls = append(h.log.calls, h.module+":Created:"+path)
	if h.fail == "Created" {
		return errHook
	}
	return nil
}

func (h hook) PathsChanged(_ context.Context, _ tenancy.Tx, _ uuid.UUID, ids []uuid.UUID, paths []string) error {
	if len(ids) != len(paths) {
		return errors.New("ids and paths differ")
	}
	return h.say("PathsChanged", len(ids))
}

func (h hook) Deleted(_ context.Context, _ tenancy.Tx, _ uuid.UUID, ids []uuid.UUID) error {
	return h.say("Deleted", len(ids))
}

func (h hook) ResourceMoved(_ context.Context, _ tenancy.Tx, _, _ uuid.UUID, _ string, _, _ uuid.UUID) error {
	return h.say("ResourceMoved", 1)
}

// graphWorld is the part on a graph that holds the Projects, the things of the ping module and the balls of the pong module, with
// the units of work of ping.
type graphWorld struct {
	*world
	g      *graph.Graph
	cfg    projects.Config
	kernel worktest.Units
	ping   worktest.Units
	pings  *graph.Units
}

func newGraphWorld(t *testing.T, change ...func(*projects.Config)) *graphWorld {
	t.Helper()
	return newGraphWorldWith(t, graph.Settings{}, change...)
}

// newGraphWorldWith is newGraphWorld with the graph's settings given.
func newGraphWorldWith(t *testing.T, set graph.Settings, change ...func(*projects.Config)) *graphWorld {
	t.Helper()
	cell, appURL := wall.NewCellAt(t)
	clk := clock.NewFake(start())
	mem := recordtest.Memory(entry.WithClock(clk))
	if err := projects.DeclareKinds(mem.Registry()); err != nil {
		t.Fatal(err)
	}
	reg := graph.NewRegistry()
	kinds := []string{"ping.thing", "pong.ball"}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(reg.Declare("projects", graph.ResolveDecl(projects.GraphDecl(), kinds)))
	must(reg.Declare("ping", graph.Decl{Nodes: []graph.NodeKind{{Name: "ping.thing", Explain: "A thing.", Props: []graph.Prop{{Name: "name", Type: graph.PropString, Max: 40}}}}}))
	must(reg.Declare("pong", graph.Decl{Nodes: []graph.NodeKind{{Name: "pong.ball", Explain: "A ball."}}}))
	must(reg.Seal())
	g, err := graph.New(reg, set)
	must(err)
	cfg := projects.Config{Recorder: mem, Clock: clk, Graph: g, Kinds: map[string][]projects.KindDecl{
		pingModule:  {{Name: thing, Explain: "A thing the ping module keeps."}},
		otherModule: {{Name: other, Explain: "A ball the pong module keeps."}},
	}}
	for _, c := range change {
		c(&cfg)
	}
	svc, err := projects.New(cfg)
	must(err)
	w := &world{t: t, mem: mem, svc: svc, clock: clk, a: wall.NewOrganization(t, cell, "projects-a"), b: wall.NewOrganization(t, cell, "projects-b"), cell: &wallCell{appURL: appURL}}
	return &graphWorld{world: w, g: g, cfg: cfg, pings: g.UnitsFor("ping", nil, nil),
		ping:   worktest.Units{Module: pingModule, Recorder: mem, Checker: wall.Checker(t, cell)},
		kernel: worktest.Units{Module: "projects", Recorder: mem, Checker: wall.Checker(t, cell)}}
}

func projectRef(id uuid.UUID) graph.Ref { return graph.Ref{Kind: "projects.project", Key: id.String()} }

// node reads a node as the graph holds it now.
func (w *graphWorld) node(ref graph.Ref) (graph.NodeSpan, error) {
	var n graph.NodeSpan
	err := w.mem.InOrg(actortest.Job(w.t.Context(), "test.read", uuid.New()), w.a, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		n, err = w.g.Node(ctx, tx, w.a, everyone{}, ref, nil)
		return err
	})
	return n, err
}

// holds lists what a Project holds now, as the graph says it, by the keys of the resources.
func (w *graphWorld) holds(project uuid.UUID, at *time.Time) []string {
	w.t.Helper()
	var keys []string
	err := w.mem.InOrg(actortest.Job(w.t.Context(), "test.read", uuid.New()), w.a, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		for _, kind := range []string{"projects.holds"} {
			page, err := w.g.Neighbors(ctx, tx, w.a, everyone{}, graph.NeighborQuery{Of: projectRef(project), Kind: kind, Direction: graph.Out, At: at})
			if err != nil {
				return err
			}
			for _, n := range page.Items {
				keys = append(keys, n.Node.Key)
			}
		}
		return nil
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return keys
}

// thingNode writes the node of a thing of the ping module and places the thing, in one unit of ping; fail ends the unit with an error.
func (w *graphWorld) placeThing(id, project uuid.UUID, node bool, fail error) error {
	return w.ping.Do(actortest.User(w.t.Context(), person, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
		if node {
			b := graph.Batch{Nodes: []graph.Node{{Ref: graph.Ref{Kind: "ping.thing", Key: id.String()}, Props: map[string]any{"name": "first"}, How: graph.Observed}}}
			if _, err := w.pings.WriteIn(ctx, u, b); err != nil {
				return err
			}
		}
		if _, err := w.svc.Units().PlaceIn(ctx, u, thing, id, project, projects.VisibilityPrivate); err != nil {
			return err
		}
		return fail
	})
}

// A Project is a node of the graph, written with the change that made it: its name, its path and whether it is archived follow every
// rename, move and archive, below it too; a deleted Project's node ends.
func TestAProjectIsANodeOfTheGraphWrittenWithEachChange(t *testing.T) {
	w := newGraphWorld(t)
	a := w.create(w.a, uuid.Nil, "alpha")
	b := w.create(w.a, a.ID, "beta")
	c := w.create(w.a, b.ID, "gamma")
	if n, err := w.node(projectRef(c.ID)); err != nil || !strings.Contains(string(n.Props), `"path": "alpha/beta/gamma"`) || n.Writer != "projects" {
		t.Fatalf("a made Project: %+v, %v", n, err)
	}
	x := "x"
	if _, err := w.update(w.a, a.ID, projects.Change{Name: &x}); err != nil {
		t.Fatal(err)
	}
	if n, err := w.node(projectRef(c.ID)); err != nil || !strings.Contains(string(n.Props), `"path": "x/beta/gamma"`) {
		t.Fatalf("below a renamed Project: %+v, %v", n, err)
	}
	w.archiveMoveAndDelete(t, b, c)
}

// archiveMoveAndDelete goes on with the Projects of the test above: an archive and a restore, a move to the top and a deletion.
func (w *graphWorld) archiveMoveAndDelete(t *testing.T, b, c projects.Project) {
	t.Helper()
	yes := true
	if _, err := w.update(w.a, b.ID, projects.Change{Archived: &yes}); err != nil {
		t.Fatal(err)
	}
	if n, err := w.node(projectRef(b.ID)); err != nil || !strings.Contains(string(n.Props), `"archived": true`) {
		t.Fatalf("an archived Project: %+v, %v", n, err)
	}
	no := false
	if _, err := w.update(w.a, b.ID, projects.Change{Archived: &no}); err != nil {
		t.Fatal(err)
	}
	top := uuid.Nil
	if _, err := w.update(w.a, c.ID, projects.Change{Parent: &top}); err != nil {
		t.Fatal(err)
	}
	if n, err := w.node(projectRef(c.ID)); err != nil || !strings.Contains(string(n.Props), `"path": "gamma"`) {
		t.Fatalf("a moved Project: %+v, %v", n, err)
	}
	w.must(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := w.svc.Delete(ctx, tx, w.a, c.ID, false, nil)
		return err
	})
	if _, err := w.node(projectRef(c.ID)); !errors.Is(err, graph.ErrNotFound) {
		t.Fatalf("a deleted Project's node: %v", err)
	}
	if _, err := w.node(projectRef(projects.DefaultID(w.a.Organization().ID()))); err != nil {
		t.Fatalf("the default Project: %v", err)
	}
}

// What a Project holds is an edge from it to the resource, written in the unit that places it: it commits with the unit and is gone
// with it, and a placement whose resource has no node in the graph is refused with nothing left.
func TestAPlaceAndItsEdgeCommitTogether(t *testing.T) {
	w := newGraphWorld(t)
	home := projects.DefaultID(w.a.Organization().ID())
	id := uuid.New()
	boom := errors.New("the module's own change failed")
	if err := w.placeThing(id, home, true, boom); !errors.Is(err, boom) {
		t.Fatalf("a unit that failed: %v", err)
	}
	if got := w.holds(home, nil); len(got) != 0 {
		t.Fatalf("a placement that was rolled back holds an edge: %v", got)
	}
	if err := w.placeThing(id, home, true, nil); err != nil {
		t.Fatal(err)
	}
	if got := w.holds(home, nil); !slices.Equal(got, []string{id.String()}) {
		t.Fatalf("the home of a placed thing: %v", got)
	}
	if err := w.placeThing(uuid.New(), home, false, nil); !errors.Is(err, graph.ErrNoNode) {
		t.Fatalf("a placement whose resource has no node: %v", err)
	}
}

// Moving a resource ends the edge of the home it left and begins the edge of the home it goes to, in one change, and the old home is
// still answered at the time before; removing it ends the edge.
func TestAMoveEndsTheOldHoldsEdgeAndBeginsTheNew(t *testing.T) {
	w := newGraphWorld(t)
	home := projects.DefaultID(w.a.Organization().ID())
	folder := w.create(w.a, uuid.Nil, "folder")
	id := uuid.New()
	if err := w.placeThing(id, home, true, nil); err != nil {
		t.Fatal(err)
	}
	before := time.Now()
	err := w.ping.Do(actortest.User(t.Context(), person, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, merr := w.svc.Units().MoveIn(ctx, u, thing, id, folder.ID)
		return merr
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := w.holds(home, nil); len(got) != 0 {
		t.Fatalf("the old home after the move: %v", got)
	}
	if got := w.holds(folder.ID, nil); !slices.Equal(got, []string{id.String()}) {
		t.Fatalf("the new home after the move: %v", got)
	}
	if got := w.holds(home, &before); !slices.Equal(got, []string{id.String()}) {
		t.Fatalf("the old home before the move: %v", got)
	}
	err = w.ping.Do(actortest.User(t.Context(), person, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
		return w.svc.Units().RemoveIn(ctx, u, thing, id)
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := w.holds(folder.ID, nil); len(got) != 0 {
		t.Fatalf("a removed resource is still held: %v", got)
	}
}

// A person moves a resource of any module with the kernel's own form: it must be in the Project the person names, the move is one
// change in the register and the graph, and moving it where it is changes nothing.
func TestAPersonMovesAResourceOfAnyModule(t *testing.T) {
	w := newGraphWorld(t)
	home := projects.DefaultID(w.a.Organization().ID())
	folder := w.create(w.a, uuid.Nil, "folder")
	id := uuid.New()
	if err := w.placeThing(id, home, true, nil); err != nil {
		t.Fatal(err)
	}
	move := func(from, to uuid.UUID) error {
		return w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
			_, err := w.svc.MoveResourceOf(ctx, tx, w.a, from, id, to)
			return err
		})
	}
	if err := move(folder.ID, home); !errors.Is(err, projects.ErrNotFound) {
		t.Fatalf("a resource that is not in the Project named: %v", err)
	}
	if err := move(home, folder.ID); err != nil {
		t.Fatal(err)
	}
	if err := move(folder.ID, folder.ID); err != nil {
		t.Fatalf("a move to where it is: %v", err)
	}
	if got := w.holds(folder.ID, nil); !slices.Equal(got, []string{id.String()}) {
		t.Fatalf("after the move: %v", got)
	}
	var held []projects.Resource
	w.must(w.a, func(ctx context.Context, tx tenancy.Tx) (err error) {
		held, err = w.svc.Held(ctx, tx, w.a, folder.ID, "", "", uuid.Nil, 10, true)
		return err
	})
	if len(held) != 1 || held[0].ID != id || held[0].Kind != "ping.thing" {
		t.Fatalf("what the Project holds: %+v", held)
	}
}

// A path of the most the database keeps is written whole: the node's property and the budget of properties hold it.
func TestTheLongestPathIsWrittenWholeIntoTheGraph(t *testing.T) {
	w := newGraphWorld(t, func(c *projects.Config) { c.DepthCeiling, c.Depth = projects.HardDepth, projects.HardDepth })
	parent := uuid.Nil
	var last projects.Project
	for i := range 64 {
		name := strings.Repeat(string(rune('a'+i%26)), 63)
		last = w.create(w.a, parent, name)
		parent = last.ID
	}
	if len(last.Path) != 64*63+63 {
		t.Fatalf("the path is %d bytes", len(last.Path))
	}
	n, err := w.node(projectRef(last.ID))
	if err != nil || !strings.Contains(string(n.Props), last.Path) {
		t.Fatalf("the longest path in the graph: %v", err)
	}
}

// The hooks of the modules hear of every change of the Projects, in the order of the modules' names, in the transaction: an error
// of one fails the change and leaves nothing.
func TestTheHooksOfTheModulesHearOfTheProjectsInOrder(t *testing.T) {
	log := &hookLog{}
	w := newGraphWorld(t, func(c *projects.Config) {
		c.HookBatch = 2
		c.Hooks = []projects.NamedHooks{{Module: "zeta", Hooks: hook{module: "zeta", log: log}}, {Module: "alpha", Hooks: hook{module: "alpha", log: log}}}
	})
	a := w.create(w.a, uuid.Nil, "alpha")
	if !slices.Equal(log.calls, []string{"alpha:Created:default", "zeta:Created:default", "alpha:Created:alpha", "zeta:Created:alpha"}) {
		t.Fatalf("a made Project: %v", log.calls)
	}
	for _, name := range []string{"one", "two", "three", "four"} {
		w.create(w.a, a.ID, name)
	}
	log.calls = nil
	renamed := "renamed"
	if _, err := w.update(w.a, a.ID, projects.Change{Name: &renamed}); err != nil {
		t.Fatal(err)
	}
	want := []string{"alpha:PathsChanged:2", "zeta:PathsChanged:2", "alpha:PathsChanged:2", "zeta:PathsChanged:2", "alpha:PathsChanged:1", "zeta:PathsChanged:1"}
	if !slices.Equal(log.calls, want) {
		t.Fatalf("a rename of five Projects, two at a call: %v", log.calls)
	}
	log.calls = nil
	w.must(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := w.svc.Delete(ctx, tx, w.a, a.ID, true, nil)
		return err
	})
	want = []string{"alpha:Deleted:2", "zeta:Deleted:2", "alpha:Deleted:2", "zeta:Deleted:2", "alpha:Deleted:1", "zeta:Deleted:1"}
	if !slices.Equal(log.calls, want) {
		t.Fatalf("a recursive deletion of five Projects: %v", log.calls)
	}
}

func TestAHookThatRefusesFailsTheChangeAndLeavesNothing(t *testing.T) {
	for _, call := range []string{"Created", "PathsChanged", "Deleted"} {
		t.Run(call, func(t *testing.T) {
			log := &hookLog{}
			fail := ""
			w := newGraphWorld(t, func(c *projects.Config) {
				c.Hooks = []projects.NamedHooks{{Module: "inventory", Hooks: hookFailing{hook{module: "inventory", log: log}, &fail}}}
			})
			a := w.create(w.a, uuid.Nil, "alpha")
			fail = call
			var err error
			switch call {
			case "Created":
				err = w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
					_, cerr := w.svc.Create(ctx, tx, w.a, uuid.Nil, "beta")
					return cerr
				})
				if _, rerr := w.resolve(w.a, "beta"); !errors.Is(rerr, projects.ErrNotFound) {
					t.Errorf("the Project of a refused creation: %v", rerr)
				}
			case "PathsChanged":
				renamed := "renamed"
				_, err = w.update(w.a, a.ID, projects.Change{Name: &renamed})
				if got, rerr := w.resolve(w.a, "alpha"); rerr != nil || got.ID != a.ID {
					t.Errorf("the Project of a refused rename: %+v, %v", got, rerr)
				}
				if n, nerr := w.node(projectRef(a.ID)); nerr != nil || strings.Contains(string(n.Props), "renamed") {
					t.Errorf("the node of a refused rename: %+v, %v", n, nerr)
				}
			default:
				err = w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
					_, derr := w.svc.Delete(ctx, tx, w.a, a.ID, false, nil)
					return derr
				})
				if _, rerr := w.resolve(w.a, "alpha"); rerr != nil {
					t.Errorf("the Project of a refused deletion: %v", rerr)
				}
			}
			if !errors.Is(err, errHook) {
				t.Errorf("the change was not refused by the hook of the module: %v", err)
			}
		})
	}
}

// hookFailing is a hook that refuses the call named by *fail, read when the call is made.
type hookFailing struct {
	hook
	fail *string
}

func (h hookFailing) Created(ctx context.Context, tx tenancy.Tx, org, id uuid.UUID, path string) error {
	h.hook.fail = *h.fail
	return h.hook.Created(ctx, tx, org, id, path)
}

func (h hookFailing) PathsChanged(ctx context.Context, tx tenancy.Tx, org uuid.UUID, ids []uuid.UUID, paths []string) error {
	h.hook.fail = *h.fail
	return h.hook.PathsChanged(ctx, tx, org, ids, paths)
}

func (h hookFailing) ResourceMoved(ctx context.Context, tx tenancy.Tx, org, id uuid.UUID, kind string, from, to uuid.UUID) error {
	h.hook.fail = *h.fail
	return h.hook.ResourceMoved(ctx, tx, org, id, kind, from, to)
}

func (h hookFailing) Deleted(ctx context.Context, tx tenancy.Tx, org uuid.UUID, ids []uuid.UUID) error {
	h.hook.fail = *h.fail
	return h.hook.Deleted(ctx, tx, org, ids)
}

// The Projects an Organization made before the graph are written into it by the backfill job, once, and the job ends its schedule; a
// second run finds the graph whole and changes nothing.
func TestTheBackfillWritesTheProjectsThatWereThereBeforeTheGraph(t *testing.T) {
	w := newGraphWorld(t, func(c *projects.Config) { c.Graph = nil })
	a := w.create(w.a, uuid.Nil, "alpha")
	b := w.create(w.a, a.ID, "beta")
	if _, err := w.node(projectRef(b.ID)); !errors.Is(err, graph.ErrNotFound) {
		t.Fatalf("before the backfill: %v", err)
	}
	cfg := w.cfg
	cfg.Graph = w.g
	graphed, err := projects.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	run := func() error { _, rerr := w.backfillAll(t.Context(), graphed); return rerr }
	if err = run(); !errors.Is(err, projects.ErrStopSchedule) {
		t.Fatalf("the first run: %v", err)
	}
	for _, id := range []uuid.UUID{a.ID, b.ID, projects.DefaultID(w.a.Organization().ID())} {
		if _, nerr := w.node(projectRef(id)); nerr != nil {
			t.Fatalf("after the backfill: %v", nerr)
		}
	}
	before, berr := w.node(projectRef(b.ID))
	if err = run(); !errors.Is(err, projects.ErrStopSchedule) {
		t.Fatalf("the second run: %v", err)
	}
	if after, aerr := w.node(projectRef(b.ID)); berr != nil || aerr != nil || after.Begun != before.Begun || after.ID != before.ID {
		t.Fatalf("a second run changed what was there: %+v then %+v (%v, %v)", before, after, berr, aerr)
	}
}
