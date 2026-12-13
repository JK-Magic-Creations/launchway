package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

const (
	acmeWidgets   = "/v1/organizations/acme/widgets"
	globexWidgets = "/v1/organizations/globex/widgets"
)

// walledWorld is a world with the widgets module, and a stored widget in each Organization: "acme-one" and "acme-two" in acme and
// "globex-one" in globex. Bob may use both Organizations and Alice only acme, so a wall that depended on who asks would show.
type walledWorld struct {
	*world
	acmeIDs   []string
	globexIDs []string
}

func newWalledWorld(t *testing.T, tweak func(*world, *api.Config)) *walledWorld {
	t.Helper()
	w := newWorld(t, options{modules: []api.Module{widgetsModule{}}, tweak: tweak})
	ww := &walledWorld{world: w}
	for _, name := range []string{"acme-one", "acme-two"} {
		ww.acmeIDs = append(ww.acmeIDs, ww.create(acmeWidgets, "alice", name))
	}
	ww.globexIDs = append(ww.globexIDs, ww.create(globexWidgets, "bob", "globex-one"))
	return ww
}

func (w *walledWorld) create(path, who, name string) string {
	w.t.Helper()
	got := w.do("POST", path, who, `{"name":"`+name+`"}`)
	if got.status != 201 {
		w.t.Fatalf("create %s in %s: %d %s", name, path, got.status, got.body)
	}
	var out widget
	if err := json.Unmarshal(got.body, &out); err != nil {
		w.t.Fatal(err)
	}
	return out.ID
}

func (w *walledWorld) names(path, who string) []string {
	w.t.Helper()
	got := w.do("GET", path+"?limit=5", who, "")
	if got.status != 200 {
		w.t.Fatalf("list %s: %d %s", path, got.status, got.body)
	}
	var page widgetPage
	if err := json.Unmarshal(got.body, &page); err != nil {
		w.t.Fatal(err)
	}
	var out []string
	for _, it := range page.Items {
		out = append(out, it.Name)
	}
	return out
}

// asMissing says that an answer is the one for an object that exists nowhere: the status, the code and the text.
func asMissing(t *testing.T, what string, got, ref reply) {
	t.Helper()
	if got.status != 404 || got.code(t) != "not_found" || got.status != ref.status || got.problem(t)["detail"] != ref.problem(t)["detail"] {
		t.Errorf("%s: %d %s, and an id that exists nowhere: %d %s", what, got.status, got.body, ref.status, ref.body)
	}
}

// TestTheWallHoldsForStoredObjectsOfTwoOrganizations: Bob may use both Organizations, and with a stored object of the other one
// named in the path of this one, he reads, lists, renames, deletes, pages and streams, and is told nothing exists and sees none.
func TestTheWallHoldsForStoredObjectsOfTwoOrganizations(t *testing.T) {
	w := newWalledWorld(t, nil)
	other := w.globexIDs[0]
	missingID := "0192f6c2-7c4a-7b1e-9d1a-3f8f0e2a4b10"
	// Read, update and delete: all as missing, and the row is as it was.
	asMissing(t, "read", w.do("GET", acmeWidgets+"/"+other, "bob", ""), w.do("GET", acmeWidgets+"/"+missingID, "bob", ""))
	if got := w.do("GET", globexWidgets+"/"+other, "bob", ""); got.status != 200 {
		t.Fatalf("the widget is not readable in its own Organization: %d %s", got.status, got.body)
	}
	asMissing(t, "rename", w.do("PUT", acmeWidgets+"/"+other, "bob", `{"name":"taken"}`), w.do("PUT", acmeWidgets+"/"+missingID, "bob", `{"name":"taken"}`))
	asMissing(t, "delete", w.do("DELETE", acmeWidgets+"/"+other, "bob", ""), w.do("DELETE", acmeWidgets+"/"+missingID, "bob", ""))
	if got := w.do("GET", globexWidgets+"/"+other, "bob", ""); got.status != 200 || !strings.Contains(string(got.body), `"globex-one"`) {
		t.Errorf("the other Organization's widget was changed or removed from outside: %d %s", got.status, got.body)
	}
	w.wallLists(t)
	w.wallStream(t)
	// Alice is not a member of globex: for her it is as missing as an Organization that does not exist.
	ref := w.do("GET", "/v1/organizations/nowhere/widgets/"+other, "alice", "")
	asMissing(t, "a read in an Organization the caller may not use", w.do("GET", globexWidgets+"/"+other, "alice", ""), ref)
}

