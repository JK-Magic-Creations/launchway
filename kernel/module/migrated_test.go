package module_test

import (
	"context"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// A module reads which of its own migrations the database has had, by their names, in its unit: a removing one that waits for the older servers
// to stop is not there yet. The name of a migration it does not have, the kernel's too, is an error and not a no that would last for ever.
func TestAModuleAsksWhichOfItsOwnMigrationsTheDatabaseHasHad(t *testing.T) {
	files := migrationsOf("0001_notes.sql", "0002_contract_notes_rest.sql")
	m := with("notes", func(m *module.Manifest) { m.Migrations, m.Participant = files, noErase{} })
	var kit *module.Kit
	m.start = func(_ context.Context, k *module.Kit) error { kit = k; return nil }
	set, err := module.Load(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = set.Start(t.Context(), deps()); err != nil {
		t.Fatal(err)
	}
	source := wall.SourceOf("notes", wall.Migrations{FS: files.FS})
	cell, _ := wall.NewCellWith(t, wall.Pool{Database: testlib.DatabaseURLBeforeNamed(t, "notes", "contract_notes_rest", source)})
	units := worktest.Units{Module: "notes", Recorder: recordtest.Memory(), Checker: wall.Checker(t, cell)}
	if err = units.Do(t.Context(), wall.NewOrganization(t, cell, "acme"), true, func(ctx context.Context, u *work.Unit) error {
		for name, want := range map[string]bool{"notes": true, "contract_notes_rest": false} {
			if had, merr := kit.Migrated(ctx, u, name); merr != nil || had != want {
				t.Errorf("%s: %v %v, want %v", name, had, merr, want)
			}
		}
		for _, name := range []string{"contract_validate_session_proof", "0001_notes", "note", ""} {
			if had, merr := kit.Migrated(ctx, u, name); merr == nil || had {
				t.Errorf("%q is no migration of the module: %v %v, want an error", name, had, merr)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
