package engine

// Schema 80: stage S4 of the wall between Organizations (internal/store, docs/development/the-wall.md): the configuration, the
// variables and the data keys belong to an Organization.

// schemaWallSettings is the schema that brought it.
const schemaWallSettings = 80

func init() {
	if len(migrations) != schemaWallSettings-1 {
		panic("migration 80 must follow migrations 1 to 79")
	}
	migrations = append(migrations, wallSettingsMigration)
}

// 80: base_id on the tables that were keyed by the Group slot (org) alone: the configuration objects, their history,
// the imports and the revision counter; the variables and their history; the data keys. Each gets base_id with a
// default naming the default Organization, and a unique index that begins with it, beside the old key, so that an older
// server which knows no Organizations goes on reading and writing the same tables. The old keys are replaced by keys
// that begin with base_id only when several Organizations are turned on, by store.ContractKeys (one way, never part of
// a migration, so that upgrading takes away no way back). New: encryption_base_keks, the key-encryption keys of the
// Organizations other than the default one, each wrapped by the installation's root key; the default Organization's data
// keys stay under the installation's key-encryption keys, so nothing sealed before changes.
//
//	Compatibility: additive: a new table, new columns with defaults, new indexes.
//	Downgrade: nothing to undo; the older server ignores base_id and the new table.
var wallSettingsMigration = migration{additive, `
ALTER TABLE config_objects ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE config_changes ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE config_imports ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE config_revisions ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE variables ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE variable_changes ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE encryption_deks ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';

CREATE UNIQUE INDEX config_objects_base_key ON config_objects(base_id, org, kind, name);
CREATE UNIQUE INDEX config_changes_base_id ON config_changes(base_id, id);
CREATE UNIQUE INDEX config_imports_base_id ON config_imports(base_id, id);
CREATE UNIQUE INDEX config_revisions_base_org ON config_revisions(base_id, org);
CREATE UNIQUE INDEX variables_base_key ON variables(base_id, org, level, scope, name, environment);
CREATE UNIQUE INDEX variable_changes_base_id ON variable_changes(base_id, id);
CREATE UNIQUE INDEX encryption_deks_base_key ON encryption_deks(base_id, purpose, org, version);

CREATE TABLE encryption_base_keks (
  base_id    TEXT    NOT NULL,
  version    {{BIG}} NOT NULL,
  holder     TEXT    NOT NULL,
  wrapped    TEXT    NOT NULL,
  created_at {{BIG}} NOT NULL DEFAULT 0,
  retired_at {{BIG}} NOT NULL DEFAULT 0,
  PRIMARY KEY (base_id, version)
);
`}
