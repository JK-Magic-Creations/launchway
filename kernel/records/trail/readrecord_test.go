package trail_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/trail"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// factsOf reads the facts of an entry.
func factsOf(t *testing.T, r entry.Row) map[string]any {
	t.Helper()
	var f map[string]any
	if err := json.Unmarshal(r.Facts, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestTheFirstReadsOfAMinuteAreRecordedWithWhatWasSearchedAndTheRestCounted(t *testing.T) {
	w := newWorld(t)
	path := "/v1/organizations/acme/audit-trail?limit=5&kind=api.denied_count"
	extra := 2
	for range api.ReadIndividually + extra {
		if r := w.get(path, "auditor"); r.status != http.StatusOK {
			t.Fatalf("%d %s", r.status, r.body)
		}
	}
	reads := w.recordedReads(w.acme)
	if len(reads) != api.ReadIndividually {
		t.Fatalf("%d reads recorded one by one, want %d", len(reads), api.ReadIndividually)
	}
	f := factsOf(t, reads[0])
	if f["filter_kind"] != "api.denied_count" || f["limit"] != float64(5) || f["from"] == nil || f["until"] == nil {
		t.Errorf("the read was recorded with the facts %v", f)
	}
	if n := len(w.entriesOf(w.acme, api.KindReadCount)); n != 0 {
		t.Fatalf("a count was written before its minute ended: %d", n)
	}
	// The next minute's first read writes the count of the minute before, and is itself recorded.
	w.clk.Advance(time.Minute)
	if r := w.get(path, "auditor"); r.status != http.StatusOK {
		t.Fatalf("%d %s", r.status, r.body)
	}
	counts := w.entriesOf(w.acme, api.KindReadCount)
	if len(counts) != 1 || factsOf(t, counts[0])["count"] != float64(extra) || counts[0].Actor.Ref != pid("auditor") || counts[0].Operation != "listAuditTrail" {
		t.Fatalf("the counts: %+v", counts)
	}
	if n := len(w.recordedReads(w.acme)); n != api.ReadIndividually+1 {
		t.Errorf("%d reads recorded one by one after the minute, want %d", n, api.ReadIndividually+1)
	}
}

func TestEveryOpeningOfPrivateFieldsIsItsOwnEntryWhateverTheMinute(t *testing.T) {
	w := newWorld(t)
	kept := sealed(w, w.acme, month(2027, 8), 1, `{"email":"someone@example.com"}`, true)
	n := api.ReadIndividually + 2
	for range n {
		if r := w.get("/v1/organizations/acme/audit-trail/"+kept.String()+"/private", "exporter"); r.status != http.StatusOK {
			t.Fatalf("%d %s", r.status, r.body)
		}
	}
	reads := w.recordedReads(w.acme)
	if len(reads) != n {
		t.Fatalf("%d openings recorded, want %d", len(reads), n)
	}
	for i, r := range reads {
		if r.Operation != "openAuditTrailEntryPrivate" || r.Target != (entry.Ref{Kind: trail.EntryTarget, ID: kept}) {
			t.Errorf("opening %s was recorded as %+v", strconv.Itoa(i), r)
		}
	}
	if c := len(w.entriesOf(w.acme, api.KindReadCount)); c != 0 {
		t.Errorf("openings were counted: %d", c)
	}
}

func TestAForbiddenAttemptOnTheTrailIsADenialInTheOrganizationsLedger(t *testing.T) {
	w := newWorld(t)
	if r := w.get("/v1/organizations/acme/audit-trail", "member"); r.status != http.StatusNotFound {
		t.Fatalf("a caller without the permission: %d %s", r.status, r.body)
	}
	if got := <-w.denials; got != api.DenialRecorded {
		t.Fatalf("the denial: %s", got)
	}
	denied := w.entriesOf(w.acme, api.KindDenied)
	if len(denied) != 1 || denied[0].Actor.Ref != pid("member") || denied[0].Operation != "listAuditTrail" || denied[0].Outcome != entry.Denied {
		t.Errorf("the denials: %+v", denied)
	}
	if n := len(w.recordedReads(w.acme)); n != 0 {
		t.Errorf("a refused read was recorded as a read: %d", n)
	}
}

// yesTrail is an installation's trail that never refuses and counts how often it is asked.
type yesTrail struct {
	mu    *sync.Mutex
	asked *int
}

func (y yesTrail) ReadTrail(context.Context, tenancy.TrailQuery) (tenancy.TrailPage, error) {
	y.mu.Lock()
	*y.asked++
	y.mu.Unlock()
	return tenancy.TrailPage{}, nil
}

func (y yesTrail) TrailEntryByID(_ context.Context, id uuid.UUID, _ []tenancy.TrailMonth) (tenancy.TrailEntry, error) {
	y.mu.Lock()
	*y.asked++
	y.mu.Unlock()
	return tenancy.TrailEntry{ID: id}, nil
}

// The module refuses anyone but an operator before it asks the installation's trail, so a trail that would answer anyone is never
// asked: the check of the tenancy part is the second layer, not the only one.
func TestTheModuleRefusesAPersonBeforeItAsksTheInstallationsTrail(t *testing.T) {
	asked := 0
	yes := yesTrail{mu: &sync.Mutex{}, asked: &asked}
	w := newWorld(t, func(c *trail.Config) { c.Installation = yes })
	id := uuid.Must(uuid.NewV7())
	for _, path := range []string{"/v1/installation/trail", "/v1/installation/trail/" + id.String(), "/v1/installation/trail-kinds"} {
		if r := w.get(path, "impostor"); r.status != http.StatusForbidden || r.code(t) != "forbidden" {
			t.Errorf("%s: %d %s", path, r.status, r.body)
		}
	}
	yes.mu.Lock()
	defer yes.mu.Unlock()
	if asked != 0 {
		t.Errorf("the installation's trail was asked %d times for a person", asked)
	}
}

// An Organization that is not active yet (a name kept for one that does not exist) answers as one that does not exist, with the
// same answer an unknown name gets.
func TestANameKeptForAnOrganizationThatDoesNotExistYetAnswersAsUnknown(t *testing.T) {
	w := newWorld(t)
	if err := w.cell.ReserveSlug(t.Context(), "initech", "kept for a customer"); err != nil {
		t.Fatal(err)
	}
	kept := w.get("/v1/organizations/initech/audit-trail", "auditor")
	unknown := w.get("/v1/organizations/nowhere/audit-trail", "auditor")
	if kept.status != http.StatusNotFound || kept.code(t) != "not_found" || unknown.status != kept.status || unknown.code(t) != kept.code(t) {
		t.Errorf("a kept name: %d %s; an unknown one: %d %s", kept.status, kept.body, unknown.status, unknown.body)
	}
}

// A read by request keeps the request's id in its entry, as an id; every fact a read may keep is an id, a time, a number or a
// declared kind, never text the caller wrote.
func TestARecordedReadKeepsOnlyIdsAndDeclaredValuesOfWhatWasSearched(t *testing.T) {
	w := newWorld(t)
	req := uuid.New()
	if r := w.get("/v1/organizations/acme/audit-trail?request="+req.String(), "auditor"); r.status != http.StatusOK {
		t.Fatalf("%d %s", r.status, r.body)
	}
	reads := w.recordedReads(w.acme)
	if len(reads) != 1 || factsOf(t, reads[0])["filter_request"] != req.String() {
		t.Fatalf("the read by request was recorded as %+v", reads)
	}
	for _, f := range api.ReadFields() {
		closed := f.Type == entry.FieldUUID || f.Type == entry.FieldTime || f.Type == entry.FieldInt || f.Name == "filter_kind"
		if !closed {
			t.Errorf("the fact %s of a read may hold text a caller wrote (%v)", f.Name, f.Type)
		}
	}
}
