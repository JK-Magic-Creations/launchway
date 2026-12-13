package access_test

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// A notice committed with its change waits when the server stops before delivering it: a server started later delivers it, and
// it is recorded in the Organization's ledger once however many servers deliver at the same time, and however often, in the name
// of the operator who made the change.
func TestANoticeCommittedBeforeACrashIsRecordedOnceLater(t *testing.T) {
	w := newWorld(t)
	crashed := w.server()
	scope := crashed.org("acme")
	org := scope.Organization().ID()
	operator := uuid.New()
	ctx := actortest.Operator(t.Context(), operator, uuid.New())
	n := access.Notice{Org: org, Kind: access.KindOwnersListed, Target: entry.Ref{Kind: "organization", ID: org}, Facts: map[string]any{"owners": int64(1)}}
	if err := crashed.svc.QueueOnlyForTest(ctx, n); err != nil {
		t.Fatal(err)
	}
	if k := w.ledgerKinds(scope)[access.KindOwnersListed]; k != 0 {
		t.Fatalf("recorded before any delivery: %d", k)
	}
	one, two := w.server(), w.server()
	var wg sync.WaitGroup
	for _, s := range []*server{one, two, one} {
		wg.Go(func() {
			if err := s.svc.DeliverNotices(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if err := two.svc.DeliverNotices(t.Context()); err != nil {
		t.Fatal(err)
	}
	var found []entry.Row
	for _, r := range w.ledger(scope) {
		if r.Kind == access.KindOwnersListed {
			found = append(found, r)
		}
	}
	if len(found) != 1 || found[0].Actor.Kind != entry.ActorOperator || found[0].Actor.Ref != operator {
		t.Errorf("the deliveries: %+v", found)
	}
}

// An operator is shown the member ids of an Organization's Owners and nothing about its other members, recorded in the
// installation's trail and the Organization's ledger in the operator's name; the Owner of an Organization is named for a recovery
// code only while it has exactly one.
func TestAnOperatorSeesOnlyTheOwnersAndBothRecordsSaySo(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	scope, owner, _ := s.owner("acme", a)
	_, me := s.memberMe(owner)
	org := scope.Organization().ID()
	w.addMember(s, scope, access.RoleViewer)
	operator := uuid.New()
	ctx := actortest.Operator(t.Context(), operator, uuid.New())
	owners, err := s.svc.Owners(ctx, org)
	if err != nil || len(owners) != 1 || owners[0] != me.Member {
		t.Fatalf("the Owners: %v %v", owners, err)
	}
	if k := w.ledgerKinds(scope)[access.KindOwnersListed]; k != 1 {
		t.Errorf("%d showings in the ledger", k)
	}
	shown := 0
	for _, e := range w.trail() {
		if e.Kind == access.KindOwnersShown && e.OperatorRef == operator {
			shown++
		}
	}
	if shown != 1 {
		t.Errorf("%d showings in the trail", shown)
	}
	if sole, serr := s.svc.SoleOwner(t.Context(), org); serr != nil || sole != me.Member {
		t.Errorf("the sole Owner: %v %v", sole, serr)
	}
	w.addMember(s, scope, access.RoleOwner)
	if _, err = s.svc.SoleOwner(t.Context(), org); !errors.Is(err, access.ErrNotSoleOwner) {
		t.Errorf("two Owners: %v", err)
	}
}

// A notice that cannot be delivered does not hold back those queued after it: a hundred notices whose facts cannot be read, then
// a good one, and the good one reaches its ledger.
func TestANoticeThatFailsDoesNotHoldBackTheOthers(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope := s.org("acme")
	s.queueOwnersListed(scope, "x", 100)
	s.queueOwnersListed(scope, int64(1), 1)
	queued := w.clk.Now()
	w.clk.Advance(time.Minute)
	// One more pass than the tries: the first pass takes a batch of 100, so one unreadable notice waits a pass for its first try.
	for range access.NoticeTries + 1 {
		if err := s.svc.DeliverNotices(t.Context()); err == nil {
			t.Error("a pass that met unreadable notices reported nothing")
		}
	}
	found := w.ledgerOf(scope, access.KindOwnersListed)
	if len(found) != 1 {
		t.Fatalf("the good notice was recorded %d times", len(found))
	}
	var facts struct {
		ChangedAt time.Time `json:"changed_at"`
	}
	if err := json.Unmarshal(found[0].Facts, &facts); err != nil || !facts.ChangedAt.Equal(queued) {
		t.Errorf("the entry dates the change at %v, not %v (%v)", facts.ChangedAt, queued, err)
	}
	// Every unreadable notice is now parked: kept and counted, and no longer tried.
	b, err := s.svc.Notices(t.Context())
	if err != nil || b.Parked != 100 || b.Waiting != 0 || b.Late {
		t.Fatalf("after every try: %+v %v", b, err)
	}
	if err = s.svc.DeliverNotices(t.Context()); err != nil {
		t.Errorf("a pass with only parked notices: %v", err)
	}
	if b, err = s.svc.Notices(t.Context()); err != nil || b.Parked != 100 {
		t.Errorf("after one more pass: %+v %v", b, err)
	}
}

// A notice that waits longer than NoticeLateAfter is reported late, with the age of the oldest that waits.
func TestANoticeThatWaitsTooLongIsReportedLate(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope := s.org("acme")
	org := scope.Organization().ID()
	n := access.Notice{Org: org, Kind: access.KindOwnersListed, Target: entry.Ref{Kind: "organization", ID: org}, Facts: map[string]any{"owners": int64(1)}}
	if err := s.svc.QueueOnlyForTest(actortest.Operator(t.Context(), uuid.New(), uuid.New()), n); err != nil {
		t.Fatal(err)
	}
	w.clk.Advance(access.NoticeLateAfter - time.Second)
	if b, err := s.svc.Notices(t.Context()); err != nil || b.Waiting != 1 || b.Oldest != access.NoticeLateAfter-time.Second || b.Late {
		t.Fatalf("just before it is late: %+v %v", b, err)
	}
	w.clk.Advance(time.Second)
	if b, err := s.svc.Notices(t.Context()); err != nil || !b.Late {
		t.Fatalf("when it is late: %+v %v", b, err)
	}
	if err := s.svc.DeliverNotices(t.Context()); err != nil {
		t.Fatal(err)
	}
	if b, err := s.svc.Notices(t.Context()); err != nil || b != (access.NoticeBacklog{}) {
		t.Errorf("once delivered: %+v %v", b, err)
	}
}

// The loop of a server delivers the notices each second, and once a minute tells its Backlog hook the state of those not yet
// delivered: a notice that cannot be delivered is parked, and counted there.
func TestTheLoopParksANoticeThatFailsAndCountsIt(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope := s.org("acme")
	org := scope.Organization().ID()
	bad := access.Notice{Org: org, Kind: access.KindOwnersListed, Target: entry.Ref{Kind: "organization", ID: org}, Facts: map[string]any{"owners": "x"}}
	if err := s.svc.QueueOnlyForTest(actortest.Operator(t.Context(), uuid.New(), uuid.New()), bad); err != nil {
		t.Fatal(err)
	}
	s.run()
	// One tick more than a minute: the loop tells the hook after the minute's read of the feed, before the next.
	for range time.Minute/time.Second + 1 {
		w.tick(s)
	}
	select {
	case b := <-s.backlogs:
		if b.Parked != 1 || b.Waiting != 0 {
			t.Errorf("the loop's count: %+v", b)
		}
	default:
		t.Error("the loop told its hook nothing in a minute")
	}
}

// queueOwnersListed queues n notices of an Owners listing for the Organization's ledger, with owners as their fact, in an
// operator's name, and delivers none.
func (s *server) queueOwnersListed(scope tenancy.Scope, owners any, n int) {
	s.t.Helper()
	org := scope.Organization().ID()
	ctx := actortest.Operator(s.t.Context(), uuid.New(), uuid.New())
	for range n {
		notice := access.Notice{Org: org, Kind: access.KindOwnersListed, Target: entry.Ref{Kind: "organization", ID: org}, Facts: map[string]any{"owners": owners}}
		if err := s.svc.QueueOnlyForTest(ctx, notice); err != nil {
			s.t.Fatal(err)
		}
	}
}

// ledgerOf is the entries of a kind in the Organization's ledger.
func (w *world) ledgerOf(scope tenancy.Scope, kind entry.Kind) []entry.Row {
	var found []entry.Row
	for _, r := range w.ledger(scope) {
		if r.Kind == kind {
			found = append(found, r)
		}
	}
	return found
}
