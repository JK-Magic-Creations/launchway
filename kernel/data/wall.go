package data

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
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

// KernelSchema is what the start-up check of units of work holds the database's own triggers and functions to: the kernel's own
// migrations of this build, split by the ledger of the database into those it has applied and those it has not. A removing
// migration is applied after the rollout of the build that made it, so a build started during the rollout runs on a database that
// does not have it yet (see MigrateConfig.HoldRemoving); what such a migration adds is not there yet, and the check must not ask for
// it. What the database has is always judged by what the applied migrations made; the kernel names no migration of its own here.
type KernelSchema struct {
	applied, held []Migration
}

// KernelSchemaOf splits the kernel's migrations of this build by recorded, the versions of the kernel's source the ledger of the
// database holds (kernel.schema_migrations). A version the build does not know is a migration of a newer build and says nothing here.
// Only a removing migration may be missing from the ledger: an expanding one the ledger lacks is ErrBehind, as CheckSchema says it
// before the check runs, so that nothing is taken to be waiting that the rollout should have applied.
func KernelSchemaOf(recorded []int32) (KernelSchema, error) {
	files, err := kernelFiles()
	if err != nil {
		return KernelSchema{}, err
	}
	var k KernelSchema
	for _, m := range files {
		switch {
		case slices.Contains(recorded, m.Version):
			k.applied = append(k.applied, m)
		case m.Removing():
			k.held = append(k.held, m)
		default:
			return KernelSchema{}, fmt.Errorf("%w: the ledger does not hold %04d_%s, an expanding migration of this build: only a removing one may wait for the run after a rollout",
				ErrBehind, m.Version, m.Name)
		}
	}
	return k, nil
}

// The migrations of this build are embedded and never change, so what is read from them is read once. The start-up check reads it
// between the statements of a transaction, and a transaction the pool finds idle for too long (DefaultIdleInTxTimeout) is ended by
// the database: on a machine that gives the process little of its CPU, reading and scanning sixty-odd files there outlasts it. Open
// reads them first (WarmKernelSchema), so that the check finds them ready.
var (
	kernelFiles = sync.OnceValues(func() ([]Migration, error) { return Load(KernelSource()) })
	// kernelFunctionBodies is the body each kernel migration gives each function of the mark and of the check at commit, by version.
	kernelFunctionBodies = sync.OnceValue(func() map[int32]map[string]string {
		files, err := kernelFiles()
		bodies := map[int32]map[string]string{}
		if err != nil {
			return bodies
		}
		for _, m := range files {
			for _, name := range UnitFunctionNames() {
				if body, ok := functionBody(m.SQL, name); ok {
					if bodies[m.Version] == nil {
						bodies[m.Version] = map[string]string{}
					}
					bodies[m.Version][name] = body
				}
			}
		}
		return bodies
	})
)

// WarmKernelSchema reads the kernel's migrations and the bodies of the functions of the check at commit that the start-up check
// compares the database's with, so that the check, which runs inside a transaction, does none of that work there.
func WarmKernelSchema() {
	_ = kernelFunctionBodies()
}

// Held names the kernel's migrations of this build the database has not applied, as NNNN_name.
func (k KernelSchema) Held() []string {
	var out []string
	for _, m := range k.held {
		out = append(out, fmt.Sprintf("%04d_%s", m.Version, m.Name))
	}
	return out
}

// Triggers are the kernel's own triggers besides those of the wall (KernelTriggers) that the database is to have, given have, those
// it has ("<enabled> <definition>", the way KernelTriggers writes them): every one the applied migrations made, and those of a
// migration it has not applied only when they are there, for such a migration is not there yet, and a trigger that is there must be
// exactly the kernel's. The order is KernelTriggers's.
func (k KernelSchema) Triggers(have []string) []string {
	held := map[string]bool{}
	for _, m := range k.held {
		for _, key := range createdTriggers(m.SQL) {
			held[key] = true
		}
	}
	var out []string
	for _, want := range KernelTriggers() {
		if held[triggerKey(want)] && !slices.Contains(have, want) {
			continue
		}
		out = append(out, want)
	}
	return out
}

// UnitFunctionNames are the functions of the mark and of the check at commit that the start-up check reads: the migration check
// refuses a removing migration that writes one.
func UnitFunctionNames() []string { return []string{"unit_written", "unit_recorded", "unit_commit"} }

