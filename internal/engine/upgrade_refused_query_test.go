package engine

import (
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// scripts/refused-before-upgrade.sql is what an operator runs before upgrading. It must run on the schema the operator has
// (62 up) and list exactly what the upgrade then refuses.
func refusedQueries(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile("../../scripts/refused-before-upgrade.sql")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	var name string
	var cur []string
	flush := func() {
		if name != "" {
			out[name] = strings.TrimSuffix(strings.TrimSpace(strings.Join(cur, "\n")), ";")
		}
		cur = nil
	}
	for _, l := range strings.Split(string(b), "\n") {
		switch {
		case strings.HasPrefix(l, "-- ==== "):
			flush()
			name = strings.TrimPrefix(l, "-- ==== ")
		case strings.HasPrefix(strings.TrimSpace(l), "--"):
		default:
			cur = append(cur, l)
		}
	}
	flush()
	return out
}

func queryRefused(t *testing.T, e *Engine, q string) []string {
	t.Helper()
	rows, err := e.db.Query(q)
	if err != nil {
		t.Fatalf("%v\n%s", err, q)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var kind, base, who, id, name string
		var at int64
		if err := rows.Scan(&kind, &base, &who, &id, &name, &at); err != nil {
			t.Fatal(err)
		}
		out = append(out, kind+":"+who)
	}
	sort.Strings(out)
	return out
}

func TestRefusedBeforeUpgradeQueriesRunFromSchema62AndMatchTheUpgrade(t *testing.T) {
	qs := refusedQueries(t)
	var sessTok, keys82, keysOld, clash string
	for k, v := range qs {
		switch {
		case strings.HasPrefix(k, "sessions and tokens"):
			sessTok = v
		case strings.HasPrefix(k, "SSH keys, schema 82"):
			keys82 = v
		case strings.HasPrefix(k, "SSH keys, before"):
			keysOld = v
		case strings.HasPrefix(k, "names that"):
			clash = v
		}
	}
	if sessTok == "" || keys82 == "" || keysOld == "" || clash == "" {
		t.Fatalf("sections found: %v", qs)
	}
	clk, addr := newClock(), testdb.Empty(t)
	old := mustOpenAs(t, addr, clk, schemaSizing, &syncBuffer{}) // schema 62: ssh_keys has no base_id
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := old.db.Exec(q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	for _, a := range []struct {
		name, users string
		at          int64
	}{{"ann", `["launchway:local:admin"]`, 100}, {"cy", `["staff"]`, 100}, {"eve", `["launchway:local:admin"]`, 5000}, {"fay", `["launchway:local:admin"]`, 100}} {
		exec(`INSERT INTO local_accounts(username, role, password_hash, created_at, disabled) VALUES(?,'admin','x',?,0)`, a.name, a.at)
		exec(`INSERT INTO users(username, group_list, last_login) VALUES(?,?,1)`, a.name, a.users)
		exec(`INSERT INTO sessions(id_hash, username, created_at, last_seen, expires_at) VALUES(?,?,200,1,99999999999999)`, "sh-"+a.name, a.name)
		exec(`INSERT INTO api_tokens(id, hash, username, name, created_at, expires_at) VALUES(?,?,?,'ci',200,99999999999999)`, "tk-"+a.name, "th-"+a.name, a.name)
		keyGroups := `["launchway:local:admin"]`
		if a.name == "fay" {
			keyGroups = `[]`
		}
		exec(`INSERT INTO ssh_keys(id, kind, owner, name, key_type, public, fingerprint, groups, created_at) VALUES(?,'user',?,'key','ssh-ed25519','k',?,?,200)`, "ky-"+a.name, a.name, "SHA256:"+a.name, keyGroups)
	}
	before := append(queryRefused(t, old, sessTok), queryRefused(t, old, keysOld)...)
	sort.Strings(before)
	if _, err := old.db.Query(keys82); err == nil {
		t.Error("the schema 82 form of the key query ran on schema 62; this test no longer shows why the old form exists")
	}
	if clashes := queryRefusedAny(t, old, clash); clashes != 1 {
		t.Errorf("name clashes before the upgrade: %d, want 1 (cy)", clashes)
	}
	old.Close()
	cur := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	r, err := cur.RefusedCredentials(cur.LiveScope(), "")
	if err != nil {
		t.Fatal(err)
	}
	var after []string
	for _, x := range r {
		k := map[string]string{"key": "ssh_key"}[x.Kind]
		if k == "" {
			k = x.Kind
		}
		after = append(after, k+":"+x.User)
	}
	sort.Strings(after)
	if strings.Join(before, ",") != strings.Join(after, ",") || len(after) == 0 {
		t.Errorf("the query before the upgrade lists %v; the upgrade refuses %v", before, after)
	}
	// And the current form of the key query agrees on the migrated database.
	now := append(queryRefused(t, cur, sessTok), queryRefused(t, cur, keys82)...)
	sort.Strings(now)
	if strings.Join(now, ",") != strings.Join(after, ",") {
		t.Errorf("the queries on the upgraded database list %v; the upgrade refused %v", now, after)
	}
}

func queryRefusedAny(t *testing.T, e *Engine, q string) int {
	t.Helper()
	rows, err := e.db.Query(q)
	if err != nil {
		t.Fatalf("%v\n%s", err, q)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		n++
	}
	return n
}
