package testlib

import (
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// The owner login the helper connects for a test that runs what only the owner may: it is the owner, the login that migrates.
func TestOwnerPoolConnectsAsTheOwner(t *testing.T) {
	pool := OwnerPool(t)
	var who string
	if err := pool.QueryRow(t.Context(), "SELECT current_user::text").Scan(&who); err != nil {
		t.Fatal(err)
	}
	if who != OwnerLogin {
		t.Fatalf("OwnerPool connects as %q, want %q", who, OwnerLogin)
	}
}

// ChangeTriggers runs the changes of the kernel's triggers as the owner, and HasSettingsTrigger reads whether the trigger of the
// module settings is there: the change that drops it takes it away, and the one that makes it brings it back.
func TestChangeTriggersAreMadeAndReadBack(t *testing.T) {
	url := DatabaseURL(t)
	if !HasSettingsTrigger(t, url) {
		t.Fatal("a database of this build has no trigger of the module settings")
	}
	ChangeTriggers(t, url, DropSettingsTrigger)
	if HasSettingsTrigger(t, url) {
		t.Error("the trigger is there after the change that drops it")
	}
	ChangeTriggers(t, url, SettingsTriggerOnInsert)
	if !HasSettingsTrigger(t, url) {
		t.Error("the trigger is absent after the change that makes it")
	}
	r := &recorder{TB: t}
	if !catch(func() { ChangeTriggers(r, url, "no_such_change") }) || r.failed == "" {
		t.Fatalf("a change that is not one of the list ran (failed=%q)", r.failed)
	}
}

// DatabaseURLBefore is the database of the run before a rollout: every migration of this build but the removing one named, which
// the run after it applies. The trigger that migration adds is absent there, and a migration that is not removing is refused.
func TestDatabaseURLBeforeHoldsBackTheRemovingMigration(t *testing.T) {
	before := DatabaseURLBeforeKernel(t, "contract_module_settings_recorded")
	if HasSettingsTrigger(t, before) {
		t.Error("the trigger of the removing migration is on the database before the rollout")
	}
	r := &recorder{TB: t}
	if !catch(func() { DatabaseURLBefore(r, data.KernelName, 1) }) || r.failed == "" {
		t.Fatalf("a migration that is not removing was held back (failed=%q)", r.failed)
	}
	if !catch(func() { DatabaseURLBeforeKernel(r, "no_such_migration") }) || r.failed == "" {
		t.Fatalf("a name the kernel has no migration of was accepted (failed=%q)", r.failed)
	}
}

// DatabaseURLAwaitingKernel holds back removing migrations only: what a later build only added is on the database.
func TestDatabaseURLAwaitingKernelHoldsBackTheRemovingMigrationsAndNoOthers(t *testing.T) {
	url := DatabaseURLAwaitingKernel(t, "contract_module_settings_recorded")
	if HasSettingsTrigger(t, url) {
		t.Error("the trigger of the removing migration is on the database that awaits it")
	}
	r := &recorder{TB: t}
	for _, name := range []string{"no_such_migration", "station_objects"} {
		if !catch(func() { DatabaseURLAwaitingKernel(r, name) }) || r.failed == "" {
			t.Fatalf("%s is no removing migration of the kernel and was accepted", name)
		}
		r.failed = ""
	}
}
