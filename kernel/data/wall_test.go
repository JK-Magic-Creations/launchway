package data_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// kernelFiles are the kernel's migrations.
func kernelFiles(t *testing.T) []data.Migration {
	t.Helper()
	files, err := data.Load(data.KernelSource())
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// schemaWithout is the kernel's schema of a database that lacks the migration called name and every one after it, which the run
// before a rollout holds back, and the number of that migration.
func schemaWithout(t *testing.T, name string) data.KernelSchema {
	t.Helper()
	var versions []int32
	for _, m := range kernelFiles(t) {
		if m.Name == name {
			schema, err := data.KernelSchemaOf(versions)
			if err != nil {
				t.Fatal(err)
			}
			return schema
		}
		versions = append(versions, m.Version)
	}
	t.Fatalf("the kernel has no migration %s", name)
	return data.KernelSchema{}
}

// wholeSchema is the kernel's schema of a database that has applied every migration of the build.
func wholeSchema(t *testing.T) data.KernelSchema {
	t.Helper()
	var versions []int32
	for _, m := range kernelFiles(t) {
		versions = append(versions, m.Version)
	}
	schema, err := data.KernelSchemaOf(versions)
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// without is the list without the entries that name a trigger.
func without(list []string, names ...string) []string {
	return slices.DeleteFunc(slices.Clone(list), func(e string) bool {
		return slices.ContainsFunc(names, func(n string) bool { return strings.Contains(e, " TRIGGER "+n+" ") })
	})
}

// A database that has applied every migration of the build is held to every trigger of the kernel's list, whatever it has.
func TestADatabaseWithEveryMigrationIsHeldToEveryTriggerOfTheKernel(t *testing.T) {
	schema := wholeSchema(t)
	if got := schema.Triggers(nil); !slices.Equal(got, data.KernelTriggers()) {
		t.Errorf("no trigger there: %v", got)
	}
	if held := schema.Held(); len(held) != 0 {
		t.Errorf("holds back %v", held)
	}
}

// A database that holds a removing migration back may lack what that migration adds, and only that; what it has must be the list's.
func TestADatabaseThatHoldsARemovingMigrationBackMayLackWhatItAddsAndNothingElse(t *testing.T) {
	all := data.KernelTriggers()
	for held, adds := range map[string][]string{
		"contract_module_settings_recorded": {"module_settings_recorded"},
		"contract_people_recorded":          {"people_recorded", "person_passkeys_recorded", "memberships_recorded"},
	} {
		schema := schemaWithout(t, held)
		lacking := without(all, adds...)
		if len(lacking) != len(all)-len(adds) {
			t.Fatalf("%s: the list does not name %v", held, adds)
		}
		if got := schema.Triggers(lacking); !slices.Equal(got, lacking) {
			t.Errorf("%s held, its triggers not there: asked for %v", held, got)
		}
		if got := schema.Triggers(all); !slices.Equal(got, all) {
			t.Errorf("%s held, its triggers there as the kernel's: asked for %v", held, got)
		}
		changed := slices.Clone(all)
		for i, e := range changed {
			if strings.Contains(e, " TRIGGER "+adds[0]+" ") {
				changed[i] = strings.Replace(e, "BEFORE", "AFTER", 1)
			}
		}
		if got := schema.Triggers(changed); slices.Equal(got, changed) {
			t.Errorf("%s held, a trigger of it there and changed: the database is taken for the kernel's", held)
		}
		asked := schema.Triggers(nil)
		for _, applied := range []string{"organizations_recorded", "directory_keys_recorded", "jobs_counted_on_insert"} {
			if len(without(asked, applied)) == len(asked) {
				t.Errorf("%s held: %s, of a migration applied, is not asked for", held, applied)
			}
		}
		if len(without(asked, adds...)) != len(asked) {
			t.Errorf("%s held, no trigger there: asked for %v", held, adds)
		}
	}
}

// The functions of the check at commit are those the last applied migration that writes them wrote.
func TestTheFunctionsOfTheCheckAreThoseTheLastAppliedMigrationWrote(t *testing.T) {
	all, err := wholeSchema(t).UnitFunctions()
	if err != nil || len(all) != 3 {
		t.Fatalf("every migration applied: %v, %v", all, err)
	}
	for name, f := range all {
		if f.Optional || strings.TrimSpace(f.Body) == "" {
			t.Errorf("%s with every migration applied: %+v", name, f)
		}
	}
	got, err := schemaWithout(t, "unit_commit").UnitFunctions()
	if err != nil {
		t.Fatal(err)
	}
	if got["unit_written"].Optional || got["unit_written"].Body == all["unit_written"].Body {
		t.Errorf("before unit_commit, the body of unit_written is the earlier migration's: %+v", got["unit_written"])
	}
}

// A function that only a migration not applied yet writes may be missing, and is held to the body that migration writes.
func TestAFunctionOnlyAMigrationNotAppliedWritesMayBeMissing(t *testing.T) {
	all, err := wholeSchema(t).UnitFunctions()
	if err != nil {
		t.Fatal(err)
	}
	got, err := schemaWithout(t, "unit_commit").UnitFunctions()
	if err != nil {
		t.Fatal(err)
	}
	if !got["unit_commit"].Optional || !got["unit_recorded"].Optional || got["unit_commit"].Body != all["unit_commit"].Body {
		t.Errorf("before unit_commit, the functions that migration adds are optional: %+v", got)
	}
}
