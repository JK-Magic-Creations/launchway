package api_test

import (
	"encoding/json"
	"runtime"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

const globexThings = "/v1/organizations/globex/things"

// entriesOfKind are the entries of a kind the world's ledger holds.
func (w *world) entriesOfKind(kind entry.Kind) []entry.Row {
	var out []entry.Row
	for _, r := range w.rec.Entries() {
		if r.Kind == kind {
			out = append(out, r)
		}
	}
	return out
}

// awaitDenials waits until the record of denials has said what became of n more denials, and returns how many of each.
func (w *world) awaitDenials(n int) map[api.DenialRecord]int {
	got := map[api.DenialRecord]int{}
	for range n {
		got[w.metrics.denial()]++
	}
	return got
}

// A caller refused inside an Organization has the first denials of a minute recorded one by one, in the Organization's ledger, in
// the caller's name and the request's; the rest of the minute are one count, written once the minute is over.
func TestTheFirstDenialsOfAMinuteAreRecordedAndTheRestCounted(t *testing.T) {
	w := newWorld(t, options{})
	extra := 3
	var requests []string
	for range api.DeniedIndividually + extra {
		got := w.do("GET", globexThings, "alice", "")
		if got.status != 404 {
			t.Fatalf("a denied caller was answered %d", got.status)
		}
		requests = append(requests, got.header.Get("X-Request-Id"))
	}
	if got := w.awaitDenials(api.DeniedIndividually + extra); got[api.DenialRecorded] != api.DeniedIndividually || got[api.DenialCounted] != extra {
		t.Fatalf("what became of the denials: %v", got)
	}
	globex, err := w.orgs.Organization(t.Context(), "globex")
	if err != nil {
		t.Fatal(err)
	}
	w.checkIndividualDenials(t, globex.ID(), requests[0])
	for w.denialPace.Beats() == 0 {
		runtime.Gosched()
	}
	w.clk.Advance(time.Minute)
	w.denialPace.Advance(time.Minute)
	if got := w.metrics.denial(); got != api.DenialCountRecorded {
		t.Fatalf("after the minute: %s", got)
	}
	w.checkDenialCount(t, globex.ID(), extra)
}

// checkIndividualDenials holds the entries of the denials recorded one by one: as many as are allowed, the first of them about the
// first request, and no count yet.
func (w *world) checkIndividualDenials(t *testing.T, org uuid.UUID, firstRequest string) {
	t.Helper()
	one := w.entriesOfKind(api.KindDenied)
	if len(one) != api.DeniedIndividually {
		t.Fatalf("%d denials were recorded one by one, want %d", len(one), api.DeniedIndividually)
	}
	if r := one[0]; r.Outcome != entry.Denied || r.Actor.Ref != pid("alice") || r.OrgID != org || r.Operation != "listThings" || r.Request != firstRequest {
		t.Errorf("the entry of the first denial: %+v", r)
	}
	if n := len(w.entriesOfKind(api.KindDeniedCount)); n != 0 {
		t.Fatalf("the count was written before its minute was over: %d", n)
	}
}

// checkDenialCount holds the one count of a window: about the Organization, in alice's name, of no single request, with n in it.
func (w *world) checkDenialCount(t *testing.T, org uuid.UUID, n int) {
	t.Helper()
	counts := w.entriesOfKind(api.KindDeniedCount)
	if len(counts) != 1 || counts[0].OrgID != org || counts[0].Actor.Ref != pid("alice") || counts[0].Request != "" {
		t.Fatalf("the counts: %+v", counts)
	}
	var facts struct {
		Count int `json:"count"`
	}
	if err := json.Unmarshal(counts[0].Facts, &facts); err != nil || facts.Count != n {
		t.Errorf("the count says %s (%v), want %d", counts[0].Facts, err, n)
	}
}

// A refusal answers the same, after the same work on the request's path, as an Organization that does not exist; only the
// refusal is recorded, because only it is about an Organization.
func TestARefusalIsAnsweredLikeAMissingOrganizationAndOnlyItIsRecorded(t *testing.T) {
	w := newWorld(t, options{})
	denied := w.do("GET", globexThings, "alice", "")
	missing := w.do("GET", "/v1/organizations/nowhere/things", "alice", "")
	if denied.status != 404 || missing.status != 404 || denied.code(t) != missing.code(t) {
		t.Fatalf("denied %d %s, missing %d %s", denied.status, denied.body, missing.status, missing.body)
	}
	if got := w.metrics.denial(); got != api.DenialRecorded {
		t.Fatalf("the denial: %s", got)
	}
	if n := len(w.entriesOfKind(api.KindDenied)); n != 1 {
		t.Errorf("%d denials recorded, want the refusal's alone", n)
	}
}

// When the server stops, the counts it holds are written, ended or not.
func TestStoppingTheServerWritesTheCountsItHolds(t *testing.T) {
	w := newWorld(t, options{})
	for range api.DeniedIndividually + 1 {
		w.do("GET", globexThings, "alice", "")
	}
	w.awaitDenials(api.DeniedIndividually + 1)
	if err := w.srv.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := w.metrics.denial(); got != api.DenialCountRecorded {
		t.Fatalf("at the stop: %s", got)
	}
	if n := len(w.entriesOfKind(api.KindDeniedCount)); n != 1 {
		t.Errorf("%d counts written at the stop, want 1", n)
	}
}

// A denial in a suspended Organization is recorded: a suspended Organization is one whose probes matter. A denial in an
// Organization being deleted is answered the same way and not recorded, and is no failure of the record.
func TestADenialInASuspendedOrganizationIsRecordedAndInADeletedOneIsNot(t *testing.T) {
	w := newWorld(t, options{})
	globex, err := w.orgs.Organization(t.Context(), "globex")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.cell.Suspend(t.Context(), globex.ID()); err != nil {
		t.Fatal(err)
	}
	if got := w.do("GET", globexThings, "alice", ""); got.status != 404 {
		t.Fatalf("a denial in a suspended Organization: %d", got.status)
	}
	if what := w.metrics.denial(); what != api.DenialRecorded || len(w.entriesOfKind(api.KindDenied)) != 1 {
		t.Errorf("a denial in a suspended Organization became %s, with %d entries", what, len(w.entriesOfKind(api.KindDenied)))
	}
	if _, err = w.cell.BeginDeletion(t.Context(), globex.ID()); err != nil {
		t.Fatal(err)
	}
	if got := w.do("GET", globexThings, "alice", ""); got.status != 404 {
		t.Fatalf("a denial in an Organization being deleted: %d", got.status)
	}
	if what := w.metrics.denial(); what != api.DenialGone || len(w.entriesOfKind(api.KindDenied)) != 1 {
		t.Errorf("a denial in an Organization being deleted became %s, with %d entries", what, len(w.entriesOfKind(api.KindDenied)))
	}
}
