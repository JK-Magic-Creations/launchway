package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// The wall, stage S5 (schema 90): the Runners' roster and the build caches belong to one Organization. Two Organizations
// hold a runner of the same id, a cache entry of the same id, and a project of the same name; a third, with nothing in it,
// is the control.

func fillRunnersCaches(t *testing.T, e *Engine, sc store.Scope, canary string) {
	t.Helper()
	r := e.wall.roster
	if err := r.Touch(sc, store.RosterIdentity, store.RosterRow{ID: "rnr-same", Name: "runner " + canary, Executor: "host", Version: "v-" + canary, LastSeen: 1000,
		Pool: "pool-" + canary, Features: "images", Kind: "build", Auth: "identity", Labels: "gpu", Accept: "{}", OS: "linux", Arch: "amd64"}, false); err != nil {
		t.Fatalf("a runner of %s: %v", canary, err)
	}
	err := e.cacheDo(sc, true, func(ct *store.CacheTx) error {
		if err := ct.LockUsage("web"); err != nil {
			return err
		}
		if ok, err := ct.Charge("web", 100, 1000); err != nil || !ok {
			t.Fatalf("a charge in %s: %v %v", canary, ok, err)
		}
		if err := ct.Insert(store.CacheRow{ID: "cch-same", Project: "web", Scope: "default", Name: "deps", Key: "k-" + canary, Platform: "linux/amd64",
			BlobKey: "caches/cch-same", Store: "database", SHA256: "sha-" + canary, Bytes: 100, Status: cacheKept, Generation: 1, Parts: "[]", CreatedAt: 1, LastUsedAt: 1, BornAt: 1}); err != nil {
			return err
		}
		return ct.SetPolicy("", store.CachePolicyRow{Enabled: true, MaxProject: 5000, MaxEntry: 500, IdleDays: 3, MaxAgeDays: 7, UpdatedAt: 1, UpdatedBy: canary})
	})
	if err != nil {
		t.Fatalf("caches of %s: %v", canary, err)
	}
}

