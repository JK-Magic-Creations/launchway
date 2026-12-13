package records_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/canon"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// errRollBack ends a script's transaction without committing it.
var errRollBack = errors.New("roll back")

// recorderUnderTest runs a script of steps in one transaction on a Recorder and reads back what it kept.
type recorderUnderTest interface {
	// run runs the steps in a transaction of the scope, committing it when commit is true.
	run(ctx context.Context, t *testing.T, scope tenancy.Scope, commit bool, steps []step) []string
	// kept is what the Recorder holds for the Organization, oldest first.
	kept(t *testing.T, scope tenancy.Scope) []entry.Row
}

// step is one call on a Recorder: it returns the error the call gave.
type step func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, r entry.Recorder) error

type realRecorder struct{ rec *records.Recorder }

func (d realRecorder) run(ctx context.Context, t *testing.T, scope tenancy.Scope, commit bool, steps []step) []string {
	t.Helper()
	var outcomes []string
	err := tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		outcomes = runSteps(ctx, tx, scope, d.rec, steps)
		if !commit {
			return errRollBack
		}
		return nil
	})
	if err != nil && !errors.Is(err, errRollBack) {
		t.Fatalf("the transaction: %v", err)
	}
	return outcomes
}

func (realRecorder) kept(t *testing.T, scope tenancy.Scope) []entry.Row {
	t.Helper()
	var out []entry.Row
	err := tenancy.InOrg(t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		out, err = records.List(ctx, tx, scope, records.Query{Limit: records.MaxPageSize})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(out)
	return out
}

type memoryRecorder struct{ mem *entry.MemoryRecorder }

func (d memoryRecorder) run(ctx context.Context, t *testing.T, scope tenancy.Scope, commit bool, steps []step) []string {
	t.Helper()
	var outcomes []string
	err := d.mem.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		outcomes = runSteps(ctx, tx, scope, d.mem, steps)
		if !commit {
			return errRollBack
		}
		return nil
	})
	if err != nil && !errors.Is(err, errRollBack) {
		t.Fatalf("the transaction: %v", err)
	}
	return outcomes
}

func (d memoryRecorder) kept(_ *testing.T, scope tenancy.Scope) []entry.Row {
	var out []entry.Row
	for _, r := range d.mem.Entries() {
		if r.OrgID == scope.Organization().ID() {
			out = append(out, r)
		}
	}
	return out
}

// runSteps runs each step and names the error it gave by the error of the package it matches.
func runSteps(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, r entry.Recorder, steps []step) []string {
	var out []string
	for _, s := range steps {
		err := s(ctx, tx, scope, r)
		name := "ok"
		for _, known := range knownErrors() {
			if errors.Is(err, known.err) {
				name = known.name
			}
		}
		if err != nil && name == "ok" {
			name = "unexpected"
		}
		out = append(out, name)
	}
	return out
}

// knownErrors are the refusals a script can meet, by a name that both recorders are held to agree on.
func knownErrors() []struct {
	name string
	err  error
} {
	return []struct {
		name string
		err  error
	}{
		{"undeclared", entry.ErrUndeclared}, {"not allowed field", entry.ErrNotAllowedField}, {"not in transaction", entry.ErrNotInTx},
		{"wrong organization", entry.ErrWrongOrganization}, {"no actor", entry.ErrNoActor}, {"no call", entry.ErrNoCall},
		{"bad entry", entry.ErrBadEntry}, {"too large", entry.ErrTooLarge}, {"private", entry.ErrPrivateNotAvailable},
		{"controlled", entry.ErrControlledNotAvailable},
	}
}

func rec(e entry.Entry) step {
	return func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, r entry.Recorder) error {
		return r.Record(ctx, tx, scope, e)
	}
}

func endCall(changed bool) step {
	return func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, r entry.Recorder) error {
		return r.EndCall(ctx, tx, scope, changed)
	}
}

// scriptCase is one script run on both recorders: the context it runs in, whether it commits, and its steps.
type scriptCase struct {
	name   string
	commit bool
	ctx    func(context.Context) context.Context
	steps  []step
}

