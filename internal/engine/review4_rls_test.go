package engine

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// With several Organizations on PostgreSQL the tables are under FORCE ROW LEVEL SECURITY, which binds a table owner that is
// not a superuser: an UPDATE with no app.base_id (a migration) changes no rows, silently. The credential source migration
// turns row security off for its own transaction, so that such a role gets an ERROR instead of a sort that touched
// nothing and left every built-in credential refused. (The test role of the other tests is a superuser, which is exempt.)
func TestReview4MigrationFailsLoudlyForANonSuperuserOwnerUnderForcedRLS(t *testing.T) {
	if !testdb.Postgres() {
		t.Skip("PostgreSQL only")
	}
	clk, addr := newClock(), testdb.New(t)
	e := openMulti(t, addr, clk)
	tb := newTwoBases(t, e)
	b := string(tb.a.ID())
	if err := e.Identity().CreateLocalAccount(tb.a, &store.LocalAccount{Username: "ann", Role: "admin", PasswordHash: "x", CreatedAt: 100}, nil); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users(base_id, username, group_list, last_login) VALUES('` + b + `','ann','["launchway:local:admin"]',1)`,
		`INSERT INTO sessions(base_id, id_hash, username, created_at, last_seen, expires_at) VALUES('` + b + `','sh-r4','ann',200,1,99999999999999)`,
	} {
		if _, err := e.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	var schema, rnd string
	_ = e.db.QueryRow(`SELECT current_schema()`).Scan(&schema)
	_ = e.db.QueryRow(`SELECT substr(md5(random()::text), 1, 8)`).Scan(&rnd)
	role := "lw_r4own_" + rnd
	stmts := []string{`CREATE ROLE ` + role + ` NOSUPERUSER NOBYPASSRLS`, `GRANT ` + role + ` TO current_user`, `GRANT USAGE ON SCHEMA ` + schema + ` TO ` + role}
	for _, tbl := range []string{"sessions", "users", "local_accounts", "api_tokens", "ssh_keys", "audit", "meta"} {
		stmts = append(stmts, `ALTER TABLE `+tbl+` OWNER TO `+role)
	}
	for _, s := range stmts {
		if _, err := e.db.Exec(s); err != nil {
			t.Skipf("%s: %v", s, err)
		}
	}
	t.Cleanup(func() {
		for _, tbl := range []string{"sessions", "users", "local_accounts", "api_tokens", "ssh_keys", "audit", "meta"} {
			_, _ = e.db.Exec(`ALTER TABLE ` + tbl + ` OWNER TO current_user`)
		}
		_, _ = e.db.Exec(`DROP OWNED BY ` + role)
		_, _ = e.db.Exec(`DROP ROLE IF EXISTS ` + role)
	})
	if !strings.Contains(credentialSourceMigration.sql, "{{RLSOFF}}") {
		t.Fatal("the credential source migration does not turn row security off for its transaction")
	}
	sort := store.SortSourceSQL("sessions", "username", "") + ` WHERE source = ''`
	run := func(prelude, stmt string) (int64, error) {
		tx, err := e.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if _, err := tx.Exec(`SET LOCAL ROLE ` + role); err != nil {
			t.Fatal(err)
		}
		if prelude != "" {
			if _, err := tx.Exec(prelude); err != nil {
				t.Fatal(err)
			}
		}
		res, err := tx.Exec(stmt)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		return n, nil
	}
	// Without the prelude the owner is bound and the sort silently changes nothing.
	if n, err := run("", sort); err != nil || n != 0 {
		t.Fatalf("the hazard is not what this test assumes (%d rows, %v)", n, err)
	}
	// With the migration's prelude it fails, loudly.
	if _, err := run(store.Render(true, "{{RLSOFF}}"), sort); err == nil || !strings.Contains(err.Error(), "row-level security") {
		t.Errorf("the sort as a non-superuser owner did not fail loudly: %v", err)
	}
	// The prelude is harmless for a role that may bypass (the test's own).
	if _, err := e.db.Exec(store.Render(true, "{{RLSOFF}}")); err != nil {
		t.Errorf("the prelude outside a transaction: %v", err)
	}
}
