package projects_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// A Project made before the graph existed has no node until the backfill reaches it. A module that places a resource in it before
// then must not be refused: the placement writes the Project's node in the same batch as its edge.
func TestAResourceIsPlacedInAProjectThatWasMadeBeforeTheGraphAndNotYetBackfilled(t *testing.T) {
	w := newGraphWorld(t, func(c *projects.Config) { c.Graph = nil })
	old := w.create(w.a, uuid.Nil, "old") // made while the part wrote no graph
	if _, err := w.node(projectRef(old.ID)); !errors.Is(err, graph.ErrNotFound) {
		t.Fatalf("a Project made before the graph has a node: %v", err)
	}
	graphed := w.withGraph()
	id := uuid.New()
	err := w.ping.Do(actortest.User(t.Context(), person, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
		b := graph.Batch{Nodes: []graph.Node{{Ref: graph.Ref{Kind: "ping.thing", Key: id.String()}, How: graph.Observed}}}
		if _, err := w.pings.WriteIn(ctx, u, b); err != nil {
			return err
		}
		_, err := graphed.Units().PlaceIn(ctx, u, thing, id, old.ID, projects.VisibilityPrivate)
		return err
	})
	if err != nil {
		t.Fatalf("the placement into a Project the backfill has not reached: %v", err)
	}
	n, err := w.node(projectRef(old.ID))
	if err != nil || !strings.Contains(string(n.Props), "old") {
		t.Fatalf("the node of the Project: %+v, %v", n, err)
	}
	if got := w.holds(old.ID, nil); !slices.Equal(got, []string{id.String()}) {
		t.Fatalf("the Project holds %v", got)
	}
}

// subscriber counts the subscriptions the part asks the queue for.
type subscriber struct{ asked int }

func (s *subscriber) Subscribe(context.Context, tenancy.Tx, tenancy.Scope, string) error {
	s.asked++
	return nil
}

// The subscription of an Organization to the backfill is written in the transaction of the change that asks for it. A change that
// rolls back leaves no subscription, so the next change must ask again: the part does not remember a subscription its process only
// wrote, never committed.
func TestTheSubscriptionToTheBackfillIsAskedAgainAfterAChangeRolledBack(t *testing.T) {
	w := newGraphWorld(t)
	sub := &subscriber{}
	w.svc.UseQueue(sub)
	errRolledBack := errors.New("rolled back")
	err := w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		if _, cerr := w.svc.Create(ctx, tx, w.a, uuid.Nil, "doomed"); cerr != nil {
			return cerr
		}
		return errRolledBack
	})
	if !errors.Is(err, errRolledBack) || sub.asked != 1 {
		t.Fatalf("the change that rolled back: %v, asked %d", err, sub.asked)
	}
	w.create(w.a, uuid.Nil, "kept")
	if sub.asked != 2 {
		t.Fatalf("the subscription was asked %d times, want it asked again by the change that committed", sub.asked)
	}
}

// A module cannot remove the node of a resource the register still places: the graph would say the resource has no home while the
// register keeps it. It takes the resource out of the register first; then the node goes, and a node written again does not bring
// the placement back.
func TestAModuleCannotRemoveTheNodeOfAResourceThatIsStillPlaced(t *testing.T) {
	w := newGraphWorld(t)
	home := projects.DefaultID(w.a.Organization().ID())
	id := uuid.New()
	if err := w.placeThing(id, home, true, nil); err != nil {
		t.Fatal(err)
	}
	ref := graph.Ref{Kind: "ping.thing", Key: id.String()}
	removeNode := func() error {
		return w.ping.Do(actortest.User(t.Context(), person, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
			_, err := w.pings.WriteIn(ctx, u, graph.Batch{Removes: []graph.Ref{ref}})
			return err
		})
	}
	if err := removeNode(); !errors.Is(err, graph.ErrStillHeld) {
		t.Fatalf("a removal of a node that is still placed: %v", err)
	}
	if _, err := w.node(ref); err != nil || !slices.Equal(w.holds(home, nil), []string{id.String()}) {
		t.Fatalf("the refused removal left the node %v and the Project holding %v", err, w.holds(home, nil))
	}
	err := w.ping.Do(actortest.User(t.Context(), person, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
		if err := w.svc.Units().RemoveIn(ctx, u, thing, id); err != nil {
			return err
		}
		_, err := w.pings.WriteIn(ctx, u, graph.Batch{Removes: []graph.Ref{ref}})
		return err
	})
	if err != nil {
		t.Fatalf("the removal after the register let the resource go: %v", err)
	}
	err = w.ping.Do(actortest.User(t.Context(), person, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
		if _, werr := w.pings.WriteIn(ctx, u, graph.Batch{Nodes: []graph.Node{{Ref: ref, How: graph.Observed}}}); werr != nil {
			return werr
		}
		// the act the unit records: the module places another resource, whose node it writes too
		other := uuid.New()
		if _, werr := w.pings.WriteIn(ctx, u, graph.Batch{Nodes: []graph.Node{{Ref: graph.Ref{Kind: "ping.thing", Key: other.String()}, How: graph.Observed}}}); werr != nil {
			return werr
		}
		_, werr := w.svc.Units().PlaceIn(ctx, u, thing, other, home, projects.VisibilityPrivate)
		return werr
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := w.holds(home, nil); slices.Contains(got, id.String()) {
		t.Fatalf("the graph says the Project holds %v after the register let the resource go", got)
	}
	err = w.ping.Do(actortest.User(t.Context(), person, uuid.New()), w.a, true, func(ctx context.Context, u *work.Unit) error {
		_, rerr := w.svc.Units().ResourceIn(ctx, u, thing, id)
		if !errors.Is(rerr, projects.ErrNotFound) {
			t.Errorf("the register still has the resource: %v", rerr)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
