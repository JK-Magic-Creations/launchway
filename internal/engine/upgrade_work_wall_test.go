package engine

import (
	"context"
	"database/sql"
	"net/url"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// Schema 93 (work items, comments and links behind the wall) on a database that already holds work: every row is kept and
// belongs to the default Organization, the build of schema 92 goes on reading and writing the same tables, and turning several
// Organizations on rebuilds the keys without losing a row. On SQLite and, with LAUNCHWAY_TEST_POSTGRES set, on PostgreSQL.

var workWallTables = []string{"work_scopes", "work_items", "work_labels", "work_assignees", "work_watchers", "work_criteria", "work_comments",
	"work_comment_edits", "work_links", "work_code_links", "work_reactions", "work_time_entries", "work_decisions"}

func TestUpgradeToTheWorkWallKeepsEveryRowAndTheOlderBuildStillWorks(t *testing.T) {
	if schemaWorkWall != 93 || len(migrations) < schemaWorkWall {
		t.Fatalf("this test names schema 93; the work wall is %d with %d migrations", schemaWorkWall, len(migrations))
	}
	ctx := context.Background()
	clk, addr := newClock(), testdb.Empty(t)
	old := mustOpenAs(t, addr, clk, schemaWorkWall-1, &syncBuffer{})
	exec := func(e *Engine, q string, a ...any) {
		t.Helper()
		if _, err := e.db.Exec(q, a...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	// Work as the build before this one wrote it: no base_id anywhere.
	exec(old, `INSERT INTO work_scopes(scope_kind, scope_id, prefix, next_number, settings, created_at) VALUES('project','acme/shop','SHOP',3,'{}',1)`)
	for i, id := range []string{"wi_1", "wi_2"} {
		exec(old, `INSERT INTO work_items(id, scope_kind, scope_id, number, title, created_at, updated_at) VALUES(?, 'project','acme/shop', ?, ?, 1, 1)`, id, i+1, "item "+id)
	}
	exec(old, `INSERT INTO work_labels(item_id, label) VALUES('wi_1','ui')`)
	exec(old, `INSERT INTO work_assignees(item_id, who, kind) VALUES('wi_1','bob','person')`)
	exec(old, `INSERT INTO work_watchers(item_id, who) VALUES('wi_1','bob')`)
	exec(old, `INSERT INTO work_criteria(id, item_id, pos, text, done) VALUES('wc_1','wi_1',0,'it works',0)`)
	exec(old, `INSERT INTO work_comments(id, item_id, author, body, created_at) VALUES('wcm_1','wi_1','ada','hello',1)`)
	exec(old, `INSERT INTO work_comment_edits(comment_id, rev, body, edited_by, at) VALUES('wcm_1',1,'earlier','ada',2)`)
	exec(old, `INSERT INTO work_links(id, from_id, to_id, kind, created_by, created_at) VALUES('wl_1','wi_1','wi_2','blocks','ada',1)`)
	exec(old, `INSERT INTO work_code_links(id, item_id, kind, repo, ref, created_at, updated_at) VALUES('wk_1','wi_1','commit','acme/shop','abc',1,1)`)
	exec(old, `INSERT INTO work_reactions(target_kind, target_id, who, reaction, created_at) VALUES('item','wi_1','bob','thumbs_up',1)`)
	exec(old, `INSERT INTO work_time_entries(id, item_id, who, kind, day, minutes, created_at, updated_at) VALUES('wt_1','wi_1','ada','manual','2026-03-02',30,1,1)`)
	exec(old, `INSERT INTO work_decisions(item_id, status, answer) VALUES('wi_2','accepted','yes')`)
	old.Close()

	cur := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	checkMarkers(t, cur, schemaLast)
	count := func(e *Engine, q string, a ...any) (n int) {
		t.Helper()
		if err := e.db.QueryRow(q, a...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}
	for _, table := range workWallTables {
		all, mine := count(cur, `SELECT COUNT(*) FROM `+table), count(cur, `SELECT COUNT(*) FROM `+table+` WHERE base_id = 'bs_default'`)
		if all == 0 || all != mine {
			t.Errorf("%s: %d rows, %d of them the default Organization's; every planted row must be kept and belong to it", table, all, mine)
		}
	}
	cur.Close()

	// The build of the schema before runs against the migrated database: it reads the work and writes more, with no base_id.
	older := mustOpenAs(t, addr, clk, schemaWorkWall-1, &syncBuffer{})
	if oi, err := older.Schema(ctx); err != nil || oi.Database != schemaLast || oi.Code != schemaWorkWall-1 || !oi.Compatible() {
		t.Fatalf("the build of schema 92 against the migrated database: %+v %v", oi, err)
	}
	if n := count(older, `SELECT COUNT(*) FROM work_items i JOIN work_labels l ON l.item_id = i.id WHERE i.id = 'wi_1'`); n != 1 {
		t.Fatalf("the older build cannot read the work it left: %d", n)
	}
	exec(older, `INSERT INTO work_items(id, scope_kind, scope_id, number, title, created_at, updated_at) VALUES('wi_3','project','acme/shop',3,'written by the older build',1,1)`)
	exec(older, `INSERT INTO work_comments(id, item_id, author, body, created_at) VALUES('wcm_2','wi_3','ada','from the older build',1)`)
	older.Close()

	// Turning several Organizations on rebuilds the keys: nothing is lost, the old build's rows are the default Organization's,
	// two Organizations may use one project name, and a statement that forgets base_id now fails.
	multi, err := Open(Options{Database: addr, LeaseTTL: ttl, Now: clk.Now, MultiBase: true})
	if err != nil {
		t.Fatal(err)
	}
	defer multi.Close()
	env := multi.StoreEnv()
	b, err := multi.Bases().CreateBase(ctx, store.NewBase{Handle: "bravo", Host: "bravo.example.test", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := env.ContractWorkKeys(ctx, schemaWorkWall); err != nil {
		t.Fatal(err)
	}
	if err := env.ContractWorkKeys(ctx, schemaWorkWall); err != nil {
		t.Fatalf("the contraction is not safe to repeat: %v", err)
	}
	if err := env.EnsureRLS(ctx); err != nil {
		t.Fatal(err)
	}
	if ok, err := env.WorkKeysAreComposite(); err != nil || !ok {
		t.Fatalf("the contraction is not recorded: %v %v", ok, err)
	}
	for table, want := range map[string]int{"work_items": 3, "work_comments": 2, "work_scopes": 1, "work_links": 1, "work_time_entries": 1} {
		if got := count(multi, `SELECT COUNT(*) FROM `+table+` WHERE base_id = 'bs_default'`); got != want {
			t.Errorf("%s: %d rows kept for the default Organization, want %d", table, got, want)
		}
	}
	if _, err := multi.db.Exec(`INSERT INTO work_scopes(base_id, scope_kind, scope_id, prefix, next_number, settings, created_at) VALUES(?,'project','acme/shop','SHOP',1,'{}',1)`, string(b.ID)); err != nil {
		t.Errorf("another Organization cannot use the project name and the prefix the default one has: %v", err)
	}
	if _, err := multi.db.Exec(`INSERT INTO work_items(id, scope_kind, scope_id, number, title, created_at, updated_at) VALUES('wi_x','project','acme/shop',9,'no base',1,1)`); err == nil || !strings.Contains(strings.ToLower(err.Error()), "base_id") {
		t.Errorf("a statement that forgets base_id was accepted after the contraction: %v", err)
	}
}

// The contraction as the documented production role runs it: a table owner that is no superuser and has no BYPASSRLS, so that
// forced row-level security binds it. With row-level security already forced and no Organization named, a plain copy sees no
// rows; the contraction must lift the force first, keep every row and leave the policy and the force back in place.
func TestWorkContractionAsANonSuperuserOwnerLosesNoRowEvenWithRowSecurityAlreadyOn(t *testing.T) {
	if !testdb.Postgres() {
		t.Skip("row-level security is PostgreSQL's: set " + testdb.EnvVar)
	}
	for _, rlsFirst := range []bool{false, true} {
		name := "contraction then row-level security"
		if rlsFirst {
			name = "row-level security already on, then contraction"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			clk, addr := newClock(), testdb.New(t)
			cur := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
			for _, q := range []string{
				`INSERT INTO work_scopes(scope_kind, scope_id, prefix, next_number, settings, created_at) VALUES('project','acme/shop','SHOP',3,'{}',1)`,
				`INSERT INTO work_items(id, scope_kind, scope_id, number, title, created_at, updated_at) VALUES('wi_1','project','acme/shop',1,'one',1,1)`,
				`INSERT INTO work_items(id, scope_kind, scope_id, number, title, created_at, updated_at) VALUES('wi_2','project','acme/shop',2,'two',1,1)`,
				`INSERT INTO work_labels(item_id, label) VALUES('wi_1','ui')`,
				`INSERT INTO work_comments(id, item_id, author, body, created_at) VALUES('wcm_1','wi_1','ada','hello',1)`,
			} {
				if _, err := cur.db.Exec(q); err != nil {
					t.Fatal(err)
				}
			}
			cur.Close()

			asOwner, admin := ownerRole(t, addr)

			if rlsFirst {
				e, err := Open(Options{Database: asOwner, LeaseTTL: ttl, Now: clk.Now})
				if err != nil {
					t.Fatal(err)
				}
				if err := e.StoreEnv().EnsureRLS(ctx); err != nil {
					t.Fatal(err)
				}
				e.Close()
			}
			multi, err := Open(Options{Database: asOwner, LeaseTTL: ttl, Now: clk.Now, MultiBase: true})
			if err != nil {
				t.Fatalf("the contraction as a non-superuser owner: %v", err)
			}
			defer multi.Close()
			if ok, err := multi.StoreEnv().WorkKeysAreComposite(); err != nil || !ok {
				t.Fatalf("the contraction did not run: %v %v", ok, err)
			}
			// Counted as the superuser, who sees every row whatever the policy says.
			for table, want := range map[string]int{"work_scopes": 1, "work_items": 2, "work_labels": 1, "work_comments": 1} {
				var n int
				if err := admin.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil || n != want {
					t.Errorf("%s: %d rows after the contraction, want %d (%v)", table, n, want, err)
				}
			}
			state, err := multi.StoreEnv().RLSState(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, table := range workWallTables {
				if !state[table] {
					t.Errorf("row-level security (forced, with the policy) is not back on %s", table)
				}
			}
		})
	}
}

// ownerRole makes a role that is no superuser and has no BYPASSRLS the owner of every table of the test schema, and returns the
// address to connect as it and a connection as the test's own (superuser) role, which sees every row whatever a policy says.
// The role is dropped when the test ends.
func ownerRole(t *testing.T, addr string) (asOwner string, admin *sql.DB) {
	t.Helper()
	u, err := url.Parse(addr)
	if err != nil {
		t.Fatal(err)
	}
	schema := u.Query().Get("search_path")
	admin, err = sql.Open("pgx", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	var rnd string
	if err := admin.QueryRow(`SELECT substr(md5(random()::text), 1, 8)`).Scan(&rnd); err != nil {
		t.Fatal(err)
	}
	role := "lw_own_" + rnd
	if _, err := admin.Exec(`CREATE ROLE ` + role + ` LOGIN PASSWORD 'wall' NOSUPERUSER NOBYPASSRLS`); err != nil {
		t.Skipf("the test database role cannot create roles (%v)", err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(`DROP OWNED BY ` + role)
		_, _ = admin.Exec(`DROP ROLE IF EXISTS ` + role)
	})
	for _, q := range []string{
		`GRANT USAGE, CREATE ON SCHEMA ` + schema + ` TO ` + role,
		`DO $$ DECLARE r record; BEGIN
	   FOR r IN SELECT tablename FROM pg_tables WHERE schemaname = '` + schema + `' LOOP
	     EXECUTE format('ALTER TABLE %I.%I OWNER TO ` + role + `', '` + schema + `', r.tablename);
	   END LOOP;
	   FOR r IN SELECT sequencename FROM pg_sequences WHERE schemaname = '` + schema + `' LOOP
	     EXECUTE format('ALTER SEQUENCE %I.%I OWNER TO ` + role + `', '` + schema + `', r.sequencename);
	   END LOOP;
	 END $$`,
	} {
		if _, err := admin.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	u.User = url.UserPassword(role, "wall")
	asOwner = u.String()
	var super, bypass bool
	if err := admin.QueryRow(`SELECT rolsuper, rolbypassrls FROM pg_roles WHERE rolname = $1`, role).Scan(&super, &bypass); err != nil || super || bypass {
		t.Fatalf("the owner role must be neither superuser nor BYPASSRLS: %v %v %v", super, bypass, err)
	}
	return asOwner, admin
}

// The same, for the two older contractions that share the rebuild: one table of the identity group and one of the configuration
// group, with row-level security forced before the contraction runs.
func TestIdentityAndSettingsContractionsAsANonSuperuserOwnerLoseNoRowWithRowSecurityOn(t *testing.T) {
	if !testdb.Postgres() {
		t.Skip("row-level security is PostgreSQL's: set " + testdb.EnvVar)
	}
	ctx := context.Background()
	clk, addr := newClock(), testdb.New(t)
	cur := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	for _, q := range []string{
		`INSERT INTO users(username, group_list, last_login) VALUES('zed','',1)`,
		`INSERT INTO users(username, group_list, last_login) VALUES('yan','',1)`,
		`INSERT INTO config_objects(org, kind, name, spec, version, created_at, updated_at) VALUES('default','Thing','one','{}',1,1,1)`,
	} {
		if _, err := cur.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	cur.Close()
	asOwner, admin := ownerRole(t, addr)
	e, err := Open(Options{Database: asOwner, LeaseTTL: ttl, Now: clk.Now})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.StoreEnv().EnsureRLS(ctx); err != nil {
		t.Fatal(err)
	}
	e.Close()
	if ok, _ := e.StoreEnv().KeysAreComposite(); ok {
		t.Fatal("the identity keys were contracted without several Organizations on")
	}
	multi, err := Open(Options{Database: asOwner, LeaseTTL: ttl, Now: clk.Now, MultiBase: true})
	if err != nil {
		t.Fatalf("the contraction as a non-superuser owner: %v", err)
	}
	defer multi.Close()
	if a, _ := multi.StoreEnv().KeysAreComposite(); !a {
		t.Fatal("the identity contraction did not run")
	}
	if b, _ := multi.StoreEnv().SettingsKeysAreComposite(); !b {
		t.Fatal("the configuration contraction did not run")
	}
	for table, want := range map[string]int{"users": 2, "config_objects": 1} {
		var n int
		if err := admin.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil || n != want {
			t.Errorf("%s: %d rows after the contraction, want %d (%v)", table, n, want, err)
		}
	}
}
