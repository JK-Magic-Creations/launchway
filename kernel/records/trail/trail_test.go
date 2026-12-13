package trail_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/ledgerfix"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/trail"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// seeded is what seed wrote: the ids of each Organization's entries that can be searched, newest first, and the rest.
type seeded struct {
	acme, glob []uuid.UUID
	archived   uuid.UUID
	// actor, target and request name one entry of acme each; globex has entries with the same request id.
	actor, target uuid.UUID
	request       string
	byActor       uuid.UUID
	byTarget      uuid.UUID
	byRequest     uuid.UUID
	denied        []uuid.UUID
}

// seed writes two entries a month for each Organization from January 2027 (archived at now) to February 2028.
func seed(w *world) seeded {
	w.t.Helper()
	s := seeded{actor: uuid.New(), target: uuid.New(), request: uuid.NewString()}
	write := func(scope tenancy.Scope, mine bool) []uuid.UUID {
		var es []ledgerfix.Entry
		offset := uint32(500) // the ids of the two Organizations differ, as ids made by two writers do
		if mine {
			offset = 0
		}
		for m := range 14 {
			for i := range uint32(2) {
				e := ledgerfix.Entry{N: offset + uint32(m)*10 + i, TxnAt: month(2027, 1).AddDate(0, m, 3).Add(time.Duration(i) * time.Hour)}
				if i == 1 {
					e.Kind, e.Facts = "api.denied_count", []byte(`{"count":3,"from":"2027-05-01T00:00:00Z","until":"2027-05-01T00:01:00Z"}`)
				}
				if m == 5 && i == 0 {
					e.Request = s.request // globex too: one id, two Organizations
					if mine {
						e.Actor, e.Target = s.actor, s.target
					}
				}
				es = append(es, e)
			}
		}
		return ledgerfix.Write(w.t, w.url, scope.Organization().ID(), es)
	}
	acme, glob := write(w.acme, true), write(w.glob, false)
	s.archived = acme[0]
	s.byActor, s.byTarget, s.byRequest = acme[10], acme[10], acme[10]
	for i := len(acme) - 1; i >= 2; i-- {
		s.acme = append(s.acme, acme[i])
		if i%2 == 1 {
			s.denied = append(s.denied, acme[i])
		}
	}
	for i := len(glob) - 1; i >= 2; i-- {
		s.glob = append(s.glob, glob[i])
	}
	return s
}

// isNewest reports whether e reads as the newest entry the seed wrote.
func isNewest(e trail.Entry, id uuid.UUID) bool {
	return e.ID == id && e.Kind == "api.denied_count" && e.Outcome == "succeeded" && e.Actor.Kind == "person" && e.Actor.Ref != nil &&
		e.Target.Kind == "organization" && len(e.Sum) == 64 && !e.HasPrivate && len(e.Facts) == 3 && e.Facts[0].Name == "count" &&
		e.Facts[0].Value == "3" && e.Facts[1].Name == "from" && e.Facts[1].Value == "2027-05-01T00:00:00Z"
}

// recordedAs reports whether the entry of a read names the operation, its target, the caller and the request.
func recordedAs(e entry.Row, op string, target entry.Ref, who uuid.UUID, r reply) bool {
	return e.Operation == op && e.Target == target && e.Actor.Ref == who && e.Request == r.header.Get("X-Request-Id")
}

func TestAnOrganizationReadsItsTrailNewestFirstInPagesOfTheMonthsThatCanBeSearched(t *testing.T) {
	w := newWorld(t)
	s := seed(w)
	first := w.get("/v1/organizations/acme/audit-trail?limit=5", "auditor")
	p := first.page(t)
	if got := first.header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control %q", got)
	}
	if !p.SearchableFrom.Equal(month(2027, 2)) || len(p.Items) != 5 || p.NextCursor == nil {
		t.Fatalf("the first page: %d items, from %v, next %v", len(p.Items), p.SearchableFrom, p.NextCursor)
	}
	if !settledNow(p) {
		t.Errorf("settled before %v", p.SettledBefore)
	}
	if e := p.Items[0]; !isNewest(e, s.acme[0]) {
		t.Errorf("the newest entry reads %+v", e)
	}
	got := w.all("/v1/organizations/acme/audit-trail?limit=7", "auditor")
	if !slices.Equal(got, s.acme) {
		t.Errorf("read %d entries, want the %d of the searchable months: %v", len(got), len(s.acme), got)
	}
	if slices.Contains(got, s.archived) {
		t.Error("an archived entry was searched")
	}
}