// wallLists checks the lists and the pages: each Organization's holds only its own, and a cursor of one is no good in the other.
func (w *walledWorld) wallLists(t *testing.T) {
	t.Helper()
	if got := strings.Join(w.names(acmeWidgets, "bob"), ","); got != "acme-one,acme-two" {
		t.Errorf("the list of acme: %s", got)
	}
	if got := strings.Join(w.names(globexWidgets, "bob"), ","); got != "globex-one" {
		t.Errorf("the list of globex: %s", got)
	}
	first := w.do("GET", acmeWidgets+"?limit=1", "bob", "")
	var page widgetPage
	if err := json.Unmarshal(first.body, &page); err != nil || page.NextCursor == nil || len(page.Items) != 1 {
		t.Fatalf("the first page: %s %v", first.body, err)
	}
	if got := w.do("GET", globexWidgets+"?limit=1&cursor="+*page.NextCursor, "bob", ""); got.status != 400 || got.code(t) != "invalid_cursor" {
		t.Errorf("a cursor of acme used on globex: %d %s", got.status, got.body)
	}
	second := w.do("GET", acmeWidgets+"?limit=1&cursor="+*page.NextCursor, "bob", "")
	if second.status != 200 || strings.Contains(string(first.body)+string(second.body), "globex") {
		t.Errorf("the second page of acme: %d %s", second.status, second.body)
	}
}

// wallStream checks that a stream sends only the widgets of the Organization it was opened on.
func (w *walledWorld) wallStream(t *testing.T) {
	t.Helper()
	s, refused := w.openStream("/v1/organizations/acme/widget-events", "bob")
	if refused != nil {
		t.Fatalf("the stream was refused: %d %s", refused.status, refused.body)
	}
	var seen []string
	for range 3 {
		f := s.nextEvent()
		seen = append(seen, f.event+" "+f.data)
	}
	if joined := strings.Join(seen, "|"); strings.Contains(joined, "globex") || !strings.Contains(joined, "acme-one") || !strings.Contains(joined, "acme-two") {
		t.Errorf("the stream of acme sent: %s", joined)
	}
}

// A credential that is bound to one Organization may act only in that one, whatever the Authorizer would say, unless the identity
// part has marked it as an operator's. The check is the framework's, made for every route and every stream.
func TestACredentialBoundToAnOrganizationActsOnlyInIt(t *testing.T) {
	var mu sync.Mutex
	bound := map[string]api.Principal{}
	w := newWalledWorld(t, func(_ *world, cfg *api.Config) {
		cfg.Authenticator = principals{inner: cfg.Authenticator, mu: &mu, set: bound}
	})
	var acmeID, globexID string
	for slug, dst := range map[string]*string{"acme": &acmeID, "globex": &globexID} {
		org, err := w.orgs.Organization(t.Context(), slug)
		if err != nil {
			t.Fatal(err)
		}
		*dst = org.ID().String()
	}
	w.creds.Store("root", true)
	w.authz.of["root"] = []string{"acme", "globex"}
	mu.Lock()
	bound["bob"] = api.Principal{ID: pid("bob"), Kind: entry.ActorPerson, Via: entry.ViaToken, Organization: globexID}
	bound["root"] = api.Principal{ID: pid("root"), Kind: entry.ActorOperator, Via: entry.ViaToken, Organization: globexID}
	mu.Unlock()
	if got := w.do("GET", globexWidgets, "bob", ""); got.status != 200 {
		t.Errorf("bob in the Organization his credential is bound to: %d %s", got.status, got.body)
	}
	missing := w.do("GET", "/v1/organizations/nowhere/widgets", "bob", "")
	for _, c := range []struct{ method, path, body string }{
		{"GET", acmeWidgets, ""}, {"POST", acmeWidgets, `{"name":"x"}`}, {"GET", acmeWidgets + "/" + w.acmeIDs[0], ""}, {"DELETE", acmeWidgets + "/" + w.acmeIDs[0], ""},
	} {
		got := w.do(c.method, c.path, "bob", c.body)
		if got.status != 404 || got.code(t) != "not_found" || got.problem(t)["detail"] != missing.problem(t)["detail"] {
			t.Errorf("%s %s with a credential bound to globex: %d %s", c.method, c.path, got.status, got.body)
		}
	}
	if _, refused := w.openStream("/v1/organizations/acme/widget-events", "bob"); refused == nil || refused.status != 404 {
		t.Errorf("a stream of another Organization than the credential's: %+v", refused)
	}
	if got := w.do("GET", acmeWidgets+"/"+w.acmeIDs[0], "root", ""); got.status != 200 {
		t.Errorf("an operator's credential was held to its Organization: %d %s", got.status, got.body)
	}
	if got := w.do("GET", acmeWidgets+"/"+w.acmeIDs[0], "alice", ""); got.status != 200 {
		t.Errorf("a credential bound to none was refused: %d", got.status)
	}
}

// principals gives the principals the authenticator knows the extra facts a test sets: the Organization a credential is bound to.
type principals struct {
	inner api.Authenticator
	mu    *sync.Mutex
	set   map[string]api.Principal
}

