package core

import (
	"context"
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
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
// value, or a clear of a setting the rule does not declare, writes nothing and no entry.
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
	if err := w.cell.ClearModuleSetting(t.Context(), w.a, "notes", "other"); !errors.Is(err, ErrInvalidSetting) {
		t.Errorf("a clear of a setting the rule does not declare: %v", err)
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

// failingRecorder fails every entry, after the change it records was written in the same transaction.
type failingRecorder struct{ calls *int }

const errRecorderBroke Err = "the recorder broke"

func (r failingRecorder) RecordCell(context.Context, data.DBTX, CellEntry) error {
	*r.calls++
	return errRecorderBroke
}

// A setting and its entry commit together: when the entry fails after the value was written (or removed) in the same
// transaction, the act fails and leaves neither the change nor an entry.
func TestASettingAndItsEntryCommitTogether(t *testing.T) {
	w := newWorld(t)
	w.cell.settings = rule{}
	if err := w.cell.SetModuleSetting(t.Context(), w.a, "notes", "max", "5"); err != nil {
		t.Fatal(err)
	}
	before := len(eventsOf(t, w.cell))
	was, calls := w.cell.recorder, 0
	w.cell.recorder = failingRecorder{calls: &calls}
	if err := w.cell.SetModuleSetting(t.Context(), w.a, "notes", "max", "9"); !errors.Is(err, errRecorderBroke) {
		t.Errorf("a change whose entry failed: %v", err)
	}
	if err := w.cell.SetModuleSetting(t.Context(), w.b, "notes", "max", "9"); !errors.Is(err, errRecorderBroke) {
		t.Errorf("a first value whose entry failed: %v", err)
	}
	if err := w.cell.ClearModuleSetting(t.Context(), w.a, "notes", "max"); !errors.Is(err, errRecorderBroke) {
		t.Errorf("a clear whose entry failed: %v", err)
	}
	w.cell.recorder = was
	if calls != 3 {
		t.Fatalf("the entry was asked for %d times, not after each of the 3 writes", calls)
	}
	if got, ok := settingOf(t, w.a, "notes", "max"); got != "5" || !ok {
		t.Errorf("after a failed change and a failed clear the value is %q, %v", got, ok)
	}
	if _, ok := settingOf(t, w.b, "notes", "max"); ok {
		t.Error("a first value whose entry failed was kept")
	}
	if n := len(eventsOf(t, w.cell)); n != before {
		t.Errorf("the failed acts left %d entries", n-before)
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
