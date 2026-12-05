package engine

import (
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// Migration 90 on a database that has people: every session, token and SSH key that exists is sorted in the migration, once,
// by what the database shows and with no guess. A row is "local" only on positive evidence, and everything else is
// "provider", which is refused under a built-in account's name and costs nothing that cannot be undone. Nothing is deleted.
// On SQLite and, with LAUNCHWAY_TEST_POSTGRES set, on PostgreSQL.

type planted struct {
	t   *testing.T
	old *Engine
}

func (p planted) exec(q string, args ...any) {
	p.t.Helper()
	if _, err := p.old.db.Exec(q, args...); err != nil {
		p.t.Fatalf("%s: %v", q, err)
	}
}

// account makes a built-in account at schema 89 made at time `at`; users says what its users row holds ("" for none).
func (p planted) account(name, role string, at int64, users string) {
	p.t.Helper()
	if err := p.old.Identity().CreateLocalAccount(p.old.LiveScope(), &store.LocalAccount{Username: name, Role: role, PasswordHash: "x", CreatedAt: at}, nil); err != nil {
		p.t.Fatal(err)
	}
	if users != "" {
		p.exec(`INSERT INTO users(base_id, username, group_list, last_login) VALUES('bs_default',?,?,1)`, name, users)
	}
}

// creds plants a session, a token and a key under a name, all made at `at`; keyGroups is what the key was registered with.
func (p planted) creds(name string, at int64, keyGroups string) {
	p.t.Helper()
	p.exec(`INSERT INTO sessions(base_id, id_hash, username, created_at, last_seen, expires_at) VALUES('bs_default',?,?,?,1,99999999999999)`, "sh-"+name, name, at)
	p.exec(`INSERT INTO api_tokens(base_id, id, hash, username, name, created_at, expires_at) VALUES('bs_default',?,?,?,'ci',?,99999999999999)`, "tk-"+name, "th-"+name, name, at)
	p.exec(`INSERT INTO ssh_keys(base_id, id, kind, owner, name, key_type, public, fingerprint, groups, created_at) VALUES('bs_default',?,'user',?,'key','ssh-ed25519','k',?,?,?)`, "ky-"+name, name, "SHA256:"+name, keyGroups, at)
}

func (p planted) upgrade(addr string, clk *clock) *Engine {
	p.t.Helper()
	p.old.Close()
	return mustOpenAs(p.t, addr, clk, 0, &syncBuffer{})
}

func srcOf(t *testing.T, e *Engine, table, id string) string {
	t.Helper()
	var s string
	if err := e.db.QueryRow(`SELECT source FROM `+table+` WHERE id`+map[bool]string{true: "_hash", false: ""}[table == "sessions"]+` = ?`, id).Scan(&s); err != nil {
		return "(gone)"
	}
	return s
}

func (e *Engine) groupsFor(name, source string) ([]string, error) {
	return e.LiveGroupsIn(e.LiveScope(), name, nil, source)
}

func TestUpgradeCredentialSourceWalkOneBuiltInAccountsOnly(t *testing.T) { // the owner's production
	if len(migrations) < schemaCredentialSource {
		t.Fatalf("%d migrations; this test names schema %d as the first it needs", len(migrations), schemaCredentialSource)
	}
	clk, addr := newClock(), testdb.Empty(t)
	p := planted{t, mustOpenAs(t, addr, clk, schemaCredentialSource-1, &syncBuffer{})}
	p.account("ann", "admin", 100, `["launchway:local:admin"]`)
	p.account("bob", "viewer", 100, `["launchway:local:viewer"]`)
	p.creds("ann", 200, `["launchway:local:admin"]`)
	p.creds("bob", 200, `["launchway:local:viewer"]`)
	// An automation token the administrator made for a service account, and a token that account owns.
	p.exec(`INSERT INTO api_tokens(base_id, id, hash, username, name, created_at, expires_at) VALUES('bs_default','tk-svc','th-svc','service:deploy','deploy',300,99999999999999)`)
	cur := p.upgrade(addr, clk)
	for _, n := range []string{"ann", "bob"} {
		for _, c := range [][2]string{{"sessions", "sh-" + n}, {"api_tokens", "tk-" + n}, {"ssh_keys", "ky-" + n}} {
			if got := srcOf(t, cur, c[0], c[1]); got != "local" {
				t.Errorf("%s %s: source %q, want local", c[0], c[1], got)
			}
		}
	}
	if got := srcOf(t, cur, "api_tokens", "tk-svc"); got != "provider" {
		t.Errorf("a service account's token: %q", got)
	}
	if g, err := cur.groupsFor("ann", "local"); err != nil || len(g) != 1 || g[0] != "launchway:local:admin" {
		t.Errorf("ann's credentials after the upgrade: %v %v", g, err)
	}
	// The service token still works at its own role (the service account's record decides), and nothing was deleted.
	if _, g, err := cur.LookupTokenIn(cur.LiveScope(), "th-svc"); err != nil || len(g) != 0 {
		t.Errorf("the automation token: %v %v", g, err)
	}
	if n := scalar(t, cur, `SELECT count(*) FROM sessions`) + scalar(t, cur, `SELECT count(*) FROM api_tokens`) + scalar(t, cur, `SELECT count(*) FROM ssh_keys`); n != 7 {
		t.Errorf("%d credentials after the upgrade, want 7", n)
	}
	if r, err := cur.RefusedCredentials(cur.LiveScope(), ""); err != nil || len(r) != 0 {
		t.Errorf("refused: %v %v", r, err)
	}
}

func TestUpgradeCredentialSourceWalkTwoProviderOnly(t *testing.T) { // the owner's dev installation
	clk, addr := newClock(), testdb.Empty(t)
	p := planted{t, mustOpenAs(t, addr, clk, schemaCredentialSource-1, &syncBuffer{})}
	p.exec(`INSERT INTO users(base_id, username, group_list, last_login) VALUES('bs_default','pat','["staff"]',1)`)
	p.creds("pat", 200, `["staff"]`)
	cur := p.upgrade(addr, clk)
	for _, c := range [][2]string{{"sessions", "sh-pat"}, {"api_tokens", "tk-pat"}, {"ssh_keys", "ky-pat"}} {
		if got := srcOf(t, cur, c[0], c[1]); got != "provider" {
			t.Errorf("%s %s: source %q, want provider", c[0], c[1], got)
		}
	}
	if g, err := cur.groupsFor("pat", "provider"); err != nil || len(g) != 1 || g[0] != "staff" {
		t.Errorf("pat after the upgrade: %v %v", g, err)
	}
	if n := scalar(t, cur, `SELECT count(*) FROM api_tokens`); n != 1 {
		t.Errorf("%d tokens", n)
	}
}

func TestUpgradeCredentialSourceWalkThreeMixedWithClashes(t *testing.T) {
	clk, addr := newClock(), testdb.Empty(t)
	p := planted{t, mustOpenAs(t, addr, clk, schemaCredentialSource-1, &syncBuffer{})}
	// ann: a built-in account with nothing against it.
	p.account("ann", "admin", 100, `["launchway:local:admin"]`)
	p.creds("ann", 200, `["launchway:local:admin"]`)
	// cy: the latest sign-in under the name is the provider's.
	p.account("cy", "admin", 100, `["staff"]`)
	p.creds("cy", 200, `["launchway:local:admin"]`)
	// dee: the users row says built-in, but the provider's callback signed a "dee" in once (the audit log remembers).
	p.account("dee", "admin", 100, `["launchway:local:admin"]`)
	p.creds("dee", 200, `["launchway:local:admin"]`)
	p.exec(`INSERT INTO audit(at, username, source, action, project, target, outcome, detail) VALUES(50,'dee','','auth.sign_in','','','ok','groups: staff')`)
	// eve: credentials made before her account existed were made by somebody else.
	p.account("eve", "admin", 5000, `["launchway:local:admin"]`)
	p.creds("eve", 200, `["launchway:local:admin"]`)
	// fay: a key registered with the provider's groups (the provider's access token), a token and a session of the built-in kind.
	p.account("fay", "admin", 100, `["launchway:local:admin"]`)
	p.creds("fay", 200, `[]`)
	// gus and hal: a provider group that merely CONTAINS the reserved text, or spells it in another case, is not the built-in group.
	p.account("gus", "admin", 100, `["x-launchway:local:admin"]`)
	p.creds("gus", 200, `["launchway:local:admin"]`)
	p.account("hal", "admin", 100, `["LAUNCHWAY:LOCAL:ADMIN"]`)
	p.creds("hal", 200, `["launchway:local:admin"]`)
	// pat: a provider person with no account.
	p.exec(`INSERT INTO users(base_id, username, group_list, last_login) VALUES('bs_default','pat','["staff"]',1)`)
	p.creds("pat", 200, `["staff"]`)
	cur := p.upgrade(addr, clk)
	want := map[string]string{"ann": "local", "cy": "provider", "dee": "provider", "eve": "provider", "gus": "provider", "hal": "provider", "pat": "provider"}
	for n, w := range want {
		for _, c := range [][2]string{{"sessions", "sh-" + n}, {"api_tokens", "tk-" + n}, {"ssh_keys", "ky-" + n}} {
			if got := srcOf(t, cur, c[0], c[1]); got != w {
				t.Errorf("%s %s: source %q, want %q", c[0], c[1], got, w)
			}
		}
	}
	// fay's session and token are sorted by the name's facts (local), but her key carries no built-in group: provider.
	if got := srcOf(t, cur, "ssh_keys", "ky-fay"); got != "provider" {
		t.Errorf("a key registered with the provider's groups: %q", got)
	}
	if got := srcOf(t, cur, "sessions", "sh-fay") + srcOf(t, cur, "api_tokens", "tk-fay"); got != "locallocal" {
		t.Errorf("fay's session and token: %q", got)
	}
	// What is refused is refused, not deleted, and the administrator can see it and delete it.
	if _, err := cur.groupsFor("cy", "provider"); !errors.Is(err, ErrNameTaken) {
		t.Errorf("a provider credential under a built-in name: %v", err)
	}
	r, err := cur.RefusedCredentials(cur.LiveScope(), "cy")
	if err != nil || len(r) != 3 {
		t.Errorf("refused for cy: %v %v", r, err)
	}
	if n := scalar(t, cur, `SELECT count(*) FROM api_tokens`); n != 8 {
		t.Errorf("%d tokens, want 8 (nothing deleted)", n)
	}
	gone, err := cur.DeleteRefusedCredentials(cur.LiveScope(), "cy")
	if err != nil || len(gone.Tokens) != 1 || len(gone.Keys) != 1 || gone.Sessions != 1 {
		t.Errorf("deleting cy's refused credentials: %+v %v", gone, err)
	}
	clashes, _ := cur.wall.identity.NameClashes(cur.LiveScope())
	var names []string
	for _, c := range clashes {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "cy,gus,hal" { // exact elements: an infix or another case is the provider's
		t.Errorf("name clashes: %v", names)
	}
}

// A second start changes nothing: the sort happened once, in the migration.
func TestUpgradeCredentialSourceIsOnce(t *testing.T) {
	clk, addr := newClock(), testdb.Empty(t)
	p := planted{t, mustOpenAs(t, addr, clk, schemaCredentialSource-1, &syncBuffer{})}
	p.account("ann", "admin", 100, `["launchway:local:admin"]`)
	cur := p.upgrade(addr, clk)
	// What an older server writes during a rolling deploy has no source, and stays "not built-in" at the next start.
	if _, err := cur.db.Exec(`INSERT INTO api_tokens(base_id, id, hash, username, name, created_at, expires_at) VALUES('bs_default','tk-old','th-old','ann','old',500,99999999999999)`); err != nil {
		t.Fatal(err)
	}
	cur.Close()
	again := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	if got := srcOf(t, again, "api_tokens", "tk-old"); got != "" {
		t.Errorf("a token an older server wrote: source %q after another start, want it left unsorted", got)
	}
	if _, _, err := again.LookupTokenIn(again.LiveScope(), "th-old"); !errors.Is(err, ErrNameTaken) {
		t.Errorf("that token under a built-in name: %v", err)
	}
}

// Several Organizations, and on PostgreSQL the server connected as the restricted role the wall recommends: the sorting
// statements of the migration (run here on rows planted unsorted in two Organizations, since the migration itself runs
// once at the upgrade) see every Organization's rows as the owner of the tables, and the application's own role then finds
// each credential sorted.
func TestUpgradeCredentialSourceSortsEveryOrganization(t *testing.T) {
	clk, addr := newClock(), testdb.New(t)
	cur := openMultiRLS(t, addr, clk)
	tb := newTwoBases(t, cur)
	for _, sc := range []store.Scope{tb.a, tb.b} {
		if err := cur.Identity().CreateLocalAccount(sc, &store.LocalAccount{Username: "ann", Role: "admin", PasswordHash: "x", CreatedAt: 100}, nil); err != nil {
			t.Fatal(err)
		}
		b := string(sc.ID())
		for _, q := range []string{
			`INSERT INTO users(base_id, username, group_list, last_login) VALUES('` + b + `','ann','["launchway:local:admin"]',1)`,
			`INSERT INTO api_tokens(base_id, id, hash, username, name, created_at, expires_at) VALUES('` + b + `','tk-` + b + `','th-` + b + `','ann','ci',200,99999999999999)`,
			`INSERT INTO sessions(base_id, id_hash, username, created_at, last_seen, expires_at) VALUES('` + b + `','sh-` + b + `','ann',200,1,99999999999999)`,
		} {
			if _, err := cur.db.Exec(q); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
	}
	for _, q := range []string{store.SortSourceSQL("sessions", "username", "") + ` WHERE source = ''`, store.SortSourceSQL("api_tokens", "username", "") + ` WHERE source = ''`} {
		if _, err := cur.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if n := scalar(t, cur, `SELECT count(*) FROM api_tokens WHERE source = 'local'`) + scalar(t, cur, `SELECT count(*) FROM sessions WHERE source = 'local'`); n != 4 {
		t.Fatalf("%d of 4 rows sorted local in the two Organizations", n)
	}
	if !testdb.Postgres() {
		return
	}
	app := appRole(t, cur, addr)
	env := &store.Env{DB: store.SQLConn{DB: app, PG: true}, PG: true}
	asApp := store.NewIdentity(env)
	for _, sc := range []store.Scope{tb.a, tb.b} {
		_, g, err := asApp.TokenByHash(sc, "th-"+string(sc.ID()))
		if err != nil || len(g) != 1 || g[0] != "launchway:local:admin" {
			t.Errorf("as the restricted role in %s: %v %v", sc.ID(), g, err)
		}
		if _, err := asApp.SessionByHash(sc, "sh-"+string(sc.ID())); err != nil {
			t.Errorf("session as the restricted role in %s: %v", sc.ID(), err)
		}
	}
}
