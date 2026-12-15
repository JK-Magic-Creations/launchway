package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"
)

// rule takes the values of one setting, notes.max, and keeps them as they are; it refuses "bad".
type rule struct{}

func (rule) CheckSetting(module, name, value string) (string, error) {
	if module != "notes" || name != "max" || value == "bad" {
		return "", errors.New("refused")
	}
	return value, nil
}

func (rule) Declares(module, name string) bool { return module == "notes" && name == "max" }

func settingOf(t *testing.T, o Organization, module, name string) (string, bool) {
	t.Helper()
	var (
		got string
		ok  bool
	)
	err := InOrg(t.Context(), OrgScope(o), Options{ReadOnly: true}, func(ctx context.Context, tx Tx) (err error) {
		got, ok, err = ModuleSetting(ctx, tx, OrgScope(o), module, name)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return got, ok
}

// A cell writes a value for a setting of a module only after its rule takes it: a cell with no rule writes none, and a refused
// value writes nothing and no entry.
func TestACellWritesOnlyASettingItsRuleTakes(t *testing.T) {
	w := newWorld(t)
	if err := w.cell.SetModuleSetting(t.Context(), w.a, "notes", "max", "5"); !errors.Is(err, ErrNoSettingRule) {
		t.Fatalf("a cell with no rule: %v", err)
	}
	w.cell.settings = rule{}
	before := len(eventsOf(t, w.cell))
	for _, bad := range [][3]string{{"notes", "max", "bad"}, {"notes", "other", "1"}, {"billing", "max", "1"}} {
		if err := w.cell.SetModuleSetting(t.Context(), w.a, bad[0], bad[1], bad[2]); !errors.Is(err, ErrInvalidSetting) {
			t.Errorf("%v: %v", bad, err)
		}
	}
	if n := len(eventsOf(t, w.cell)); n != before {
		t.Fatalf("refused values left %d entries", n-before)
	}
}

// A value is written for one Organization only, and each change is an entry of the installation's trail written by the same
// transaction; a clear that changes nothing writes no entry.
func TestAnOrganizationsSettingIsWrittenForItAloneAndRecorded(t *testing.T) {
	w := newWorld(t)
	w.cell.settings = rule{}
	before := len(eventsOf(t, w.cell))
	for _, v := range []string{"5", "7"} {
		if err := w.cell.SetModuleSetting(t.Context(), w.a, "notes", "max", v); err != nil {
			t.Fatal(err)
		}
	}
	if got, ok := settingOf(t, w.a, "notes", "max"); got != "7" || !ok {
		t.Errorf("the Organization's value is %q, %v", got, ok)
	}
	if _, ok := settingOf(t, w.b, "notes", "max"); ok {
		t.Error("the value of one Organization is another's")
	}
	events := eventsOf(t, w.cell)
	if len(events) != before+2 || events[before].Kind != reasonSetModuleSetting || events[before].SubjectOrg != w.a.ID() ||
		string(events[before+1].Facts) != `{"module":"notes","setting":"max","value":"7"}` {
		t.Errorf("the entries: %+v", events[before:])
	}
	for range 2 {
		if err := w.cell.ClearModuleSetting(t.Context(), w.a, "notes", "max"); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := settingOf(t, w.a, "notes", "max"); ok {
		t.Error("a cleared value is still read")
	}
	if events = eventsOf(t, w.cell); len(events) != before+3 || events[before+2].Kind != reasonClearModuleSetting {
		t.Errorf("a clear, and a clear that changed nothing: %+v", events[before+2:])
	}
}

// failingRecorder is the cell's recorder with a failure after it: it first checks, through the transaction it is handed, what the
// act wrote before it asked for the entry, then records the entry with the cell's own recorder in that transaction, and only then
// fails. An act that wrote the entry in a transaction of its own, or wrote the change outside the one it recorded in, is seen at
// the check; one that leaves a change or an entry after the failure is seen by the reads of the test from a fresh transaction.
type failingRecorder struct {
	real   CellRecorder
	check  func(ctx context.Context, tx data.DBTX) error
	called *int
}

const errRecorderBroke Err = "the recorder broke"

func (r failingRecorder) RecordCell(ctx context.Context, tx data.DBTX, e CellEntry) error {
	*r.called++
	if err := r.check(ctx, tx); err != nil {
		return fmt.Errorf("in the transaction the entry is recorded in: %w", err)
	}
	if err := r.real.RecordCell(ctx, tx, e); err != nil {
		return err
	}
	return errRecorderBroke
}

// valueSeenBy is a check for failingRecorder: through the transaction it is handed, the value of notes.max of the Organization is the
// one wanted (or there is none), and its other value, notes.keep, is there: seeing it proves the transaction is bound to the
// Organization, as it must be to see the table behind the wall at all.
func valueSeenBy(o Organization, want string, wantOK bool) func(ctx context.Context, tx data.DBTX) error {
	return func(ctx context.Context, tx data.DBTX) error {
		kept, ok, err := ModuleSetting(ctx, tx, OrgScope(o), "notes", "keep")
		if err != nil {
			return err
		}
		if !ok || kept != "1" {
			return fmt.Errorf("the transaction does not see the Organization's other value: %q, %v", kept, ok)
		}
		got, ok, err := ModuleSetting(ctx, tx, OrgScope(o), "notes", "max")
		if err != nil {
			return err
		}
		if got != want || ok != wantOK {
			return fmt.Errorf("the value is %q, %v; want %q, %v", got, ok, want, wantOK)
		}
		return nil
	}
}

// A setting and its entry commit together: when the entry fails after the value was written (or removed) in the same
// transaction, the act fails and leaves neither the change nor an entry. Each case sees the change in the transaction the entry is
// recorded in, has the entry recorded there, then fails, and what is read from a fresh transaction is as it was before the act.
func TestASettingAndItsEntryCommitTogether(t *testing.T) {
	w := newWorld(t)
	w.cell.settings = anyRule{declares: true}
	if err := w.cell.SetModuleSetting(t.Context(), w.a, "notes", "max", "5"); err != nil {
		t.Fatal(err)
	}
	// Each Organization has another value that no case touches (see valueSeenBy).
	for _, o := range []Organization{w.a, w.b} {
		if err := w.cell.SetModuleSetting(t.Context(), o, "notes", "keep", "1"); err != nil {
			t.Fatal(err)
		}
	}
	was := w.cell.recorder
	seen := valueSeenBy
	cases := []struct {
		name  string
		org   Organization
		act   func() error
		check func(ctx context.Context, tx data.DBTX) error
		// after is what a fresh transaction reads when the act failed.
		after string
		kept  bool
	}{
		{"a change", w.a, func() error { return w.cell.SetModuleSetting(t.Context(), w.a, "notes", "max", "9") }, seen(w.a, "9", true), "5", true},
		{"a first value", w.b, func() error { return w.cell.SetModuleSetting(t.Context(), w.b, "notes", "max", "9") }, seen(w.b, "9", true), "", false},
		{"a clear", w.a, func() error { return w.cell.ClearModuleSetting(t.Context(), w.a, "notes", "max") }, seen(w.a, "", false), "5", true},
	}
	for _, c := range cases {
		before := len(eventsOf(t, w.cell))
		called := 0
		w.cell.recorder = failingRecorder{real: was, check: c.check, called: &called}
		err := c.act()
		w.cell.recorder = was
		if !errors.Is(err, errRecorderBroke) || called != 1 {
			t.Errorf("%s whose entry failed: %v, the entry asked for %d times", c.name, err, called)
		}
		if got, ok := settingOf(t, c.org, "notes", "max"); got != c.after || ok != c.kept {
			t.Errorf("after %s whose entry failed the value is %q, %v; want %q, %v", c.name, got, ok, c.after, c.kept)
		}
		if n := len(eventsOf(t, w.cell)); n != before {
			t.Errorf("%s whose entry failed left %d entries", c.name, n-before)
		}
	}
}

// An Organization being deleted is given no value.
func TestAnOrganizationBeingDeletedIsGivenNoSetting(t *testing.T) {
	w := newWorld(t)
	w.cell.settings = rule{}
	if _, err := w.cell.BeginDeletion(t.Context(), w.a.ID()); err != nil {
		t.Fatal(err)
	}
	if err := w.cell.SetModuleSetting(t.Context(), w.a, "notes", "max", "1"); !errors.Is(err, ErrGone) {
		t.Errorf("a value for an Organization being deleted: %v", err)
	}
}

// storedAndDropped is a world whose Organizations hold a value of notes.max, written when the build declared it, and whose cell's
// rule has since dropped every setting.
func storedAndDropped(t *testing.T) *world {
	t.Helper()
	w := newWorld(t)
	w.cell.settings = rule{}
	for _, o := range []Organization{w.a, w.b} {
		if err := w.cell.SetModuleSetting(t.Context(), o, "notes", "max", "5"); err != nil {
			t.Fatal(err)
		}
	}
	return w
}

// A value stored for a setting the build declares is not left over, and one for a setting it no longer declares is listed, but
// not for an Organization that is being deleted.
func TestAValueOfASettingTheBuildNoLongerDeclaresIsListed(t *testing.T) {
	w := storedAndDropped(t)
	scan, err := w.cell.LeftoverSettings(t.Context())
	if err != nil || len(scan.Found) != 0 || !scan.Complete {
		t.Fatalf("the values of a declared setting are left over: %+v, %v", scan, err)
	}
	w.cell.settings = anyRule{}
	if _, err = w.cell.BeginDeletion(t.Context(), w.b.ID()); err != nil {
		t.Fatal(err)
	}
	want := []LeftoverSetting{{Org: w.a.ID(), Module: "notes", Name: "max"}}
	if scan, err = w.cell.LeftoverSettings(t.Context()); err != nil || !slices.Equal(scan.Found, want) || !scan.Complete {
		t.Errorf("the left-over values: %+v, %v; want %v", scan, err, want)
	}
}

// The operator clears such a value: the clear is recorded and the list is empty again; a clear of a setting with no value writes
// nothing and records nothing.
func TestAValueOfASettingTheBuildNoLongerDeclaresIsCleared(t *testing.T) {
	w := storedAndDropped(t)
	w.cell.settings = anyRule{}
	before := len(eventsOf(t, w.cell))
	if err := w.cell.ClearModuleSetting(t.Context(), w.a, "notes", "max"); err != nil {
		t.Fatalf("a clear of a setting the build no longer declares: %v", err)
	}
	if err := w.cell.ClearModuleSetting(t.Context(), w.a, "notes", "other"); err != nil {
		t.Fatalf("a clear of a setting with no value: %v", err)
	}
	if _, ok := settingOf(t, w.a, "notes", "max"); ok {
		t.Error("the cleared value is still stored")
	}
	if events := eventsOf(t, w.cell); len(events) != before+1 || events[before].Kind != reasonClearModuleSetting {
		t.Errorf("the entries of the two clears: %+v", events[before:])
	}
	scan, err := w.cell.LeftoverSettings(t.Context())
	if err != nil || !scan.Complete || !slices.Equal(scan.Found, []LeftoverSetting{{Org: w.b.ID(), Module: "notes", Name: "max"}}) {
		t.Errorf("after the clear of one Organization's: %+v, %v", scan, err)
	}
}

// A cell made with no rule cannot say what a value is left over from.
func TestACellWithNoRuleListsNoLeftoverSettings(t *testing.T) {
	w := newWorld(t)
	if _, err := w.cell.LeftoverSettings(t.Context()); !errors.Is(err, ErrNoSettingRule) {
		t.Errorf("a cell with no rule: %v", err)
	}
}

// anyRule takes every value of every setting, and declares them all or none, as a build that has them or has dropped them.
type anyRule struct{ declares bool }

func (anyRule) CheckSetting(_, _, value string) (string, error) { return value, nil }

func (r anyRule) Declares(string, string) bool { return r.declares }

// The search is made of pages: with a page of one row, the entries of several Organizations and of several settings of one, and
// a setting given, taken away and given again, are read across pages, and each Organization's table is read across pages too.
// What is held is what the last entry of each setting says, in the order of the trail.
func TestTheSearchForLeftOverValuesReadsByPagesAndFollowsTheLastEntryOfEachSetting(t *testing.T) {
	w := newWorld(t)
	w.cell.scanPage = 1
	c := mustCreate(t, w.cell, "charlie")
	w.cell.settings = anyRule{declares: true}
	set := func(o Organization, name string) {
		t.Helper()
		if err := w.cell.SetModuleSetting(t.Context(), o, "notes", name, "1"); err != nil {
			t.Fatal(err)
		}
	}
	take := func(o Organization, name string) {
		t.Helper()
		if err := w.cell.ClearModuleSetting(t.Context(), o, "notes", name); err != nil {
			t.Fatal(err)
		}
	}
	set(w.a, "x")
	set(w.a, "y")
	set(w.a, "z")
	take(w.a, "y") // given, then taken away
	set(w.b, "x")
	take(w.b, "x")
	set(w.b, "x") // given, taken away, given again
	set(c, "x")
	take(c, "x") // given, then taken away
	w.cell.settings = anyRule{}
	scan, err := w.cell.LeftoverSettings(t.Context())
	if err != nil || !scan.Complete {
		t.Fatalf("the scan: %+v, %v", scan, err)
	}
	var got []string
	for _, l := range scan.Found {
		got = append(got, l.Org.String()+" "+l.Module+"."+l.Name)
	}
	var want []string
	for _, l := range []LeftoverSetting{{w.a.ID(), "notes", "x"}, {w.a.ID(), "notes", "z"}, {w.b.ID(), "notes", "x"}} {
		want = append(want, l.Org.String()+" "+l.Module+"."+l.Name)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("found\n%v\nwant\n%v", got, want)
	}
}

// Another cell's Organizations are not this cell's to look at: on one database, the search of a cell does not stop at an
// Organization that lives in another (which the door refuses with ErrNotHere), and does not list its values.
func TestTheSearchForLeftOverValuesIgnoresTheOrganizationsOfAnotherCell(t *testing.T) {
	w := newWorld(t)
	other := cellOn(t, w.cell.pool, "c2")
	foreign := mustCreate(t, other, "foreign")
	for _, c := range []*Cell{w.cell, other} {
		c.settings = anyRule{declares: true}
	}
	if err := w.cell.SetModuleSetting(t.Context(), w.a, "notes", "x", "1"); err != nil {
		t.Fatal(err)
	}
	if err := other.SetModuleSetting(t.Context(), foreign, "notes", "x", "1"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*Cell{w.cell, other} {
		c.settings = anyRule{}
	}
	// The entries the search reads are those of this cell's Organizations: the door's refusal (ErrNotHere) is not what keeps the
	// others out of the search.
	var entries []tenancydb.ListSettingEntriesRow
	err := w.cell.unbound(t.Context(), true, func(ctx context.Context, q *tenancydb.Queries) (err error) {
		entries, err = q.ListSettingEntries(ctx, tenancydb.ListSettingEntriesParams{HomeCell: "c1", Topic: reasonSetModuleSetting, PageSize: 10})
		return err
	})
	if err != nil || len(entries) != 1 || entries[0].OrgID != w.a.ID() {
		t.Errorf("the entries read for the first cell: %+v, %v", entries, err)
	}
	scan, err := w.cell.LeftoverSettings(t.Context())
	if err != nil || !scan.Complete || !slices.Equal(scan.Found, []LeftoverSetting{{Org: w.a.ID(), Module: "notes", Name: "x"}}) {
		t.Errorf("the first cell: %+v, %v", scan, err)
	}
	scan, err = other.LeftoverSettings(t.Context())
	if err != nil || !scan.Complete || !slices.Equal(scan.Found, []LeftoverSetting{{Org: foreign.ID(), Module: "notes", Name: "x"}}) {
		t.Errorf("the second cell: %+v, %v", scan, err)
	}
}

// A scan whose context has ended says it is not complete, with the error, and finds nothing it did not read.
func TestAScanWhoseTimeIsUpIsNotComplete(t *testing.T) {
	w := newWorld(t)
	w.cell.settings = anyRule{declares: true}
	if err := w.cell.SetModuleSetting(t.Context(), w.a, "notes", "x", "1"); err != nil {
		t.Fatal(err)
	}
	w.cell.settings = anyRule{}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	scan, err := w.cell.LeftoverSettings(ctx)
	if !errors.Is(err, context.Canceled) || scan.Complete || len(scan.Found) != 0 {
		t.Errorf("a scan with no time: %+v, %v", scan, err)
	}
}
