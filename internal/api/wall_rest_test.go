package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/forge"
	"github.com/jk-magic-creations/launchway/internal/forge/egress"
	"github.com/jk-magic-creations/launchway/internal/forge/hosting"
	"github.com/jk-magic-creations/launchway/internal/forge/mirror"
	"github.com/jk-magic-creations/launchway/internal/forge/storage"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// The wall, stage S3 (schema 89): the issues imported from outside, the mirrors, the Git storage ledger, the languages
// and contributors of the Overview and an owner's fork switch belong to an Organization. Two Organizations hold
// repositories of the same path; A's credentials against B's data answer exactly like a missing one.

// sameAsMissing asks for what is another Organization's and for what is nowhere, and wants a refusal and the same answer
// (with the names that differ made equal).
func (g *wallGit) sameAsMissing(t *testing.T, base, method, other, nowhere, suffix, body string) {
	t.Helper()
	code, got := g.as(t, base, method, other+suffix, body)
	ctl, ctlBody := g.as(t, base, method, nowhere+suffix, body)
	if code < 400 || code != ctl || strings.ReplaceAll(got, strings.TrimPrefix(other, "/api/v1/repositories/"), "R") != strings.ReplaceAll(ctlBody, strings.TrimPrefix(nowhere, "/api/v1/repositories/"), "R") {
		t.Errorf("%s %s%s from another Organization: %d %s, but a repository that is nowhere is %d %s", method, other, suffix, code, got, ctl, ctlBody)
	}
}

const archiveDoc = `{"format":"launchway-archive/1","source":{"name":"old"},"issues":[{"number":1,"title":"CANARY-%s issue","state":"open","author":"ada","body":"body %s",
"comments":[{"author":"bob","body":"comment %s"}]},{"number":2,"title":"second %s","state":"closed","author":"ada"}]}`

func archiveBody(canary string) string { return strings.ReplaceAll(archiveDoc, "%s", canary) }

func TestImportedIssuesAreOneOrganizationsOwn(t *testing.T) {
	g := newWallGit(t)
	for _, base := range []string{"acme", "bravo"} {
		g.mustAs(t, base, "POST", "/api/v1/repositories", `{"owner":"ops","name":"web"}`)
	}
	g.mustAs(t, "bravo", "POST", "/api/v1/repositories", `{"owner":"bravo-only","name":"vault"}`)
	const issues = "/archive/issues"
	g.mustAs(t, "acme", "POST", "/api/v1/repositories/ops/web"+issues, archiveBody("ACME"))
	g.mustAs(t, "bravo", "POST", "/api/v1/repositories/ops/web"+issues, archiveBody("BRAVO"))
	g.mustAs(t, "bravo", "POST", "/api/v1/repositories/bravo-only/vault"+issues, archiveBody("VAULT"))

	// The same repository path in both Organizations lists only its own issues, searches only its own text.
	for base, other := range map[string]string{"acme": "BRAVO", "bravo": "ACME"} {
		own := strings.ToUpper(base)
		list := g.mustAs(t, base, "GET", "/api/v1/repositories/ops/web"+issues, "")
		if !strings.Contains(list, "CANARY-"+own) || strings.Contains(list, other) || strings.Contains(list, "VAULT") {
			t.Errorf("%s lists %s", base, list)
		}
		if found := g.mustAs(t, base, "GET", "/api/v1/repositories/ops/web"+issues+"?q="+strings.ToLower(other), ""); strings.Contains(found, "CANARY") {
			t.Errorf("%s found %s's issue by searching: %s", base, other, found)
		}
		if one := g.mustAs(t, base, "GET", "/api/v1/repositories/ops/web"+issues+"/1", ""); !strings.Contains(one, "comment "+own) || strings.Contains(one, other) {
			t.Errorf("%s reads issue 1: %s", base, one)
		}
	}
	// The empty control lists nothing, and a repository of B's, asked for by A, is a repository that is nowhere.
	g.mustAs(t, "empty", "POST", "/api/v1/repositories", `{"owner":"ops","name":"web"}`)
	if list := g.mustAs(t, "empty", "GET", "/api/v1/repositories/ops/web"+issues, ""); strings.Contains(list, "CANARY") || !strings.Contains(list, `"total":0`) {
		t.Errorf("the empty Organization lists %s", list)
	}
	const vault, nowhere = "/api/v1/repositories/bravo-only/vault", "/api/v1/repositories/nothing/there"
	g.sameAsMissing(t, "acme", "GET", vault, nowhere, issues, "")
	g.sameAsMissing(t, "acme", "GET", vault, nowhere, issues+"/1", "")
	g.sameAsMissing(t, "acme", "POST", vault, nowhere, issues, archiveBody("ACME-INTO-BRAVO"))
	if list := g.mustAs(t, "bravo", "GET", vault+issues, ""); strings.Contains(list, "ACME-INTO-BRAVO") {
		t.Errorf("A imported into B's repository: %s", list)
	}
	// Importing again into one's own replaces only one's own, and the rows carry the Organization they belong to.
	g.mustAs(t, "acme", "POST", "/api/v1/repositories/ops/web"+issues, archiveBody("ACME2"))
	if list := g.mustAs(t, "bravo", "GET", "/api/v1/repositories/ops/web"+issues, ""); !strings.Contains(list, "CANARY-BRAVO") || strings.Contains(list, "ACME") {
		t.Errorf("A's second import touched B: %s", list)
	}
	var n int
	if err := g.eng.Database().QueryRow(t.Context(), `SELECT count(*) FROM imported_issues WHERE base_id = ?`, string(g.scope["acme"].ID())).Scan(&n); err != nil || n != 2 {
		t.Errorf("A holds %d imported issues (%v), want 2", n, err)
	}
}

