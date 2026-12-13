package tenancy_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// trailCell is a cell on a fresh database, for tests of the installation's trail.
func trailCell(t *testing.T) *admin.Cell {
	t.Helper()
	pool, err := data.Open(t.Context(), data.Config{URL: testlib.DatabaseURL(t, fixture.Source())})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cell, err := admin.New(admin.Config{Name: "c1", Pool: pool, Clock: clock.NewFake(time.Date(2026, 12, 12, 1, 2, 3, 0, time.UTC))})
	if err != nil {
		t.Fatal(err)
	}
	return cell
}

// lastTrailEntry is the newest entry of the installation's trail and its facts.
func lastTrailEntry(t *testing.T, cell *admin.Cell) (admin.TrailEntry, map[string]any) {
	t.Helper()
	trail, err := cell.Trail(t.Context(), uuid.Nil, admin.MaxPageSize)
	if err != nil || len(trail) == 0 {
		t.Fatalf("the trail: %d entries, %v", len(trail), err)
	}
	last := trail[len(trail)-1]
	facts := map[string]any{}
	if err = json.Unmarshal(last.Facts, &facts); err != nil {
		t.Fatal(err)
	}
	return last, facts
}

func asked(ctx context.Context, a entry.Actor, c entry.Call) context.Context {
	return entry.WithCall(entry.WithActor(ctx, a), c)
}

// wantTrail is what the newest entry of the trail must say: its kind (when given), its actor and operator, and the facts given.
type wantTrail struct {
	kind, actor string
	operator    uuid.UUID
	facts       map[string]any
}

func checkLastTrailEntry(t *testing.T, cell *admin.Cell, what string, want wantTrail) {
	t.Helper()
	last, facts := lastTrailEntry(t, cell)
	ok := (want.kind == "" || last.Kind == want.kind) && last.ActorKind == want.actor && last.OperatorRef == want.operator
	for k, v := range want.facts {
		ok = ok && facts[k] == v
	}
	if want.facts == nil {
		ok = ok && len(facts) == 0
	}
	if !ok {
		t.Errorf("%s: %+v %v", what, last, facts)
	}
}

// The installation's trail names who asked for its work: an operator by its id, with the operation and the request it asked in;
// a job as the system, with its kind and its id; work nobody asked for as the system alone.
func TestTheTrailNamesTheCallerOfGlobalWork(t *testing.T) {
	cell := trailCell(t)
	noop := func(context.Context, data.DBTX) error { return nil }
	operator := uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a70")
	byOperator := asked(t.Context(), entry.Actor{Kind: entry.ActorOperator, Ref: operator, Via: entry.ViaToken},
		entry.Call{Operation: "createThing", Method: "POST", Request: "req-0001"})
	if err := admin.Global(byOperator, cell, "test.by_operator", noop); err != nil {
		t.Fatal(err)
	}
	checkLastTrailEntry(t, cell, "an operator's work", wantTrail{kind: "test.by_operator", actor: "operator", operator: operator,
		facts: map[string]any{"operation": "createThing", "request": "req-0001"}})
	job := uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a71")
	byJob := asked(t.Context(), entry.Actor{Kind: entry.ActorSystem, Via: entry.ViaJob}, entry.Call{Operation: "test.sweep", Request: job.String()})
	if err := admin.Global(byJob, cell, "test.by_job", noop); err != nil {
		t.Fatal(err)
	}
	checkLastTrailEntry(t, cell, "a job's work", wantTrail{kind: "test.by_job", actor: "system",
		facts: map[string]any{"operation": "test.sweep", "request": job.String()}})
	if err := admin.Global(t.Context(), cell, "test.by_nobody", noop); err != nil {
		t.Fatal(err)
	}
	checkLastTrailEntry(t, cell, "work nobody asked for", wantTrail{kind: "test.by_nobody", actor: "system"})
	org, err := cell.Create(byOperator, admin.CreateParams{Slug: "limited"})
	if err != nil {
		t.Fatal(err)
	}
	if err = cell.SetLimit(byOperator, org, tenancy.LimitRunningJobs, 3); err != nil {
		t.Fatal(err)
	}
	checkLastTrailEntry(t, cell, "an operator's limit", wantTrail{actor: "operator", operator: operator,
		facts: map[string]any{"request": "req-0001", "limit": "running_jobs"}})
}

// A person, a service or any actor other than the system and an operator may not work on the installation: the work is refused
// and leaves no entry.
func TestOnlyTheSystemOrAnOperatorWorksOnTheInstallation(t *testing.T) {
	cell := trailCell(t)
	noop := func(context.Context, data.DBTX) error { return nil }
	for name, ctx := range map[string]context.Context{
		"a call with no actor":   entry.WithCall(t.Context(), entry.Call{Operation: "createThing", Request: "req-0003"}),
		"an actor of no kind":    asked(t.Context(), entry.Actor{Via: entry.ViaToken}, entry.Call{Operation: "createThing", Request: "req-0004"}),
		"an operator with no id": asked(t.Context(), entry.Actor{Kind: entry.ActorOperator, Via: entry.ViaToken}, entry.Call{Request: "req-0005"}),
	} {
		if err := admin.Global(ctx, cell, "test.by_no_one_known", noop); !errors.Is(err, admin.ErrNotOperator) {
			t.Errorf("%s: %v", name, err)
		}
	}
	ran := false
	byPerson := asked(t.Context(), entry.Actor{Kind: entry.ActorPerson, Ref: uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a72"), Via: entry.ViaToken},
		entry.Call{Operation: "createThing", Request: "req-0002"})
	err := admin.Global(byPerson, cell, "test.by_person", func(context.Context, data.DBTX) error { ran = true; return nil })
	if !errors.Is(err, admin.ErrNotOperator) || ran {
		t.Errorf("a person's global work: ran %v, %v", ran, err)
	}
	trail, err := cell.Trail(t.Context(), uuid.Nil, admin.MaxPageSize)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range trail {
		if e.Kind == "test.by_person" || e.Kind == "test.by_no_one_known" {
			t.Errorf("the refused work left an entry: %+v", e)
		}
	}
}