func (p principals) Authenticate(ctx context.Context, r *http.Request) (api.Principal, error) {
	who, err := p.inner.Authenticate(ctx, r)
	if err != nil {
		return who, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if known, ok := p.set[nameOf(who.ID)]; ok {
		return known, nil
	}
	return who, nil
}

// entriesOf are the entries the door ended the calls of one request with (entry.CallKind), committed, in every Organization: a
// module's own entries of the same request are not among them.
func (w *world) entriesOf(requestID string) []entry.Row {
	w.t.Helper()
	var out []entry.Row
	for _, r := range w.rec.Entries() {
		if r.Request == requestID && r.Kind == entry.CallKind {
			out = append(out, r)
		}
	}
	return out
}

// Every change made through the framework ends with one entry of the ledger, written by the door in the transaction of the change;
// a change that was not committed has none, and neither has a read or a replay.
func TestEveryChangeHasItsEntryInTheSameTransactionAndNothingElseDoes(t *testing.T) {
	w := newWalledWorld(t, nil)
	org, err := w.orgs.Organization(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	created := w.do("POST", acmeWidgets, "alice", `{"name":"audited"}`, "Idempotency-Key", "audit-key-1")
	rows := w.entriesOf(created.header.Get("X-Request-Id"))
	if created.status != 201 || len(rows) != 1 {
		t.Fatalf("a change: %d, %d entries", created.status, len(rows))
	}
	if !callEntryIs(rows[0], "createWidget", org) {
		t.Errorf("the entry of the change: %+v", rows[0])
	}
	cases := map[string]reply{
		"a read":                    w.do("GET", acmeWidgets, "alice", ""),
		"a replay":                  w.do("POST", acmeWidgets, "alice", `{"name":"audited"}`, "Idempotency-Key", "audit-key-1"),
		"a change that was refused": w.do("POST", acmeWidgets, "alice", `{"name":"audited"}`),
		"a change to nothing":       w.do("DELETE", acmeWidgets+"/0192f6c2-7c4a-7b1e-9d1a-3f8f0e2a4b10", "alice", ""),
	}
	for name, got := range cases {
		if n := len(w.entriesOf(got.header.Get("X-Request-Id"))); n != 0 {
			t.Errorf("%s (status %d) left %d entries", name, got.status, n)
		}
	}
	deleted := w.do("DELETE", acmeWidgets+"/"+w.acmeIDs[0], "alice", "")
	if rows = w.entriesOf(deleted.header.Get("X-Request-Id")); deleted.status != 204 || len(rows) != 1 || !callEntryIs(rows[0], "deleteWidget", org) {
		t.Errorf("a delete: %d %+v", deleted.status, rows)
	}
}

// When the ledger refuses the entry of a change, the change is not committed either, and the caller is told the server failed.
func TestAChangeWhoseEntryIsRefusedIsNotCommitted(t *testing.T) {
	w := newWalledWorld(t, nil)
	w.rec.FailWith(errors.New("the ledger is full"))
	got := w.do("POST", acmeWidgets, "alice", `{"name":"unrecorded"}`, "Idempotency-Key", "audit-key-2")
	w.rec.FailWith(nil)
	if got.status != 500 || got.code(t) != "internal_error" {
		t.Errorf("a change whose entry was refused: %d %s", got.status, got.body)
	}
	if names := strings.Join(w.names(acmeWidgets, "alice"), ","); strings.Contains(names, "unrecorded") {
		t.Errorf("the change was committed without its entry: %s", names)
	}
	if again := w.do("POST", acmeWidgets, "alice", `{"name":"unrecorded"}`, "Idempotency-Key", "audit-key-2"); again.status != 201 || again.header.Get("Idempotency-Replayed") != "" {
		t.Errorf("the key of a change that was not committed was kept: %d %s", again.status, again.body)
	}
}

// callEntryIs says whether an entry is the one the door ends alice's call to an operation with: the call kind, about the
// Organization, with alice as the actor and the operation as the call's.
func callEntryIs(r entry.Row, operation string, org tenancy.Organization) bool {
	return r.Kind == entry.CallKind && r.Outcome == entry.Succeeded && r.Actor.Ref == pid("alice") && r.Actor.Kind == entry.ActorPerson &&
		r.Operation == operation && r.OrgID == org.ID() && r.Target == entry.TargetOfCall(org.ID())
}

// A stream that changes something leaves one entry for each transaction that writes, and a stream that only reads leaves none;
// a global route that changes something leaves one entry of the installation's trail, written by the tenancy part's recorded
// door in the transaction of the work. A handler has no other way to the database: the stream's Work and the call's Platform are
// the doors.
func TestAStreamsWriteLeavesExactlyOneEntry(t *testing.T) {
	w := newWalledWorld(t, nil)
	org, err := w.orgs.Organization(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	stamp, refused := w.openStream("/v1/organizations/acme/widget-stamps", "alice")
	if refused != nil {
		t.Fatalf("the stream was refused: %d %s", refused.status, refused.body)
	}
	if f := stamp.nextEvent(); f.event != "stamped" {
		t.Fatalf("the stream said %q %s", f.event, f.data)
	}
	rows := w.entriesOf(stamp.res.Header.Get("X-Request-Id"))
	if len(rows) != 1 || !callEntryIs(rows[0], "stampWidgets", org) {
		t.Errorf("the write of a stream left %+v", rows)
	}
	if got := strings.Join(w.names(acmeWidgets, "alice"), ","); !strings.Contains(got, "stamped") {
		t.Errorf("the stream's write is not there: %s", got)
	}
	watch, refused := w.openStream("/v1/organizations/acme/widget-events", "alice")
	if refused != nil {
		t.Fatalf("the stream was refused: %d %s", refused.status, refused.body)
	}
	watch.nextEvent()
	if rows = w.entriesOf(watch.res.Header.Get("X-Request-Id")); len(rows) != 0 {
		t.Errorf("a stream that only reads left %d entries", len(rows))
	}
}

// A global write is an operator's, and the installation's trail names the operator and the request; anyone else is refused, and
// the refusal leaves no entry.
func TestAGlobalWriteIsRecordedInTheNameOfTheOperatorWhoAskedForIt(t *testing.T) {
	var mu sync.Mutex
	set := map[string]api.Principal{"ops": {ID: pid("ops"), Kind: entry.ActorOperator, Via: entry.ViaToken}}
	w := newWalledWorld(t, func(_ *world, cfg *api.Config) {
		cfg.Authenticator = principals{inner: cfg.Authenticator, mu: &mu, set: set}
	})
	w.creds.Store("ops", true)
	before := w.trailKinds()
	pinged := w.do("POST", "/v1/widget-pings", "ops", "")
	if pinged.status != 204 || len(w.entriesOf(pinged.header.Get("X-Request-Id"))) != 0 {
		t.Fatalf("an operator's global write: %d %s", pinged.status, pinged.body)
	}
	last, facts := w.lastTrailEntry()
	if after := w.trailKinds(); len(after) != len(before)+1 || last.Kind != "api.ping_widgets" || last.ActorKind != "operator" ||
		last.OperatorRef != pid("ops") || facts["operation"] != "pingWidgets" || facts["request"] != pinged.header.Get("X-Request-Id") {
		t.Errorf("the trail went from %v to %v, ending with %+v %v", before, after, last, facts)
	}
	before = w.trailKinds()
	refused := w.do("POST", "/v1/widget-pings", "alice", "")
	if after := w.trailKinds(); refused.status != 403 || refused.code(t) != "forbidden" || len(after) != len(before) {
		t.Errorf("a person's global write: %d, the trail went from %v to %v", refused.status, before, after)
	}
}

// lastTrailEntry is the newest entry of the installation's trail and its facts.
func (w *walledWorld) lastTrailEntry() (admin.TrailEntry, map[string]any) {
	w.t.Helper()
	entries, err := w.cell.Trail(w.t.Context(), uuid.Nil, admin.MaxPageSize)
	if err != nil || len(entries) == 0 {
		w.t.Fatalf("the trail: %d entries, %v", len(entries), err)
	}
	last := entries[len(entries)-1]
	facts := map[string]any{}
	if err = json.Unmarshal(last.Facts, &facts); err != nil {
		w.t.Fatal(err)
	}
	return last, facts
}

// trailKinds are the kinds of the entries of the installation's trail, oldest first.
func (w *walledWorld) trailKinds() []string {
	w.t.Helper()
	entries, err := w.cell.Trail(w.t.Context(), uuid.Nil, admin.MaxPageSize)
	if err != nil {
		w.t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Kind)
	}
	return out
}

// A kernel part's operation (bound with HandlePart, given the transaction and the Scope) is held like a module's: a change it does
// not record does not commit, and the caller is told the server failed.
func TestAKernelPartsChangeThatRecordsNothingIsNotCommitted(t *testing.T) {
	w := newWalledWorld(t, func(_ *world, cfg *api.Config) {
		for i, m := range cfg.Modules {
			if _, ok := m.(widgetsModule); ok {
				cfg.Modules[i] = widgetsModule{asPart: true}
			}
		}
	})
	got := w.do("PUT", acmeWidgets+"/"+w.acmeIDs[0], "alice", `{"name":"unrecorded"}`)
	if got.status != 500 || got.code(t) != "internal_error" {
		t.Errorf("a kernel part's change that recorded nothing: %d %s", got.status, got.body)
	}
	if names := strings.Join(w.names(acmeWidgets, "alice"), ","); names != "acme-one,acme-two" {
		t.Errorf("the change was committed without an entry: %s", names)
	}
}
