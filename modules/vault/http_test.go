package vault_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/vault"
)

var (
	owner  = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60")
	viewer = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a62")
	// now is the server's clock; a caller who proved themselves a minute before it is inside the step-up window of 300 seconds.
	now = time.Date(2026, 1, 7, 12, 0, 0, 0, time.UTC)
)

// callers: "owner" holds a fresh passkey proof, "stale" the same person with a proof older than the step-up window, "provider" the same with the word of an identity provider, "viewer" only reads.
type callers struct{}

func (callers) Authenticate(_ context.Context, r *http.Request) (api.Principal, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return api.Principal{}, api.ErrUnauthenticated
	}
	p := api.Principal{ID: owner, Kind: entry.ActorPerson, Via: entry.ViaToken, AuthTime: now.Add(-time.Minute)}
	switch token {
	case "stale":
		p.AuthTime = now.Add(-time.Hour)
	case "never":
		p.AuthTime = time.Time{}
	case "provider": // signed in a moment ago, by the word of an identity provider
		p.Provider = uuid.New()
	case "viewer":
		p.ID = viewer
	}
	return p, nil
}

type roles struct{}

func (roles) Authorize(_ context.Context, req api.AuthzRequest) error {
	held := map[uuid.UUID][]string{
		owner:  {vault.PermissionRead, vault.PermissionAdmin},
		viewer: {vault.PermissionRead},
	}
	if slices.Contains(held[req.Principal.ID], req.Permission) {
		return nil
	}
	return api.ErrDenied
}

func (r roles) AuthorizeIn(ctx context.Context, _ *work.Unit, req api.AuthzRequest) error {
	return r.Authorize(ctx, req)
}

type server struct {
	ts   *httptest.Server
	cell *wall.Cell
	rec  *recordtest.MemoryRecorder
	acme tenancy.Scope
}

func newServer(t *testing.T) *server {
	t.Helper()
	set, err := module.Load(vault.Module{})
	if err != nil {
		t.Fatal(err)
	}
	man := vault.Module{}.Manifest()
	keys := crypttest.New(t)
	clk := clock.NewFake(now)
	participants := append([]tenancy.Participant{keys.Participant()}, set.Participants(clk)...)
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: participants, Settings: set},
		wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir}))
	svc, err := projects.New(projects.Config{Recorder: recordtest.Memory(), Clock: clk, Kinds: set.ResourceKinds()})
	if err != nil {
		t.Fatal(err)
	}
	deps := moduletest.Deps()
	deps.Projects = svc.Units()
	deps.Authorizer, deps.Organizations = roles{}, api.CellOrganizations(cell)
	if deps.Graph, err = moduletest.GraphFor(set); err != nil {
		t.Fatal(err)
	}
	started, err := set.Start(t.Context(), deps)
	if err != nil {
		t.Fatal(err)
	}
	acme := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, acme)
	crypttest.Provision(t, keys, wall.NewOrganization(t, cell, "globex"))
	rec := recordtest.Memory()
	if err = errors.Join(api.DeclareKinds(rec.Registry()), set.DeclareKinds(rec.Registry())); err != nil {
		t.Fatal(err)
	}
	srv, err := api.NewServer(t.Context(), api.Config{
		Modules: started.API(), Units: wall.Checker(t, cell), Organizations: api.CellOrganizations(cell), Authenticator: callers{},
		Authorizer: roles{}, Clock: clk, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), CursorKeys: [][]byte{bytes.Repeat([]byte("k"), 32)},
		Recorder: rec, Crypt: keys, Ready: started.Ready(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return &server{ts: ts, cell: cell, rec: rec, acme: acme}
}

type answer struct {
	status   int
	location string
	raw      string
	body     map[string]any
}

func (s *server) callAs(t *testing.T, token, method, org, path, body string) answer {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, s.ts.URL+"/v1/organizations/"+org+"/vault/entries"+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := s.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			t.Error(cerr)
		}
	}()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	out := answer{status: res.StatusCode, location: res.Header.Get("Location"), raw: string(raw), body: map[string]any{}}
	if len(raw) > 0 && json.Unmarshal(raw, &out.body) != nil {
		out.body = map[string]any{}
	}
	return out
}

