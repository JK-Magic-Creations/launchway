package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The wall, stage S3 (schema 89): the issues imported from outside, the mirrors, the Git storage ledger, the languages
// and contributors of the Overview and an owner's fork switch belong to an Organization. Two Organizations hold
// repositories of the same path; A's credentials against B's data answer exactly like a missing one.

// sameAsMissing asks for what is another Organization's and for what is nowhere, and wants the same answer (with the
// names that differ made equal).
func (g *wallGit) sameAsMissing(t *testing.T, base, method, other, nowhere, suffix, body string) {
	t.Helper()
	code, got := g.as(t, base, method, other+suffix, body)
	ctl, ctlBody := g.as(t, base, method, nowhere+suffix, body)
	if code != 404 || code != ctl || strings.ReplaceAll(got, strings.TrimPrefix(other, "/api/v1/repositories/"), "R") != strings.ReplaceAll(ctlBody, strings.TrimPrefix(nowhere, "/api/v1/repositories/"), "R") {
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
