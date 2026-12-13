package notice_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/notice"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// ledger keeps what it is asked to record, with the actor named in the context.
type ledger struct {
	entries []entry.Entry
	actors  []entry.Actor
}

func (l *ledger) Record(ctx context.Context, _ tenancy.Tx, _ tenancy.Scope, e entry.Entry) error {
	a, _ := entry.ActorFrom(ctx)
	l.entries, l.actors = append(l.entries, e), append(l.actors, a)
	return nil
}

// kind is a kind the queue's database takes, declared here with a fact of each type.
const kind = "access.owners.listed"

func kindOf(k string) (entry.Spec, bool) {
	return entry.Spec{Kind: kind, Fields: []entry.Field{
		{Name: "count", Type: entry.FieldInt}, {Name: "who", Type: entry.FieldUUID}, {Name: "when", Type: entry.FieldTime},
		{Name: "why", Type: entry.FieldString}, {Name: "changed_at", Type: entry.FieldTime},
	}}, k == kind
}

// queue is an Organization of a cell whose notices the test queues and delivers.
type queue struct {
	t     *testing.T
	scope tenancy.Scope
}

func newQueue(t *testing.T) queue {
	t.Helper()
	return queue{t: t, scope: wall.NewOrganization(t, wall.NewCell(t), "acme")}
}

// add queues a notice of the kind k with the facts, in the name of operator (the zero id is the system), at the time.
func (q queue) add(k string, facts string, operator uuid.UUID, at time.Time) uuid.UUID {
	q.t.Helper()
	p := accessdb.InsertOrgNoticeParams{
		ID: uuid.New(), OrganizationID: q.scope.Organization().ID(), Kind: k, TargetKind: "organization", TargetID: q.scope.Organization().ID(),
		ActorKind: string(entry.ActorSystem), Facts: []byte(facts), CreatedAt: at,
	}
	if operator != uuid.Nil {
		p.ActorKind, p.ActorRef = string(entry.ActorOperator), &operator
	}
	if err := q.in(func(ctx context.Context, tx tenancy.Tx) error { return accessdb.New(tx).InsertOrgNotice(ctx, p) }); err != nil {
		q.t.Fatal(err)
	}
	return p.ID
}

func (q queue) in(fn func(ctx context.Context, tx tenancy.Tx) error) error {
	return tenancy.InOrg(q.t.Context(), q.scope, tenancy.Options{}, fn)
}

// deliver delivers the notice to l, in a transaction of the Organization that commits only when it succeeds.
func (q queue) deliver(ctx context.Context, l *ledger, id uuid.UUID) error {
	return tenancy.InOrg(ctx, q.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return notice.Deliver(ctx, tx, q.scope, l, id, kindOf)
	})
}

// A notice is recorded once, in the name it was queued in, an operator's or the system's, with its facts of the types the kind
// declares and the time of the change; a second delivery finds nothing left.
func TestANoticeIsRecordedOnceInTheNameItWasQueuedIn(t *testing.T) {
	q := newQueue(t)
	operator, who := uuid.New(), uuid.New()
	at := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	facts := `{"count": 3, "who": "` + who.String() + `", "when": "2026-05-06T07:00:00Z", "why": "because"}`
	for name, c := range map[string]struct {
		operator uuid.UUID
		want     entry.Actor
	}{
		"an operator's": {operator: operator, want: entry.Actor{Kind: entry.ActorOperator, Ref: operator, Via: entry.ViaSession}},
		"the system's":  {want: entry.Actor{Kind: entry.ActorSystem, Via: entry.ViaJob}},
	} {
		l := &ledger{}
		id := q.add(kind, facts, c.operator, at)
		for range 2 {
			if err := q.deliver(t.Context(), l, id); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		if len(l.entries) != 1 || l.actors[0] != c.want {
			t.Fatalf("%s: %+v %+v", name, l.entries, l.actors)
		}
		e := l.entries[0]
		want := map[string]any{"count": int64(3), "who": who, "when": time.Date(2026, 5, 6, 7, 0, 0, 0, time.UTC), "why": "because", "changed_at": at}
		if e.Kind != kind || e.Target != (entry.Ref{Kind: "organization", ID: q.scope.Organization().ID()}) || len(e.Facts) != len(want) {
			t.Fatalf("%s: %+v", name, e)
		}
		for k, v := range want {
			got := e.Facts[k]
			if tm, ok := got.(time.Time); ok {
				got = tm.UTC()
			}
			if got != v {
				t.Errorf("%s: fact %s is %#v, want %#v", name, k, e.Facts[k], v)
			}
		}
	}
}

// A notice of a kind that is not delivered, or with facts that cannot be read as the kind declares them, records nothing and
// stays queued; so does one met by a database that does not answer.
func TestANoticeThatCannotBeRecordedRecordsNothingAndStays(t *testing.T) {
	q := newQueue(t)
	at := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	for name, c := range map[string]struct {
		kind, facts string
		kindErr     bool
	}{
		"a kind not delivered":    {kind: "access.member.recovered", facts: `{}`, kindErr: true},
		"a number that is text":   {kind: kind, facts: `{"count": "x"}`, kindErr: true},
		"an id that is a number":  {kind: kind, facts: `{"who": 1}`, kindErr: true},
		"a time that is a number": {kind: kind, facts: `{"when": 1}`, kindErr: true},
		"an id that is not one":   {kind: kind, facts: `{"who": "x"}`},
		"a time that is not one":  {kind: kind, facts: `{"when": "x"}`},
		"a number too large":      {kind: kind, facts: `{"count": 1e400}`},
	} {
		l := &ledger{}
		id := q.add(c.kind, c.facts, uuid.Nil, at)
		err := q.deliver(t.Context(), l, id)
		if err == nil || c.kindErr != errors.Is(err, notice.ErrKind) || len(l.entries) != 0 {
			t.Errorf("%s: %v %+v", name, err, l.entries)
		}
	}
	l := &ledger{}
	id := q.add(kind, `{}`, uuid.Nil, at)
	err := q.in(func(ctx context.Context, tx tenancy.Tx) error {
		gone, cancel := context.WithCancel(ctx)
		cancel()
		return notice.Deliver(gone, tx, q.scope, l, id, kindOf)
	})
	if err == nil || len(l.entries) != 0 {
		t.Errorf("a database that does not answer: %v %+v", err, l.entries)
	}
	if err = q.deliver(t.Context(), l, id); err != nil || len(l.entries) != 1 {
		t.Errorf("the notice did not stay: %v %+v", err, l.entries)
	}
}