func (s *server) call(t *testing.T, method, path, body string) answer {
	t.Helper()
	return s.callAs(t, "owner", method, "acme", path, body)
}

func str(m map[string]any, k string) string {
	if v, ok := m[k].(string); ok {
		return v
	}
	return ""
}

func items(m map[string]any) []any {
	if v, ok := m["items"].([]any); ok {
		return v
	}
	return nil
}

func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

func first(m map[string]any) map[string]any {
	all := items(m)
	if len(all) == 0 {
		return map[string]any{}
	}
	return asMap(all[0])
}

func entryJSON(name string) string {
	return fmt.Sprintf(`{"name":%q,"use":"env","store_kind":"vault","store_name":"corp-vault","key":"apps/payments/deploy","field":"token","description":"Deploy token"}`, name)
}

func (s *server) make(t *testing.T, name string) answer {
	t.Helper()
	a := s.call(t, "POST", "", entryJSON(name))
	if a.status != 201 {
		t.Fatalf("make %s: %d %s", name, a.status, a.raw)
	}
	return a
}

// kinds counts the entries of the ledger by kind.
func (s *server) kinds() map[string]int {
	out := map[string]int{}
	for _, e := range s.rec.Entries() {
		if strings.HasPrefix(string(e.Kind), "vault.") {
			out[string(e.Kind)]++
		}
	}
	return out
}

func TestAnEntryIsMadeThroughTheDoorAndAnswersWithTheLocationAndThePlaceOnly(t *testing.T) {
	s := newServer(t)
	a := s.make(t, "deploy-token")
	if a.location != "/v1/organizations/acme/vault/entries/deploy-token" {
		t.Errorf("location: %q", a.location)
	}
	for k, want := range map[string]string{"name": "deploy-token", "use": "env", "store_kind": "vault", "store_name": "corp-vault", "key": "apps/payments/deploy", "field": "token", "description": "Deploy token"} {
		if got := str(a.body, k); got != want {
			t.Errorf("%s: %q, want %q", k, got, want)
		}
	}
	by := asMap(a.body["created_by"])
	if str(by, "kind") != "person" || str(by, "id") != owner.String() {
		t.Errorf("created_by: %v", by)
	}
	if str(a.body, "created_at") != "2026-01-07T12:00:00Z" || str(a.body, "updated_at") != "2026-01-07T12:00:00Z" {
		t.Errorf("times: %v", a.body)
	}
	if k := s.kinds(); k[string(vault.KindEntryCreated)] != 1 {
		t.Errorf("the ledger: %v", k)
	}
}

func TestNoValueIsAcceptedStoredOrReturnedByAnEntry(t *testing.T) {
	s := newServer(t)
	const planted = "planted-value-9f2c41ab"
	for _, field := range []string{"value", "secret", "password", "ciphertext", "token"} {
		withValue := strings.Replace(entryJSON("with-"+field), "{", `{"`+field+`":"`+planted+`",`, 1)
		if a := s.call(t, "POST", "", withValue); a.status != 400 {
			t.Errorf("an entry with a field %s: %d %s", field, a.status, a.raw)
		}
	}
	// A description is words about the entry; the entry still carries only the places.
	s.make(t, "deploy-token")
	if a := s.call(t, "PATCH", "/deploy-token", `{"value":"`+planted+`"}`); a.status != 400 {
		t.Errorf("a change with a value: %d %s", a.status, a.raw)
	}
	for _, e := range s.rec.Entries() {
		if strings.Contains(string(e.Facts), planted) {
			t.Errorf("the ledger holds the value: %s", e.Facts)
		}
	}
	for _, path := range []string{"", "/deploy-token"} {
		if a := s.call(t, "GET", path, ""); strings.Contains(a.raw, planted) || a.status != 200 {
			t.Errorf("GET %q: %d %s", path, a.status, a.raw)
		}
	}
	if k := s.kinds(); len(k) != 1 || k[string(vault.KindEntryCreated)] != 1 {
		t.Errorf("only the entry that was made is recorded: %v", k)
	}
	for _, e := range s.rec.Entries() {
		var facts map[string]any
		if err := json.Unmarshal(e.Facts, &facts); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{"name", "use", "store_kind", "store_name", "key", "field"} {
			delete(facts, k)
		}
		if len(facts) != 0 {
			t.Errorf("facts beyond the places: %v", facts)
		}
	}
}

