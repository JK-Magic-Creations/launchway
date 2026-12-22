package work_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// settingsContract is the removing migration of the kernel that adds the trigger of the module settings (kernel.module_settings_recorded):
// held until after a rollout, so absent from a database in the middle of one.
const settingsContract = "contract_module_settings_recorded"

// stateOf is a database as the two ends of a rollout have it: "rollout" is migrated without the removing migration that adds the
// trigger of the module settings (the run before the rollout held it back, the older build still serves), "contracted" with it.
func stateOf(t *testing.T, state string) string {
	t.Helper()
	if state == "contracted" {
		_, url := wall.NewCellAt(t)
		if !testlib.HasSettingsTrigger(t, url) {
			t.Fatal("a database with every migration applied lacks the trigger of the module settings")
		}
		return url
	}
	url := testlib.DatabaseURLBeforeKernel(t, settingsContract)
	if testlib.HasSettingsTrigger(t, url) {
		t.Fatal("a database before the removing migration has the trigger of the module settings")
	}
	return url
}

func checkerOn(t *testing.T, url string) error {
	t.Helper()
	cell, _ := wall.NewCellWith(t, wall.Pool{Database: url})
	_, err := wall.NewChecker(t.Context(), cell, nil)
	return err
}

func refusedFor(err error) []string {
	var refused *work.NotMarkedError
	if errors.As(err, &refused) && errors.Is(err, work.ErrNotMarked) {
		return refused.Differs
	}
	return nil
}

// A removing migration of a release that an expanding one follows has no window in which a new build may start without it: the
// ledger keeps that build behind until the run after the rollout applies the removing one. The settings trigger's removing
// migration has been followed by an expanding one (the stations), so only the contracted state can be built here; the window
// itself is covered where a removing migration is the last of its source, by TestTheBuildStartsWhileEachRemovingMigrationIsHeld.
func TestTheCheckerStartsInTheContractedStateAndOnlyThen(t *testing.T) {
	if err := checkerOn(t, stateOf(t, "contracted")); err != nil {
		t.Errorf("a database whose removing migration is applied: %v", err)
	}
	url := stateOf(t, "contracted")
	testlib.ChangeTriggers(t, url, testlib.DropSettingsTrigger)
	if got := refusedFor(checkerOn(t, url)); !slices.Equal(got, []string{"the triggers outside the wall"}) {
		t.Errorf("a database whose removing migration is applied and lacks its trigger: %v", got)
	}
}

// What a held migration may leave absent is only what it adds, and nothing else is let through in either state: a trigger of the
// kernel's list that is there must be exactly the one the kernel lists, and no trigger outside the list may exist.
func TestTheCheckerRefusesWhatIsNotTheKernelsInEveryState(t *testing.T) {
	for _, state := range []string{"contracted"} {
		for name, change := range map[string]string{
			"an unknown trigger":                testlib.AddStrayTrigger,
			"the trigger fires on fewer events": testlib.SettingsTriggerOnInsert,
			"the trigger turned off":            testlib.SettingsTriggerOff,
			"the trigger runs another function": testlib.SettingsTriggerOtherFunction,
		} {
			url := stateOf(t, state)
			testlib.ChangeTriggers(t, url, change)
			if err := checkerOn(t, url); len(refusedFor(err)) == 0 {
				t.Errorf("%s, %s: not refused: %v", state, name, err)
			}
		}
	}
}

// The start-up check compares lists that the database orders by its own collation with the kernel's: a database that does not
// order text as bytes is accepted all the same, and a change in it is still seen.
func TestTheCheckerStartsWhateverCollationTheDatabaseHas(t *testing.T) {
	url := testlib.LinguisticDatabaseURL(t)
	if err := checkerOn(t, url); err != nil {
		t.Fatalf("a database with a linguistic collation: %v", err)
	}
	testlib.ChangeTriggers(t, url, testlib.DropSettingsTrigger)
	if got := refusedFor(checkerOn(t, url)); !slices.Equal(got, []string{"the triggers outside the wall"}) {
		t.Errorf("a trigger dropped from it: %v", got)
	}
}
