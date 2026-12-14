package data

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"strings"
)

// WallTrigger is one trigger kernel.wall gives a table behind the wall, as the database prints it (pg_get_triggerdef). A mark of a
// write is held to its Definition, to the letter. The check at commit is held to its Digest instead: the text of its condition is
// the one place the kernel's setting of the queued check is written (migration 0033), and no other code spells it out.
type WallTrigger struct {
	Name string
	// Definition is the text the database prints for a mark of a write; empty for the check at commit.
	Definition string
	// Digest is, for the check at commit, the SHA-256 (hex) of the text the database prints with the table written as $table and
	// the root as $root (UnitCommitDigest); empty for a mark.
	Digest string
}

// Holds says whether printed, the definition the database prints for this trigger on table, whose root is root, is this one.
func (w WallTrigger) Holds(printed, table, root string) bool {
	if w.Digest == "" {
		return printed == w.Definition
	}
	return TriggerDigest(printed, table, root) == w.Digest
}

// TriggerDigest is the SHA-256 (hex) of a definition the database prints for a trigger on table, whose root is root, with the
// table written as $table and the root as $root: the same for every table behind the wall that holds rows.
func TriggerDigest(printed, table, root string) string {
	general := strings.Replace(printed, " ON "+table+" ", " ON $table ", 1)
	general = strings.Replace(general, "kernel.unit_commit('"+root+"')", "kernel.unit_commit('$root')", 1)
	sum := sha256.Sum256([]byte(general))
	return hex.EncodeToString(sum[:])
}

// UnitCommitDigest is the digest (TriggerDigest) of the check at commit kernel.wall gives a table behind the wall that holds rows,
// as migration 0033 makes it: a test reads it from a freshly migrated database, so it cannot drift from the migration.
const UnitCommitDigest = "4f979540fea8f6a926521eb95c311c2a171304aa35bb4d50943ab56515b9e8d2"

// WallTriggers are the triggers kernel.wall gives a table behind the wall, sorted by name: table is the table ("schema.table"),
// root the root of its partition tree (the table itself when it is no partition), and leaf whether it holds rows (a plain table or
// a partition, not a partitioned table). The four marks of a write run after each statement that inserts, updates, deletes or
// truncates and name the root; a table that holds rows also has the deferred check at commit, queued by the first row written
// while no check is queued, naming the root too. The migration check and the start-up check of the kernel both hold what a table
// has to these (WallTrigger.Holds).
func WallTriggers(table, root string, leaf bool) []WallTrigger {
	mark := func(event, transition string) string {
		return "CREATE TRIGGER unit_written_" + strings.ToLower(event) + " AFTER " + event + " ON " + table + transition +
			" FOR EACH STATEMENT EXECUTE FUNCTION kernel.unit_written('" + root + "')"
	}
	out := []WallTrigger{}
	if leaf {
		out = append(out, WallTrigger{Name: "unit_commit", Digest: UnitCommitDigest})
	}
	return append(out,
		WallTrigger{Name: "unit_written_delete", Definition: mark("DELETE", " REFERENCING OLD TABLE AS written")},
		WallTrigger{Name: "unit_written_insert", Definition: mark("INSERT", " REFERENCING NEW TABLE AS written")},
		WallTrigger{Name: "unit_written_truncate", Definition: mark("TRUNCATE", "")},
		WallTrigger{Name: "unit_written_update", Definition: mark("UPDATE", " REFERENCING NEW TABLE AS written")},
	)
}

// RecordMark is the one trigger of the ledger's table that marks a transaction that recorded an entry, as the database prints it.
const RecordMark = "CREATE TRIGGER unit_recorded AFTER INSERT ON kernel.record_entries REFERENCING NEW TABLE AS recorded " +
	"FOR EACH STATEMENT EXECUTE FUNCTION kernel.unit_recorded()"