func TestNoRouteLeadsIntoAnotherOrganizationsTrail(t *testing.T) {
	w := newWorld(t)
	s := seed(w)
	acme := w.all("/v1/organizations/acme/audit-trail?limit=200", "auditor")
	for _, id := range s.glob {
		if slices.Contains(acme, id) {
			t.Fatalf("acme's trail shows globex's entry %s", id)
		}
	}
	// By id, the entry of another Organization does not exist, and its private fields neither.
	for _, path := range []string{"/v1/organizations/acme/audit-trail/" + s.glob[0].String(), "/v1/organizations/acme/audit-trail/" + s.glob[0].String() + "/private"} {
		who := "auditor"
		if strings.HasSuffix(path, "/private") {
			who = "exporter"
		}
		if r := w.get(path, who); r.status != http.StatusNotFound || r.code(t) != "not_found" {
			t.Errorf("%s: %d %s", path, r.status, r.body)
		}
	}
	// Filters that name globex's things find nothing of globex's in acme.
	for _, q := range []string{"request=" + s.request, "actor=" + s.actor.String(), "target=" + s.glob[0].String(), "target=" + w.glob.Organization().ID().String()} {
		for _, id := range w.all("/v1/organizations/acme/audit-trail?"+q, "auditor") {
			if slices.Contains(s.glob, id) {
				t.Errorf("%s found globex's %s", q, id)
			}
		}
	}
	if got := w.all("/v1/organizations/acme/audit-trail?request="+s.request, "auditor"); !slices.Equal(got, []uuid.UUID{s.byRequest}) {
		t.Errorf("the request of two Organizations, in acme: %v", got)
	}
	// A cursor of globex's trail, of a caller of both, does not open acme's, nor another list or filter.
	gp := w.get("/v1/organizations/globex/audit-trail?limit=1", "both").page(t)
	ap := w.get("/v1/organizations/acme/audit-trail?limit=1&kind=api.call", "both").page(t)
	for name, path := range map[string]string{
		"another Organization": "/v1/organizations/acme/audit-trail?limit=1&cursor=" + *gp.NextCursor,
		"another filter":       "/v1/organizations/acme/audit-trail?limit=1&kind=api.denied_count&cursor=" + *ap.NextCursor,
		"no filter":            "/v1/organizations/acme/audit-trail?limit=1&cursor=" + *ap.NextCursor,
		"another list":         "/v1/installation/trail?limit=1&cursor=" + *gp.NextCursor,
	} {
		who := "both"
		if strings.HasPrefix(path, "/v1/installation") {
			who = "operator"
		}
		if r := w.get(path, who); r.status != http.StatusBadRequest || r.code(t) != "invalid_cursor" {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
}

func TestAnOrganizationOneMayNotReadAndOneThatDoesNotExistAnswerTheSame(t *testing.T) {
	w := newWorld(t)
	s := seed(w)
	strip := func(r reply) string {
		var p map[string]any
		if err := json.Unmarshal(r.body, &p); err != nil {
			t.Fatal(err)
		}
		delete(p, "request_id")
		out, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	for _, suffix := range []string{"/audit-trail", "/audit-trail/" + s.acme[0].String(), "/audit-trail/" + s.acme[0].String() + "/private", "/audit-kinds"} {
		forbidden := w.get("/v1/organizations/acme"+suffix, "member")
		missing := w.get("/v1/organizations/nowhere"+suffix, "member")
		elsewhere := w.get("/v1/organizations/globex"+suffix, "auditor")
		if forbidden.status != http.StatusNotFound || strip(forbidden) != strip(missing) || strip(elsewhere) != strip(missing) {
			t.Errorf("%s: forbidden %d %s, missing %d %s, elsewhere %d %s", suffix, forbidden.status, forbidden.body, missing.status, missing.body, elsewhere.status, elsewhere.body)
		}
	}
}

func TestEachOperationNeedsThePermissionItDeclares(t *testing.T) {
	w := newWorld(t)
	s := seed(w)
	inst := ledgerfix.WriteCell(t, w.url, []ledgerfix.CellEntry{{N: 1, TxnAt: month(2027, 9), Kind: "organization.suspend", Organization: w.acme.Organization().ID()}})
	private := sealed(w, w.acme, month(2027, 8), 1, `{"email":"someone@example.com"}`, true)
	ops := []struct {
		name, path string
	}{
		{"list", "/v1/organizations/acme/audit-trail"},
		{"get", "/v1/organizations/acme/audit-trail/" + s.acme[0].String()},
		{"open", "/v1/organizations/acme/audit-trail/" + private.String() + "/private"},
		{"kinds", "/v1/organizations/acme/audit-kinds"},
		{"installation list", "/v1/installation/trail"},
		{"installation get", "/v1/installation/trail/" + inst[0].String()},
		{"installation kinds", "/v1/installation/trail-kinds"},
	}
	// The status each caller gets from each operation, in the order of ops.
	matrix := map[string][]int{
		"auditor":     {200, 200, 404, 200, 403, 403, 403},
		"exporter":    {200, 200, 200, 200, 403, 403, 403},
		"member":      {404, 404, 404, 404, 403, 403, 403},
		"service-acm": {200, 200, 404, 200, 403, 403, 403},
		"operator":    {404, 404, 404, 404, 200, 200, 200},
		"op-in-acme":  {200, 200, 404, 200, 403, 403, 403},
		"no-cell":     {404, 404, 404, 404, 403, 403, 403},
		"impostor":    {404, 404, 404, 404, 403, 403, 403},
		"":            {401, 401, 401, 401, 401, 401, 401},
	}
	for who, want := range matrix {
		for i, op := range ops {
			if r := w.get(op.path, who); r.status != want[i] {
				t.Errorf("%q, %s: %d, want %d (%s)", who, op.name, r.status, want[i], r.body)
			}
		}
	}
	w.authz.mu.Lock()
	defer w.authz.mu.Unlock()
	want := map[string]string{
		"listAuditTrail": "audit.read", "getAuditTrailEntry": "audit.read", "openAuditTrailEntryPrivate": "audit.export", "listAuditKinds": "audit.read",
		"listInstallationTrail": "cell.read", "getInstallationTrailEntry": "cell.read", "listInstallationTrailKinds": "cell.read",
	}
	for _, req := range w.authz.asked {
		if req.Permission != want[req.OperationID] {
			t.Errorf("%s asked the Authorizer about %q", req.OperationID, req.Permission)
		}
	}
}

// sealed writes an entry of the scope's Organization with private fields sealed under its keys (and, when store, its side row).
func sealed(w *world, scope tenancy.Scope, at time.Time, n uint32, fields string, store bool) uuid.UUID {
	w.t.Helper()
	id := ledgerfix.IDAt(at, n)
	plain := append([]byte("0123456789abcdef"), fields...)
	commit := sha256.Sum256(plain)
	col, err := crypt.SealedColumn("kernel.record_private", "fields_sealed")
	if err != nil {
		w.t.Fatal(err)
	}
	var box crypt.Sealed
	err = wall.InOrg(w.t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (serr error) {
		box, serr = w.keys.Seal(ctx, tx, scope, col, id, plain)
		return serr
	})
	if err != nil {
		w.t.Fatal(err)
	}
	var side []ledgerfix.Private
	if store {
		side = append(side, ledgerfix.Private{ID: id, TxnAt: at, Subject: pid("someone"), Sealed: box.Bytes()})
	}
	ledgerfix.Write(w.t, w.url, scope.Organization().ID(), []ledgerfix.Entry{{N: n, TxnAt: at, PrivateCommit: commit[:]}}, side...)
	return id
}

func TestPrivateFieldsAreNeverListedAndOpenWithTheirOwnPermissionAsARecordedRead(t *testing.T) {
	w := newWorld(t)
	kept := sealed(w, w.acme, month(2027, 8), 1, `{"email":"someone@example.com"}`, true)
	for _, path := range []string{"/v1/organizations/acme/audit-trail", "/v1/organizations/acme/audit-trail/" + kept.String()} {
		r := w.get(path, "exporter")
		if r.status != http.StatusOK || strings.Contains(string(r.body), "example.com") || !strings.Contains(string(r.body), `"has_private":true`) {
			t.Errorf("%s: %d %s", path, r.status, r.body)
		}
	}
	before := len(w.recordedReads(w.acme))
	r := w.get("/v1/organizations/acme/audit-trail/"+kept.String()+"/private", "exporter")
	if !opensAs(r, kept, pid("someone"), "someone@example.com") {
		t.Fatalf("opened %d %s", r.status, r.body)
	}
	reads := w.recordedReads(w.acme)
	if len(reads) != before+1 {
		t.Fatalf("%d reads recorded, then %d", before, len(reads))
	}
	if last := reads[len(reads)-1]; !recordedAs(last, "openAuditTrailEntryPrivate", entry.Ref{Kind: trail.EntryTarget, ID: kept}, pid("exporter"), r) {
		t.Errorf("the opening was recorded as %+v", last)
	}
	if strings.Contains(w.logged(), "example.com") {
		t.Error("the log holds a private field")
	}
}

// opensAs reports whether the answer opened the fields of the entry id: one field, email, of the subject.
func opensAs(r reply, id, subject uuid.UUID, email string) bool {
	var opened trail.Private
	if err := json.Unmarshal(r.body, &opened); err != nil || r.status != http.StatusOK {
		return false
	}
	return opened.Entry == id && opened.Subject != nil && *opened.Subject == subject && len(opened.Fields) == 1 &&
		opened.Fields[0].Name == "email" && opened.Fields[0].Value == email
}

func TestEachWayPrivateFieldsCannotBeOpenedIsItsOwnAnswerAndNotARead(t *testing.T) {
	w := newWorld(t)
	kept := sealed(w, w.acme, month(2027, 8), 1, `{"email":"someone@example.com"}`, true)
	erased := sealed(w, w.acme, month(2027, 8), 2, `{"email":"gone@example.com"}`, false)
	plain := ledgerfix.Write(t, w.url, w.acme.Organization().ID(), []ledgerfix.Entry{{N: 3, TxnAt: month(2027, 8)}})[0]
	for name, c := range map[string]struct {
		id     uuid.UUID
		status int
		code   string
	}{
		"erased":  {erased, http.StatusGone, "private_fields_erased"},
		"none":    {plain, http.StatusNotFound, "no_private_fields"},
		"no such": {ledgerfix.IDAt(month(2027, 8), 99), http.StatusNotFound, "not_found"},
	} {
		if r := w.get("/v1/organizations/acme/audit-trail/"+c.id.String()+"/private", "exporter"); r.status != c.status || r.code(t) != c.code {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
	if err := w.keys.Shred(t.Context(), w.acme); err != nil {
		t.Fatal(err)
	}
	if r := w.get("/v1/organizations/acme/audit-trail/"+kept.String()+"/private", "exporter"); r.status != http.StatusGone || r.code(t) != "private_fields_unreadable" {
		t.Errorf("destroyed keys: %d %s", r.status, r.body)
	}
	// The entry itself is kept and read, its actor still an opaque id.
	if r := w.get("/v1/organizations/acme/audit-trail/"+kept.String(), "exporter"); r.status != http.StatusOK || strings.Contains(string(r.body), "example.com") {
		t.Errorf("the entry after its keys were destroyed: %d %s", r.status, r.body)
	}
	if n := len(w.recordedReads(w.acme)); n != 1 {
		t.Errorf("%d reads recorded after the refusals and one read, want 1", n)
	}
}

func TestEveryReadOfTheTrailIsRecordedAndTheCatalogueIsNot(t *testing.T) {
	w := newWorld(t)
	s := seed(w)
	list := w.get("/v1/organizations/acme/audit-trail?limit=2", "auditor")
	one := w.get("/v1/organizations/acme/audit-trail/"+s.acme[3].String(), "auditor")
	kinds := w.get("/v1/organizations/acme/audit-kinds", "auditor")
	for _, r := range []reply{list, one, kinds} {
		if r.status != http.StatusOK {
			t.Fatalf("%d %s", r.status, r.body)
		}
	}
	reads := w.recordedReads(w.acme)
	if len(reads) != 2 {
		t.Fatalf("%d reads recorded", len(reads))
	}
	if !recordedAs(reads[0], "listAuditTrail", entry.TargetOfCall(w.acme.Organization().ID()), pid("auditor"), list) {
		t.Errorf("the list was recorded as %+v", reads[0])
	}
	if !recordedAs(reads[1], "getAuditTrailEntry", entry.Ref{Kind: trail.EntryTarget, ID: s.acme[3]}, pid("auditor"), one) {
		t.Errorf("the read of one entry was recorded as %+v", reads[1])
	}
	if n := len(w.recordedReads(w.glob)); n != 0 {
		t.Errorf("globex's ledger holds %d reads of acme's", n)
	}
	checkCatalogue(t, kinds)
}

// checkCatalogue requires the catalogue of an Organization to explain its kinds and the record of a read.
func checkCatalogue(t *testing.T, kinds reply) {
	t.Helper()
	var cat trail.Kinds
	if err := json.Unmarshal(kinds.body, &cat); err != nil {
		t.Fatal(err)
	}
	names := map[string]trail.Kind{}
	for _, k := range cat.Items {
		names[k.Kind] = k
	}
	if k, ok := names["api.denied_count"]; !ok || len(k.Facts) != 3 || k.Explain == "" {
		t.Errorf("the catalogue: %+v", cat.Items)
	}
	if _, ok := names[string(api.KindRead)]; !ok {
		t.Error("the catalogue does not explain the record of a read")
	}
}

func TestTheFiltersAndTheWindowOfASearch(t *testing.T) {
	w := newWorld(t)
	s := seed(w)
	base := "/v1/organizations/acme/audit-trail?"
	for name, c := range map[string]struct {
		query string
		want  []uuid.UUID
	}{
		"kind":    {"kind=api.denied_count", s.denied},
		"actor":   {"actor=" + s.actor.String(), []uuid.UUID{s.byActor}},
		"target":  {"target=" + s.target.String(), []uuid.UUID{s.byTarget}},
		"request": {"request=" + url.QueryEscape(s.request), []uuid.UUID{s.byRequest}},
		"months":  {"from=" + url.QueryEscape(month(2027, 6).Format(time.RFC3339)) + "&until=" + url.QueryEscape(month(2027, 7).Format(time.RFC3339)), s.acme[16:18]},
	} {
		if got := w.all(base+c.query, "auditor"); !slices.Equal(got, c.want) {
			t.Errorf("%s: read %v, want %v", name, got, c.want)
		}
	}
	for name, c := range map[string]struct {
		query  string
		status int
		code   string
	}{
		"an archived start":       {"from=" + url.QueryEscape(month(2027, 1).Format(time.RFC3339)), http.StatusUnprocessableEntity, "trail_archived"},
		"an empty range":          {"from=" + url.QueryEscape(month(2027, 6).Format(time.RFC3339)) + "&until=" + url.QueryEscape(month(2027, 6).Format(time.RFC3339)), http.StatusBadRequest, "invalid_request"},
		"two filters":             {"kind=api.call&actor=" + s.actor.String(), http.StatusBadRequest, "invalid_request"},
		"a kind nobody declared":  {"kind=blob.object.vanished", http.StatusBadRequest, "invalid_request"},
		"a page too large":        {"limit=201", http.StatusBadRequest, "invalid_request"},
		"an empty page":           {"limit=0", http.StatusBadRequest, "invalid_request"},
		"a long request":          {"request=" + strings.Repeat("r", 129), http.StatusBadRequest, "invalid_request"},
		"a request of words":      {"request=my-own-words", http.StatusBadRequest, "invalid_request"},
		"a nil request":           {"request=" + uuid.Nil.String(), http.StatusBadRequest, "invalid_request"},
		"a request in upper case": {"request=" + strings.ToUpper(s.request), http.StatusUnprocessableEntity, "unprocessable"},
		"a time that is not":      {"from=yesterday", http.StatusBadRequest, "invalid_request"},
		"a nil actor":             {"actor=" + uuid.Nil.String(), http.StatusBadRequest, "invalid_request"},
	} {
		if r := w.get(base+c.query, "auditor"); r.status != c.status || r.code(t) != c.code {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
	for name, c := range map[string]struct {
		id     string
		status int
		code   string
	}{
		"archived":       {s.archived.String(), http.StatusNotFound, "not_found"},
		"not a UUIDv7":   {uuid.NewString(), http.StatusNotFound, "not_found"},
		"not there":      {ledgerfix.IDAt(month(2027, 6), 77).String(), http.StatusNotFound, "not_found"},
		"globex's":       {s.glob[4].String(), http.StatusNotFound, "not_found"},
		"newest of acme": {s.acme[0].String(), http.StatusOK, ""},
	} {
		r := w.get("/v1/organizations/acme/audit-trail/"+c.id, "auditor")
		if r.status != c.status || (c.code != "" && r.code(t) != c.code) {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
}

// A search by kind or by request whose index the step after rollout has not yet built is refused, with its own answer, and
// the other searches are served; the catalogue says which are ready.
func TestASearchWhoseIndexIsNotBuiltIsRefusedAndTheOthersServed(t *testing.T) {
	w := newWorld(t, func(c *trail.Config) {
		c.Searches = func() records.Searches { return records.SearchesOf(records.RequiredIndexes()...) }
	})
	s := seed(w)
	base := "/v1/organizations/acme/audit-trail?"
	for _, q := range []string{"kind=api.denied_count", "request=" + url.QueryEscape(s.request)} {
		if r := w.get(base+q, "auditor"); r.status != http.StatusUnprocessableEntity || r.code(t) != "trail_search_not_ready" {
			t.Errorf("%s: %d %s", q, r.status, r.body)
		}
	}
	if r := w.get("/v1/installation/trail?kind=organization.create", "operator"); r.status != http.StatusUnprocessableEntity || r.code(t) != "trail_search_not_ready" {
		t.Errorf("the installation's trail by kind: %d %s", r.status, r.body)
	}
	if got := w.all(base+"actor="+s.actor.String(), "auditor"); !slices.Equal(got, []uuid.UUID{s.byActor}) {
		t.Errorf("by actor: %v", got)
	}
	var ready records.Searches
	err := wall.InOrg(t.Context(), w.acme, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (cerr error) {
		ready, cerr = records.CheckSearches(ctx, tx)
		return cerr
	})
	if err != nil || ready != records.AllSearches() {
		t.Errorf("a database migrated to the end: %+v, %v", ready, err)
	}
	testlib.DropIndex(t, w.url, "kernel."+records.RequestIndex)
	err = wall.InOrg(t.Context(), w.acme, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (cerr error) {
		ready, cerr = records.CheckSearches(ctx, tx)
		return cerr
	})
	if err != nil || ready != records.SearchesOf(append(records.RequiredIndexes(), records.KindIndex, records.InstallationKindIndex)...) {
		t.Errorf("without the index of the search by request: %+v, %v", ready, err)
	}
	// Without an index that a read every server serves walks, the check fails and the server does not start: no statement held
	// to indexes is ever left without its own.
	for _, index := range []string{records.ActorIndex, records.InstallationTimeIndex} {
		testlib.DropIndex(t, w.url, "kernel."+index)
		err = wall.InOrg(t.Context(), w.acme, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (cerr error) {
			_, cerr = records.CheckSearches(ctx, tx)
			return cerr
		})
		if !errors.Is(err, records.ErrNoIndex) {
			t.Errorf("without %s: %v", index, err)
		}
	}
}

func TestACursorThatWasChangedOrHasExpiredIsRefused(t *testing.T) {
	w := newWorld(t)
	seed(w)
	p := w.get("/v1/organizations/acme/audit-trail?limit=2", "auditor").page(t)
	cursor := *p.NextCursor
	flipped := []byte(cursor)
	flipped[len(flipped)/2] ^= 0x01
	for name, c := range map[string]string{
		"a changed byte": string(flipped),
		"cut short":      cursor[:len(cursor)-4],
		"made up":        "eyJwIjpbIjAwMDAwMDAwLTAwMDAtNzAwMC04MDAwLTAwMDAwMDAwMDAwMCJdfQ",
	} {
		if r := w.get("/v1/organizations/acme/audit-trail?limit=2&cursor="+url.QueryEscape(c), "auditor"); r.status != http.StatusBadRequest || r.code(t) != "invalid_cursor" {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
	if r := w.get("/v1/organizations/acme/audit-trail?limit=2&cursor="+url.QueryEscape(cursor), "auditor"); r.status != http.StatusOK {
		t.Fatalf("the cursor as given: %d %s", r.status, r.body)
	}
	w.clk.Advance(api.CursorTTL + time.Minute)
	if r := w.get("/v1/organizations/acme/audit-trail?limit=2&cursor="+url.QueryEscape(cursor), "auditor"); r.status != http.StatusBadRequest || r.code(t) != "invalid_cursor" {
		t.Errorf("an expired cursor: %d %s", r.status, r.body)
	}
}

func TestASuspendedOrganizationReadsItsTrailAndOneBeingDeletedIsGone(t *testing.T) {
	w := newWorld(t)
	s := seed(w)
	if _, err := w.cell.Suspend(t.Context(), w.acme.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	if got := w.all("/v1/organizations/acme/audit-trail?limit=200", "auditor"); !slices.Equal(got, s.acme) {
		t.Errorf("the suspended Organization read %d entries", len(got))
	}
	if n := len(w.recordedReads(w.acme)); n != 1 {
		t.Errorf("%d reads of the suspended Organization recorded", n)
	}
	if _, err := w.cell.BeginDeletion(t.Context(), w.glob.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/v1/organizations/globex/audit-trail", "/v1/organizations/globex/audit-trail/" + s.glob[0].String()} {
		if r := w.get(path, "both"); r.status != http.StatusGone || r.code(t) != "gone" {
			t.Errorf("%s of an Organization being deleted: %d %s", path, r.status, r.body)
		}
	}
}

func TestAnOperatorReadsTheInstallationsTrailAndTheReadIsInIt(t *testing.T) {
	w := newWorld(t)
	org := w.acme.Organization().ID()
	ids := ledgerfix.WriteCell(t, w.url, []ledgerfix.CellEntry{
		{N: 1, TxnAt: month(2027, 1).AddDate(0, 0, 5), Kind: "organization.create", Organization: org}, // archived
		{N: 2, TxnAt: month(2027, 4), Kind: "organization.suspend", Operator: pid("operator"), Organization: org},
		{N: 3, TxnAt: month(2027, 5), Kind: "organization.resume", Operator: pid("operator"), Organization: org},
		{N: 4, TxnAt: month(2027, 6), Kind: "organization.list", Operator: pid("no-cell")},
	})
	if p := w.get("/v1/installation/trail?limit=1", "operator").page(t); !settledNow(p) {
		t.Errorf("settled before %v", p.SettledBefore)
	}
	all := w.all("/v1/installation/trail?limit=1", "operator")
	if !slices.Equal(all, []uuid.UUID{ids[3], ids[2], ids[1]}) {
		t.Errorf("read %v", all)
	}
	for name, c := range map[string]struct {
		query string
		want  []uuid.UUID
	}{
		"kind":         {"kind=organization.suspend", []uuid.UUID{ids[1]}},
		"organization": {"organization=" + org.String(), []uuid.UUID{ids[2], ids[1]}},
		"operator":     {"operator=" + pid("no-cell").String(), []uuid.UUID{ids[3]}},
		"months":       {"from=" + url.QueryEscape(month(2027, 5).Format(time.RFC3339)) + "&until=" + url.QueryEscape(month(2027, 6).Format(time.RFC3339)), []uuid.UUID{ids[2]}},
	} {
		if got := w.all("/v1/installation/trail?"+c.query, "operator"); !slices.Equal(got, c.want) {
			t.Errorf("%s: read %v, want %v", name, got, c.want)
		}
	}
	if r := w.get("/v1/installation/trail/"+ids[1].String(), "operator"); !installationEntryIs(r, ids[1], pid("operator"), org) {
		t.Errorf("by id: %d %s", r.status, r.body)
	}
	for name, c := range map[string]struct {
		path, code string
		status     int
	}{
		"an archived entry": {"/v1/installation/trail/" + ids[0].String(), "not_found", http.StatusNotFound},
		"an archived start": {"/v1/installation/trail?from=" + url.QueryEscape(month(2027, 1).Format(time.RFC3339)), "trail_archived", http.StatusUnprocessableEntity},
		"no such entry":     {"/v1/installation/trail/" + ledgerfix.IDAt(month(2027, 4), 9).String(), "not_found", http.StatusNotFound},
		"a kind of no one":  {"/v1/installation/trail?kind=organization.vanish", "invalid_request", http.StatusBadRequest},
		"an Organization 0": {"/v1/installation/trail?organization=" + uuid.Nil.String(), "invalid_request", http.StatusBadRequest},
	} {
		if r := w.get(c.path, "operator"); r.status != c.status || r.code(t) != c.code {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
	// Each read that answered is in the trail, in the operator's name: the first page alone, three pages, four filtered reads and
	// one by id.
	if reads := w.installationReads(t); reads != 1+3+4+1 {
		t.Errorf("%d reads of the installation's trail are in it", reads)
	}
	var cat trail.Kinds
	if err := json.Unmarshal(w.get("/v1/installation/trail-kinds", "operator").body, &cat); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(cat.Items, func(k trail.Kind) bool { return k.Kind == "trail.read" && k.Explain != "" }) ||
		!slices.IsSortedFunc(cat.Items, func(a, b trail.Kind) int { return strings.Compare(a.Kind, b.Kind) }) {
		t.Errorf("the catalogue: %+v", cat.Items)
	}
}

// installationEntryIs reports whether the answer is the entry id, by the operator, about the Organization org.
func installationEntryIs(r reply, id, operator, org uuid.UUID) bool {
	var e trail.InstallationEntry
	if err := json.Unmarshal(r.body, &e); err != nil || r.status != http.StatusOK {
		return false
	}
	return e.ID == id && e.Actor.Kind == "operator" && e.Actor.Ref != nil && *e.Actor.Ref == operator && e.Organization != nil && *e.Organization == org
}

// installationReads counts the reads in the installation's trail, and requires each to name the operator and the call.
func (w *world) installationReads(t *testing.T) int {
	t.Helper()
	trailNow, err := w.cell.Trail(t.Context(), uuid.Nil, 500)
	if err != nil {
		t.Fatal(err)
	}
	reads := 0
	for _, e := range trailNow {
		if e.Kind == "trail.read" {
			reads++
			if e.OperatorRef != pid("operator") || !strings.Contains(string(e.Facts), "Trail") {
				t.Errorf("a read recorded as %+v", e)
			}
		}
	}
	return reads
}

func TestTheModuleServesNothingWithoutItsParts(t *testing.T) {
	if _, err := trail.New(trail.Config{}); err == nil {
		t.Error("a module with no parts was made")
	}
	reg := api.NewRegistry()
	if err := (trail.Module{}).Register(reg); err == nil {
		t.Error("the zero module registered its handlers")
	}
	if frag := (trail.Module{}).Contract(); frag.Name != "trail" || len(frag.Data) == 0 || (trail.Module{}).Name() != "trail" {
		t.Errorf("the contract of the zero module: %q", frag.Name)
	}
}

// An index dropped, or left invalid, while the server runs is seen at the next reading of the catalogue: from then on the reads
// that walk it are refused (trail_index_unavailable), never read the months whole, the others are served, and the watch names it.
func TestAnIndexLostWhileTheServerRunsRefusesItsReadsFromTheNextCheck(t *testing.T) {
	w := newWorld(t)
	s := seed(w)
	pacer := wait.NewFakePacer()
	readings := make(chan records.Searches, 4)
	ctx, stop := context.WithCancel(t.Context())
	run := spawn.Go(ctx, "watch the indexes", func(ctx context.Context) error {
		return w.watch.Run(ctx, pacer, func(_, after records.Searches, err error) {
			if err != nil {
				t.Error(err)
			}
			readings <- after
		})
	})
	t.Cleanup(func() {
		stop()
		if err := run.Wait(context.Background()); !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	})
	for pacer.Beats() == 0 {
		runtime.Gosched()
	}
	base := "/v1/organizations/acme/audit-trail?"
	if got := w.all(base+"actor="+s.actor.String(), "auditor"); !slices.Equal(got, []uuid.UUID{s.byActor}) {
		t.Fatalf("by actor, before: %v", got)
	}
	testlib.DropIndex(t, w.url, "kernel."+records.ActorIndex)
	testlib.DropIndex(t, w.url, "kernel."+records.InstallationOperatorIndex)
	if r := w.get(base+"actor="+s.actor.String(), "auditor"); r.status != http.StatusOK {
		t.Errorf("before the next check the watch still holds what it read: %d %s", r.status, r.body)
	}
	pacer.Advance(records.SearchCheckEvery)
	if after := <-readings; after.Has(records.ActorIndex) || !after.Has(records.TimeIndex) {
		t.Fatalf("the reading after the drop: %+v", after)
	}
	for _, path := range []string{base + "actor=" + s.actor.String(), "/v1/installation/trail?operator=" + pid("operator").String()} {
		who := "auditor"
		if strings.HasPrefix(path, "/v1/installation") {
			who = "operator"
		}
		if r := w.get(path, who); r.status != http.StatusServiceUnavailable || r.code(t) != "trail_index_unavailable" {
			t.Errorf("%s: %d %s", path, r.status, r.body)
		}
	}
	if r := w.get(base+"limit=1", "auditor"); r.status != http.StatusOK {
		t.Errorf("the whole trail: %d %s", r.status, r.body)
	}
	if got := w.watch.Searches().Missing(); !slices.Equal(got, []string{records.ActorIndex, records.InstallationOperatorIndex}) {
		t.Errorf("missing %v", got)
	}
}
