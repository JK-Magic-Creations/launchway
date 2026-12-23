package testlib

import (
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// The changes of the kernel's triggers and columns a test makes, as the owner login: each is a script
// of ddl/ run on the database of an address of DatabaseURL.
const (
	// DropSettingsTrigger drops the trigger of the module settings (kernel.module_settings_recorded).
	DropSettingsTrigger = "trigger_drop_settings"
	// AddStrayTrigger adds a trigger the kernel does not list, on a table of the kernel's.
	AddStrayTrigger = "trigger_stray"
	// SettingsTriggerOnInsert makes the trigger of the module settings fire on inserts only; SettingsTriggerOff makes it as the
	// kernel's and turns it off; SettingsTriggerOtherFunction makes it run another function. Each makes the trigger if it is absent.
	SettingsTriggerOnInsert      = "trigger_settings_fewer_events"
	SettingsTriggerOff           = "trigger_settings_off"
	SettingsTriggerOtherFunction = "trigger_settings_other_function"
	// SweepNamesLinguistic gives the names of the records of a look a collation that ignores punctuation at first, as en_US.UTF-8
	// does with some C libraries: no statement may take a range of names to be a prefix of them.
	SweepNamesLinguistic = "sweep_names_linguistic"
)

// ChangeTriggers runs one of these changes as the owner login on the database of appURL, as an administrator's change by
// hand would be.
func ChangeTriggers(t testing.TB, appURL, change string) {
	t.Helper()
	script := ddlText(change + ".sql")
	if script == "" {
		t.Fatalf("%q is not one of the changes of triggers", change)
	}
	pool, err := pgxpool.New(t.Context(), OwnerURL(t, appURL))
	if err != nil {
		t.Fatalf("connect as the owner: %v", err)
	}
	defer pool.Close()
	if _, err = pool.Exec(t.Context(), script, pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatalf("change the triggers (%s): %v", change, err)
	}
}

// HasSettingsTrigger says whether the database of appURL has the trigger of the module settings.
func HasSettingsTrigger(t testing.TB, appURL string) bool {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), OwnerURL(t, appURL))
	if err != nil {
		t.Fatalf("connect as the owner: %v", err)
	}
	defer pool.Close()
	var n int
	if err = pool.QueryRow(t.Context(), ddlText("trigger_settings_count.sql")).Scan(&n); err != nil {
		t.Fatalf("count the triggers: %v", err)
	}
	return n > 0
}

// DatabaseURLBeforeKernel is DatabaseURLBefore for the removing migration of the kernel named name (the name without its number and
// its extension, such as contract_module_settings_recorded).
func DatabaseURLBeforeKernel(t testing.TB, name string, sources ...data.Source) string {
	t.Helper()
	return DatabaseURLBeforeNamed(t, data.KernelName, name, sources...)
}

// DatabaseURLBeforeNamed is DatabaseURLBefore for the removing migration of source named name (the name without its number and its extension).
func DatabaseURLBeforeNamed(t testing.TB, source, name string, sources ...data.Source) string {
	t.Helper()
	files, err := data.Load(append([]data.Source{data.KernelSource()}, sources...)...)
	if err != nil {
		t.Fatalf("load the migrations: %v", err)
	}
	for _, m := range files {
		if m.Source == source && m.Name == name {
			return DatabaseURLBefore(t, m.Source, m.Version, sources...)
		}
	}
	t.Fatalf("%s has no migration %s", source, name)
	return ""
}

// LinguisticDatabaseURL is DatabaseURL for a database whose collation orders text by language and passes punctuation by, as a
// server's own locale may: what the database orders is then not in the order of the bytes.
func LinguisticDatabaseURL(t testing.TB, sources ...data.Source) string {
	t.Helper()
	files, err := data.Load(append([]data.Source{data.KernelSource()}, sources...)...)
	if err != nil {
		t.Fatalf("load the migrations: %v", err)
	}
	admin := NeedPostgres(t)
	tmpl, err := ensureTemplateMade(t.Context(), admin, "create_database_linguistic.sql", files, false)
	if err != nil {
		t.Fatalf("template database: %v", err)
	}
	return cloneTemplate(t, admin, tmpl, AppLogin)
}

// DatabaseURLBetweenBuilds is a database as the run before a rollout leaves it, for every source at once: it lacks the removing migrations at
// the end of each source, and has every other one.
func DatabaseURLBetweenBuilds(t testing.TB, sources ...data.Source) string {
	t.Helper()
	files, err := data.Load(append([]data.Source{data.KernelSource()}, sources...)...)
	if err != nil {
		t.Fatalf("load the migrations: %v", err)
	}
	expanded := map[string]int32{}
	for _, m := range files {
		if !m.Removing() {
			expanded[m.Source] = m.Version
		}
	}
	files = slices.DeleteFunc(files, func(m data.Migration) bool { return m.Version > expanded[m.Source] })
	admin := NeedPostgres(t)
	tmpl, err := ensureFilesTemplate(t.Context(), admin, files, false)
	if err != nil {
		t.Fatalf("template database: %v", err)
	}
	return cloneTemplate(t, admin, tmpl, AppLogin)
}

// DatabaseURLAwaitingKernel is DatabaseURLAwaiting for the kernel's removing migration named name, with no other source.
func DatabaseURLAwaitingKernel(t testing.TB, name string) string {
	t.Helper()
	return DatabaseURLAwaiting(t, data.KernelName, name)
}

// DatabaseURLAwaiting is a database whose ledger lacks the removing migration of source named name and every removing one of that
// source after it, and holds every expanding one, those numbered after it too. It is what a build finds when the removing migrations
// of an older release still wait and a newer build's expanding ones have been applied: a test of what waits for a removing migration
// stays about that migration when a later one only adds.
func DatabaseURLAwaiting(t testing.TB, source, name string, sources ...data.Source) string {
	t.Helper()
	files, err := data.Load(append([]data.Source{data.KernelSource()}, sources...)...)
	if err != nil {
		t.Fatalf("load the migrations: %v", err)
	}
	from := int32(0)
	for _, m := range files {
		if m.Source == source && m.Name == name && m.Removing() {
			from = m.Version
		}
	}
	if from == 0 {
		t.Fatalf("%s has no removing migration %s", source, name)
	}
	files = slices.DeleteFunc(files, func(m data.Migration) bool { return m.Source == source && m.Version >= from && m.Removing() })
	admin := NeedPostgres(t)
	tmpl, err := ensureFilesTemplate(t.Context(), admin, files, false)
	if err != nil {
		t.Fatalf("template database: %v", err)
	}
	return cloneTemplate(t, admin, tmpl, AppLogin)
}