// pushFile makes a repository through the API of base and pushes one commit holding the file.
func (g *wallGit) pushFile(t *testing.T, base, owner, name, file, content string) {
	t.Helper()
	g.mustAs(t, base, "POST", "/api/v1/repositories", `{"owner":"`+owner+`","name":"`+name+`"}`)
	src := t.TempDir()
	g.mustGit(t, base, src, "init", "-q")
	if err := os.WriteFile(filepath.Join(src, file), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	g.mustGit(t, base, src, "add", "-A")
	g.mustGit(t, base, src, "commit", "-q", "-m", "add "+file)
	g.mustGit(t, base, src, "push", "-q", g.remote(base, owner+"/"+name), "HEAD:refs/heads/main")
}

func TestLanguagesContributorsAndForkSwitchesAreOneOrganizationsOwn(t *testing.T) {
	g := newWallGit(t)
	g.pushFile(t, "acme", "ops", "web", "main.go", "package main\n\nfunc main() {}\n")
	g.pushFile(t, "bravo", "ops", "web", "app.py", "print('hi')\n")
	g.pushFile(t, "bravo", "bravo-only", "vault", "x.rs", "fn main() {}\n")

	// Each Organization's ops/web answers with its own files, cached under its own Organization.
	for base, c := range map[string]struct{ want, other string }{"acme": {"Go", "Python"}, "bravo": {"Python", "Go"}} {
		for i := 0; i < 2; i++ { // the second answer comes from the cache
			got := g.mustAs(t, base, "GET", "/api/v1/repositories/ops/web/languages", "")
			if !strings.Contains(got, c.want) || strings.Contains(got, c.other) {
				t.Errorf("%s's languages (read %d): %s", base, i+1, got)
			}
		}
	}
	for base := range map[string]bool{"acme": true, "bravo": true} {
		var n int
		if err := g.eng.Database().QueryRow(t.Context(), `SELECT count(*) FROM repo_languages WHERE base_id = ?`, string(g.scope[base].ID())).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s holds %d cached language answers (%v), want 1", base, n, err)
		}
	}
	const vault, nowhere = "/api/v1/repositories/bravo-only/vault", "/api/v1/repositories/nothing/there"
	for _, suffix := range []string{"/languages", "/contributors?period=30d"} {
		g.sameAsMissing(t, "acme", "GET", vault, nowhere, suffix, "")
	}

	// Contributors: each Organization's job is its own, and the row says whose it is.
	for _, base := range []string{"acme", "bravo"} {
		for i := 0; i < 200; i++ {
			if strings.Contains(g.mustAs(t, base, "GET", "/api/v1/repositories/ops/web/contributors?period=all", ""), `"state":"done"`) {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		var n int
		if err := g.eng.Database().QueryRow(t.Context(), `SELECT count(*) FROM repo_contributors WHERE base_id = ? AND state = 'done'`, string(g.scope[base].ID())).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s holds %d finished contributor answers (%v), want 1", base, n, err)
		}
	}
	if code, _ := g.as(t, "empty", "GET", "/api/v1/repositories/ops/web/languages", ""); code != 404 {
		t.Errorf("the empty Organization read languages of a repository it does not have: %d", code)
	}

	// An owner's fork switch is the Organization's own: A turns forks off for owner ops, B's ops is unset.
	g.mustAs(t, "acme", "PUT", "/api/v1/owners/ops/fork-settings", `{"allow_forks":"off"}`)
	g.mustAs(t, "bravo", "PUT", "/api/v1/owners/ops/fork-settings", `{"allow_forks":"on"}`)
	rd := func(base string) string { return g.mustAs(t, base, "GET", "/api/v1/owners/ops/fork-settings", "") }
	if a, b, e := rd("acme"), rd("bravo"), rd("empty"); !strings.Contains(a, "off") || strings.Contains(a, `"on"`) || !strings.Contains(b, "on") || strings.Contains(e, "off") || strings.Contains(e, `"on"`) {
		t.Errorf("fork switches: acme %s, bravo %s, empty %s", a, b, e)
	}
	g.mustAs(t, "acme", "PUT", "/api/v1/owners/ops/fork-settings", `{"allow_forks":"default"}`)
	if b := rd("bravo"); !strings.Contains(b, "on") {
		t.Errorf("A removing its switch removed B's: %s", b)
	}
}

// upstreamOf makes a bare repository, as an outside Git server would hold it, with one commit holding the file.
func upstreamOf(t *testing.T, file, content string) string {
	t.Helper()
	d := t.TempDir()
	mustGit(t, d, "init", "-q")
	commit(t, d, file, content, "add "+file)
	return bareOf(t, d)
}

func TestMirrorsAreOneOrganizationsOwn(t *testing.T) {
	g := newWallGitWith(t, func(o *hosting.Options) {
		o.Guard = &egress.Guard{AllowFiles: true}
		o.Mirror.Tick = 20 * time.Millisecond
	})
	for _, base := range []string{"acme", "bravo"} {
		g.mustAs(t, base, "POST", "/api/v1/repositories", `{"owner":"ops","name":"mir"}`)
	}
	g.mustAs(t, "bravo", "POST", "/api/v1/repositories", `{"owner":"bravo-only","name":"vault"}`)
	upA, upB := upstreamOf(t, "acme.txt", "ACME-UPSTREAM\n"), upstreamOf(t, "bravo.txt", "BRAVO-UPSTREAM\n")

	// Both Organizations mirror a repository of the same path; A and B both use A's address too (an address is not unique
	// across Organizations).
	type view struct {
		ID, State string
		Refs      int
	}
	mk := func(base, up, extra string) view {
		var v view
		out := g.mustAs(t, base, "POST", "/api/v1/repositories/ops/mir/mirrors", `{"url":"file://`+up+`"`+extra+`}`)
		if err := json.Unmarshal([]byte(out), &v); err != nil || v.ID == "" {
			t.Fatalf("a mirror for %s: %s %v", base, out, err)
		}
		return v
	}
	ma, mb := mk("acme", upA, `,"interval_seconds":3600`), mk("bravo", upB, "")
	// A credential is a reference to the server's own variables and files: only the server's own Organization may name one.
	if code, body := g.as(t, "bravo", "POST", "/api/v1/repositories/bravo-only/vault/mirrors", `{"direction":"push","url":"file://`+upB+`","credential":{"env":"PATH"}}`); code != 400 || !strings.Contains(body, "server itself") {
		t.Errorf("another Organization's mirror named a credential of the server: %d %s", code, body)
	}
	if code, body := g.as(t, "acme", "POST", "/api/v1/repositories/ops/mir/mirrors", `{"direction":"push","url":"file://`+upA+`","credential":{"file":"/etc/hostname"}}`); code != 400 || !strings.Contains(body, "server itself") {
		t.Errorf("an Organization named a file of the server: %d %s", code, body)
	}

	// Lists are one's own.
	for base, c := range map[string]struct{ want, other string }{"acme": {ma.ID, mb.ID}, "bravo": {mb.ID, ma.ID}} {
		for _, path := range []string{"/api/v1/repositories/ops/mir/mirrors", "/api/v1/mirrors"} {
			got := g.mustAs(t, base, "GET", path, "")
			if !strings.Contains(got, c.want) || strings.Contains(got, c.other) {
				t.Errorf("%s lists %s: %s", base, path, got)
			}
		}
	}
	if got := g.mustAs(t, "empty", "GET", "/api/v1/mirrors", ""); strings.Contains(got, "mir_") {
		t.Errorf("the empty Organization lists mirrors: %s", got)
	}

	// A's credentials against B's mirror (through the same repository path, which A has too) and against one that is
	// nowhere: the same answer, for read, update, sync and delete.
	for _, c := range []struct{ method, tail, body string }{
		{"PATCH", "", `{"enabled":false}`}, {"DELETE", "", ""}, {"POST", "/sync", ""},
	} {
		code, body := g.as(t, "acme", c.method, "/api/v1/repositories/ops/mir/mirrors/"+mb.ID+c.tail, c.body)
		ctl, ctlBody := g.as(t, "acme", c.method, "/api/v1/repositories/ops/mir/mirrors/mir_nowhere"+c.tail, c.body)
		if code != 404 || code != ctl || strings.ReplaceAll(body, mb.ID, "ID") != strings.ReplaceAll(ctlBody, "mir_nowhere", "ID") {
			t.Errorf("%s %s from another Organization: %d %s, but a mirror that does not exist is %d %s", c.method, c.tail, code, body, ctl, ctlBody)
		}
	}
	// B's repository, asked for by A, is a repository that is nowhere, for create and list as well.
	const vault, nowhere = "/api/v1/repositories/bravo-only/vault", "/api/v1/repositories/nothing/there"
	g.sameAsMissing(t, "acme", "GET", vault, nowhere, "/mirrors", "")
	g.sameAsMissing(t, "acme", "POST", vault, nowhere, "/mirrors", `{"url":"file://`+upA+`"}`)
	g.sameAsMissing(t, "acme", "POST", vault, nowhere, "/stop-mirroring", `{}`)
	// B's mirror is untouched.
	var n int
	if err := g.eng.Database().QueryRow(t.Context(), `SELECT count(*) FROM repo_mirrors WHERE base_id = ? AND id = ? AND enabled = 1`, string(g.scope["bravo"].ID()), mb.ID).Scan(&n); err != nil || n != 1 {
		t.Errorf("B's mirror after A's attempts: %d %v", n, err)
	}

	// The sync loop walks the Organizations: each mirror is run under its own, so each repository holds its own upstream.
	ctx, cancel := context.WithCancel(t.Context())
	done := g.h.Mirrors.Start(ctx)
	defer func() { cancel(); <-done }()
	ok := func() bool {
		for _, c := range []struct{ base, id string }{{"acme", ma.ID}, {"bravo", mb.ID}} {
			if !strings.Contains(g.mustAs(t, c.base, "GET", "/api/v1/repositories/ops/mir/mirrors", ""), `"state":"ok"`) {
				return false
			}
		}
		return true
	}
	for i := 0; i < 300 && !ok(); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if !ok() {
		t.Fatalf("the mirrors were not synced: %s | %s", g.mustAs(t, "acme", "GET", "/api/v1/repositories/ops/mir/mirrors", ""), g.mustAs(t, "bravo", "GET", "/api/v1/repositories/ops/mir/mirrors", ""))
	}
	for base, want := range map[string]string{"acme": "acme.txt", "bravo": "bravo.txt"} {
		dir := t.TempDir()
		g.mustGit(t, base, dir, "clone", "-q", g.remote(base, "ops/mir"), "c")
		if _, err := os.Stat(filepath.Join(dir, "c", want)); err != nil {
			t.Errorf("the clone of %s's mirror lacks %s: %v", base, want, err)
		}
		other := map[string]string{"acme": "bravo.txt", "bravo": "acme.txt"}[base]
		if _, err := os.Stat(filepath.Join(dir, "c", other)); err == nil {
			t.Errorf("the clone of %s's mirror holds %s", base, other)
		}
	}
	// A pull mirror is ended by its own Organization only.
	if code, _ := g.as(t, "acme", "POST", "/api/v1/repositories/ops/mir/stop-mirroring", `{"sync_first":false}`); code != 200 {
		t.Errorf("A ending its own mirror: %d", code)
	}
	if got := g.mustAs(t, "bravo", "GET", "/api/v1/repositories/ops/mir/mirrors", ""); !strings.Contains(got, mb.ID) {
		t.Errorf("A ending its mirror ended B's: %s", got)
	}
}

// The storage maintenance, which walks the Organizations the way the server's own does, consolidates the packs of each
// Organization's repository under its own scope: the same repository path in both, and each ledger moves by itself.
func TestStorageMaintenanceActsForEachOrganizationOnItsOwnRepositories(t *testing.T) {
	g := newWallGit(t)
	g.create(t, "acme", "ops", "web", "ACME-ONE")
	g.create(t, "bravo", "ops", "web", "BRAVO-ONE")
	// Enough pushes for the maintenance to consolidate (more live packs than storage.ConsolidateAbove).
	for base, canary := range map[string]string{"acme": "ACME", "bravo": "BRAVO"} {
		dir := t.TempDir()
		g.mustGit(t, base, dir, "clone", "-q", g.remote(base, "ops/web"), "c")
		for i := 2; i <= storage.ConsolidateAbove+1; i++ {
			name := fmt.Sprintf("%s-%d.txt", canary, i)
			if err := os.WriteFile(filepath.Join(dir, "c", name), []byte(name+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			g.mustGit(t, base, filepath.Join(dir, "c"), "add", "-A")
			g.mustGit(t, base, filepath.Join(dir, "c"), "commit", "-q", "-m", name)
			g.mustGit(t, base, filepath.Join(dir, "c"), "push", "-q", "origin", "HEAD:refs/heads/main")
		}
	}
	count := func(base, state string) int {
		var n int
		if err := g.eng.Database().QueryRow(t.Context(), `SELECT count(*) FROM repo_packs WHERE base_id = ? AND state = ?`, string(g.scope[base].ID()), state).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	gen := func(base string) int {
		var n int
		if err := g.eng.Database().QueryRow(t.Context(), `SELECT gen FROM repo_generation WHERE base_id = ?`, string(g.scope[base].ID())).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := map[string]int{"acme": gen("acme"), "bravo": gen("bravo")}
	if count("acme", "live") < 2 || count("bravo", "live") < 2 {
		t.Fatalf("two pushes made %d and %d live packs", count("acme", "live"), count("bravo", "live"))
	}
	g.h.Maintain(t.Context(), true)
	for _, base := range []string{"acme", "bravo"} {
		if l := count(base, "live"); l != 1 {
			t.Errorf("%s has %d live packs after maintenance, want 1", base, l)
		}
		if gen(base) != before[base]+1 {
			t.Errorf("%s's generation went from %d to %d, want one step", base, before[base], gen(base))
		}
		var wrong int
		if err := g.eng.Database().QueryRow(t.Context(), `SELECT count(*) FROM repo_packs WHERE base_id = ? AND blob_key NOT LIKE ?`, string(g.scope[base].ID()), "bases/"+string(g.scope[base].ID())+"/%").Scan(&wrong); err != nil || wrong != 0 {
			t.Errorf("%s has %d packs outside its own prefix (%v)", base, wrong, err)
		}
		dir := t.TempDir()
		g.mustGit(t, base, dir, "clone", "-q", g.remote(base, "ops/web"), "c")
		own, other := strings.ToUpper(base), map[string]string{"acme": "BRAVO", "bravo": "ACME"}[base]
		for _, f := range []string{own + "-2.txt", fmt.Sprintf("%s-%d.txt", own, storage.ConsolidateAbove+1)} {
			if _, err := os.Stat(filepath.Join(dir, "c", f)); err != nil {
				t.Errorf("%s's repository lost %s after maintenance: %v", base, f, err)
			}
		}
		if _, err := os.Stat(filepath.Join(dir, "c", other+"-2.txt")); err == nil {
			t.Errorf("%s's repository holds %s's file", base, other)
		}
	}
	// A repository of the empty Organization is not touched: it has none, and maintenance made none.
	var n int
	if err := g.eng.Database().QueryRow(t.Context(), `SELECT count(*) FROM repo_generation WHERE base_id = ?`, string(g.scope["empty"].ID())).Scan(&n); err != nil || n != 0 {
		t.Errorf("the empty Organization has %d ledger rows (%v)", n, err)
	}
}

// An import connection names a credential as a reference to the server's own variables and files; another Organization
// than the server's own may not name one, when it is made or when it is used.
func TestAnImportConnectionOfAnotherOrganizationNamesNoServerSecret(t *testing.T) {
	g := newWallGit(t)
	ctx := g.scoped("acme")
	for _, ref := range []forge.SecretRef{{Env: "PATH"}, {File: "/etc/hostname"}, forge.Sealed("someone-elses-token")} {
		if _, err := g.h.Mirrors.AddConnection(ctx, "src", forge.KindPlain, "https://git.example.com", ref, "ada"); !errors.Is(err, forge.ErrInvalid) || !strings.Contains(err.Error(), "server itself") {
			t.Errorf("a connection naming %v: %v", ref, err)
		}
	}
	// One that is already stored (made before this check, or by another path) is refused when it is used.
	if err := g.eng.ForgeRows().CreateConnection(g.scope["acme"], store.ConnectionRow{ID: "con_src", Name: "old", Kind: "plain", BaseURL: "https://git.example.com", CredEnv: "PATH", Enabled: true, CreatedAt: 1, UpdatedAt: 1, AuthKind: "token"}); err != nil {
		t.Fatal(err)
	}
	if _, err := g.h.Mirrors.Import(ctx, mirror.ImportRequest{SourceRequest: mirror.SourceRequest{Connection: "old"}}, "ada"); !errors.Is(err, forge.ErrInvalid) || !strings.Contains(err.Error(), "server itself") {
		t.Errorf("an import through a stored connection that names a server variable: %v", err)
	}
	// No credential is no trouble: a connection without one is made.
	if _, err := g.h.Mirrors.AddConnection(ctx, "open", forge.KindPlain, "", forge.SecretRef{}, "ada"); err != nil {
		t.Errorf("a connection with no credential: %v", err)
	}
}

// A repository shows the clone addresses of the Organization that is asking, on its own host, whatever address was stored
// when it was made: the same path in two Organizations never gives the other's address.
func TestCloneAddressesAreOnTheOrganizationsOwnHost(t *testing.T) {
	g := newWallGit(t)
	for _, base := range []string{"acme", "bravo"} {
		g.mustAs(t, base, "POST", "/api/v1/repositories", `{"owner":"ops","name":"web"}`)
	}
	port := g.srv.URL[strings.LastIndex(g.srv.URL, ":"):]
	for _, base := range []string{"acme", "bravo"} {
		var r struct {
			Clone struct{ HTTPS string } `json:"clone"`
		}
		if err := json.Unmarshal([]byte(g.mustAs(t, base, "GET", "/api/v1/repositories/ops/web", "")), &r); err != nil {
			t.Fatal(err)
		}
		if want := "http://" + base + "." + wallDomain + port + "/git/ops/web.git"; r.Clone.HTTPS != want {
			t.Errorf("%s shows the clone address %q, want %q", base, r.Clone.HTTPS, want)
		}
		if list := g.mustAs(t, base, "GET", "/api/v1/repositories", ""); !strings.Contains(list, base+"."+wallDomain) || strings.Contains(list, map[string]string{"acme": "bravo", "bravo": "acme"}[base]+"."+wallDomain) {
			t.Errorf("%s lists %s", base, list)
		}
	}
}
