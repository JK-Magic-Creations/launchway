// Review 3 attack tests. Put in internal/engine/review3_attack_test.go (package engine). Each failing assertion = attack/defect works at HEAD 180a1b93.
// A1-A3, A5, A6 fail on SQLite and PostgreSQL; A4 is PostgreSQL-only (LAUNCHWAY_TEST_POSTGRES).
package engine

import (
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// Review 3 attacks on the upgrade's sorting of existing credentials.

func hasLocalAdmin(g []string) bool {
	for _, x := range g {
		if x == "launchway:local:admin" {
			return true
		}
	}
	return false
}

// A1: a provider person "ann" used only the OAuth/MCP bearer (no users row is written by that path) and registered an
// SSH key / held a token under the name of the built-in administrator "ann", whose own latest sign-in is the built-in one.
// After the upgrade the planted key and token are sorted "local" and carry the built-in admin role.
func TestReview3PlantedMCPCredentialSortedLocal(t *testing.T) {
	clk, addr := newClock(), testdb.Empty(t)
	old := mustOpenAs(t, addr, clk, schemaCredentialSource-1, &syncBuffer{})
	sc := old.LiveScope()
	if err := old.Identity().CreateLocalAccount(sc, &store.LocalAccount{Username: "ann", Role: "admin", PasswordHash: "x", CreatedAt: 1000}, nil); err != nil {
		t.Fatal(err)
	}
	ex := func(q string, a ...any) {
		t.Helper()
		if _, err := old.db.Exec(q, a...); err != nil {
			t.Fatal(err)
		}
	}
	ex(`INSERT INTO users(base_id, username, group_list, last_login) VALUES('bs_default','ann','["launchway:local:admin"]',2000)`)
	// The attacker's token and key: made BEFORE the built-in account existed (created_at 1 < 1000).
	ex(`INSERT INTO api_tokens(base_id, id, hash, username, name, created_at, expires_at) VALUES('bs_default','tkevil','thevil','ann','evil',1,99999999999999)`)
	ex(`INSERT INTO ssh_keys(base_id, id, kind, owner, name, key_type, public, fingerprint, created_at) VALUES('bs_default','kyevil','user','ann','evil','ssh-ed25519','k','SHA256:evil',1)`)
	old.Close()

	cur := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	_, g, err := cur.LookupTokenIn(cur.LiveScope(), "thevil")
	if err == nil && hasLocalAdmin(g) {
		t.Errorf("ATTACK WORKS: a token planted under ann's name before ann's account existed is sorted local and has %v", g)
	}
	g2, err := cur.LiveGroupsIn(cur.LiveScope(), "ann", nil, sourceOf(t, cur, "ssh_keys", "kyevil"))
	if err == nil && hasLocalAdmin(g2) {
		t.Errorf("ATTACK WORKS: an SSH key planted under ann's name is sorted local and has %v", g2)
	}
}

// A2: a provider group whose name CONTAINS (not starts with) "launchway:local:" survives StripReservedGroups, and the
// sort's LIKE '%launchway:local:%' then reads the provider's latest sign-in as the built-in account's: the clash is not
// seen, and the provider person's token is sorted local.
func TestReview3InfixGroupHidesClash(t *testing.T) {
	clk, addr := newClock(), testdb.Empty(t)
	old := mustOpenAs(t, addr, clk, schemaCredentialSource-1, &syncBuffer{})
	sc := old.LiveScope()
	if err := old.Identity().CreateLocalAccount(sc, &store.LocalAccount{Username: "bob", Role: "admin", PasswordHash: "x", CreatedAt: 1}, nil); err != nil {
		t.Fatal(err)
	}
	ex := func(q string, a ...any) {
		t.Helper()
		if _, err := old.db.Exec(q, a...); err != nil {
			t.Fatal(err)
		}
	}
	ex(`INSERT INTO users(base_id, username, group_list, last_login) VALUES('bs_default','bob','["x-launchway:local:admin"]',2000)`)
	ex(`INSERT INTO api_tokens(base_id, id, hash, username, name, created_at, expires_at) VALUES('bs_default','tkbob','thbob','bob','p',5,99999999999999)`)
	old.Close()
	var log syncBuffer
	cur := mustOpenAs(t, addr, clk, 0, &log)
	if s := sourceOf(t, cur, "api_tokens", "tkbob"); s == "local" {
		_, g, err := cur.LookupTokenIn(cur.LiveScope(), "thbob")
		t.Errorf("ATTACK WORKS: the provider's sign-in with an infix group hid the clash; token sorted local, groups %v err %v", g, err)
	}
}

// A3: rolling upgrade or rollback. An older server (schema 88 build, still running against the additive schema) makes a
// credential with no source under a built-in account's name after a newer server has started; the next start of the
// newer server sorts it local. (The migration's "Downgrade" note says such a row is revoked, not guessed at.)
func TestReview3OldServerRowSortedLocal(t *testing.T) {
	clk, addr := newClock(), testdb.New(t)
	cur := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	sc := cur.LiveScope()
	if err := cur.Identity().CreateLocalAccount(sc, &store.LocalAccount{Username: "cy", Role: "admin", PasswordHash: "x", CreatedAt: 1}, nil); err != nil {
		t.Fatal(err)
	}
	cur.Close()
	old := mustOpenAs(t, addr, clk, schemaCredentialSource-1, &syncBuffer{})
	// What the old build writes: no source column named (schema-limited statements), e.g. a key added through MCP.
	if _, err := old.db.Exec(`INSERT INTO ssh_keys(base_id, id, kind, owner, name, key_type, public, fingerprint, created_at) VALUES('bs_default','kyold','user','cy','old','ssh-ed25519','k','SHA256:old',5)`); err != nil {
		t.Fatal(err)
	}
	old.Close()
	again := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	if s := sourceOf(t, again, "ssh_keys", "kyold"); s == "local" {
		t.Errorf("ATTACK WORKS: a key made by an older server under the built-in administrator's name (no users row) was sorted %q", s)
	}
}

func sourceOf(t *testing.T, e *Engine, table, id string) string {
	t.Helper()
	var s string
	if err := e.db.QueryRow(`SELECT source FROM `+table+` WHERE id = ?`, id).Scan(&s); err != nil {
		return "(gone)"
	}
	return s
}

// A5: the last-administrator rule counts only administrators who are not locked out. Anyone can lock an account out by
// failing its password; with every administrator locked, "before" is 0 and the rule lets the last administrators be
// deleted and demoted, leaving none once the locks expire.
func TestReview3LockoutSwitchesOffTheLastAdminRule(t *testing.T) {
	clk, addr := newClock(), testdb.New(t)
	e := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	sc := e.LiveScope()
	for _, n := range []string{"ann", "bob"} {
		if err := e.Identity().CreateLocalAccount(sc, &store.LocalAccount{Username: n, Role: "admin", PasswordHash: "x", CreatedAt: 1}, nil); err != nil {
			t.Fatal(err)
		}
	}
	far := clk.Now().Add(1e12).UnixMilli()
	if _, err := e.db.Exec(`UPDATE local_accounts SET locked_until = ?`, far); err != nil {
		t.Fatal(err)
	}
	errDel := e.DeleteLocalAccount("bob", store.KeepAnAdmin())
	errRole := e.SetLocalRole("ann", "viewer", store.KeepAnAdmin())
	if errDel == nil && errRole == nil {
		t.Errorf("DEFECT: with both administrators locked out, one was deleted and the other demoted under KeepAnAdmin; administrators left: %d",
			scalar(t, e, `SELECT count(*) FROM local_accounts WHERE role = 'admin'`))
	}
}

// A6: who minted a service token is backfilled from free text that any person writes: a token's project patterns may
// hold ", for service:ci", and the newest entry wins.
func TestReview3MintedByBackfillTrustsFreeText(t *testing.T) {
	clk, addr := newClock(), testdb.New(t)
	e := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	if _, err := e.db.Exec(`INSERT INTO api_tokens(base_id, id, hash, username, name, created_at, expires_at, source) VALUES('bs_default','tksvc','thsvc','service:ci','pipeline',1,99999999999999,'provider')`); err != nil {
		t.Fatal(err)
	}
	// The real minter (older entry) and mallory's own token of the same name whose project patterns are ["x,", "for", "service:ci"].
	_ = e.Audit(AuditEntry{At: 5, User: "ann", Action: "token.create", Target: "pipeline", Detail: "expires in 90 days, for service:ci", Outcome: "ok"})
	_ = e.Audit(AuditEntry{At: 6, User: "mallory", Action: "token.create", Target: "pipeline", Detail: "expires in 90 days, projects x, for service:ci", Outcome: "ok"})
	e.Close()
	again := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	var by string
	_ = again.db.QueryRow(`SELECT minted_by FROM api_tokens WHERE id = 'tksvc'`).Scan(&by)
	if by == "mallory" {
		t.Errorf("DEFECT: the service token's minter was backfilled as %q from a person's own token's project patterns (the real minter was ann)", by)
	}
}
