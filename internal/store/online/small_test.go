package online

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"
)

// An invalid index may be another session's build in progress: it is waited for, not dropped.
func TestAnIndexBeingBuiltByAnotherSessionIsNotDroppedAsInvalid(t *testing.T) {
	db := pgDB(t)
	ctx := context.Background()
	seedItems(t, db, 20000)
	mustExec(t, db, `UPDATE items SET base_id = id`)
	// An open transaction with a snapshot makes a concurrent build wait for it at the end of its first phase, with the index
	// already there and invalid.
	blocker, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Rollback()
	if _, err := blocker.Exec(`SELECT count(*) FROM items`); err != nil {
		t.Fatal(err)
	}
	spec := IndexSpec{Table: "items", Name: "items_base_uq", Columns: []string{"base_id"}, Unique: true}
	first := make(chan error, 1)
	go func() { _, err := BuildIndex(ctx, db, spec); first <- err }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		exists, valid, _ := IndexState(ctx, db, spec.Name)
		busy, _ := BuildInProgress(ctx, db, spec.Name)
		if exists && !valid && busy {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the first build never showed as in progress")
		}
		time.Sleep(10 * time.Millisecond)
	}
	second := make(chan error, 1)
	var res IndexResult
	go func() {
		var err error
		res, err = BuildIndex(ctx, db, spec)
		second <- err
	}()
	time.Sleep(1200 * time.Millisecond) // the second sees an invalid index with a build running
	blocker.Rollback()
	for i, ch := range []chan error{first, second} {
		select {
		case err := <-ch:
			if err != nil {
				t.Fatalf("build %d failed: %v (the second dropped the first's index?)", i+1, err)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("build %d did not finish", i+1)
		}
	}
	if res.DroppedInvalid {
		t.Fatal("the second build dropped an index that was being built")
	}
	if _, valid, _ := IndexState(ctx, db, spec.Name); !valid {
		t.Fatal("the index is not valid")
	}
}

// A swap that finds the table's lock held by a reader for a while gets it, after several short tries, and no session waits behind a
// try for longer than the try's lock timeout.
func TestSwapKeySucceedsAfterSeveralBlockedTries(t *testing.T) {
	db := pgDB(t)
	ctx := context.Background()
	seedItems(t, db, 500)
	mustExec(t, db, `UPDATE items SET base_id = 'x'`)
	mustExec(t, db, `ALTER TABLE items ALTER COLUMN base_id SET NOT NULL`)
	if _, err := BuildIndex(ctx, db, IndexSpec{Table: "items", Name: SwapSpec{Table: "items", Columns: []string{"base_id", "id"}}.IndexName(), Columns: []string{"base_id", "id"}, Unique: true}); err != nil {
		t.Fatal(err) // built first, so that the build's own wait for old transactions is not what the reader delays
	}
	reader, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Rollback()
	if _, err := reader.Exec(`SELECT count(*) FROM items`); err != nil { // ACCESS SHARE, held while the reader's transaction is open
		t.Fatal(err)
	}
	go func() { time.Sleep(900 * time.Millisecond); reader.Rollback() }()
	var worst time.Duration
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			started := time.Now()
			var n int
			if err := db.QueryRow(`SELECT count(*) FROM items WHERE id = 'k00000001'`).Scan(&n); err == nil {
				worst = max(worst, time.Since(started))
			}
			time.Sleep(2 * time.Millisecond)
		}
	}()
	res, err := SwapKey(ctx, db, SwapSpec{Table: "items", Columns: []string{"base_id", "id"}, Lock: LockPolicy{Timeout: 100 * time.Millisecond, Backoff: 20 * time.Millisecond}})
	close(stop)
	<-done
	if err != nil {
		t.Fatal(err)
	}
	if res.Tries < 3 {
		t.Fatalf("the swap took %d tries: it did not meet the held lock", res.Tries)
	}
	if worst > 450*time.Millisecond {
		t.Fatalf("a reader waited %s behind a try whose lock timeout is 100 ms", worst)
	}
	t.Logf("swap needed %d tries; the longest wait of a reader behind them: %s", res.Tries, worst.Round(time.Millisecond))
}

// The swap is one transaction: other sessions never see the table without a primary key, and a duplicate of an existing key is
// refused at every moment of it.
func TestSwapKeyIsAtomicForOtherSessions(t *testing.T) {
	db := pgDB(t)
	ctx := context.Background()
	seedItems(t, db, 30000)
	mustExec(t, db, `UPDATE items SET base_id = 'x'`)
	stop := make(chan struct{})
	done := make(chan struct{})
	var noKey, dupAccepted, probes int
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			probes++
			var n int
			if err := db.QueryRow(`SELECT count(*) FROM pg_constraint WHERE conrelid = 'items'::regclass AND contype = 'p'`).Scan(&n); err == nil && n != 1 {
				noKey++
			}
			// A row whose key exists under the old key and under the new one: it must be refused every time.
			if _, err := db.Exec(`INSERT INTO items(id, base_id) VALUES ('k00000001', 'x')`); err == nil {
				dupAccepted++
				_, _ = db.Exec(`DELETE FROM items WHERE n = 0 AND id = 'k00000001' AND ctid <> (SELECT min(ctid) FROM items WHERE id = 'k00000001')`)
			} else if !isUnique(err) {
				t.Errorf("the probe: %v", err)
				return
			}
		}
	}()
	time.Sleep(50 * time.Millisecond)
	if _, err := SwapKey(ctx, db, SwapSpec{Table: "items", Columns: []string{"base_id", "id"}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	close(stop)
	<-done
	if noKey > 0 || dupAccepted > 0 {
		t.Fatalf("in %d probes, %d showed no primary key and %d duplicates were accepted: the swap is not one transaction", probes, noKey, dupAccepted)
	}
}

func isUnique(err error) bool {
	var s interface{ SQLState() string }
	return errors.As(err, &s) && s.SQLState() == "23505"
}
