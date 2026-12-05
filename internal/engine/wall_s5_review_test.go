package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/blobstore"
	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// The bytes of an Organization's caches are under bases/<id>/caches/ (the default Organization's stay under caches/), and
// the stray sweep of one Organization lists its own prefix only: it never deletes another's.
func TestCacheBytesOfAnotherOrganizationAreUnderItsOwnPrefixAndNeverSweptByTheDefaultOne(t *testing.T) {
	clk := newClock()
	e, err := Open(Options{Database: testdb.NewWalled(t), LeaseTTL: ttl, Now: clk.Now, Artifacts: ArtifactOptions{Choice: StoreDatabase}, MultiBase: true, WallWithoutPolicies: !testdb.WallPolicies()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	d := e.ArtifactOptions().Store.(*blobstore.Database)
	b, err := e.Bases().CreateBase(context.Background(), store.NewBase{Handle: "bravo", Host: "bravo.example.test", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	sc, err := e.Bases().ServiceScope(context.Background(), b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.cacheKeyPrefix(e.scope0()); got != "caches/" {
		t.Errorf("the default Organization's prefix is %q", got)
	}
	prefix := e.cacheKeyPrefix(sc)
	if prefix != "bases/"+string(sc.ID())+"/caches/" {
		t.Fatalf("another Organization's prefix is %q", prefix)
	}
	ctx := context.Background()
	live := prefix + "cch-live"
	for _, k := range []string{live, prefix + "orphan", "caches/orphan-default"} {
		if err := putSmall(ctx, d, k, []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	err = e.cacheDo(sc, true, func(ct *store.CacheTx) error {
		return ct.Insert(store.CacheRow{ID: "cch-live", Project: "web", Scope: "default", Name: "deps", Key: "k", Platform: "linux/amd64", BlobKey: live,
			Store: "database", Bytes: 1, Status: cacheKept, Generation: 1, Parts: "[]", CreatedAt: 1, LastUsedAt: 1, BornAt: 1})
	})
	if err != nil {
		t.Fatal(err)
	}
	advanceClock(t, e, clk, strayGrace+time.Hour)
	// The sweep of the default Organization alone never touches the other's prefix.
	for i := 0; i < 3; i++ {
		e.collectCacheStrays(ctx, e.scope0())
	}
	if _, err := d.Stat(ctx, "caches/orphan-default"); !errors.Is(err, blobstore.ErrNotFound) {
		t.Errorf("the default Organization's own orphan is still there: %v", err)
	}
	for _, k := range []string{live, prefix + "orphan"} {
		if _, err := d.Stat(ctx, k); err != nil {
			t.Errorf("the default Organization's sweep deleted %s: %v", k, err)
		}
	}
	// Its own sweep removes its orphan and keeps what an entry refers to.
	for i := 0; i < 3; i++ {
		e.collectCacheStrays(ctx, sc)
	}
	if _, err := d.Stat(ctx, prefix+"orphan"); !errors.Is(err, blobstore.ErrNotFound) {
		t.Errorf("its own orphan is still there: %v", err)
	}
	if _, err := d.Stat(ctx, live); err != nil {
		t.Errorf("its own sweep deleted the bytes of a live entry: %v", err)
	}
}

// Over its quota, A evicts A's entries: B's entry of the same project name and the same age survives, and so does B's charge.
func TestEvictionForOneOrganizationNeverEndsAnotherOrganizationsEntry(t *testing.T) {
	e := openWalled(t, newClock())
	tb := newTwoBases(t, e)
	for _, sc := range []store.Scope{tb.a, tb.b} {
		fillRunnersCaches(t, e, sc, string(sc.ID()))
	}
	// A reserves more room than its quota holds: its own entry must go; B's must not.
	err := e.cacheDo(tb.a, true, func(ct *store.CacheTx) error {
		evicted, _, fits, err := reserveCacheBytes(ct, "web", 950, 1000, 5)
		if err != nil || !fits || evicted != 1 {
			t.Errorf("A's reservation: evicted %d fits %v %v", evicted, fits, err)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, e, `SELECT count(*) FROM caches WHERE base_id = '`+string(tb.a.ID())+`' AND status = 'ended'`); n != 1 {
		t.Errorf("A's entries ended: %d", n)
	}
	if n := scalar(t, e, `SELECT count(*) FROM caches WHERE base_id = '`+string(tb.b.ID())+`' AND status = 'kept'`); n != 1 {
		t.Errorf("B's entries kept after A's eviction: %d", n)
	}
	if n := scalar(t, e, `SELECT bytes FROM cache_usage WHERE base_id = '`+string(tb.b.ID())+`' AND project = 'web'`); n != 100 {
		t.Errorf("B's charge after A's eviction: %d", n)
	}
	// And the victim query itself, asked by the control, finds nothing.
	err = e.cacheDo(tb.c, false, func(ct *store.CacheTx) error {
		if id, found, err := ct.Victim("web", cacheKept, cacheScopeDefault); err != nil || found {
			t.Errorf("the control found a victim %q: %v", id, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
