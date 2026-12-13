package api_test

import (
	"context"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/internal/apidb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// keyRow reads the row of alice's key as it would be seen at the time asked, whether or not the key has expired by now.
func (w *world) keyRow(t *testing.T, key string, seenAt time.Time) bool {
	t.Helper()
	org, err := w.orgs.Organization(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	inOrg(t, w.orgs.Scope(org), true, func(ctx context.Context, q *apidb.Queries) error {
		_, err := q.GetKey(ctx, apidb.GetKeyParams{OrgID: org.ID(), PrincipalRef: pid("alice"), IdemKey: key, Now: seenAt})
		found = err == nil
		return nil
	})
	return found
}

func TestAnExpiredKeyNeverReplaysAndTheNextClaimTakesItsRow(t *testing.T) {
	w := newWorld(t, options{})
	first := w.do("POST", thingsPath, "alice", `{"name":"once"}`, keyHeader, "key-0000010")
	w.clk.Advance(api.IdempotencyTTL + time.Hour)
	again := w.do("POST", thingsPath, "alice", `{"name":"once"}`, keyHeader, "key-0000010")
	if first.status != 201 || again.status != 201 || again.header.Get("Idempotency-Replayed") != "" {
		t.Fatalf("first %d, after the expiry %d replayed=%q", first.status, again.status, again.header.Get("Idempotency-Replayed"))
	}
	if n := w.things.created.Load(); n != 2 {
		t.Errorf("the handler ran %d times, want 2: an expired key must not replay", n)
	}
	// The key is held again by the new request, for another day.
	third := w.do("POST", thingsPath, "alice", `{"name":"once"}`, keyHeader, "key-0000010")
	if third.header.Get("Idempotency-Replayed") != "true" {
		t.Errorf("the claim that took the expired row was not remembered: %d", third.status)
	}
}

func TestExpiredKeysAreRemovedByTheJobAndNeverByARequest(t *testing.T) {
	w := newWorld(t, options{})
	start := w.clk.Now()
	w.do("POST", thingsPath, "alice", `{"name":"old"}`, keyHeader, "key-0000011")
	w.clk.Advance(api.IdempotencyTTL + time.Hour)
	// A keyed request after the expiry removes nothing: the expired row is still there.
	w.do("POST", thingsPath, "alice", `{"name":"new"}`, keyHeader, "key-0000012")
	if !w.keyRow(t, "key-0000011", start) {
		t.Fatal("a request removed an expired key")
	}
	// One run of the job removes it, and leaves the key that has not expired.
	org, err := w.orgs.Organization(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	scope := w.orgs.Scope(org)
	run := api.PurgeExpiredKeys(w.clk)
	units := worktest.Units{Module: "api", Recorder: w.rec, Checker: wall.Checker(t, w.cell)}
	err = units.Do(t.Context(), scope, false, func(ctx context.Context, u *work.Unit) error { return run(ctx, u, nil) })
	if err != nil {
		t.Fatal(err)
	}
	if w.keyRow(t, "key-0000011", start) {
		t.Error("the job did not remove the expired key")
	}
	if !w.keyRow(t, "key-0000012", start) {
		t.Error("the job removed a key that has not expired")
	}
}

func TestTheFirstKeyOfAnOrganizationStartsItsPurgeSchedule(t *testing.T) {
	w := newWorld(t, options{})
	w.do("POST", thingsPath, "alice", `{"name":"a"}`)
	w.subs.mu.Lock()
	none := len(w.subs.kind)
	w.subs.mu.Unlock()
	if none != 0 {
		t.Fatalf("a request with no key started the schedule %d times", none)
	}
	w.do("POST", thingsPath, "alice", `{"name":"b"}`, keyHeader, "key-0000013")
	w.subs.mu.Lock()
	defer w.subs.mu.Unlock()
	if len(w.subs.kind) != 1 || w.subs.kind[0] != api.PurgeKind || w.subs.orgs[0] != "acme" {
		t.Errorf("subscribed %v for %v, want the purge kind for acme once", w.subs.kind, w.subs.orgs)
	}
}
