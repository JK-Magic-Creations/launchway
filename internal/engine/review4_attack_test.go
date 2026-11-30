// Review 4 attack tests (overlay into internal/engine/review4_attack_test.go, package engine). A failing assertion means
// the attack works at HEAD ff8b9a77.
package engine

import (
	"encoding/json"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/testdb"
)

func r4groups(t *testing.T, g ...string) string {
	t.Helper()
	b, err := json.Marshal(g) // the form sshkeys.Add and Identity.SignIn write
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// R4-1: on main the provider's access token (MCP bearer) kept the claim groups as they came, and the key registration
// route stored id.Groups. A claim group x"launchway:local:admin is not the built-in group (it granted nothing on main), but
// json.Marshal writes it as "x\"launchway:local:admin", which contains the quoted text BuiltInGroupSQL looks for. No users
// row (the bearer path wrote none on main), no auth.sign_in audit entry: the key sorts local and acts as the built-in admin.
func TestReview4QuotedGroupKeySortsLocal(t *testing.T) {
	clk, addr := newClock(), testdb.Empty(t)
	p := planted{t, mustOpenAs(t, addr, clk, schemaCredentialSource-1, &syncBuffer{})}
	p.account("ann", "admin", 100, "")
	g := r4groups(t, "staff", `x"launchway:local:admin`)
	t.Logf("stored groups: %s", g)
	p.exec(`INSERT INTO ssh_keys(base_id, id, kind, owner, name, key_type, public, fingerprint, groups, created_at) VALUES('bs_default','ky-evil','user','ann','key','ssh-ed25519','k','SHA256:evil',?,200)`, g)
	cur := p.upgrade(addr, clk)
	if got := srcOf(t, cur, "ssh_keys", "ky-evil"); got != "provider" {
		t.Errorf("ATTACK: a key registered with the provider group %s sorted %q", g, got)
	}
}

// R4-2 (g1): the audit trail was pruned (history policy audit_days, minimum 30, automatic). The provider person "ann"
// minted a token under the built-in name; the built-in ann signed in after (users row = built-in group). Only the pruned
// audit entry showed the provider sign-in: the token sorts local.
func TestReview4PrunedAuditTokenSortsLocal(t *testing.T) {
	clk, addr := newClock(), testdb.Empty(t)
	p := planted{t, mustOpenAs(t, addr, clk, schemaCredentialSource-1, &syncBuffer{})}
	p.account("ann", "admin", 100, `["launchway:local:admin"]`)
	p.exec(`INSERT INTO api_tokens(base_id, id, hash, username, name, created_at, expires_at) VALUES('bs_default','tk-evil','th-evil','ann','evil',200,99999999999999)`)
	// The trail was pruned: its anchor is recorded and the oldest entry left is newer than the account.
	p.exec(`INSERT INTO meta(key, value) VALUES('audit_anchor', '7:abc')`)
	p.exec(`INSERT INTO audit(at, username, source, action, project, target, outcome, detail) VALUES(1000,'x','','run.start','','','ok','')`)
	cur := p.upgrade(addr, clk)
	if got := srcOf(t, cur, "api_tokens", "tk-evil"); got != "provider" {
		t.Errorf("ATTACK (g1, needs pruned audit): provider-made token sorted %q", got)
	}
}

// R4-2b: a pruned trail that still reaches back to the account proves what it shows, so the built-in account's own token
// stays local.
func TestReview4PrunedAuditThatReachesTheAccountIsEvidence(t *testing.T) {
	clk, addr := newClock(), testdb.Empty(t)
	p := planted{t, mustOpenAs(t, addr, clk, schemaCredentialSource-1, &syncBuffer{})}
	p.account("ann", "admin", 100, `["launchway:local:admin"]`)
	p.exec(`INSERT INTO api_tokens(base_id, id, hash, username, name, created_at, expires_at) VALUES('bs_default','tk-own','th-own','ann','own',200,99999999999999)`)
	p.exec(`INSERT INTO meta(key, value) VALUES('audit_anchor', '7:abc')`)
	p.exec(`INSERT INTO audit(at, username, source, action, project, target, outcome, detail) VALUES(50,'x','','run.start','','','ok','')`)
	cur := p.upgrade(addr, clk)
	if got := srcOf(t, cur, "api_tokens", "tk-own"); got != "local" {
		t.Errorf("the account's own token sorted %q although the trail reaches back to the account", got)
	}
}

// R4-3: as R4-2 but the provider person signed in LAST, with the group x"launchway:local:admin (kept on main: the strip
// looked only at the start of a group). The users row then passes the exact-element test too.
func TestReview4QuotedGroupUsersRowSortsLocal(t *testing.T) {
	clk, addr := newClock(), testdb.Empty(t)
	p := planted{t, mustOpenAs(t, addr, clk, schemaCredentialSource-1, &syncBuffer{})}
	p.account("ann", "admin", 100, r4groups(t, `x"launchway:local:admin`))
	p.exec(`INSERT INTO api_tokens(base_id, id, hash, username, name, created_at, expires_at) VALUES('bs_default','tk-evil','th-evil','ann','evil',200,99999999999999)`)
	cur := p.upgrade(addr, clk)
	if got := srcOf(t, cur, "api_tokens", "tk-evil"); got != "provider" {
		t.Errorf("ATTACK: users row %s counted as built-in; token sorted %q", r4groups(t, `x"launchway:local:admin`), got)
	}
	if c, _ := cur.wall.identity.NameClashes(cur.LiveScope()); len(c) == 0 {
		t.Errorf("ATTACK: the clash is not reported either")
	}
}

// R4-4 (g2): a bearer key registered with an exact claim group launchway:local:admin among others.
func TestReview4ExactClaimKeySortsLocal(t *testing.T) {
	clk, addr := newClock(), testdb.Empty(t)
	p := planted{t, mustOpenAs(t, addr, clk, schemaCredentialSource-1, &syncBuffer{})}
	p.account("ann", "operator", 100, "")
	p.exec(`INSERT INTO ssh_keys(base_id, id, kind, owner, name, key_type, public, fingerprint, groups, created_at) VALUES('bs_default','ky-evil','user','ann','key','ssh-ed25519','k','SHA256:evil',?,200)`,
		r4groups(t, "staff", "launchway:local:admin"))
	cur := p.upgrade(addr, clk)
	if got := srcOf(t, cur, "ssh_keys", "ky-evil"); got != "provider" {
		t.Errorf("ATTACK (g2): a key with provider groups plus the exact built-in group sorted %q (a built-in session's key is exactly one group)", got)
	}
}