// UnitFunctions are the functions of the mark and of the check at commit, by name, with the body the last applied migration that
// writes each one wrote: the start-up check compares the database's with them, so a function replaced in place is seen. The
// migration check refuses a removing migration that writes one, so a migration not applied yet changes none of them.
func (k KernelSchema) UnitFunctions() (map[string]string, error) {
	out := map[string]string{}
	for _, name := range UnitFunctionNames() {
		for _, m := range k.applied {
			if body, ok := kernelFunctionBodies()[m.Version][name]; ok {
				out[name] = body
			}
		}
		if _, ok := out[name]; !ok {
			return nil, fmt.Errorf("%w: the body of kernel.%s", ErrUnitFunction, name)
		}
	}
	return out, nil
}

// ErrUnitFunction means the kernel's own migrations lack the body of a function of the mark or of the check at commit.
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
		row("deploy_keys_recorded", "INSERT OR DELETE", "deploy_keys", "refuse_unrecorded"),
		row("directory_keys_recorded", all, "directory_keys", "refuse_unrecorded"),
		row("external_identities_recorded", all, "external_identities", "refuse_unrecorded"),
		row("identity_connections_recorded", all, "identity_connections", "refuse_unrecorded"),
		row("job_count_changes_bound", all, "job_count_changes", "job_orgs_bound"),
		row("job_counts_bound", all, "job_counts", "job_orgs_bound"),
		row("job_orgs_bound", all, "job_orgs", "job_orgs_bound"),
		row("job_wakes_bound", all, "job_wakes", "job_orgs_bound"),
		"O CREATE TRIGGER jobs_counted_on_delete AFTER DELETE ON kernel.jobs REFERENCING OLD TABLE AS old_rows FOR EACH STATEMENT EXECUTE FUNCTION kernel.job_counts_deleted()",
		"O CREATE TRIGGER jobs_counted_on_insert AFTER INSERT ON kernel.jobs REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION kernel.job_counts_inserted()",
		"O CREATE TRIGGER jobs_counted_on_update AFTER UPDATE ON kernel.jobs REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION kernel.job_counts_updated()",
		"O CREATE TRIGGER members_host_owner_only BEFORE INSERT OR DELETE OR UPDATE ON kernel.members FOR EACH ROW EXECUTE FUNCTION kernel.host_members_owner_only()",
		"O CREATE TRIGGER memberships_host_owner_only BEFORE INSERT OR DELETE OR UPDATE ON kernel.memberships FOR EACH ROW EXECUTE FUNCTION kernel.host_memberships_owner_only()",
		row("memberships_recorded", all, "memberships", "refuse_unrecorded"),
		row("module_settings_recorded", all, "module_settings", "refuse_unrecorded"),
		row("operator_passkeys_recorded", all, "operator_passkeys", "refuse_unrecorded"),
		row("operators_recorded", all, "operators", "refuse_unrecorded"),
		row("org_keys_destroyed_stay", "UPDATE", "org_keys", "org_keys_destroyed_stay"),
		row("organization_limits_recorded", all, "organization_limits", "refuse_unrecorded"),
		row("organizations_guard", all, "organizations", "organizations_guard"),
		row("organizations_recorded", all, "organizations", "refuse_unrecorded"),
		row("peer_keys_recorded", all, "peer_keys", "refuse_unrecorded"),
		row("people_recorded", all, "people", "refuse_unrecorded"),
		row("person_passkeys_recorded", all, "person_passkeys", "refuse_unrecorded"),
		row("person_ssh_keys_recorded", "INSERT OR DELETE", "person_ssh_keys", "refuse_unrecorded"),
		row("record_entries_erasable", "DELETE", "record_entries", "ledger_erasable"),
		row("record_private_erasable", "DELETE", "record_private", "ledger_erasable"),
		row("reserved_slugs_recorded", all, "reserved_slugs", "refuse_unrecorded"),
		"O CREATE TRIGGER storage_roots_owner_only BEFORE DELETE OR UPDATE ON kernel.storage_roots FOR EACH ROW EXECUTE FUNCTION kernel.storage_roots_owner_only()",
		"O CREATE TRIGGER tokens_host_owner_only BEFORE INSERT OR DELETE OR UPDATE ON kernel.tokens FOR EACH ROW EXECUTE FUNCTION kernel.host_tokens_owner_only()",
		"O " + RecordMark,
	}
}