// scriptCases are the scripts: a plain entry, every type of fact, a rollback, each refusal among successes, a call, an agent and the
// contexts that lack an actor or a call.
func scriptCases() []scriptCase {
	other := uuid.MustParse("0192a3b4-4444-7000-8000-0000000000aa")
	until := time.Date(2027, 1, 2, 3, 4, 5, 6000, time.UTC)
	agentCtx := func(ctx context.Context) context.Context {
		return entry.WithActor(ctx, entry.Actor{Kind: entry.ActorAgent, Ref: other, OnBehalfOf: person, Via: entry.ViaMCP, TokenRef: thing})
	}
	return []scriptCase{
		{"one entry", true, actorCtx, []step{rec(tombstone(map[string]any{"store": "main"}))}},
		{"two entries, a denial and every type of fact", true, actorCtx, []step{
			rec(tombstone(map[string]any{"bytes": int64(1), "held": true, "session": thing, "until": until})),
			rec(entry.Entry{Kind: tombstoned, Target: entry.Ref{Kind: "blob.object", ID: other}, Outcome: entry.Denied}),
		}},
		{"rolled back", false, actorCtx, []step{rec(tombstone(nil)), endCall(true)}},
		{"refusals among successes", true, actorCtx, []step{
			rec(entry.Entry{Kind: "blob.nothing", Target: entry.Ref{Kind: "x", ID: thing}}),
			rec(tombstone(map[string]any{"colour": "red"})),
			rec(tombstone(map[string]any{"bytes": "1"})),
			rec(entry.Entry{Kind: tombstoned, Target: entry.Ref{Kind: "x", ID: thing}, Private: map[string]any{"k": "v"}}),
			rec(entry.Entry{Kind: "hold.placed", Target: entry.Ref{Kind: "x", ID: thing}}),
			rec(entry.Entry{Kind: tombstoned, Target: entry.Ref{Kind: "x"}}),
			rec(tombstone(nil)),
		}},
		{"a call that changed and one that did not", true, actorCtx, []step{endCall(false), endCall(true)}},
		{"an agent acting for a person", true, func(ctx context.Context) context.Context { return agentCtx(actorCtx(ctx)) }, []step{rec(tombstone(nil)), endCall(true)}},
		{"no actor", true, func(ctx context.Context) context.Context { return ctx }, []step{rec(tombstone(nil)), endCall(true)}},
		{"no call in the context", true, func(ctx context.Context) context.Context {
			return entry.WithActor(ctx, entry.Actor{Kind: entry.ActorSystem, Via: entry.ViaJob})
		}, []step{rec(tombstone(nil)), endCall(true)}},
	}
}

// The same script is run against the real Recorder and the memory one, and they must agree on what each call said and on what was kept.
func TestTheMemoryRecorderBehavesLikeTheRealOneForTheSameScript(t *testing.T) {
	w := newWorld(t)
	cases := scriptCases()
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var results [2][]string
			var kept [2][]entry.Row
			for j := range 2 {
				scope := w.newOrg(t, fmt.Sprintf("shared-%d-%d", i, j))
				var d recorderUnderTest
				if j == 0 {
					r, err := records.New(t.Context(), w.reg, catalogIn(w.a), entry.WithClock(clock.NewFake(fakeStart)), entry.WithIDs(ids()))
					if err != nil {
						t.Fatal(err)
					}
					d = realRecorder{r}
				} else {
					mem := entry.Memory(entry.WithRegistry(w.reg), entry.WithClock(clock.NewFake(fakeStart)), entry.WithIDs(ids()))
					d = memoryRecorder{mem}
				}
				results[j] = d.run(c.ctx(t.Context()), t, scope, c.commit, c.steps)
				kept[j] = d.kept(t, scope)
				for k := range kept[j] {
					// The sum covers the Organization, which differs between the two runs, so it is checked against the entry itself.
					if sum, serr := kept[j][k].ComputeSum(); serr != nil || string(sum) != string(kept[j][k].Sum) {
						t.Errorf("entry %d of run %d: the sum is not the sum of the entry (%v)", k, j, serr)
					}
					kept[j][k].OrgID, kept[j][k].TxnAt, kept[j][k].Sum = uuid.Nil, time.Time{}, nil
					if kept[j][k].Kind == entry.CallKind {
						kept[j][k].Target.ID = uuid.Nil // the target of a call entry is the Organization itself
					}
				}
			}
			if !slices.Equal(results[0], results[1]) {
				t.Errorf("the calls said %v on the real recorder and %v on the memory one", results[0], results[1])
			}
			if fmt.Sprintf("%+v", kept[0]) != fmt.Sprintf("%+v", kept[1]) {
				t.Errorf("the real recorder kept\n%+v\nthe memory one kept\n%+v", kept[0], kept[1])
			}
			if c.commit && !slices.Contains(results[0], "ok") == (len(kept[0]) > 0) {
				t.Errorf("the script said %v and kept %d", results[0], len(kept[0]))
			}
		})
	}
}

