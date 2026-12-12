package core

import (
	"context"
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"
)

func limitOf(t *testing.T, o Organization, key LimitKey) int64 {
	t.Helper()
	var got int64
	err := InOrg(t.Context(), OrgScope(o), Options{ReadOnly: true}, func(ctx context.Context, tx Tx) (err error) {
		got, err = Limit(ctx, tx, OrgScope(o), key)
		return err
	})
	if err != nil {
		t.Fatalf("%s: %v", key, err)
	}
	return got
}

func TestAnOrganizationHasTheDefaultLimitsUntilTheOperatorSetsOne(t *testing.T) {
	w := newWorld(t)
	for _, key := range LimitKeys() {
		if got := limitOf(t, w.a, key); got != key.Default() || got <= 0 {
			t.Errorf("%s is %d, want the default %d", key, got, key.Default())
		}
	}
	if err := w.cell.SetLimit(t.Context(), w.a, LimitRunningJobs, 3); err != nil {
		t.Fatal(err)
	}
	if err := w.cell.SetLimit(t.Context(), w.a, LimitRunningJobs, 7); err != nil {
		t.Fatalf("setting a limit again: %v", err)
	}
	if got := limitOf(t, w.a, LimitRunningJobs); got != 7 {
		t.Errorf("A's running jobs is %d, want 7", got)
	}
	if got := limitOf(t, w.b, LimitRunningJobs); got != LimitRunningJobs.Default() {
		t.Errorf("B's running jobs is %d after A's was set: want the default", got)
	}
	if got := limitOf(t, w.a, LimitStorageBytes); got != LimitStorageBytes.Default() {
		t.Errorf("A's storage is %d: another limit changed", got)
	}
	if err := w.cell.SetLimit(t.Context(), w.a, LimitRunningJobs, 0); err != nil || limitOf(t, w.a, LimitRunningJobs) != 0 {
		t.Errorf("a limit of zero is allowed: %v", err)
	}
}

func TestALimitThatIsNotOneOrIsNegativeIsRefused(t *testing.T) {
	w := newWorld(t)
	if err := w.cell.SetLimit(t.Context(), w.a, "cpu_seconds", 1); !errors.Is(err, ErrInvalidLimit) {
		t.Errorf("an unknown limit: %v", err)
	}
	if err := w.cell.SetLimit(t.Context(), w.a, LimitRunningJobs, -1); !errors.Is(err, ErrInvalidLimit) {
		t.Errorf("a negative amount: %v", err)
	}
	err := InOrg(t.Context(), OrgScope(w.a), Options{ReadOnly: true}, func(ctx context.Context, tx Tx) error {
		_, lerr := Limit(ctx, tx, OrgScope(w.a), "cpu_seconds")
		return lerr
	})
	if !errors.Is(err, ErrInvalidLimit) {
		t.Errorf("reading an unknown limit: %v", err)
	}
	err = InOrg(t.Context(), OrgScope(w.a), Options{ReadOnly: true}, func(ctx context.Context, tx Tx) error {
		_, lerr := Limit(ctx, tx, Scope{}, LimitRunningJobs)
		return lerr
	})
	if !errors.Is(err, ErrNoScope) {
		t.Errorf("reading with no scope: %v", err)
	}
}

// The names in the code and the names the table allows are one list: every key is accepted by the table, and a name that is
// not a key is refused by it (the CHECK), even when the Go code is bypassed.
func TestTheTableAllowsExactlyTheLimitKeysOfTheCode(t *testing.T) {
	w := newWorld(t)
	try := func(key string) error {
		return InOrg(t.Context(), OrgScope(w.b), Options{}, func(ctx context.Context, tx Tx) error {
			_, err := tenancydb.New(tx).SetLimit(ctx, tenancydb.SetLimitParams{OrgID: w.b.ID(), ID: newID(t), LimitKey: key, Amount: 1})
			return err
		})
	}
	for _, key := range LimitKeys() {
		if err := try(string(key)); err != nil {
			t.Errorf("the table refuses the limit %s: %v", key, err)
		}
	}
	err := try("cpu_seconds")
	if kind, name, ok := data.Violation(err); !ok || kind != data.CheckViolation || name != "organization_limits_limit_key_check" {
		t.Errorf("an unknown key: %v", err)
	}
}

func TestSettingALimitWorksOnASuspendedOrganizationAndNotOnOneBeingDeleted(t *testing.T) {
	w := newWorld(t)
	if _, err := w.cell.Suspend(t.Context(), w.a.ID()); err != nil {
		t.Fatal(err)
	}
	if err := w.cell.SetLimit(t.Context(), w.a, LimitRunningJobs, 1); err != nil {
		t.Fatalf("a limit of a suspended Organization: %v", err)
	}
	if got := limitOf(t, w.a, LimitRunningJobs); got != 1 {
		t.Errorf("the limit is %d, want 1", got)
	}
	if _, err := w.cell.BeginDeletion(t.Context(), w.a.ID()); err != nil {
		t.Fatal(err)
	}
	if err := w.cell.SetLimit(t.Context(), w.a, LimitRunningJobs, 2); !errors.Is(err, ErrGone) {
		t.Errorf("a limit of an Organization being deleted: %v", err)
	}
	if LimitKey("nothing").Default() != 0 || LimitKey("nothing").Valid() {
		t.Error("a key that is not a limit has a default")
	}
}

func TestSettingALimitLeavesAnEventInTheSameTransaction(t *testing.T) {
	w := newWorld(t)
	before := len(eventsOf(t, w.cell))
	if err := w.cell.SetLimit(t.Context(), w.a, LimitStorageBytes, 5); err != nil {
		t.Fatal(err)
	}
	events := eventsOf(t, w.cell)
	if len(events) != before+1 || events[len(events)-1].Kind != reasonSetLimit || events[len(events)-1].SubjectOrg != w.a.ID() || string(events[len(events)-1].Facts) != `{"amount":5,"limit":"storage_bytes"}` {
		t.Errorf("events %+v", events[before:])
	}
	if err := w.cell.SetLimit(t.Context(), w.a, "cpu_seconds", 5); err == nil || len(eventsOf(t, w.cell)) != before+1 {
		t.Errorf("a refused limit left an event")
	}
}
