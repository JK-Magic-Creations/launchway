package online

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"
)

func seedItems(t *testing.T, db *sql.DB, n int) {
	t.Helper()
	mustExec(t, db, `CREATE TABLE items (id TEXT PRIMARY KEY, base_id TEXT, n BIGINT NOT NULL DEFAULT 0)`)
	mustExec(t, db, `INSERT INTO items(id, base_id, n) SELECT 'k' || lpad(g::text, 8, '0'), NULL, g FROM generate_series(1, $1::int) g`, n)
}

// An interrupted or failed build leaves an INVALID index; the next call drops it and builds again.
func TestInvalidConcurrentIndexIsRetried(t *testing.T) {
	db := pgDB(t)
	seedItems(t, db, 2000)
	mustExec(t, db, `UPDATE items SET base_id = 'a'`) // two rows with one value: a unique index on base_id fails
	spec := IndexSpec{Table: "items", Name: "items_base_uq", Columns: []string{"base_id"}, Unique: true, Attempts: 1}
	if _, err := BuildIndex(context.Background(), db, spec); err == nil {
		t.Fatal("a unique index over duplicates was built")
	}
	exists, valid, err := IndexState(context.Background(), db, "items_base_uq")
	if err != nil || !exists || valid {
		t.Fatalf("a failed concurrent build should leave an invalid index: exists=%v valid=%v err=%v", exists, valid, err)
	}
	mustExec(t, db, `UPDATE items SET base_id = id`)
	res, err := BuildIndex(context.Background(), db, spec)
	if err != nil {
		t.Fatal(err)
	}
	if !res.DroppedInvalid || !res.Built {
		t.Fatalf("the invalid index was not dropped and built again: %+v", res)
	}
	if _, valid, _ := IndexState(context.Background(), db, "items_base_uq"); !valid {
		t.Fatal("the index is not valid")
	}
	// Running it again changes nothing.
	if res, err = BuildIndex(context.Background(), db, spec); err != nil || res.Built || res.DroppedInvalid {
		t.Fatalf("a second run did work: %+v %v", res, err)
	}
}

func TestBuildIndexRefusesAnUnsafeName(t *testing.T) {
	for _, bad := range []string{"", "Items", "a;drop table x", "a b", `a"b`, strings.Repeat("a", 64)} {
		if _, err := (IndexSpec{Table: bad, Name: "i", Columns: []string{"c"}}).Statement(); err == nil {
			t.Errorf("table name %q was accepted", bad)
		}
	}
}

