package engine

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// Migration 89 on a database that has people: each session, token and SSH key made before the source was recorded is
// sorted by what the database shows, and what cannot be told is revoked and audited, not guessed. On SQLite and, with
// LAUNCHWAY_TEST_POSTGRES set, on PostgreSQL.
func TestUpgradeToCredentialSourceSortsEveryRow(t *testing.T) {
	if len(migrations) != schemaCredentialSource {
		t.Fatalf("%d migrations; this test names schema %d as the last", len(migrations), schemaCredentialSource)
	}
	clk, addr := newClock(), testdb.New(t)
	old := mustOpenAs(t, addr, clk, schemaCredentialSource-1, &syncBuffer{})
	sc := old.LiveScope()
	for _, n := range []string{"ann", "bob", "cy"} {
		if err := old.Identity().CreateLocalAccount(sc, &store.LocalAccount{Username: n, Role: "admin", PasswordHash: "x", CreatedAt: 1}, nil); err != nil {
			t.Fatal(err)
		}
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := old.db.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	// ann: signed in as the built-in account; bob: the latest sign-in under the name is the provider's (a clash); cy:
	// a built-in account with no sign-in row; pat: a provider person; service:ci: a service account's token.
	exec(`INSERT INTO users(base_id, username, group_list, last_login) VALUES('bs_default','ann','["launchway:local:admin"]',1)`)
	exec(`INSERT INTO users(base_id, username, group_list, last_login) VALUES('bs_default','bob','["staff"]',1)`)
	exec(`INSERT INTO users(base_id, username, group_list, last_login) VALUES('bs_default','pat','["staff"]',1)`)
	for i, n := range []string{"ann", "bob", "cy", "pat"} {
		exec(`INSERT INTO sessions(base_id, id_hash, username, created_at, last_seen, expires_at) VALUES('bs_default',?,?,1,1,99999999999999)`, "sh"+n, n)
		exec(`INSERT INTO api_tokens(base_id, id, hash, username, name, created_at, expires_at) VALUES('bs_default',?,?,?,?,1,99999999999999)`, "tk"+n, "th"+n, n, "ci"+n)
		exec(`INSERT INTO ssh_keys(base_id, id, kind, owner, name, key_type, public, fingerprint, created_at) VALUES('bs_default',?,'user',?,?,'ssh-ed25519','k','SHA256:`+n+`',1)`, "ky"+n, n, "key"+n)
		_ = i
	}
	exec(`INSERT INTO api_tokens(base_id, id, hash, username, name, created_at, expires_at) VALUES('bs_default','tksvc','thsvc','service:ci','pipeline',1,99999999999999)`)
	exec(`INSERT INTO ssh_keys(base_id, id, kind, owner, repo_id, name, key_type, public, fingerprint, created_at) VALUES('bs_default','kydep','deploy','','r1','dk','ssh-ed25519','k','SHA256:dep',1)`)
	// The audit trail knows that ann made the service token.
	if err := old.Audit(AuditEntry{At: 5, User: "ann", Action: "token.create", Target: "pipeline", Detail: "expires in 90 days, for service:ci", Outcome: "ok"}); err != nil {
		t.Fatal(err)
	}
	old.Close()

	var log syncBuffer
	cur := mustOpenAs(t, addr, clk, 0, &log)
	source := func(table, key, id string) string {
		t.Helper()
		var s string
		if err := cur.db.QueryRow(`SELECT source FROM `+table+` WHERE `+key+` = ?`, id).Scan(&s); err != nil {
			return "(gone)"
		}
		return s
	}
	for _, c := range []struct{ table, key, id, want string }{
		{"sessions", "id_hash", "shann", "local"}, {"api_tokens", "id", "tkann", "local"}, {"ssh_keys", "id", "kyann", "local"},
		{"sessions", "id_hash", "shcy", "local"}, {"api_tokens", "id", "tkcy", "local"}, {"ssh_keys", "id", "kycy", "local"},
		{"sessions", "id_hash", "shpat", "provider"}, {"api_tokens", "id", "tkpat", "provider"}, {"ssh_keys", "id", "kypat", "provider"},
		{"api_tokens", "id", "tksvc", "provider"},
		{"sessions", "id_hash", "shbob", "(gone)"}, {"api_tokens", "id", "tkbob", "(gone)"}, {"ssh_keys", "id", "kybob", "(gone)"},
		{"ssh_keys", "id", "kydep", ""},
	} {
		if got := source(c.table, c.key, c.id); got != c.want {
			t.Errorf("%s %s: source %q, want %q", c.table, c.id, got, c.want)
		}
	}
	// The ambiguous name is audited, with ids, names and fingerprints and no secret, and warned about at start.
	es, err := cur.AuditLog(AuditFilter{Action: "user.credentials_revoked"})
	if err != nil || len(es) != 1 {
		t.Fatalf("audit entries: %d %v", len(es), err)
	}
	for _, want := range []string{"bob", "tkbob", "cibob", "SHA256:bob", "1 sessions"} {
		if !strings.Contains(es[0].Detail, want) {
			t.Errorf("the audit entry %q lacks %q", es[0].Detail, want)
		}
	}
	if strings.Contains(es[0].Detail, "thbob") {
		t.Error("the audit entry holds a token's hash")
	}
	if !strings.Contains(log.String(), "credentials of an ambiguous name were revoked") || !strings.Contains(log.String(), "both a built-in account and a person of the identity provider") {
		t.Errorf("the start-up log does not warn:\n%s", log.String())
	}
	// Who made the service token comes from the audit trail.
	var by string
	if err := cur.db.QueryRow(`SELECT minted_by FROM api_tokens WHERE id = 'tksvc'`).Scan(&by); err != nil || by != "ann" {
		t.Errorf("minted_by of the service token: %q %v", by, err)
	}
	// Starting again changes nothing and revokes nothing more.
	cur.Close()
	again := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	if es, _ := again.AuditLog(AuditFilter{Action: "user.credentials_revoked"}); len(es) != 1 {
		t.Errorf("a second start wrote %d revocation entries", len(es))
	}
	if n := scalar(t, again, `SELECT count(*) FROM api_tokens`); n != 4 {
		t.Errorf("%d tokens after a second start, want 4", n)
	}
	// What the lookups make of them now.
	if _, _, err := again.LookupToken("thann"); err != nil {
		t.Errorf("the built-in account's token: %v", err)
	}
	if _, g, err := again.LookupTokenIn(again.LiveScope(), "thpat"); err != nil || len(g) != 1 || g[0] != "staff" {
		t.Errorf("the provider person's token: %v %v", g, err)
	}
}