func TestAnEntryTheRulesRefuseIsAnsweredUnprocessableWithTheRuleAndNotWhatWasWritten(t *testing.T) {
	s := newServer(t)
	const leak = "leak-text-7731"
	long := strings.Repeat("a", 201)
	for name, c := range map[string]struct {
		body, want string
	}{
		"a name in upper case":          {`{"name":"Deploy","use":"env","store_kind":"vault","store_name":"corp","key":"k"}`, "The body does not fit the contract"},
		"a name over its length":        {`{"name":"` + strings.Repeat("a", 64) + `","use":"env","store_kind":"vault","store_name":"corp","key":"k"}`, "The body does not fit the contract"},
		"a name with a control":         {`{"name":"a\u0007b","use":"env","store_kind":"vault","store_name":"corp","key":"k"}`, "The body does not fit the contract"},
		"a name that is empty":          {`{"name":"","use":"env","store_kind":"vault","store_name":"corp","key":"k"}`, "The body does not fit the contract"},
		"a use that is none":            {`{"name":"x","use":"` + leak + `","store_kind":"vault","store_name":"corp","key":"k"}`, "The body does not fit the contract"},
		"a use that is missing":         {`{"name":"x","store_kind":"vault","store_name":"corp","key":"k"}`, "The body does not fit the contract"},
		"a kind of store that is none":  {`{"name":"x","use":"env","store_kind":"` + leak + `","store_name":"corp","key":"k"}`, "The body does not fit the contract"},
		"a store name in upper case":    {`{"name":"x","use":"env","store_kind":"vault","store_name":"Corp","key":"k"}`, "The body does not fit the contract"},
		"a store name that is missing":  {`{"name":"x","use":"env","store_kind":"vault","key":"k"}`, "The body does not fit the contract"},
		"a key that climbs":             {`{"name":"x","use":"env","store_kind":"vault","store_name":"corp","key":"a/../` + leak + `"}`, "A key has"},
		"a key that is missing":         {`{"name":"x","use":"env","store_kind":"vault","store_name":"corp"}`, "The body does not fit the contract"},
		"a key over its length":         {`{"name":"x","use":"env","store_kind":"vault","store_name":"corp","key":"` + long + `"}`, "The body does not fit the contract"},
		"a field with a space":          {`{"name":"x","use":"env","store_kind":"vault","store_name":"corp","key":"k","field":"a ` + leak + `"}`, "A field is"},
		"a field over its length":       {`{"name":"x","use":"env","store_kind":"vault","store_name":"corp","key":"k","field":"` + strings.Repeat("f", 101) + `"}`, "The body does not fit the contract"},
		"a description over its length": {`{"name":"x","use":"env","store_kind":"vault","store_name":"corp","key":"k","description":"` + strings.Repeat("d", 501) + `"}`, "The body does not fit the contract"},
		"a description with a control":  {`{"name":"x","use":"env","store_kind":"vault","store_name":"corp","key":"k","description":"a\u0001b"}`, "A description is"},
		"the platform's own store":      {`{"name":"x","use":"env","store_kind":"own","store_name":"corp","key":"k"}`, "The body does not fit the contract"},
	} {
		// What the contract's schema refuses is answered by the door (400); what only the module's rules know is answered 422 with the rule.
		wantStatus := 422
		if c.want == "The body does not fit the contract" {
			wantStatus = 400
		}
		a := s.call(t, "POST", "", c.body)
		if a.status != wantStatus || !strings.Contains(a.raw, c.want) {
			t.Errorf("%s: %d %s (want %d holding %q)", name, a.status, a.raw, wantStatus, c.want)
		}
		if strings.Contains(a.raw, leak) {
			t.Errorf("%s: the answer repeats what was written: %s", name, a.raw)
		}
	}
	if a := s.call(t, "GET", "", ""); len(items(a.body)) != 0 || len(s.rec.Entries()) != 0 {
		t.Errorf("a refused entry left something: %s %v", a.raw, s.kinds())
	}
}