// UnitFunctions are the bodies of the functions of the mark and of the check at commit, by name, as the kernel's migration that
// made them last wrote them: the start-up check compares the database's with them, so a function replaced in place is seen.
func UnitFunctions() (map[string]string, error) {
	text, err := fs.ReadFile(kernelMigrations, unitMigration)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for name, tag := range map[string]string{"unit_written": "$written$", "unit_recorded": "$recorded$", "unit_commit": "$commit$"} {
		_, rest, ok := strings.Cut(string(text), "AS "+tag)
		body, _, closed := strings.Cut(rest, tag)
		if !ok || !closed {
			return nil, fmt.Errorf("%w: the body of kernel.%s", ErrUnitFunction, name)
		}
		out[name] = body
	}
	return out, nil
}

// unitMigration is the migration that last wrote the functions of the mark and of the check at commit.
const unitMigration = "migrations/0033_unit_commit.sql"

// ErrUnitFunction means the kernel's own migration lacks the body of a function of the mark or of the check at commit.
var ErrUnitFunction = errors.New("data: a function of the check at commit is missing from its migration")

// WallPolicy is the one policy kernel.wall gives a table behind the wall ("schema.table"), as the start-up check reads every
// policy: "<table> <name> <permissive> <command> <roles> <using> <with check>", the expressions as the database prints them.
func WallPolicy(table string) string {
	expr := "(org_id = (NULLIF(current_setting('" + OrgSetting + "'::text, true), ''::text))::uuid)"
	return table + " org_wall true * {0} " + expr + " " + expr
}

// KernelTriggers are the kernel's own triggers besides the marks and the checks of the wall, as "<enabled> <definition>" the way
// the database prints them, sorted: the guards of the kernel's tables, the count of the jobs and the mark of the ledger's record.
// The start-up check refuses a database with any other trigger, on any table, or with one of these missing or changed.
func KernelTriggers() []string {
	row := func(name, events, table, function string) string {
		return "O CREATE TRIGGER " + name + " BEFORE " + events + " ON kernel." + table + " FOR EACH ROW EXECUTE FUNCTION kernel." + function + "()"
	}
	const all = "INSERT OR DELETE OR UPDATE"
	return []string{
		row("directory_keys_recorded", all, "directory_keys", "refuse_unrecorded"),
		row("job_count_changes_bound", all, "job_count_changes", "job_orgs_bound"),
		row("job_counts_bound", all, "job_counts", "job_orgs_bound"),
		row("job_orgs_bound", all, "job_orgs", "job_orgs_bound"),
		row("job_wakes_bound", all, "job_wakes", "job_orgs_bound"),
		"O CREATE TRIGGER jobs_counted_on_delete AFTER DELETE ON kernel.jobs REFERENCING OLD TABLE AS old_rows FOR EACH STATEMENT EXECUTE FUNCTION kernel.job_counts_deleted()",
		"O CREATE TRIGGER jobs_counted_on_insert AFTER INSERT ON kernel.jobs REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION kernel.job_counts_inserted()",
		"O CREATE TRIGGER jobs_counted_on_update AFTER UPDATE ON kernel.jobs REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION kernel.job_counts_updated()",
		row("memberships_recorded", all, "memberships", "refuse_unrecorded"),
		row("module_settings_recorded", all, "module_settings", "refuse_unrecorded"),
		row("operator_passkeys_recorded", all, "operator_passkeys", "refuse_unrecorded"),
		row("operators_recorded", all, "operators", "refuse_unrecorded"),
		row("org_keys_destroyed_stay", "UPDATE", "org_keys", "org_keys_destroyed_stay"),
		row("organization_limits_recorded", all, "organization_limits", "refuse_unrecorded"),
		row("organizations_guard", all, "organizations", "organizations_guard"),
		row("organizations_recorded", all, "organizations", "refuse_unrecorded"),
		row("people_recorded", all, "people", "refuse_unrecorded"),
		row("person_passkeys_recorded", all, "person_passkeys", "refuse_unrecorded"),
		row("record_entries_erasable", "DELETE", "record_entries", "ledger_erasable"),
		row("record_private_erasable", "DELETE", "record_private", "ledger_erasable"),
		row("reserved_slugs_recorded", all, "reserved_slugs", "refuse_unrecorded"),
		"O " + RecordMark,
	}
}
