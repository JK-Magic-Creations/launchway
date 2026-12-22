package data_test

import (
	"errors"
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

// schemaWithout is the kernel's schema of a database that has applied every migration of the build except the one called name.
func schemaWithout(t *testing.T, name string) (data.KernelSchema, error) {
	t.Helper()
	var versions []int32
	found := false
	for _, m := range kernelFiles(t) {
		if m.Name == name {
			found = true
			continue
		}
		versions = append(versions, m.Version)
	}
	if !found {
		t.Fatalf("the kernel has no migration %s", name)
	}
	return data.KernelSchemaOf(versions)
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
		"contract_module_settings_recorded":      {"module_settings_recorded"},
		"contract_people_recorded":               {"people_recorded", "person_passkeys_recorded", "memberships_recorded"},
		"contract_host_tokens_owner_only":        {"tokens_host_owner_only"},
		"contract_host_owner_members_owner_only": {"members_host_owner_only", "memberships_host_owner_only"},
		"contract_person_ssh_keys_recorded":      {"person_ssh_keys_recorded"},
		"contract_deploy_keys_recorded":          {"deploy_keys_recorded"},
		"contract_storage_roots_owner_only":      {"storage_roots_owner_only"},
		"contract_identity_connections_recorded": {"identity_connections_recorded"},
		"contract_external_identities_recorded":  {"external_identities_recorded"},
	} {
		schema, err := schemaWithout(t, held)
		if err != nil {
			t.Fatal(err)
		}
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
	got, err := wholeSchema(t).UnitFunctions()
	if err != nil || len(got) != 3 {
		t.Fatalf("every migration applied: %v, %v", got, err)
	}
	var last data.Migration
	for _, m := range kernelFiles(t) {
		if m.Name == "unit_commit" {
			last = m
		}
	}
	for name, body := range got {
		if want, ok := data.FunctionBody(last.SQL, name); !ok || body != want || strings.TrimSpace(body) == "" {
			t.Errorf("%s: the body is not the last migration's: %q", name, body)
		}
	}
}

// Only a removing migration may be missing from the ledger: an expanding one the build has and the ledger lacks is an error, not a
// migration that waits, and a removing one that waits is not.
func TestOnlyARemovingMigrationMayWaitForTheRunAfterARollout(t *testing.T) {
	if _, err := schemaWithout(t, "unit_commit"); !errors.Is(err, data.ErrBehind) {
		t.Errorf("an expanding migration missing from the ledger: %v", err)
	}
	schema, err := schemaWithout(t, "contract_module_settings_recorded")
	if err != nil || len(schema.Held()) != 1 {
		t.Errorf("a removing migration missing from the ledger: %v, %v", schema.Held(), err)
	}
}

const trigger = " BEFORE INSERT ON kernel.a FOR EACH ROW EXECUTE FUNCTION kernel.f();"

// The triggers a migration creates are read from the statements of the file, as PostgreSQL reads them: not from a comment, a text
// or a function's body, with an identifier folded to lower case unless it is quoted, by the table with its schema, all of them.
func TestTheTriggersAMigrationCreatesAreReadAsPostgreSQLReadsThem(t *testing.T) {
	for name, c := range map[string]struct {
		sql  string
		want []string
	}{
		"a line comment":         {"-- CREATE TRIGGER gone" + trigger + "\nCREATE TRIGGER here" + trigger, []string{"here kernel.a"}},
		"a block comment":        {"/* CREATE TRIGGER gone" + trigger + " */ CREATE TRIGGER here" + trigger, []string{"here kernel.a"}},
		"a nested block comment": {"/* a /* b */ CREATE TRIGGER gone" + trigger + " */ CREATE TRIGGER here" + trigger, []string{"here kernel.a"}},
		"a function's body": {"CREATE FUNCTION kernel.w() RETURNS void LANGUAGE plpgsql AS $w$ BEGIN EXECUTE 'CREATE TRIGGER gone" + trigger + "'; END $w$;",
			nil},
		"mixed case, unquoted":            {"CREATE TRIGGER Things_Recorded BEFORE INSERT ON Kernel.Things FOR EACH ROW EXECUTE FUNCTION kernel.f();", []string{"things_recorded kernel.things"}},
		"quoted":                          {`CREATE TRIGGER "Things_Recorded" BEFORE INSERT ON "Kernel"."Things" FOR EACH ROW EXECUTE FUNCTION kernel.f();`, []string{"Things_Recorded Kernel.Things"}},
		"quoted with a quote":             {`CREATE TRIGGER "a""b" AFTER DELETE ON kernel.t FOR EACH STATEMENT EXECUTE FUNCTION kernel.f();`, []string{`a"b kernel.t`}},
		"two in one file":                 {"CREATE TRIGGER one" + trigger + "\nCREATE OR REPLACE TRIGGER two AFTER UPDATE ON kernel.b FOR EACH ROW EXECUTE FUNCTION kernel.f();", []string{"one kernel.a", "two kernel.b"}},
		"the same name on another schema": {"CREATE TRIGGER one" + trigger + " CREATE TRIGGER one BEFORE INSERT ON other.a FOR EACH ROW EXECUTE FUNCTION kernel.f();", []string{"one kernel.a", "one other.a"}},
	} {
		if got := data.CreatedTriggers(c.sql); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

const head = "CREATE OR REPLACE FUNCTION kernel.unit_commit() RETURNS trigger LANGUAGE plpgsql AS "

// The body of a function is the one its last definition in the file gives, read from the statement and not from a comment or from
// a text that mentions one, between the quotes the statement opens it with, with the body's own comments kept as written.
func TestTheBodyOfAFunctionIsThatOfItsLastDefinitionInTheFile(t *testing.T) {
	for name, c := range map[string]struct {
		sql, want string
		ok        bool
	}{
		"one":              {head + "$commit$ BEGIN RETURN NULL; END $commit$;", " BEGIN RETURN NULL; END ", true},
		"two":              {head + "$a$ first $a$;\n" + head + "$b$ second $b$;", " second ", true},
		"a comment after":  {head + "$a$ first $a$;\n-- " + head + "$b$ second $b$;", " first ", true},
		"a block comment":  {"/* " + head + "$b$ second $b$; */\n" + head + "$a$ first $a$;", " first ", true},
		"a comment in it":  {head + "$a$ -- a note\n RETURN NULL; /* b */ $a$;", " -- a note\n RETURN NULL; /* b */ ", true},
		"another function": {"CREATE FUNCTION kernel.unit_written() RETURNS trigger LANGUAGE plpgsql AS $a$ x $a$;", "", false},
		"another schema":   {"CREATE FUNCTION other.unit_commit() RETURNS trigger LANGUAGE plpgsql AS $a$ x $a$;", "", false},
		"quoted":           {`CREATE FUNCTION "kernel"."unit_commit"() RETURNS trigger LANGUAGE plpgsql AS $a$ y $a$;`, " y ", true},
		"mixed case":       {"create function Kernel.Unit_Commit() returns trigger language plpgsql as $a$ z $a$;", " z ", true},
		"inside another":   {"CREATE FUNCTION kernel.w() RETURNS void LANGUAGE sql AS $w$ " + head + "$a$ x $a$; $w$;", "", false},
	} {
		body, ok := data.FunctionBody(c.sql, "unit_commit")
		if ok != c.ok || body != c.want {
			t.Errorf("%s: %q, %v; want %q, %v", name, body, ok, c.want, c.ok)
		}
	}
}
