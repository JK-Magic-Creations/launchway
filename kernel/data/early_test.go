package data_test

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// The statements of the tests that run the check before COMMIT: a row of the unit's bookkeeping (probe.events, a partitioned
// table), the check run at once, all of it or by its name, and deferred again.
const (
	addEvent      = "INSERT INTO probe.events (org_id, id, at) VALUES ($1, gen_random_uuid(), '2026-06-01 00:00:00+00')"
	addBoth       = "WITH e AS (INSERT INTO probe.events (org_id, id, at) VALUES ($1, gen_random_uuid(), '2026-06-01 00:00:00+00')) INSERT INTO probe.notes (org_id, id, body) VALUES ($1, $2, 'x')"
	checkNow      = "SET CONSTRAINTS ALL IMMEDIATE"
	checkNowNamed = "SET CONSTRAINTS probe.unit_commit IMMEDIATE"
	checkLater    = "SET CONSTRAINTS ALL DEFERRED"
	keptEvents    = "probe.events"
)

// step is one statement of a test transaction; the note's id is given to the statements that add the note.
type step struct {
	sql  string
	args func(org, note uuid.UUID) []any
}

func orgArg(org, _ uuid.UUID) []any                              { return []any{org} }
func noteArgs(org, note uuid.UUID) []any                         { return []any{org, note} }
func callArgs(org, _ uuid.UUID) []any                            { return []any{org, "api.call"} }
func recordArgs(org, _ uuid.UUID) []any                          { return []any{org, "probe.noted"} }
func noArgs(uuid.UUID, uuid.UUID) []any                          { return nil }
func statement(sql string) step                                  { return step{sql: sql, args: noArgs} }
func with(sql string, args func(org, note uuid.UUID) []any) step { return step{sql: sql, args: args} }

// runSteps runs the steps in one transaction of a unit bound to org with the probe's events as its bookkeeping, then commits, and
// returns the first error: of a statement, or of the COMMIT.
func runSteps(t *testing.T, pool *pgxpool.Pool, org, note uuid.UUID, steps []step) error {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer rollback(t, tx)
	must(t, tx, bindChecked, data.OrgSetting, org.String(), data.UnitSetting, unitOn, data.UnitKeptSetting, keptEvents)
	for _, s := range steps {
		if _, err = tx.Exec(t.Context(), s.sql, s.args(org, note)...); err != nil {
			return err
		}
	}
	return tx.Commit(t.Context())
}

// A check run before COMMIT, by SET CONSTRAINTS ... IMMEDIATE (all of them or by name, deferred again after or not, queued by a
// row of the bookkeeping or by the entry that ends a call), lets no unrecorded write commit: the write after it queues a new check,
// and a write whose own check already ran in its statement is refused at once. A transaction that recorded commits however its
// checks ran.
func TestAnEarlyCheckLetsNoUnrecordedWriteCommit(t *testing.T) {
	pool := testlib.Database(t, probe("mark"))
	org := uuid.New()
	note, record, call, event := with(addNote, noteArgs), with(recordEntry, recordArgs), with(recordEntry, callArgs), with(addEvent, orgArg)
	for _, c := range []struct {
		name   string
		steps  []step
		commit bool
	}{
		{"checks at once, then a write", []step{statement(checkNow), note}, false},
		{"bookkeeping queues the check, it runs at once, then a write", []step{event, statement(checkNow), note}, false},
		{"the same, deferred again before the write", []step{event, statement(checkNow), statement(checkLater), note}, false},
		{"the check named", []step{event, statement(checkNowNamed), note}, false},
		{"the entry that ends a call queues the check first", []step{call, statement(checkNow), note}, false},
		{"bookkeeping and a write in one statement, checked at once", []step{statement(checkNow), with(addBoth, noteArgs)}, false},
		{"a check run in a save point rolled back, then a write", []step{
			statement("SAVEPOINT a"), event, statement(checkNow), statement("ROLLBACK TO SAVEPOINT a"), note}, false},
		{"checks at once, an entry, then a write", []step{statement(checkNow), record, note}, true},
		{"a write and an entry, then checks at once", []step{note, record, statement(checkNow)}, true},
		{"a check run early, then a write and an entry", []step{event, statement(checkNow), statement(checkLater), note, record}, true},
	} {
		id := uuid.New()
		err := runSteps(t, pool, org, id, c.steps)
		tables, refused := data.Unrecorded(err)
		switch {
		case c.commit && err != nil:
			t.Errorf("%s: refused: %v", c.name, err)
		case !c.commit && (!refused || !slices.Contains(tables, "probe.notes")):
			t.Errorf("%s: not refused for probe.notes: %v", c.name, err)
		case !c.commit && noted(t, pool, org, id):
			t.Errorf("%s: the refused write is there", c.name)
		}
	}
}

