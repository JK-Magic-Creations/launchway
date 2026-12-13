package core

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// trailFrom and trailUntil bound a window wide enough for every entry a test writes, whatever the database's clock says.
var trailFrom, trailUntil = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)

// wholeTrail is that window as the one "month" of a read: the core takes the months it is given and reads each by one statement.
func wholeTrail() []TrailMonth {
	return []TrailMonth{{From: trailFrom, Until: trailUntil, CursorAt: trailUntil, CursorID: uuid.Max}}
}

// trailOfTwo is a cell in which an operator made two Organizations, and that operator's context naming the call.
func trailOfTwo(t *testing.T) (*Cell, uuid.UUID, context.Context) {
	t.Helper()
	c := newCell(t)
	operator := uuid.New()
	as := WithCaller(t.Context(), Caller{Kind: cellActorOperator, Ref: operator, Operation: "listInstallationTrail", Request: "r-1"})
	for _, slug := range []string{"first", "second"} {
		if _, err := c.Create(as, CreateParams{Slug: slug}); err != nil {
			t.Fatal(err)
		}
	}
	return c, operator, as
}

// Only an operator reads the installation's trail: nobody, the system, a person and an operator with no id are refused, as is a
// query with no window or a page out of bounds.
func TestTheCoreRefusesTheInstallationsTrailToAnyoneButAnOperator(t *testing.T) {
	c, operator, as := trailOfTwo(t)
	q := TrailQuery{Months: wholeTrail(), Limit: 1}
	for name, ctx := range map[string]context.Context{
		"nobody": t.Context(),
		"system": WithCaller(t.Context(), Caller{Kind: cellActorSystem}),
		"person": WithCaller(t.Context(), Caller{Kind: "person", Ref: operator}),
		"no id":  WithCaller(t.Context(), Caller{Kind: cellActorOperator}),
	} {
		if _, err := c.ReadTrail(ctx, q); !errors.Is(err, ErrNotOperator) {
			t.Errorf("%s read the trail: %v", name, err)
		}
		if _, err := c.TrailEntryByID(ctx, uuid.New(), wholeTrail()); !errors.Is(err, ErrNotOperator) {
			t.Errorf("%s read an entry: %v", name, err)
		}
	}
	backwards := []TrailMonth{{From: trailUntil, Until: trailFrom, CursorAt: trailFrom, CursorID: uuid.Max}}
	oldestFirst := []TrailMonth{{From: trailFrom, Until: trailFrom.AddDate(0, 1, 0)}, {From: trailFrom.AddDate(0, 1, 0), Until: trailFrom.AddDate(0, 2, 0)}}
	tooMany := make([]TrailMonth, MaxTrailMonths+1)
	for i := range tooMany {
		tooMany[i] = TrailMonth{From: trailUntil.AddDate(0, -i-1, 0), Until: trailUntil.AddDate(0, -i, 0)}
	}
	for _, bad := range []TrailQuery{
		{Months: wholeTrail()}, {Months: backwards, Limit: 1}, {Months: wholeTrail(), Limit: MaxPageSize + 1}, {Limit: 1},
		{Months: oldestFirst, Limit: 1}, {Months: tooMany, Limit: 1},
		{Months: wholeTrail(), Limit: 1, Kind: reasonCreate, Operator: operator},
	} {
		if _, err := c.ReadTrail(as, bad); !errors.Is(err, ErrInvalidTrailQuery) {
			t.Errorf("the query %+v: %v", bad, err)
		}
	}
}

// An operator reads the installation's trail a page at a time, newest first: a page of one carries the position of the next,
// which reads on; the newest entry is the operator's read itself, with the call in its facts; an entry is read by its id.
func TestTheCoreReadsTheInstallationsTrailForAnOperator(t *testing.T) {
	c, operator, as := trailOfTwo(t)
	q := TrailQuery{Months: wholeTrail(), Limit: 1}
	first, err := c.ReadTrail(as, q)
	if err != nil || len(first.Entries) != 1 || first.Next == nil || first.Next.ID != first.Entries[0].ID {
		t.Fatalf("the first page: %+v %v", first, err)
	}
	q.Months[0].CursorAt, q.Months[0].CursorID = first.Next.At, first.Next.ID
	second, err := c.ReadTrail(as, q)
	if err != nil || len(second.Entries) != 1 || second.Entries[0].ID == first.Entries[0].ID {
		t.Fatalf("the second page: %+v %v", second, err)
	}
	read := first.Entries[0]
	checkOperatorsRead(t, read, operator)
	got, err := c.TrailEntryByID(as, read.ID, wholeTrail())
	if err != nil || got.ID != read.ID || got.Kind != read.Kind {
		t.Errorf("the entry by its id: %+v %v", got, err)
	}
	if _, err = c.TrailEntryByID(as, uuid.New(), wholeTrail()); !errors.Is(err, ErrNotFound) {
		t.Errorf("an id with no entry: %v", err)
	}
}

// checkOperatorsRead checks that an entry is the operator's read of the trail, with the call in its facts.
func checkOperatorsRead(t *testing.T, read TrailEntry, operator uuid.UUID) {
	t.Helper()
	if read.Kind != reasonTrailRead || read.OperatorRef != operator || read.ActorKind != cellActorOperator {
		t.Errorf("the newest entry is %+v, not the operator's read", read)
	}
	var facts map[string]any
	if err := json.Unmarshal(read.Facts, &facts); err != nil || facts["operation"] != "listInstallationTrail" || facts["request"] != "r-1" {
		t.Errorf("the read's facts: %s %v", read.Facts, err)
	}
}

// Each kind the tenancy part writes to the trail is named once and explained.
func TestEveryKindOfTheInstallationsTrailIsNamedOnceAndExplained(t *testing.T) {
	seen := map[string]bool{}
	for _, k := range TrailKinds() {
		if k.Kind == "" || k.Explain == "" || seen[k.Kind] {
			t.Errorf("the kind %+v", k)
		}
		seen[k.Kind] = true
	}
	if !seen[reasonTrailRead] {
		t.Errorf("the read of the trail is not a kind: %v", seen)
	}
}