func TestAnEntryIsReadByNameAndAMissingOneIsNotFound(t *testing.T) {
	s := newServer(t)
	made := s.make(t, "deploy-token")
	got := s.callAs(t, "viewer", "GET", "acme", "/deploy-token", "")
	if got.status != 200 || str(got.body, "id") != str(made.body, "id") || str(got.body, "key") != "apps/payments/deploy" {
		t.Errorf("read: %d %s", got.status, got.raw)
	}
	if a := s.call(t, "GET", "/nothing-here", ""); a.status != 404 || str(a.body, "code") != "not_found" {
		t.Errorf("a missing entry: %d %s", a.status, a.raw)
	}
}

func TestEntriesAreListedInPagesAndTheCursorIsFollowedToTheEnd(t *testing.T) {
	s := newServer(t)
	names := []string{"e1", "e2", "e3", "e4", "e5"}
	for _, n := range names {
		s.make(t, n)
	}
	var seen []string
	path := "?limit=2"
	for pages := 0; ; pages++ {
		if pages > 5 {
			t.Fatal("the cursor never ends")
		}
		a := s.callAs(t, "viewer", "GET", "acme", path, "")
		if a.status != 200 {
			t.Fatalf("page: %d %s", a.status, a.raw)
		}
		items := items(a.body)
		if len(items) > 2 {
			t.Errorf("a page of %d with a limit of 2", len(items))
		}
		for _, it := range items {
			seen = append(seen, str(asMap(it), "name"))
		}
		next := str(a.body, "next_cursor")
		if next == "" {
			if pages != 2 {
				t.Errorf("ended after %d pages, want 3", pages+1)
			}
			break
		}
		path = "?limit=2&cursor=" + next
	}
	if !slices.Equal(seen, names) {
		t.Errorf("entries in the order they were made: %v", seen)
	}
}

func TestAListWithACursorThatIsNotOneIsRefused(t *testing.T) {
	s := newServer(t)
	s.make(t, "deploy-token")
	if a := s.call(t, "GET", "?cursor=not-a-cursor", ""); a.status != 400 || str(a.body, "code") != "invalid_cursor" {
		t.Errorf("a bad cursor: %d %s", a.status, a.raw)
	}
}

func TestAnEntryIsChangedAndTheLedgerNamesWhatChanged(t *testing.T) {
	s := newServer(t)
	made := s.make(t, "deploy-token")
	a := s.call(t, "PATCH", "/deploy-token", `{"key":"apps/payments/deploy-v2","use":"git","store_kind":"kubernetes","store_name":"cluster","field":"","description":"New words"}`)
	if a.status != 200 {
		t.Fatalf("change: %d %s", a.status, a.raw)
	}
	for k, want := range map[string]string{"key": "apps/payments/deploy-v2", "use": "git", "store_kind": "kubernetes", "store_name": "cluster", "description": "New words", "id": str(made.body, "id"), "name": "deploy-token"} {
		if got := str(a.body, k); got != want {
			t.Errorf("%s: %q, want %q", k, got, want)
		}
	}
	if _, has := a.body["field"]; has {
		t.Errorf("the field was emptied: %v", a.body["field"])
	}
	var changed string
	for _, e := range s.rec.Entries() {
		if e.Kind == vault.KindEntryChanged {
			var f map[string]any
			if err := json.Unmarshal(e.Facts, &f); err != nil {
				t.Fatal(err)
			}
			changed = str(f, "changed")
		}
	}
	if changed != "use,store_kind,store_name,key,field,description" {
		t.Errorf("the fields the ledger says changed: %q", changed)
	}
	if got := s.call(t, "GET", "/deploy-token", ""); str(got.body, "key") != "apps/payments/deploy-v2" {
		t.Errorf("the change is kept: %s", got.raw)
	}
}