func TestTheRosterAndCachesOfOneOrganizationAreNotReachableFromAnother(t *testing.T) {
	e := openMulti(t, testdb.New(t), newClock())
	tb := newTwoBases(t, e)
	fillRunnersCaches(t, e, tb.a, "AAA")
	fillRunnersCaches(t, e, tb.b, "BBB")
	r := e.wall.roster

	// Each Organization sees its own runner and no other.
	for _, c := range []struct {
		sc   store.Scope
		want string
	}{{tb.a, "runner AAA"}, {tb.b, "runner BBB"}} {
		list, err := r.List(c.sc, true)
		if err != nil || len(list) != 1 || list[0].Name != c.want || list[0].ID != "rnr-same" {
			t.Errorf("the roster of %s: %+v %v", c.want, list, err)
		}
		live, err := r.Live(c.sc, 0)
		if err != nil || len(live) != 1 || live[0].Name != c.want {
			t.Errorf("the live runners of %s: %+v %v", c.want, live, err)
		}
		if n, err := r.CountWithFeature(c.sc, 0, "images", "images %", "% images%"); err != nil || n != 1 {
			t.Errorf("runners that build images in %s: %d %v", c.want, n, err)
		}
		if counts, err := r.PoolCounts(c.sc, 0); err != nil || len(counts) != 1 {
			t.Errorf("pools of %s: %v %v", c.want, counts, err)
		}
	}
	if list, err := r.List(tb.c, true); err != nil || len(list) != 0 {
		t.Errorf("the empty control's roster: %+v %v", list, err)
	}
	if live, _ := r.Live(tb.c, 0); len(live) != 0 {
		t.Errorf("the control sees live runners: %+v", live)
	}
	// Forgetting, reviving, seeing: only the Organization's own.
	if err := r.Do(tb.c, true, func(t *store.RosterTx) error {
		if err := t.Forget("rnr-same"); err != nil {
			return err
		}
		if n, err := t.ForgetBefore(1 << 50); err != nil || n != 0 {
			return errors.New("the control forgot runners that are not its own")
		}
		if err := t.Revive(5000, 0); err != nil {
			return err
		}
		return t.Seen("rnr-same", 9000, 9001)
	}); err != nil {
		t.Fatal(err)
	}
	for _, sc := range []store.Scope{tb.a, tb.b} {
		if list, _ := r.List(sc, true); len(list) != 1 || list[0].LastSeen != 1000 {
			t.Errorf("the control changed a roster: %+v", list)
		}
	}
	if err := r.Do(tb.a, true, func(t *store.RosterTx) error { return t.Forget("rnr-same") }); err != nil {
		t.Fatal(err)
	}
	if list, _ := r.List(tb.a, true); len(list) != 0 {
		t.Errorf("A did not forget its runner: %+v", list)
	}
	if list, _ := r.List(tb.b, true); len(list) != 1 {
		t.Errorf("A's forgetting took B's runner: %+v", list)
	}
	// The same key twice in one Organization is one runner (an upsert), in two it is two rows.
	if n := scalar(t, e, `SELECT count(*) FROM runners WHERE id = 'rnr-same'`); n != 1 {
		t.Errorf("rows of that runner after A forgot its own: %d", n)
	}

	// Caches: the same entry id in two Organizations are two entries; the control finds neither.
	for _, c := range []struct {
		sc     store.Scope
		canary string
	}{{tb.a, "AAA"}, {tb.b, "BBB"}} {
		err := e.cacheDo(c.sc, false, func(ct *store.CacheTx) error {
			row, err := ct.Row("cch-same")
			if err != nil || row.Key != "k-"+c.canary {
				t.Errorf("the entry of %s: %+v %v", c.canary, row, err)
			}
			h, err := ct.Find(store.CacheFind{Project: "web", Scope: "default", Pipeline: "", Name: "deps", Platform: "linux/amd64", Store: "database", WriteScope: "default", Status: cacheKept})
			if err != nil || h.SHA256 != "sha-"+c.canary {
				t.Errorf("a restore in %s: %+v %v", c.canary, h, err)
			}
			list, err := ct.List("web", cacheKept, cacheUploading)
			if err != nil || len(list) != 1 {
				t.Errorf("the list of %s: %+v %v", c.canary, list, err)
			}
			if n, err := ct.Usage("web"); err != nil || n != 100 {
				t.Errorf("the charge of %s: %d %v", c.canary, n, err)
			}
			if used, err := ct.KeyInUse("caches/cch-same"); err != nil || !used {
				t.Errorf("the blob key of %s: %v %v", c.canary, used, err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	err := e.cacheDo(tb.c, false, func(ct *store.CacheTx) error {
		if _, err := ct.Row("cch-same"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("the control found an entry: %v", err)
		}
		if _, err := ct.Find(store.CacheFind{Project: "web", Scope: "default", Name: "deps", Platform: "linux/amd64", Store: "database", WriteScope: "default", Status: cacheKept}); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("the control restored an entry: %v", err)
		}
		if list, _ := ct.List("web", cacheKept, cacheUploading); len(list) != 0 {
			t.Errorf("the control lists entries: %+v", list)
		}
		if n, _ := ct.Usage("web"); n != 0 {
			t.Errorf("the control's charge: %d", n)
		}
		if used, _ := ct.KeyInUse("caches/cch-same"); used {
			t.Error("the control's pruner would keep a key that is another Organization's")
		}
		if _, ok, _ := ct.ReadPolicy("", true); ok {
			t.Error("the control has a policy of its own that it never set")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// What the control does to an entry id it does not have changes nothing anywhere.
	err = e.cacheDo(tb.c, true, func(ct *store.CacheTx) error {
		if _, ok, err := ct.End("cch-same", cacheKept, cacheEnded, "x", 5); err != nil || ok {
			t.Errorf("the control ended an entry: %v %v", ok, err)
		}
		if ok, err := ct.Use("cch-same", cacheKept, 5, true); err != nil || ok {
			t.Errorf("the control used an entry: %v %v", ok, err)
		}
		if ok, err := ct.Commit("cch-same", cacheKept, cacheEnded, 5); err != nil || ok {
			t.Errorf("the control committed an entry: %v %v", ok, err)
		}
		if err := ct.Touched("cch-same", 99); err != nil {
			return err
		}
		return ct.ClearPolicy("")
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, e, `SELECT count(*) FROM caches WHERE status = 'kept' AND last_used_at = 1`); n != 2 {
		t.Errorf("the control changed entries: %d untouched of 2", n)
	}
	// A ends its entry (and gives the bytes back to A's project); B's entry and B's charge are untouched.
	pruneIdle(t, e, tb.a)
	if n := scalar(t, e, `SELECT count(*) FROM caches WHERE base_id = '`+string(tb.a.ID())+`' AND status = 'ended'`); n != 1 {
		t.Errorf("A's entries ended by A's pruner: %d", n)
	}
	if n := scalar(t, e, `SELECT count(*) FROM caches WHERE base_id = '`+string(tb.b.ID())+`' AND status = 'kept'`); n != 1 {
		t.Errorf("B's entries after A's pruner: %d", n)
	}
	if n := scalar(t, e, `SELECT bytes FROM cache_usage WHERE base_id = '`+string(tb.b.ID())+`' AND project = 'web'`); n != 100 {
		t.Errorf("B's charge after A's pruner: %d", n)
	}
	// A policy of the Organization's own is read back by that Organization only.
	pa, pb := mustPolicy(t, e, tb.a), mustPolicy(t, e, tb.b)
	if pa.updatedBy != "AAA" || pb.updatedBy != "BBB" {
		t.Errorf("policies: A %+v B %+v", pa, pb)
	}
	if _, _, err := e.SetCachePolicyOf(tb.a, "", CachePolicy{Enabled: true, MaxProjectGiB: 1, MaxEntryGiB: 1, IdleDays: 5, MaxAgeDays: 7}, "ada"); err != nil {
		t.Fatal(err)
	}
	if v, _ := e.CachePolicyInstallationOf(tb.b); v.IdleDays == 5 {
		t.Error("A's policy change reached B")
	}
	if v, _ := e.CachePolicyInstallationOf(tb.c); v.Source != "default" {
		t.Errorf("the control's policy: %+v", v)
	}
	// The list of caches: one entry each, never the other's.
	if l, err := e.CachesOf(tb.b, "web"); err != nil || len(l.Entries) != 1 || l.Entries[0].Key != "k-BBB" {
		t.Errorf("B's caches: %+v %v", l, err)
	}
	if l, err := e.CachesOf(tb.c, "web"); err != nil || len(l.Entries) != 0 {
		t.Errorf("the control's caches: %+v %v", l, err)
	}
	// Deleting by id or name from another Organization answers as a missing entry does.
	_, errOther := e.DeleteCachesOf(tb.c, "web", "cch-same", "", "ada")
	_, errNone := e.DeleteCachesOf(tb.c, "web", "cch-nowhere", "", "ada")
	if errOther == nil || errNone == nil || strings.ReplaceAll(errOther.Error(), "cch-same", "ID") != strings.ReplaceAll(errNone.Error(), "cch-nowhere", "ID") {
		t.Errorf("deleting another Organization's entry: %v; one that is nowhere: %v", errOther, errNone)
	}
	_, errName := e.DeleteCachesOf(tb.c, "web", "", "deps", "ada")
	_, errNameNone := e.DeleteCachesOf(tb.c, "web", "", "nothing", "ada")
	if errName == nil || errNameNone == nil || strings.ReplaceAll(errName.Error(), "deps", "N") != strings.ReplaceAll(errNameNone.Error(), "nothing", "N") {
		t.Errorf("deleting by name another Organization's cache: %v; one that is nowhere: %v", errName, errNameNone)
	}
	if n := scalar(t, e, `SELECT count(*) FROM caches WHERE status = 'kept'`); n < 1 {
		t.Errorf("entries after a stranger's deletes: %d", n)
	}
	if res, err := e.DeleteCachesOf(tb.b, "web", "cch-same", "", "ada"); err != nil || res.Ended != 1 {
		t.Errorf("B deleting its own entry: %+v %v", res, err)
	}
	err = e.cacheDo(tb.b, false, func(ct *store.CacheTx) error {
		if n, err := ct.Usage("web"); err != nil || n != 0 {
			t.Errorf("B's charge after B deleted its entry: %d %v", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// pruneIdle runs the pruner of one Organization over entries that are idle for it.
func pruneIdle(t *testing.T, e *Engine, sc store.Scope) {
	t.Helper()
	// An entry idle for longer than the Organization's policy says (3 days) is ended by that Organization's pruner only.
	if err := e.expireCaches(sc, 1000*24*3600*1000); err != nil {
		t.Fatal(err)
	}
	if err := e.trimCaches(sc); err != nil {
		t.Fatal(err)
	}
}

func mustPolicy(t *testing.T, e *Engine, sc store.Scope) cacheLimits {
	t.Helper()
	l, err := e.cacheLimitsOf(sc, "web")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// The contraction of the keys of these tables runs, keeps its rows, records itself and refuses a column it does not know.
func TestContractRunnersCachesKeysChecksTheColumnsItRebuilds(t *testing.T) {
	e := mustOpenAs(t, testdb.New(t), newClock(), 0, &syncBuffer{})
	ctx := context.Background()
	sc := e.LiveScope()
	fillRunnersCaches(t, e, sc, "AAA")
	if _, err := e.db.Exec(`ALTER TABLE caches ADD COLUMN surprise TEXT NOT NULL DEFAULT ''`); err != nil {
		t.Fatal(err)
	}
	if err := e.StoreEnv().ContractRunnersCachesKeys(ctx, schemaWallRunnersCaches); err == nil || !strings.Contains(err.Error(), "surprise") {
		t.Fatalf("a table with an unknown column was rebuilt: %v", err)
	}
	if ok, _ := e.StoreEnv().RunnersCachesKeysAreComposite(); ok {
		t.Fatal("the contraction recorded itself after refusing")
	}
	if n := scalar(t, e, `SELECT count(*) FROM caches`); n != 1 {
		t.Fatalf("rows after the refusal: %d", n)
	}
	if _, err := e.db.Exec(`ALTER TABLE caches DROP COLUMN surprise`); err != nil {
		t.Fatal(err)
	}
	if err := e.StoreEnv().ContractRunnersCachesKeys(ctx, schemaWallRunnersCaches); err != nil {
		t.Fatalf("the contraction at the current schema: %v", err)
	}
	for table, want := range map[string]int{"runners": 1, "caches": 1, "cache_usage": 1, "cache_policy": 1} {
		if n := scalar(t, e, `SELECT count(*) FROM `+table+` WHERE base_id = 'bs_default'`); n != want {
			t.Errorf("%s after the contraction: %d rows in the default Organization, want %d", table, n, want)
		}
	}
	// The statements still work on the rebuilt tables, and the keys still say what they said: one entry per key and
	// generation among those that are uploading or kept, and one roster row per runner.
	err := e.cacheDo(sc, true, func(ct *store.CacheTx) error {
		dup := store.CacheRow{ID: "cch-2", Project: "web", Scope: "default", Name: "deps", Key: "k-AAA", Platform: "linux/amd64", BlobKey: "caches/cch-2", Store: "database",
			Bytes: 1, Status: cacheKept, Generation: 1, Parts: "[]"}
		if err := ct.Insert(dup); err == nil {
			t.Error("a second entry of the same key and generation after the contraction")
		}
		return nil
	})
	if err != nil && !isConflict(err) {
		t.Logf("the failed insert aborted its transaction, as expected: %v", err)
	}
	err = e.cacheDo(sc, true, func(ct *store.CacheTx) error {
		dup := store.CacheRow{ID: "cch-3", Project: "web", Scope: "default", Name: "deps", Key: "k-AAA", Platform: "linux/amd64", BlobKey: "caches/cch-3", Store: "database",
			Bytes: 1, Status: cacheKept, Generation: 2, Parts: "[]"}
		return ct.Insert(dup)
	})
	if err != nil {
		t.Errorf("the next generation of the key after the contraction: %v", err)
	}
	if err := e.wall.roster.Touch(sc, store.RosterIdentity, store.RosterRow{ID: "rnr-same", Name: "again", LastSeen: 2000}, false); err != nil {
		t.Errorf("the roster after the contraction: %v", err)
	}
	if n := scalar(t, e, `SELECT count(*) FROM runners`); n != 1 {
		t.Errorf("the roster has %d rows after a second touch of one runner", n)
	}
	if err := e.StoreEnv().ContractRunnersCachesKeys(ctx, schemaWallRunnersCaches); err != nil {
		t.Fatal(err)
	}
	if info, err := e.Schema(ctx); err != nil || info.Minimum != schemaWallRunnersCaches {
		t.Errorf("the lowest schema a build may run against after the contraction: %+v %v", info, err)
	}
}

// Rows written by a database at schema 89 (no base_id on the caches) land in the default Organization when it is upgraded to 90,
// with an older server's statements still working beside the new columns.
func TestUpgradeFromSchema89KeepsRunnersAndCachesInTheDefaultOrganization(t *testing.T) {
	addr := testdb.New(t)
	clk := newClock()
	old := mustOpenAs(t, addr, clk, schemaWallRestOfGit, &syncBuffer{})
	for _, q := range []string{
		`INSERT INTO runners(id, name, executor, version, last_seen) VALUES('rnr-old','old','host','v1',5)`,
		`INSERT INTO caches(id, project, scope, name, key, platform, blob_key, status) VALUES('cch-old','web','default','deps','k','linux/amd64','caches/cch-old','kept')`,
		`INSERT INTO cache_usage(project, bytes) VALUES('web', 10)`,
		`INSERT INTO cache_policy(project, enabled, max_project_bytes) VALUES('web', 1, 99)`,
	} {
		if _, err := old.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	old.Close()
	cur := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	for _, table := range []string{"runners", "caches", "cache_usage", "cache_policy"} {
		if n := scalar(t, cur, `SELECT count(*) FROM `+table+` WHERE base_id = 'bs_default'`); n != 1 {
			t.Errorf("%s after the upgrade: %d rows in the default Organization", table, n)
		}
	}
	sc := cur.LiveScope()
	if r, err := cur.cacheRowOf(sc, "cch-old"); err != nil || r.Name != "deps" {
		t.Errorf("an old cache entry: %+v %v", r, err)
	}
	if list, err := cur.wall.roster.List(sc, true); err != nil || len(list) != 1 || list[0].Name != "old" {
		t.Errorf("an old runner: %+v %v", list, err)
	}
	if l, err := cur.cacheLimitsOf(sc, "web"); err != nil || l.maxProject != 99 {
		t.Errorf("an old policy: %+v %v", l, err)
	}
	// An older server's statements (no base_id) still work against the upgraded tables.
	for _, q := range []string{
		`INSERT INTO runners(id, name, executor, version, last_seen) VALUES('rnr-old2','old2','host','v1',5) ON CONFLICT(id) DO UPDATE SET last_seen = excluded.last_seen`,
		`INSERT INTO caches(id, project, scope, name, key, platform, blob_key, status) VALUES('cch-old2','web','default','deps','k2','linux/amd64','caches/cch-old2','kept')`,
		`INSERT INTO cache_usage(project, bytes) VALUES('api', 0) ON CONFLICT(project) DO NOTHING`,
		`UPDATE cache_usage SET bytes = bytes + 1 WHERE project = 'web'`,
		`INSERT INTO cache_policy(project, enabled) VALUES('api', 1) ON CONFLICT(project) DO UPDATE SET enabled = excluded.enabled`,
	} {
		if _, err := cur.db.Exec(q); err != nil {
			t.Errorf("a statement of the build of schema 89 against schema 90: %s: %v", q, err)
		}
	}
}

// An idle poll writes nothing to the roster when it tells the same facts within the interval, and writes again when a fact
// changes, when the interval has gone by, and after the runner was forgotten.
func TestAnIdlePollWritesTheRosterOnlyWhenSomethingChanged(t *testing.T) {
	clk := newClock()
	e := mustOpenAs(t, testdb.New(t), clk, 0, &syncBuffer{})
	r := RunnerInfo{ID: "rnr-poll", Name: "poller", Pool: DefaultPool}
	seen := func() int { return scalar(t, e, `SELECT last_seen FROM runners WHERE id = 'rnr-poll'`) }
	e.touchRunner(r)
	first := seen()
	clk.Add(time.Second)
	e.touchRunner(r)
	if seen() != first {
		t.Error("a second poll within the interval wrote the roster")
	}
	r.Name = "renamed"
	e.touchRunner(r)
	if seen() == first {
		t.Error("a changed name was not written")
	}
	again := seen()
	clk.Add(seenEvery + time.Second)
	e.touchRunner(r)
	if seen() == again {
		t.Error("a poll after the interval did not refresh last_seen")
	}
	if err := e.RunnerLeft("rnr-poll"); err != nil {
		t.Fatal(err)
	}
	e.touchRunner(r)
	if n := scalar(t, e, `SELECT count(*) FROM runners WHERE id = 'rnr-poll'`); n != 1 {
		t.Errorf("a runner that left and polled again is in the roster %d times", n)
	}
}