// op is one step of a random transaction of the property test, and model is what the rule says of the transaction so far.
type op int

const (
	opWrite op = iota
	opKeep
	opCall
	opRecord
	opNow
	opLater
	opSave
	opBack
	opCount
)

var opSteps = map[op]step{
	opWrite:  with(addNote, func(org, _ uuid.UUID) []any { return []any{org, uuid.New()} }),
	opKeep:   with(addEvent, orgArg),
	opCall:   with(recordEntry, callArgs),
	opRecord: with(recordEntry, recordArgs),
	opNow:    statement(checkNow),
	opLater:  statement(checkLater),
	opSave:   statement("SAVEPOINT s"),
	opBack:   statement("ROLLBACK TO SAVEPOINT s"),
}

var opNames = []string{"write", "keep", "call", "record", "now", "later", "save", "back"}

// model is the rule the check enforces, written apart from the database: a check runs when one is queued and the transaction
// commits, when the checks are made immediate, and at the end of each statement while they are; it refuses when the transaction,
// as it stands after save points rolled back, wrote a table that needs an entry and recorded none. A row of any table behind the
// wall queues a check when none is queued; a save point rolled back to restores all of it, the mode of the checks included.
type model struct {
	wrote, recorded, queued, now bool
}

// fire runs the queued check, if any, and says whether it refuses.
func (m *model) fire() bool {
	if !m.queued {
		return false
	}
	m.queued = false
	return m.wrote && !m.recorded
}

// apply runs one step and says whether it is refused.
func (m *model) apply(o op) bool {
	switch o {
	case opWrite:
		m.wrote, m.queued = true, true
	case opKeep, opCall:
		m.queued = true
	case opRecord:
		m.recorded, m.queued = true, true
	case opNow:
		m.now = true
		return m.fire()
	case opLater:
		m.now = false
		return false
	default:
		return false
	}
	return m.now && m.fire()
}

// Over every transaction of up to four steps, and a fixed spread of longer ones, made of writes, bookkeeping, entries that end a
// call, entries, checks made immediate or deferred, save points and roll-backs to them, the database refuses exactly the
// transactions the rule refuses (model), at the same statement, and commits the others.
func TestTheCheckHoldsOverEveryOrderOfStatements(t *testing.T) {
	pool := testlib.Database(t, probe("mark"))
	org := uuid.New()
	seen := map[bool]int{}
	try := func(ops []op) {
		got, want := runModelled(t, pool, org, ops)
		if got != want {
			t.Errorf("%s: the database says %s, the rule %s", describe(ops), got, want)
		}
		seen[strings.HasSuffix(want, ", committed")]++
	}
	for n := 1; n <= 4; n++ {
		for i := range pow(int(opCount), n) {
			try(sequence(i, n))
		}
	}
	for i := range 200 {
		try(spread(i))
	}
	if seen[true] < 500 || seen[false] < 500 {
		t.Errorf("the sequences did not try both ends enough: %d committed, %d refused", seen[true], seen[false])
	}
}

func pow(b, n int) int {
	p := 1
	for range n {
		p *= b
	}
	return p
}