func TestAChangeThatChangesNothingWritesNothingAndARefusedChangeLeavesTheEntry(t *testing.T) {
	s := newServer(t)
	s.make(t, "deploy-token")
	if a := s.call(t, "PATCH", "/deploy-token", `{"key":"apps/payments/deploy","use":"env"}`); a.status != 200 {
		t.Errorf("a change to the same: %d %s", a.status, a.raw)
	}
	if k := s.kinds(); k[string(vault.KindEntryChanged)] != 0 {
		t.Errorf("a change that changes nothing was recorded: %v", k)
	}
	for name, c := range map[string]struct {
		body   string
		status int
	}{
		"a key that climbs":            {`{"key":"a/../b"}`, 422},
		"a field with a space":         {`{"field":"a b"}`, 422},
		"a description with a control": {`{"description":"a\u0001b"}`, 422},
		"a use that is none":           {`{"use":"other"}`, 400},
		"the own store":                {`{"store_kind":"own"}`, 400},
		"a long description":           {`{"description":"` + strings.Repeat("d", 501) + `"}`, 400},
	} {
		if a := s.call(t, "PATCH", "/deploy-token", c.body); a.status != c.status {
			t.Errorf("%s: %d %s", name, a.status, a.raw)
		}
	}
	if a := s.call(t, "GET", "/deploy-token", ""); str(a.body, "key") != "apps/payments/deploy" || str(a.body, "use") != "env" {
		t.Errorf("a refused change altered the entry: %s", a.raw)
	}
	if k := s.kinds(); k[string(vault.KindEntryChanged)] != 0 {
		t.Errorf("a refused change was recorded: %v", k)
	}
	if a := s.call(t, "PATCH", "/missing", `{"key":"k"}`); a.status != 404 {
		t.Errorf("a change of a missing entry: %d %s", a.status, a.raw)
	}
}

func TestAnEntryIsRemovedAndTheLedgerKeepsTheOnlyPlaceItWas(t *testing.T) {
	s := newServer(t)
	s.make(t, "deploy-token")
	if a := s.call(t, "DELETE", "/deploy-token", ""); a.status != 204 || a.raw != "" {
		t.Fatalf("remove: %d %s", a.status, a.raw)
	}
	if a := s.call(t, "GET", "/deploy-token", ""); a.status != 404 {
		t.Errorf("a removed entry: %d", a.status)
	}
	if a := s.call(t, "DELETE", "/deploy-token", ""); a.status != 404 {
		t.Errorf("a second removal: %d", a.status)
	}
	if k := s.kinds(); k[string(vault.KindEntryRemoved)] != 1 || k[string(vault.KindEntryCreated)] != 1 {
		t.Errorf("the ledger: %v", k)
	}
	// The name is free to be used again.
	s.make(t, "deploy-token")
}

func TestASecondEntryOfTheSameNameIsRefusedAsExisting(t *testing.T) {
	s := newServer(t)
	s.make(t, "deploy-token")
	if a := s.call(t, "POST", "", entryJSON("deploy-token")); a.status != 409 || str(a.body, "code") != "already_exists" {
		t.Errorf("a second entry: %d %s", a.status, a.raw)
	}
}

func TestAnEntryOverTheOrganizationsLimitIsRefused(t *testing.T) {
	s := newServer(t)
	if err := s.cell.SetModuleSetting(t.Context(), s.acme.Organization(), vault.Name, vault.SettingMaxEntries, "2"); err != nil {
		t.Fatal(err)
	}
	s.make(t, "one")
	s.make(t, "two")
	if a := s.call(t, "POST", "", entryJSON("three")); a.status != 422 || !strings.Contains(a.raw, "limit") {
		t.Errorf("an entry over the limit: %d %s", a.status, a.raw)
	}
	// Removing one makes room, and another Organization has a limit of its own.
	if a := s.call(t, "DELETE", "/one", ""); a.status != 204 {
		t.Fatalf("remove: %d", a.status)
	}
	s.make(t, "three")
	if a := s.callAs(t, "owner", "POST", "globex", "", entryJSON("one")); a.status != 201 {
		t.Errorf("another Organization: %d %s", a.status, a.raw)
	}
}

