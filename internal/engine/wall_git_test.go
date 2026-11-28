package engine

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// The wall, stage S3: the Git hosting core of one Organization (connections, repositories, events, delivery keys,
// old addresses, the trash, SSH keys, the hooks on outside hosts) is not reachable from another. Two Organizations hold
// the same names with different canaries; a third, with nothing in it, is the control.

func fillForge(t *testing.T, f *store.Forge, sc store.Scope, canary string) {
	t.Helper()
	// The same names in every Organization: the connection, the repository path, the key's fingerprint, the owner.
	if err := f.CreateConnection(sc, store.ConnectionRow{ID: "con_" + canary, Name: "launchway", Kind: "launchway", Enabled: true, CreatedAt: 1, UpdatedAt: 1, AuthKind: "token", BaseURL: "https://" + canary + ".test"}); err != nil {
		t.Fatalf("connection in %s: %v", canary, err)
	}
	if err := f.CreateRepository(sc, store.RepositoryRow{ID: "rep_" + canary, ConnectionID: "con_" + canary, Home: "ops", Name: "web", Path: "ops/web", Project: "proj-" + canary,
		DefaultBranch: "main", Visibility: "private", CloneHTTPS: "https://" + canary + ".test/git/ops/web.git", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatalf("repository in %s: %v", canary, err)
	}
	if err := f.CreateRepository(sc, store.RepositoryRow{ID: "rep_old_" + canary, ConnectionID: "con_" + canary, Home: "ops", Name: "old", Path: "ops/old", DefaultBranch: "main", Visibility: "private", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err := f.MoveRepository(sc, "rep_old_"+canary, "ops", "older", "ops/older", "", "", 2, "mover-"+canary); err != nil {
		t.Fatal(err)
	}
	if err := f.AppendEvent(sc, store.ForgeEventRow{Connection: "con_" + canary, Repository: "rep_" + canary, Kind: "push", Ref: "refs/heads/main", Outcome: "started", Detail: "canary " + canary, At: 3}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.SeeDelivery(sc, "con_"+canary, "delivery-1", 0, 4, 100); err != nil {
		t.Fatal(err)
	}
	if err := f.RecordTrash(sc, "rep_"+canary, 5, "deleter-"+canary); err != nil {
		t.Fatal(err)
	}
	if err := f.AddSSHKey(sc, store.SSHKeyRow{ID: "key_" + canary, Kind: "user", Owner: "ada", Name: "laptop " + canary, KeyType: "ssh-ed25519", Public: "ssh-ed25519 AAAA" + canary,
		Fingerprint: "SHA256:samekey", Groups: "[]", CreatedAt: 6, CreatedBy: "ada"}); err != nil {
		t.Fatalf("key in %s: %v", canary, err)
	}
	if err := f.PutHook(context.Background(), sc, nopSealer{}, store.HookRow{ID: "hok_" + canary, ConnectionID: "con_" + canary, Repository: "ops/web", State: "active", CreatedAt: 7},
		&store.HookSecrets{Current: "secret-" + canary}); err != nil {
		t.Fatal(err)
	}
}

type nopSealer struct{}

func (nopSealer) Seal(_ context.Context, row string, plain []byte) (string, error) {
	return "sealed:" + row + ":" + hex.EncodeToString(plain), nil
}
func (nopSealer) Open(_ context.Context, row, stored string) ([]byte, error) {
	return hex.DecodeString(stored[len("sealed:"+row+":"):])
}

// askAcross asks Organization sc for everything the other Organization holds, by the name and by the id it has there. It
// returns what it learned (nothing, when the wall holds) and the errors for each asking, so that they can be compared
// with the control's.
func askAcross(f *store.Forge, sc store.Scope, other string) (learned []string, answers map[string]error) {
	answers = map[string]error{}
	note := func(what string, err error, found bool) {
		answers[what] = err
		if found {
			learned = append(learned, what)
		}
	}
	_, err := f.Connection(sc, "con_"+other)
	note("connection by id", err, err == nil)
	_, err = f.Repository(sc, "rep_"+other)
	note("repository by id", err, err == nil)
	_, err = f.RepositoryOfProject(sc, "proj-"+other)
	note("repository by project", err, err == nil)
	_, err = f.ForkInfoOf(sc, "rep_"+other)
	note("fork info by id", err, err == nil)
	_, err = f.SSHKey(sc, "key_"+other)
	note("key by id", err, err == nil)
	_, err = f.RepoAliasesOf(sc, "rep_old_"+other)
	if rows, _ := f.RepoAliasesOf(sc, "rep_old_"+other); len(rows) > 0 {
		learned = append(learned, "aliases of "+other)
	}
	answers["aliases"] = err
	if ev, _ := f.Events(sc, "con_"+other, "", 0, 10); len(ev) > 0 {
		learned = append(learned, "events of "+other)
	}
	if ok, _ := f.TrashRows(sc); len(ok) > 0 {
		for id := range ok {
			if id == "rep_"+other {
				learned = append(learned, "trash note of "+other)
			}
		}
	}
	if hs, _ := f.HooksOfConnection(sc, "con_"+other); len(hs) > 0 {
		learned = append(learned, "hooks of "+other)
	}
	if _, ok, _ := f.HookByID(sc, "hok_"+other); ok {
		learned = append(learned, "hook by id")
	}
	if _, ok, _ := f.LastDeliveryAt(sc, "con_"+other); ok {
		learned = append(learned, "last delivery of "+other)
	}
	if rs, _ := f.Repositories(sc, "con_"+other); len(rs) > 0 {
		learned = append(learned, "repositories of "+other)
	}
	return learned, answers
}

func TestGitHostingRowsOfOneOrganizationAreNotReachableFromAnother(t *testing.T) {
	e := openMulti(t, testdb.New(t), newClock())
	tb := newTwoBases(t, e)
	f := e.ForgeRows()
	fillForge(t, f, tb.a, "AAA")
	fillForge(t, f, tb.b, "BBB")

	// A asks for B's things, and the empty Organization asks for the same: the answers are the same, and A learns nothing.
	for _, ask := range []struct {
		from  store.Scope
		other string
	}{{tb.a, "BBB"}, {tb.b, "AAA"}} {
		learned, got := askAcross(f, ask.from, ask.other)
		if len(learned) > 0 {
			t.Errorf("an Organization learned another's: %v", learned)
		}
		_, control := askAcross(f, tb.c, ask.other)
		for what, err := range got {
			if errors.Is(err, store.ErrNotFound) || errors.Is(control[what], store.ErrNotFound) {
				sameError(t, what, err, control[what])
			}
		}
	}

	// The same names are free in each Organization and mean their own rows.
	for _, sc := range []struct {
		sc     store.Scope
		canary string
	}{{tb.a, "AAA"}, {tb.b, "BBB"}} {
		c, err := f.ConnectionByName(sc.sc, "launchway")
		if err != nil || c.BaseURL != "https://"+sc.canary+".test" {
			t.Errorf("the connection of %s: %+v %v", sc.canary, c, err)
		}
		r, err := f.RepositoryByPath(sc.sc, c.ID, "ops/web")
		if err != nil || r.ID != "rep_"+sc.canary {
			t.Errorf("ops/web of %s: %+v %v", sc.canary, r, err)
		}
		k, err := f.SSHKeyByFingerprint(sc.sc, "SHA256:samekey")
		if err != nil || k.Name != "laptop "+sc.canary {
			t.Errorf("the key of %s: %+v %v", sc.canary, k, err)
		}
		if id, ok, err := f.RepoAliasTarget(sc.sc, "ops/old"); err != nil || !ok || id != "rep_old_"+sc.canary {
			t.Errorf("the old address of %s: %q %v %v", sc.canary, id, ok, err)
		}
		sec, err := f.HookSecretsOf(context.Background(), sc.sc, nopSealer{}, "hok_"+sc.canary)
		if err != nil || sec.Current != "secret-"+sc.canary {
			t.Errorf("the hook secret of %s: %+v %v", sc.canary, sec, err)
		}
		if ev, _ := f.Events(sc.sc, "con_"+sc.canary, "", 0, 10); len(ev) != 1 || ev[0].Seq != 1 || ev[0].Detail != "canary "+sc.canary {
			t.Errorf("the events of %s (each has its own sequence from 1): %+v", sc.canary, ev)
		}
	}
	// The control has nothing of the same names.
	if _, err := f.ConnectionByName(tb.c, "launchway"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the empty Organization has a connection: %v", err)
	}
	if _, err := f.SSHKeyByFingerprint(tb.c, "SHA256:samekey"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a key registered in two Organizations is in a third: %v", err)
	}

	// A delivery key seen in A is new in B (a replay memory per Organization), and the same twice in A is not.
	if fresh, err := f.SeeDelivery(tb.a, "con_AAA", "delivery-1", 0, 9, 100); err != nil || fresh {
		t.Errorf("a repeated delivery in A: %v %v", fresh, err)
	}
	if fresh, err := f.SeeDelivery(tb.b, "con_AAA", "delivery-1", 0, 9, 100); err != nil || !fresh {
		t.Errorf("A's connection id with B's memory is a new key there: %v %v", fresh, err)
	}

	// What A does to its own rows changes nothing of B's: deleting, moving and trashing by B's ids does nothing.
	if err := f.SetRepositoryColumn(tb.a, "rep_BBB", "visibility", "public", 20); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("changing another Organization's repository: %v", err)
	}
	if err := f.DeleteSSHKey(tb.a, "key_BBB"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("deleting another Organization's key: %v", err)
	}
	if err := f.MoveRepository(tb.a, "rep_BBB", "x", "y", "x/y", "", "", 21, "a"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("moving another Organization's repository: %v", err)
	}
	if n, err := f.DeleteConnection(tb.a, "con_BBB"); !errors.Is(err, store.ErrNotFound) || n != 0 {
		t.Errorf("deleting another Organization's connection: %d %v", n, err)
	}
	if removed, _ := f.DeleteRepoRows(tb.a, "rep_BBB"); removed {
		t.Error("removing another Organization's repository rows")
	}
	if r, err := f.Repository(tb.b, "rep_BBB"); err != nil || r.Visibility != "private" || r.Path != "ops/web" {
		t.Errorf("B's repository after A's attempts: %+v %v", r, err)
	}
	if _, err := f.SSHKey(tb.b, "key_BBB"); err != nil {
		t.Errorf("B's key after A's attempts: %v", err)
	}
}

// The mutation test in miniature: the lookup the store makes with its base_id predicate removed leaks, and the isolation
// check above is the thing that sees it. (On PostgreSQL the second lock would stop the mutant; this is the scope-only
// run, which is SQLite's.)
func TestRemovingABasePredicateLeaksAndTheSuiteSeesIt(t *testing.T) {
	if testdb.Postgres() {
		t.Skip("the scope-only run: PostgreSQL's second lock stops the mutant, and TestRowLevelSecurity covers that")
	}
	e := openMulti(t, testdb.New(t), newClock())
	tb := newTwoBases(t, e)
	f := e.ForgeRows()
	fillForge(t, f, tb.a, "AAA")
	fillForge(t, f, tb.b, "BBB")
	var found string
	err := e.StoreEnv().Do(tb.a, false, func(q *store.Q) error {
		// forge_repositories WHERE base_id = ? AND id = ?, with the predicate removed.
		return q.QueryRow(`SELECT id FROM forge_repositories WHERE id = ?`, "rep_BBB").Scan(&found)
	})
	if err != nil || found != "rep_BBB" {
		t.Fatalf("the mutant should find B's repository from A (it is the leak the suite exists to catch): %q %v", found, err)
	}
	if learned, _ := askAcross(f, tb.a, "BBB"); len(learned) != 0 {
		t.Fatalf("the real store learned %v", learned)
	}
}

// With PostgreSQL, the application role the policies bind sees nothing outside a scoped transaction, and a write for
// another Organization from inside one is refused, for the Git hosting tables too.
func TestGitHostingTablesUnderTheApplicationRole(t *testing.T) {
	if !testdb.Postgres() {
		t.Skip("row-level security is PostgreSQL's: set " + testdb.EnvVar)
	}
	addr := testdb.New(t)
	e := openMulti(t, addr, newClock())
	tb := newTwoBases(t, e)
	f := e.ForgeRows()
	fillForge(t, f, tb.a, "AAA")
	fillForge(t, f, tb.b, "BBB")
	app := appRole(t, e, addr)
	env := &store.Env{DB: store.SQLConn{DB: app, PG: true}, PG: true}
	af := store.NewForge(env)
	// The store works as the restricted role, and each Organization still sees its own.
	if r, err := af.RepositoryByPath(tb.a, "con_AAA", "ops/web"); err != nil || r.ID != "rep_AAA" {
		t.Fatalf("as the application role: %+v %v", r, err)
	}
	if _, err := af.Repository(tb.a, "rep_BBB"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("as the application role A read B's repository: %v", err)
	}
	for _, table := range []string{"forge_connections", "forge_repositories", "forge_events", "forge_deliveries", "outside_hooks", "repo_aliases", "repo_trash", "ssh_keys"} {
		var n int
		if err := env.DB.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: %d rows are visible to a connection that set no Organization (%v)", table, n, err)
		}
		err := env.Do(tb.a, false, func(q *store.Q) error {
			if err := q.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); err != nil {
				return err
			}
			if n != 1 && table != "forge_repositories" && table != "repo_aliases" {
				t.Errorf("%s: an unscoped count inside A's transaction is %d, A has 1", table, n)
			}
			if table == "forge_repositories" && n != 2 {
				t.Errorf("%s: an unscoped count inside A's transaction is %d, A has 2", table, n)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// A write that names B, from inside A's transaction, is refused.
	err := env.Do(tb.a, true, func(q *store.Q) error {
		_, err := q.Exec(`INSERT INTO ssh_keys(base_id, id, kind, name, key_type, public, fingerprint) VALUES(?,?,?,?,?,?,?)`,
			string(tb.b.ID()), "planted", "user", "x", "ssh-ed25519", "k", "SHA256:planted")
		return err
	})
	if err == nil {
		t.Error("a key was planted into B from inside A's transaction")
	}
}

// The Runners' identities and the limits of one Organization are not another's, and the same secret hashes can exist in
// two Organizations without one being the other.
func TestRunnerIdentitiesAndLimitsAreSeparateInEachOrganization(t *testing.T) {
	e := openMulti(t, testdb.New(t), newClock())
	tb := newTwoBases(t, e)
	ra, lim := e.wall.runners, store.NewLimits(e.StoreEnv())
	for _, c := range []struct {
		sc     store.Scope
		canary string
	}{{tb.a, "AAA"}, {tb.b, "BBB"}} {
		// The same hash (the same join secret, by chance or by theft) is a token of each Organization on its own.
		if err := ra.CreateJoinToken(c.sc, "samehash", store.JoinTokenRow{ID: "join_" + c.canary, Pool: "default", MaxUses: 1, CreatedBy: "ada", CreatedAt: 1, ExpiresAt: 1 << 40}); err != nil {
			t.Fatalf("join token in %s: %v", c.canary, err)
		}
	}
	mint := func(canary string) func(store.JoinTokenRow) (store.RunnerIdentityRow, error) {
		return func(t store.JoinTokenRow) (store.RunnerIdentityRow, error) {
			return store.RunnerIdentityRow{ID: "rnr_" + canary, Name: canary, Pool: t.Pool, PublicKey: "key-" + canary, JoinToken: t.ID, EnrolledAt: 2, KeyCreatedAt: 2}, nil
		}
	}
	if id, err := ra.Enrol(tb.a, "samehash", 5, mint("AAA")); err != nil || id.JoinToken != "join_AAA" {
		t.Fatalf("enrolling in A: %+v %v", id, err)
	}
	// A's token is used up and says so only to A; B's is untouched.
	if _, err := ra.Enrol(tb.a, "samehash", 6, mint("AA2")); !errors.Is(err, store.ErrJoinToken) {
		t.Errorf("A's used-up token: %v", err)
	}
	if _, err := ra.Enrol(tb.c, "samehash", 6, mint("CCC")); !errors.Is(err, store.ErrJoinToken) {
		t.Errorf("a token in the empty Organization: %v", err)
	}
	if id, err := ra.Enrol(tb.b, "samehash", 7, mint("BBB")); err != nil || id.JoinToken != "join_BBB" {
		t.Fatalf("enrolling in B: %+v %v", id, err)
	}
	for _, c := range []struct {
		sc    store.Scope
		other string
	}{{tb.a, "rnr_BBB"}, {tb.b, "rnr_AAA"}, {tb.c, "rnr_AAA"}} {
		if _, err := ra.Identity(c.sc, c.other); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("reading %s from another Organization: %v", c.other, err)
		}
		if ok, _ := ra.IsEnrolled(c.sc, c.other); ok {
			t.Errorf("%s is enrolled in another Organization", c.other)
		}
		if err := ra.RevokeIdentity(c.sc, c.other, "x", "y", 9); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("revoking %s from another Organization: %v", c.other, err)
		}
	}
	// An access token (the same hash in both) belongs to the runner of the Organization that gave it.
	for _, c := range []struct {
		sc     store.Scope
		canary string
	}{{tb.a, "AAA"}, {tb.b, "BBB"}} {
		if err := ra.IssueAccessToken(c.sc, "rnr_"+c.canary+"/a1", 1<<40, "tokhash", "rnr_"+c.canary, 1<<40, 10); err != nil {
			t.Fatalf("access token in %s: %v", c.canary, err)
		}
		if got, err := ra.RunnerOfAccessToken(c.sc, "tokhash", 11); err != nil || got != "rnr_"+c.canary {
			t.Errorf("the access token of %s: %q %v", c.canary, got, err)
		}
	}
	if _, err := ra.RunnerOfAccessToken(tb.c, "tokhash", 11); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("an access token in the empty Organization: %v", err)
	}
	// The same assertion id is used once in each Organization, and twice in none.
	if err := ra.IssueAccessToken(tb.a, "rnr_AAA/a1", 1<<40, "t2", "rnr_AAA", 1<<40, 12); !errors.Is(err, store.ErrReplayed) {
		t.Errorf("a replayed assertion: %v", err)
	}
	// Limits: each Organization has its own; none is the default.
	if err := lim.Set(tb.a, store.BaseLimits{Weight: 4, MaxRunning: 2, MaxRepos: 1}, "op", 1); err != nil {
		t.Fatal(err)
	}
	if v, err := lim.Of(tb.a); err != nil || v.Weight != 4 || v.MaxRepos != 1 {
		t.Errorf("A's limits: %+v %v", v, err)
	}
	if v, err := lim.Of(tb.b); err != nil || v.Weight != 1 || v.MaxRepos != 0 {
		t.Errorf("B's limits are the defaults: %+v %v", v, err)
	}
	// A's ceiling on repositories counts A's repositories only.
	f := e.ForgeRows()
	fillForge(t, f, tb.a, "AAA") // two repositories: the ceiling of one is already reached
	fillForge(t, f, tb.b, "BBB")
	if _, err := f.RepositoryRoom(tb.a); !errors.Is(err, store.ErrRepositoryCeiling) {
		t.Errorf("A is at its ceiling: %v", err)
	}
	if _, err := f.RepositoryRoom(tb.b); err != nil {
		t.Errorf("B has no ceiling: %v", err)
	}
	if _, err := f.RepositoryRoom(tb.c); err != nil {
		t.Errorf("the empty Organization has no ceiling: %v", err)
	}
}

// The contraction of the Git hosting and Runner identity keys runs on a database at the current schema, keeps its rows,
// and refuses a table whose columns it does not know instead of dropping what it would not copy.
func TestContractGitKeysChecksTheColumnsItRebuilds(t *testing.T) {
	addr := testdb.New(t)
	e := mustOpenAs(t, addr, newClock(), 0, &syncBuffer{})
	ctx := context.Background()
	if err := e.ForgeRows().CreateConnection(e.LiveScope(), store.ConnectionRow{ID: "con_x", Name: "launchway", Kind: "launchway", Enabled: true, CreatedAt: 1, UpdatedAt: 1, AuthKind: "token"}); err != nil {
		t.Fatal(err)
	}
	// A column the contraction does not know: refused, and nothing was rebuilt.
	if _, err := e.db.Exec(`ALTER TABLE ssh_keys ADD COLUMN surprise TEXT NOT NULL DEFAULT ''`); err != nil {
		t.Fatal(err)
	}
	err := e.StoreEnv().ContractGitKeys(ctx, schemaWallGit)
	if err == nil || !strings.Contains(err.Error(), "surprise") {
		t.Fatalf("a table with an unknown column was rebuilt: %v", err)
	}
	if ok, _ := e.StoreEnv().GitKeysAreComposite(); ok {
		t.Fatal("the contraction recorded itself after refusing")
	}
	if n := scalar(t, e, `SELECT count(*) FROM forge_connections`); n != 1 {
		t.Fatalf("rows after the refusal: %d", n)
	}
	if _, err := e.db.Exec(`ALTER TABLE ssh_keys DROP COLUMN surprise`); err != nil {
		t.Fatal(err)
	}
	if err := e.StoreEnv().ContractGitKeys(ctx, schemaWallGit); err != nil {
		t.Fatalf("the contraction at the current schema: %v", err)
	}
	if n := scalar(t, e, `SELECT count(*) FROM forge_connections`); n != 1 {
		t.Fatalf("rows after the contraction: %d", n)
	}
}