// sequence is the i-th transaction of n steps, counting in base opCount.
func sequence(i, n int) []op {
	ops := make([]op, n)
	for k := range ops {
		ops[k] = op(i % int(opCount))
		i /= int(opCount)
	}
	return ops
}

// spread is the i-th of a fixed set of transactions of five to eight steps, its steps taken from the SHA-256 of i: the same set on
// every run.
func spread(i int) []op {
	sum := sha256.Sum256([]byte(strconv.Itoa(i)))
	ops := make([]op, 5+int(sum[0])%4)
	for k := range ops {
		ops[k] = op(int(sum[k+1]) % int(opCount))
	}
	return ops
}

// runModelled runs the ops in one unit's transaction, and in the model beside it: after a refusal only a roll-back to a save point
// runs (the transaction is aborted until then). It returns what happened to each, as "refused at <step>" or "committed".
func runModelled(t *testing.T, pool *pgxpool.Pool, org uuid.UUID, ops []op) (got, want string) {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer rollback(t, tx)
	must(t, tx, bindChecked, data.OrgSetting, org.String(), data.UnitSetting, unitOn, data.UnitKeptSetting, keptEvents)
	var r modelRun
	var dbAborted bool
	var gotSteps []string
	for i, o := range ops {
		if o == opBack && len(r.saved) == 0 {
			continue
		}
		r.step(i, o)
		if dbAborted && o != opBack {
			continue
		}
		s := opSteps[o]
		if _, err = tx.Exec(t.Context(), s.sql, s.args(org, uuid.Nil)...); err != nil {
			if _, refused := data.Unrecorded(err); !refused {
				t.Fatalf("%s: step %d: %v", describe(ops), i, err)
			}
			dbAborted = true
			gotSteps = append(gotSteps, fmt.Sprint(i))
			continue
		}
		dbAborted = false
	}
	if !r.aborted && r.m.fire() {
		r.aborted = true
		r.steps = append(r.steps, "commit")
	}
	gotSteps, ended := commitModelled(t, tx, ops, dbAborted, gotSteps)
	return outcome(gotSteps, ended), outcome(r.steps, r.aborted)
}

// commitModelled commits the transaction of runModelled and says whether it ended refused, adding "commit" to the steps refused
// when the commit itself was.
func commitModelled(t *testing.T, tx pgx.Tx, ops []op, aborted bool, steps []string) ([]string, bool) {
	t.Helper()
	err := tx.Commit(t.Context())
	_, refused := data.Unrecorded(err)
	switch {
	case aborted && errors.Is(err, pgx.ErrTxCommitRollback), err == nil:
	case !aborted && refused:
		steps = append(steps, "commit")
	default:
		t.Fatalf("%s: commit: %v", describe(ops), err)
	}
	return steps, aborted || err != nil
}

// modelRun is the model of one transaction as runModelled steps through it: the state, the states saved at each save point, whether
// it is aborted, and the steps it refused.
type modelRun struct {
	m       model
	saved   []model
	aborted bool
	steps   []string
}

// step runs the i-th step in the model; an aborted transaction runs only a roll-back to a save point, and a roll-back with no save
// point is not run at all (runModelled skips it).
func (r *modelRun) step(i int, o op) {
	if r.aborted && o != opBack {
		return
	}
	switch o {
	case opSave:
		r.saved = append(r.saved, r.m)
	case opBack:
		r.m, r.aborted = r.saved[len(r.saved)-1], false
	default:
		if r.m.apply(o) {
			r.aborted = true
			r.steps = append(r.steps, fmt.Sprint(i))
		}
	}
}

// outcome says where a transaction was refused and whether it ended refused.
func outcome(refusals []string, refused bool) string {
	end := "committed"
	if refused {
		end = "not committed"
	}
	return "refused at [" + strings.Join(refusals, " ") + "], " + end
}

func describe(ops []op) string {
	names := make([]string, len(ops))
	for i, o := range ops {
		names[i] = opNames[o]
	}
	return strings.Join(names, " ")
}
