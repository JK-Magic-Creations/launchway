package engine

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/blobstore"
	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// The lease join names the default Organization's roster. Another Organization has a FRESH runner of the same id as the default
// Organization's holder, whose own row is stale: the holder is gone as far as the default Organization's runs go, and the other
// Organization's runner must not make it look alive (nor the other way round: below).
func TestTheLeaseJoinUsesTheDefaultOrganizationsRosterRowOfAHoldersID(t *testing.T) {
	clk := newClock()
	e := openWalled(t, clk)
	tb := newTwoBases(t, e)
	run := create(t, e, linear, Trigger{Event: "manual"})
	if _, err := e.db.Exec(`UPDATE runs SET runner = 'holder' WHERE id = ?`, run); err != nil {
		t.Fatal(err)
	}
	now := clk.Now()
	touch := func(sc store.Scope, seen time.Time) {
		if err := e.wall.roster.Touch(sc, store.RosterIdentity, store.RosterRow{ID: "holder", Name: "h", LastSeen: seen.UnixMilli(), Kind: "build", Pool: DefaultPool}, false); err != nil {
			t.Fatal(err)
		}
	}
	candidates := func() int {
		var n int
		err := e.rosterRead(e.LiveScope(), func(rd rosterReader) error {
			c, err := e.leaseCandidates(rd, RunnerInfo{Scope: testScope, ID: "other", Pool: DefaultPool}, clk.Now(), false, "", nil)
			n = len(c)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	// The default Organization's holder is alive; another Organization's runner of that id is long gone: the run stays held.
	touch(e.scope0(), now)
	touch(tb.a, now.Add(-time.Hour))
	if n := candidates(); n != 0 {
		t.Errorf("a run held by a live runner of the default Organization is open to another runner (%d candidates): the join read another Organization's row", n)
	}
	// The default Organization's holder is gone; another Organization's runner of that id is fresh: the run is open.
	touch(e.scope0(), now.Add(-time.Hour))
	touch(tb.a, now)
	if n := candidates(); n != 1 {
		t.Errorf("a run held by a runner of the default Organization that is gone is not open to another runner (%d candidates): another Organization's fresh runner of that id kept it", n)
	}
}

// spyReader records the plan of every query it runs, with sequential scans off so that the small test tables do not hide the key.
type spyReader struct {
	tx    *txx
	plans []string
	t     *testing.T
}

func (s *spyReader) Query(q string, args ...any) (*sql.Rows, error) {
	rows, err := s.tx.Query("EXPLAIN "+q, args...)
	if err != nil {
		s.t.Fatal(err)
	}
	var plan strings.Builder
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			s.t.Fatal(err)
		}
		plan.WriteString(l + "\n")
	}
	rows.Close()
	s.plans = append(s.plans, plan.String())
	return s.tx.Query(q, args...)
}
func (s *spyReader) QueryRow(q string, args ...any) *rowx { return s.tx.QueryRow(q, args...) }

// After the contraction the roster's key is (base_id, id): the SQL leaseCandidates really builds uses that key for the roster.
func TestTheLeaseQueryJoinUsesTheRostersKey(t *testing.T) {
	if !testdb.Postgres() {
		t.Skip("EXPLAIN of the key is PostgreSQL's: set " + testdb.EnvVar)
	}
	e := openWalled(t, newClock())
	tx, err := e.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`SET LOCAL enable_seqscan = off`); err != nil {
		t.Fatal(err)
	}
	spy := &spyReader{tx: tx, t: t}
	_, err = e.leaseCandidates(spy, RunnerInfo{Scope: testScope, ID: "r", Pool: DefaultPool}, time.Now(), false, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(spy.plans) != 1 {
		t.Fatalf("leaseCandidates ran %d queries", len(spy.plans))
	}
	if p := spy.plans[0]; !strings.Contains(p, "runners_pkey") || !strings.Contains(p, "base_id = 'bs_default'") {
		t.Errorf("the lease query does not use the roster's key with the Organization named:\n%s", p)
	}
	t.Logf("plan of the lease candidate query:\n%s", spy.plans[0])
}

// A cache entry begun for another Organization is stored under that Organization's own prefix of the blob store.
func TestABegunCacheOfAnotherOrganizationIsStoredUnderItsOwnPrefix(t *testing.T) {
	clk := newClock()
	store0, err := blobstore.NewFilesystem(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e, err := Open(Options{Database: testdb.NewWalled(t), LeaseTTL: ttl, Now: clk.Now, MultiBase: true, WallWithoutPolicies: !testdb.WallPolicies(), Artifacts: ArtifactOptions{Store: store0}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	e.SetDefaultBranch(func(string) string { return "main" })
	tb := newTwoBases(t, e)
	r := &cacheRig{t: t, e: e, clk: clk}
	j := r.start("demo", cacheOnMain)
	data := big(mib, 1)
	for _, c := range []struct {
		sc     store.Scope
		prefix string
	}{{e.scope0(), "caches/"}, {tb.a, "bases/" + string(tb.a.ID()) + "/caches/"}} {
		begun, err := e.beginCache(context.Background(), c.sc, j.LeaseID, BeginCache{Name: "pip", Key: cacheKey(c.prefix), Platform: linux, Bytes: int64(len(data)), Files: 1, SHA256: sum(data)})
		if err != nil || begun.ID == "" {
			t.Fatalf("beginning an entry for %s: %+v %v", c.prefix, begun, err)
		}
		var key string
		if err := e.db.QueryRow(`SELECT blob_key FROM caches WHERE id = ?`, begun.ID).Scan(&key); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(key, c.prefix) {
			t.Errorf("an entry of %s is stored under %q", c.prefix, key)
		}
		if c.sc != e.scope0() && strings.HasPrefix(key, "caches/") {
			t.Errorf("another Organization's entry is under the default prefix: %q", key)
		}
	}
}