// A jsonb column gives back text of its own making; reading the facts through canon.FromJSON must give the bytes the writer hashed,
// for whatever facts the kinds can carry.
func TestFactsReadBackFromJSONBCanonicalizeToTheBytesThatWereHashed(t *testing.T) {
	w := newWorld(t)
	reg := entry.NewRegistry()
	err := reg.Declare("prop", entry.Spec{Kind: "prop.fact.set", Explain: "Facts of every type were recorded.", Fields: []entry.Field{
		{Name: "text", Type: entry.FieldString, Max: 256}, {Name: "other", Type: entry.FieldString, Max: 64}, {Name: "n", Type: entry.FieldInt},
		{Name: "flag", Type: entry.FieldBool}, {Name: "ref", Type: entry.FieldUUID}, {Name: "moment", Type: entry.FieldTime}, {Name: "zz", Type: entry.FieldInt},
	}})
	if err != nil {
		t.Fatal(err)
	}
	r, err := records.New(t.Context(), reg, catalogIn(w.a), entry.WithClock(clock.NewFake(fakeStart)), entry.WithIDs(ids()))
	if err != nil {
		t.Fatal(err)
	}
	maker := entry.Maker{Registry: reg, Clock: clock.NewFake(fakeStart), NewID: ids()}
	rng := &sequence{state: 0x9e3779b97f4a7c15}
	const n = 150
	var want []entry.Row
	err = tenancy.InOrg(actorCtx(t.Context()), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		for range n {
			e := entry.Entry{Kind: "prop.fact.set", Target: entry.Ref{Kind: "prop", ID: thing}, Facts: randomFacts(rng)}
			row, merr := maker.Row(ctx, w.a.Organization().ID(), e)
			if merr != nil {
				return merr
			}
			want = append(want, row)
			if rerr := r.Record(ctx, tx, w.a, e); rerr != nil {
				return rerr
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	got := everyEntry(t, w)
	if len(got) != n {
		t.Fatalf("%d entries came back, want %d", len(got), n)
	}
	for i := range got {
		if err := readBackProblem(got[i], want[i]); err != nil {
			t.Errorf("entry %d: %v", i, err)
		}
	}
}

// everyEntry reads the whole trail of the first Organization, oldest first.
func everyEntry(t *testing.T, w *world) []entry.Row {
	t.Helper()
	var got []entry.Row
	for before := uuid.Nil; ; {
		page := w.trail(t, w.a, records.Query{Before: before, Limit: records.MaxPageSize})
		got = append(got, page...)
		if len(page) < records.MaxPageSize {
			break
		}
		before = page[len(page)-1].ID
	}
	slices.Reverse(got)
	return got
}

// errReadBack is what readBackProblem wraps: an entry that did not come back as it went in.
var errReadBack = errors.New("the entry did not come back as it went in")

// readBackProblem says how an entry read from the database differs from the one that was written, or nil.
func readBackProblem(got, want entry.Row) error {
	again, err := canon.FromJSON(got.Facts)
	if err != nil {
		return fmt.Errorf("%w: the facts %s do not read again: %w", errReadBack, got.Facts, err)
	}
	if string(again) != string(got.Facts) {
		return fmt.Errorf("%w: the facts %s read as %s again", errReadBack, got.Facts, again)
	}
	if string(got.Facts) != string(want.Facts) {
		return fmt.Errorf("%w: the facts came back as %s, were written as %s", errReadBack, got.Facts, want.Facts)
	}
	sum, err := got.ComputeSum()
	if err != nil {
		return fmt.Errorf("%w: the sum of the entry read back: %w", errReadBack, err)
	}
	if string(sum) != string(want.Sum) || string(got.Sum) != string(want.Sum) {
		return fmt.Errorf("%w: the sum read back is not the sum written", errReadBack)
	}
	return nil
}

// sequence is a small deterministic source of numbers (xorshift64*), so the property test makes the same facts on every run and
// needs no random package.
type sequence struct{ state uint64 }

func (q *sequence) next() uint64 {
	q.state ^= q.state >> 12
	q.state ^= q.state << 25
	q.state ^= q.state >> 27
	return q.state * 0x2545f4914f6cdd1d
}

// Int64N is a number from 0 to n-1, n above zero.
func (q *sequence) Int64N(n int64) int64 { return int64(q.next()>>1) % n }

// IntN is a number from 0 to n-1, n above zero.
func (q *sequence) IntN(n int) int { return int(q.Int64N(int64(n))) }

// randomFacts makes facts out of the things that are hard for a JSON round trip: quotes, backslashes, control characters, text
// outside the first plane, whole numbers at the edge of what a double carries, and times to the microsecond.
func randomFacts(rng *sequence) map[string]any {
	pool := []rune("aZ09 \t\n\r\"\\/\u0001\u001f\u007f\u0080é €\U0001F600דּ{}[],:")
	text := func(most int) string {
		var b strings.Builder
		for range rng.IntN(most) {
			b.WriteRune(pool[rng.IntN(len(pool))])
		}
		return b.String()
	}
	facts := map[string]any{}
	if rng.IntN(4) > 0 {
		facts["text"] = text(40)
	}
	if rng.IntN(4) > 0 {
		facts["other"] = text(12)
	}
	if rng.IntN(4) > 0 {
		edges := []int64{0, -1, 1, 1 << 53, -(1 << 53), 123456789012345, 10, 100, 1000000}
		n := edges[rng.IntN(len(edges))] + int64(rng.IntN(3)) - 1
		facts["n"] = min(max(n, -canon.MaxSafeInteger), canon.MaxSafeInteger)
	}
	if rng.IntN(4) > 0 {
		facts["flag"] = rng.IntN(2) == 0
	}
	if rng.IntN(4) > 0 {
		facts["ref"] = uuid.UUID{byte(rng.IntN(256) & 0xff), 1, 15: byte(rng.IntN(256) & 0xff)}
	}
	if rng.IntN(4) > 0 {
		facts["moment"] = time.Unix(rng.Int64N(4e9), rng.Int64N(1e9)).UTC()
	}
	if rng.IntN(4) > 0 {
		facts["zz"] = rng.Int64N(1 << 40)
	}
	return facts
}

// The four reads of the trail each run on an index that leads with the Organization, and a window on the time leaves the
// database reading one month's partition and no other.
func TestTheFourReadsUseAnIndexLedByTheOrganizationAndPrunePartitions(t *testing.T) {
	w := newWorld(t)
	actors := []uuid.UUID{person, uuid.MustParse("0192a3b4-3333-7000-8000-0000000000bb"), uuid.MustParse("0192a3b4-3333-7000-8000-0000000000cc")}
	const rows = 3000
	err := tenancy.InOrg(actorCtx(t.Context()), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		for i := range rows {
			c := entry.WithActor(ctx, entry.Actor{Kind: entry.ActorPerson, Ref: actors[i%len(actors)], Via: entry.ViaSession})
			target := uuid.UUID{0: 0x0a, 15: byte(i % 200)}
			kind := entry.Kind("blob.object.tombstoned")
			if i%5 == 0 {
				kind = entry.CallKind
			}
			if rerr := w.rec.Record(c, tx, w.a, entry.Entry{Kind: kind, Target: entry.Ref{Kind: "blob.object", ID: target}}); rerr != nil {
				return rerr
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	testlib.Analyze(t, w.url, "kernel.record_entries")
	first := w.trail(t, w.a, records.Query{Limit: 1})
	if len(first) != 1 {
		t.Fatal("nothing was written")
	}
	month := time.Date(first[0].TxnAt.Year(), first[0].TxnAt.Month(), 1, 0, 0, 0, 0, time.UTC)
	prefix := fmt.Sprintf("record_entries_%04d_%02d_", month.Year(), int(month.Month()))
	org := w.a.Organization().ID().String()
	lit := func(s string) string { return "'" + s + "'" }
	window := []string{lit("ffffffff-ffff-ffff-ffff-ffffffffffff") + "::uuid", lit(uuid.Nil.String()) + "::uuid", lit(month.Format(time.RFC3339)) + "::timestamptz", lit(month.AddDate(0, 1, 0).Format(time.RFC3339)) + "::timestamptz", "50"}
	dir := "kernel/records/internal/recordsdb"
	cases := []struct {
		name, query string
		args        []string
	}{
		{"by time", "listEntries", append([]string{lit(org) + "::uuid"}, window...)},
		{"by target", "listEntriesOfTarget", append([]string{lit(org) + "::uuid", lit(uuid.UUID{0: 0x0a, 15: 3}.String()) + "::uuid"}, window...)},
		{"by actor", "listEntriesOfActor", append([]string{lit(org) + "::uuid", lit(person.String()) + "::uuid"}, window...)},
		{"by kind", "listEntriesOfKind", append([]string{lit(org) + "::uuid", lit(string(tombstoned))}, window...)},
	}
	for _, c := range cases {
		plan := testlib.ExplainBound(t, w.url, org, testlib.Generic, planByIndex(t), dir, c.query, c.args...)
		t.Logf("%-10s indexes %v, seq scans %v, rows %d, discarded %d", c.name, plan.Indexes, plan.SeqScans, plan.Returned, plan.Discarded)
		if len(plan.SeqScans) != 0 || len(plan.Indexes) == 0 {
			t.Errorf("%s: seq scans %v, indexes %v", c.name, plan.SeqScans, plan.Indexes)
		}
		for _, ix := range plan.Indexes {
			// Every index of a partition is named for the table, then for its columns, which start with the Organization; the key is the one with the suffix pkey.
			if !strings.HasPrefix(ix, prefix+"org_id_") && ix != prefix+"pkey" {
				t.Errorf("%s reads the index %s: not one of %s, led by org_id (or its key)", c.name, ix, prefix)
			}
		}
		if plan.Returned == 0 {
			t.Errorf("%s returned no rows: the plan proves nothing", c.name)
		}
	}
}
