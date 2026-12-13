package entry_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// tx stands for a transaction: the tally only compares them, and never sends a statement.
type tx struct {
	tenancy.Tx
	n int
}

// valueRecorder is a Recorder of a type that cannot be compared (it holds a slice): it never marks a tally.
type valueRecorder struct {
	entry.Recorder
	seen []string
}

// A tally is marked only by an entry of its own Recorder, in its own transaction (straight or through the unit's handle on it),
// for its own Organization, of a kind other than the call's own; and only through the context that carries it.
func TestATallyIsMarkedOnlyByItsOwnEntries(t *testing.T) {
	rec, other := recordtest.Memory(), recordtest.Memory()
	mine, handle, theirs := &tx{n: 1}, &tx{n: 3}, &tx{n: 2}
	org := uuid.New()
	cases := map[string]struct {
		rec  entry.Recorder
		tx   *tx
		org  uuid.UUID
		kind entry.Kind
		bare bool
		want bool
	}{
		"its own entry":                    {rec: rec, tx: mine, org: org, kind: "example.note_added", want: true},
		"its own entry through the handle": {rec: rec, tx: handle, org: org, kind: "example.note_added", want: true},
		"the call's own entry":             {rec: rec, tx: mine, org: org, kind: entry.CallKind},
		"another Recorder":                 {rec: other, tx: mine, org: org, kind: "example.note_added"},
		"another transaction":              {rec: rec, tx: theirs, org: org, kind: "example.note_added"},
		"another Organization":             {rec: rec, tx: mine, org: uuid.New(), kind: "example.note_added"},
		"a context without the tally":      {rec: rec, tx: mine, org: org, kind: "example.note_added", bare: true},
		"a Recorder that cannot match":     {rec: valueRecorder{seen: []string{}}, tx: mine, org: org, kind: "example.note_added"},
	}
	for name, c := range cases {
		tally := entry.NewTally(rec, mine, handle, org)
		ctx := entry.WithTally(t.Context(), tally)
		if c.bare {
			ctx = t.Context()
		}
		entry.Tallied(ctx, c.rec, c.tx, c.org, c.kind)
		if tally.Wrote() != c.want {
			t.Errorf("%s: marked %v, want %v", name, tally.Wrote(), c.want)
		}
	}
	unmatchable := entry.NewTally(valueRecorder{seen: []string{}}, mine, handle, org)
	entry.Tallied(entry.WithTally(t.Context(), unmatchable), valueRecorder{seen: []string{}}, mine, org, "example.note_added")
	if unmatchable.Wrote() || !unmatchable.Of(mine) || !unmatchable.Of(handle) || unmatchable.Of(theirs) {
		t.Error("a tally of a Recorder that cannot be compared")
	}
}