// The key of a table with two unique indexes, whose columns change order, is switched to the new one; the other unique index stays.
func TestSwapKeyChangesOrderAndKeepsOtherIndexes(t *testing.T) {
	db := pgDB(t)
	ctx := context.Background()
	mustExec(t, db, `CREATE TABLE t (a TEXT NOT NULL, b TEXT NOT NULL, c TEXT, PRIMARY KEY (a, b))`)
	mustExec(t, db, `CREATE UNIQUE INDEX t_c_uq ON t(c)`)
	mustExec(t, db, `INSERT INTO t SELECT 'a' || g, 'b' || g, 'c' || g FROM generate_series(1, 500) g`)
	res, err := SwapKey(ctx, db, SwapSpec{Table: "t", Columns: []string{"b", "a"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.AlreadyDone {
		t.Fatal("reported done before doing anything")
	}
	if _, cols, _ := KeyColumns(ctx, db, "t", ""); strings.Join(cols, ",") != "b,a" {
		t.Fatalf("the key is %v", cols)
	}
	if n := count(t, db, `SELECT count(*) FROM pg_indexes WHERE tablename = 't' AND indexname = 't_c_uq'`); n != 1 {
		t.Fatal("the other unique index went")
	}
	if n := count(t, db, `SELECT count(*) FROM pg_indexes WHERE tablename = 't' AND indexname LIKE '%key_new'`); n != 0 {
		t.Fatal("the build's index kept its temporary name")
	}
	if res, err = SwapKey(ctx, db, SwapSpec{Table: "t", Columns: []string{"b", "a"}}); err != nil || !res.AlreadyDone {
		t.Fatalf("a second swap did work: %+v %v", res, err)
	}
	if _, err := db.Exec(`INSERT INTO t VALUES ('a1', 'b1', 'x')`); err == nil {
		t.Fatal("the new key does not refuse a duplicate")
	}
}

// A key with a nullable column is made NOT NULL by the safe route first.
func TestSwapKeyMakesColumnsNotNullFirst(t *testing.T) {
	db := pgDB(t)
	seedItems(t, db, 300)
	mustExec(t, db, `UPDATE items SET base_id = 'one'`)
	if _, err := SwapKey(context.Background(), db, SwapSpec{Table: "items", Columns: []string{"base_id", "id"}}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM pg_attribute WHERE attrelid = 'items'::regclass AND attname = 'base_id' AND attnotnull`); n != 1 {
		t.Fatal("base_id is nullable under a primary key")
	}
	if n := count(t, db, `SELECT count(*) FROM pg_constraint WHERE conrelid = 'items'::regclass AND conname LIKE '%nn_chk'`); n != 0 {
		t.Fatal("the helper's check was left behind")
	}
}

// A foreign key that depends on the key stops the swap with a clear error and nothing changed.
func TestSwapKeyRefusesWhileAForeignKeyDependsOnIt(t *testing.T) {
	db := pgDB(t)
	mustExec(t, db, `CREATE TABLE p (a TEXT NOT NULL, b TEXT NOT NULL, PRIMARY KEY (a))`)
	mustExec(t, db, `CREATE TABLE c (a TEXT REFERENCES p(a))`)
	_, err := SwapKey(context.Background(), db, SwapSpec{Table: "p", Columns: []string{"a", "b"}})
	if err == nil || !strings.Contains(err.Error(), "foreign key") {
		t.Fatalf("want a refusal naming the foreign key, got %v", err)
	}
	if _, cols, _ := KeyColumns(context.Background(), db, "p", ""); strings.Join(cols, ",") != "a" {
		t.Fatalf("the key changed: %v", cols)
	}
}

// Another transaction holds a lock on the table for longer than the swap waits: the swap gives up after its tries, with a clear
// error, and nothing blocked behind it for longer than the lock timeout.
func TestSwapKeyGivesUpUnderALongLock(t *testing.T) {
	db := pgDB(t)
	seedItems(t, db, 100)
	mustExec(t, db, `UPDATE items SET base_id = 'x'`)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`LOCK TABLE items IN ACCESS SHARE MODE`); err != nil { // blocks ACCESS EXCLUSIVE, not the build's lock
		t.Fatal(err)
	}
	started := time.Now()
	_, err = SwapKey(context.Background(), db, SwapSpec{Table: "items", Columns: []string{"base_id", "id"},
		Lock: LockPolicy{Timeout: 50 * time.Millisecond, Attempts: 3, Backoff: 10 * time.Millisecond}})
	if !errors.Is(err, ErrGaveUp) {
		t.Fatalf("want ErrGaveUp, got %v", err)
	}
	if time.Since(started) > 20*time.Second {
		t.Fatalf("took %s", time.Since(started))
	}
	tx.Rollback()
	if _, err := SwapKey(context.Background(), db, SwapSpec{Table: "items", Columns: []string{"base_id", "id"}}); err != nil {
		t.Fatalf("the run after the lock went failed: %v", err)
	}
}

func TestSetNotNullFromAValidatedCheck(t *testing.T) {
	db := pgDB(t)
	ctx := context.Background()
	seedItems(t, db, 100)
	if _, err := SetNotNull(ctx, db, "items", "base_id", LockPolicy{}); err == nil {
		t.Fatal("NOT NULL was set over rows with NULL")
	}
	// The failed validation left the NOT VALID check; once the rows are right, the same call finishes it.
	if exists, validated, _ := ConstraintState(ctx, db, "items", "items_base_id_nn_chk"); !exists || validated {
		t.Fatalf("expected a check that is not validated: %v %v", exists, validated)
	}
	mustExec(t, db, `UPDATE items SET base_id = 'z'`)
	res, err := SetNotNull(ctx, db, "items", "base_id", LockPolicy{})
	if err != nil || res.Already {
		t.Fatalf("%+v %v", res, err)
	}
	if res, err = SetNotNull(ctx, db, "items", "base_id", LockPolicy{}); err != nil || !res.Already {
		t.Fatalf("second run: %+v %v", res, err)
	}
	if _, err := db.Exec(`INSERT INTO items(id, base_id) VALUES ('x', NULL)`); err == nil {
		t.Fatal("the column still takes NULL")
	}
}

func TestAddConstraintNotValidThenValidate(t *testing.T) {
	db := pgDB(t)
	ctx := context.Background()
	seedItems(t, db, 100)
	if err := AddConstraintNotValid(ctx, db, "items", "items_n_pos", "CHECK (n > 0)", LockPolicy{}); err != nil {
		t.Fatal(err)
	}
	if err := AddConstraintNotValid(ctx, db, "items", "items_n_pos", "CHECK (n > 0)", LockPolicy{}); err != nil {
		t.Fatalf("not idempotent: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO items(id, n) VALUES ('bad', -1)`); err == nil {
		t.Fatal("a NOT VALID constraint does not check new rows")
	}
	if _, err := ValidateConstraint(ctx, db, "items", "items_n_pos"); err != nil {
		t.Fatal(err)
	}
	if _, validated, _ := ConstraintState(ctx, db, "items", "items_n_pos"); !validated {
		t.Fatal("not validated")
	}
}

func TestBackfillWalksInBatchesAndResumes(t *testing.T) {
	db := pgDB(t)
	seedItems(t, db, 5000)
	var last string
	var rows int64
	stop := errors.New("stop here")
	batches := 0
	spec := BackfillSpec{Table: "items", KeyColumn: "id", Set: "base_id = 'b'", Where: "base_id IS NULL", BatchRows: 700, Pause: time.Millisecond,
		Checkpoint: func(ctx context.Context, tx *sql.Tx, cursor string, done int64) error {
			if batches++; batches == 3 { // the holder is killed after its third batch has committed? no: before: the batch rolls back
				return stop
			}
			last, rows = cursor, done
			return nil
		}}
	_, err := Backfill(context.Background(), db, spec)
	if !errors.Is(err, stop) {
		t.Fatalf("want the checkpoint's error, got %v", err)
	}
	if rows != 1400 || count(t, db, `SELECT count(*) FROM items WHERE base_id IS NOT NULL`) != 1400 {
		t.Fatalf("the batch that failed its checkpoint was not rolled back with it: checkpoint says %d rows, table has %d",
			rows, count(t, db, `SELECT count(*) FROM items WHERE base_id IS NOT NULL`))
	}
	// Resume from the cursor the last committed batch left.
	spec.Cursor, spec.RowsDone, spec.Checkpoint = last, rows, nil
	res, err := Backfill(context.Background(), db, spec)
	if err != nil {
		t.Fatal(err)
	}
	if res.RowsWalked != 5000 || count(t, db, `SELECT count(*) FROM items WHERE base_id IS NULL`) != 0 {
		t.Fatalf("walked %d, %d rows are not filled", res.RowsWalked, count(t, db, `SELECT count(*) FROM items WHERE base_id IS NULL`))
	}
}

// A row another transaction holds delays a batch by its lock timeout, never longer, and the batch is tried again.
func TestBackfillWaitsAtMostItsLockTimeoutOnARow(t *testing.T) {
	db := pgDB(t)
	seedItems(t, db, 300)
	tx, _ := db.Begin()
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE items SET n = n WHERE id = 'k00000150'`); err != nil {
		t.Fatal(err)
	}
	go func() { time.Sleep(600 * time.Millisecond); tx.Rollback() }()
	res, err := Backfill(context.Background(), db, BackfillSpec{Table: "items", KeyColumn: "id", Set: "base_id = 'b'", Where: "base_id IS NULL",
		BatchRows: 1000, LockTimeout: 50 * time.Millisecond, Pause: 5 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if res.LockRetries == 0 {
		t.Fatal("the batch did not meet the held row")
	}
	if res.LongestTx > 500*time.Millisecond {
		t.Fatalf("a batch held for %s", res.LongestTx)
	}
	if count(t, db, `SELECT count(*) FROM items WHERE base_id IS NULL`) != 0 {
		t.Fatal("rows were skipped")
	}
}
