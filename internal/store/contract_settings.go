package store

import (
	"context"
	"database/sql"
	"errors"
)

// ContractSettingsKeys is the second half of ContractKeys, for the tables stage S4 moved: the configuration objects
// and their history, the variables and their history, and the data keys. Their keys, which began with the Group slot
// (org) and the like, begin with base_id instead, and base_id loses its default. Like the first half it is one way
// (undone only from a backup), records itself (meta wall_keys_s4), raises the lowest schema a build may run against and
// is safe to call again and from several servers at once.
func (e *Env) ContractSettingsKeys(_ context.Context, minSchema int) error {
	return e.contractTables("wall_keys_s4", LockContractSettings, contractSettingsTables, "contractSettingsTables", minSchema)
}

// SettingsKeysAreComposite says whether ContractSettingsKeys has run.
func (e *Env) SettingsKeysAreComposite() (bool, error) {
	var v string
	err := e.DB.QueryRow(`SELECT value FROM meta WHERE key = 'wall_keys_s4'`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return v == "composite", err
}

// contractSettingsTables are the tables ContractSettingsKeys rebuilds (by rebuild.rebuild, as the others are).
var contractSettingsTables = []rebuild{
	{name: "config_objects", key: "org, kind, name", columns: []string{
		"org TEXT NOT NULL DEFAULT ''",
		"kind TEXT NOT NULL",
		"name TEXT NOT NULL",
		"unit TEXT NOT NULL DEFAULT ''",
		"spec TEXT NOT NULL",
		"version {{BIG}} NOT NULL",
		"managed_by TEXT NOT NULL DEFAULT 'api'",
		"created_at {{BIG}} NOT NULL",
		"created_by TEXT NOT NULL DEFAULT ''",
		"updated_at {{BIG}} NOT NULL",
		"updated_by TEXT NOT NULL DEFAULT ''",
		"deleted_at {{BIG}} NOT NULL DEFAULT 0",
		"deleted_by TEXT NOT NULL DEFAULT ''",
	}},
	{name: "config_changes", key: "id", columns: []string{
		"id {{BIG}} NOT NULL",
		"org TEXT NOT NULL DEFAULT ''",
		"revision {{BIG}} NOT NULL",
		"kind TEXT NOT NULL",
		"name TEXT NOT NULL",
		"version {{BIG}} NOT NULL",
		"action TEXT NOT NULL",
		"actor TEXT NOT NULL DEFAULT ''",
		"at {{BIG}} NOT NULL",
		"managed_by TEXT NOT NULL DEFAULT ''",
		"unit_before TEXT NOT NULL DEFAULT ''",
		"unit_after TEXT NOT NULL DEFAULT ''",
		"spec_before TEXT NOT NULL DEFAULT ''",
		"spec_after TEXT NOT NULL DEFAULT ''",
		"import_id TEXT NOT NULL DEFAULT ''",
		"comment TEXT NOT NULL DEFAULT ''",
	},
		indexes: []string{
			`CREATE INDEX config_changes_object ON config_changes(base_id, org, kind, name, id)`,
			`CREATE INDEX config_changes_revision ON config_changes(base_id, org, revision)`,
		}},
	{name: "config_imports", key: "id", columns: []string{
		"id TEXT NOT NULL",
		"org TEXT NOT NULL DEFAULT ''",
		"at {{BIG}} NOT NULL",
		"actor TEXT NOT NULL DEFAULT ''",
		"origin TEXT NOT NULL DEFAULT ''",
		"digest TEXT NOT NULL DEFAULT ''",
		"summary TEXT NOT NULL DEFAULT ''",
		"revision {{BIG}} NOT NULL DEFAULT 0",
	}},
	{name: "config_revisions", key: "org", columns: []string{
		"org TEXT NOT NULL",
		"revision {{BIG}} NOT NULL",
		"updated_at {{BIG}} NOT NULL DEFAULT 0",
	}},
	{name: "variables", key: "org, level, scope, name, environment", columns: []string{
		"org TEXT NOT NULL DEFAULT 'default'",
		"level TEXT NOT NULL",
		"scope TEXT NOT NULL DEFAULT ''",
		"name TEXT NOT NULL",
		"environment TEXT NOT NULL DEFAULT ''",
		"type TEXT NOT NULL",
		"of_type TEXT NOT NULL DEFAULT ''",
		"value TEXT NOT NULL DEFAULT 'null'",
		"description TEXT NOT NULL DEFAULT ''",
		"locked INTEGER NOT NULL DEFAULT 0",
		"lock_reason TEXT NOT NULL DEFAULT ''",
		"locked_by TEXT NOT NULL DEFAULT ''",
		"locked_at {{BIG}} NOT NULL DEFAULT 0",
		"version INTEGER NOT NULL DEFAULT 1",
		"created_at {{BIG}} NOT NULL DEFAULT 0",
		"created_by TEXT NOT NULL DEFAULT ''",
		"updated_at {{BIG}} NOT NULL DEFAULT 0",
		"updated_by TEXT NOT NULL DEFAULT ''",
	}},
	{name: "variable_changes", key: "id", columns: []string{
		"id {{BIG}} NOT NULL",
		"org TEXT NOT NULL DEFAULT 'default'",
		"at {{BIG}} NOT NULL",
		"actor TEXT NOT NULL DEFAULT ''",
		"level TEXT NOT NULL",
		"scope TEXT NOT NULL DEFAULT ''",
		"name TEXT NOT NULL",
		"environment TEXT NOT NULL DEFAULT ''",
		"action TEXT NOT NULL",
		"old_value TEXT NOT NULL DEFAULT ''",
		"new_value TEXT NOT NULL DEFAULT ''",
		"detail TEXT NOT NULL DEFAULT ''",
	},
		indexes: []string{
			`CREATE INDEX variable_changes_by_name ON variable_changes (base_id, org, name, id)`,
		}},
	{name: "encryption_deks", key: "purpose, org, version", columns: []string{
		"purpose TEXT NOT NULL",
		"org TEXT NOT NULL DEFAULT ''",
		"version {{BIG}} NOT NULL",
		"kek_version {{BIG}} NOT NULL",
		"wrapped TEXT NOT NULL",
		"created_at {{BIG}} NOT NULL DEFAULT 0",
	}},
}