func TestAnotherOrganizationCannotSeeChangeOrRemoveAnEntry(t *testing.T) {
	s := newServer(t)
	s.make(t, "deploy-token")
	for name, c := range map[string]struct{ method, path, body string }{
		"read": {"GET", "/deploy-token", ""}, "change": {"PATCH", "/deploy-token", `{"key":"stolen"}`}, "remove": {"DELETE", "/deploy-token", ""},
	} {
		if a := s.callAs(t, "owner", c.method, "globex", c.path, c.body); a.status != 404 {
			t.Errorf("%s through another Organization: %d %s", name, a.status, a.raw)
		}
	}
	if a := s.callAs(t, "owner", "GET", "globex", "", ""); a.status != 200 || len(items(a.body)) != 0 {
		t.Errorf("the other Organization's list: %d %s", a.status, a.raw)
	}
	if a := s.call(t, "GET", "/deploy-token", ""); a.status != 200 || str(a.body, "key") != "apps/payments/deploy" {
		t.Errorf("the entry is untouched: %d %s", a.status, a.raw)
	}
	// The same name in the other Organization is a different entry.
	if a := s.callAs(t, "owner", "POST", "globex", "", entryJSON("deploy-token")); a.status != 201 {
		t.Errorf("the same name elsewhere: %d %s", a.status, a.raw)
	}
}

func TestAMemberWhoOnlyReadsCannotMakeChangeOrRemove(t *testing.T) {
	s := newServer(t)
	s.make(t, "deploy-token")
	for name, c := range map[string]struct{ method, path, body string }{
		"make": {"POST", "", entryJSON("other")}, "change": {"PATCH", "/deploy-token", `{"key":"k"}`}, "remove": {"DELETE", "/deploy-token", ""},
	} {
		if a := s.callAs(t, "viewer", c.method, "acme", c.path, c.body); a.status != 404 {
			t.Errorf("%s by a reader: %d %s", name, a.status, a.raw)
		}
	}
	if a := s.call(t, "GET", "", ""); len(items(a.body)) != 1 || str(first(a.body), "key") != "apps/payments/deploy" {
		t.Errorf("the reader changed something: %s", a.raw)
	}
}

func TestEveryChangeOfTheVaultNeedsAFreshPasskeyProof(t *testing.T) {
	s := newServer(t)
	s.make(t, "deploy-token")
	for _, token := range []string{"stale", "never", "provider"} {
		for name, c := range map[string]struct{ method, path, body string }{
			"make": {"POST", "", entryJSON("other")}, "change": {"PATCH", "/deploy-token", `{"key":"k"}`}, "remove": {"DELETE", "/deploy-token", ""},
		} {
			if a := s.callAs(t, token, c.method, "acme", c.path, c.body); a.status == 200 || a.status == 201 || a.status == 204 || str(a.body, "code") != "step_up_required" {
				t.Errorf("%s with a %s proof: %d %s", name, token, a.status, a.raw)
			}
		}
		// Reading needs none.
		if a := s.callAs(t, token, "GET", "acme", "/deploy-token", ""); a.status != 200 {
			t.Errorf("read with a %s proof: %d %s", token, a.status, a.raw)
		}
	}
	if a := s.call(t, "GET", "", ""); len(items(a.body)) != 1 || str(first(a.body), "key") != "apps/payments/deploy" {
		t.Errorf("a refused step-up changed something: %s", a.raw)
	}
	if k := s.kinds(); k[string(vault.KindEntryCreated)] != 1 || len(k) != 1 {
		t.Errorf("the ledger: %v", k)
	}
}

func TestASuspendedOrganizationCanReadItsEntriesAndNotChangeThem(t *testing.T) {
	s := newServer(t)
	s.make(t, "deploy-token")
	if _, err := s.cell.Suspend(t.Context(), s.acme.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ method, path, body string }{
		"make": {"POST", "", entryJSON("other")}, "change": {"PATCH", "/deploy-token", `{"key":"k"}`}, "remove": {"DELETE", "/deploy-token", ""},
	} {
		if a := s.call(t, c.method, c.path, c.body); a.status/100 != 4 || str(a.body, "code") != "organization_suspended" {
			t.Errorf("%s in a suspended Organization: %d %s", name, a.status, a.raw)
		}
	}
	if a := s.call(t, "GET", "/deploy-token", ""); a.status != 200 || str(a.body, "key") != "apps/payments/deploy" {
		t.Errorf("read: %d %s", a.status, a.raw)
	}
	if a := s.call(t, "GET", "", ""); a.status != 200 || len(items(a.body)) != 1 {
		t.Errorf("list: %d %s", a.status, a.raw)
	}
}
