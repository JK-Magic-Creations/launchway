package access_test

import (
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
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
