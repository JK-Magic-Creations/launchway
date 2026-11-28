package engine

// Schema 78: the connection to a CMDB (docs/guide/projects.md): which provider is in charge, its settings, what the
// last sync did, and the differences it found and did not overwrite.

// schemaCMDBConnection is the schema that brought it.
const schemaCMDBConnection = 78

func init() {
	if len(migrations) != schemaCMDBConnection-1 {
		panic("migration 78 must follow migrations 1 to 77")
	}
	migrations = append(migrations, cmdbConnectionMigration)
}

// 78: cmdb_connection holds the one connection of a Base (provider: builtin, servicenow, rest or code), its settings as
// JSON without any credential (config) and its credentials as JSON under the root key (config_sealed), and the last
// sync's time, outcome and counts. cmdb_conflicts lists the differences between Launchway and the CMDB that a sync
// found and left alone.
//
//	Compatibility: additive: new tables, ignored by an older server.
//	Downgrade: nothing to undo.
var cmdbConnectionMigration = migration{additive, `
CREATE TABLE cmdb_connection (
  base_id        TEXT    NOT NULL,
  provider       TEXT    NOT NULL DEFAULT 'builtin',
  config         TEXT    NOT NULL DEFAULT '',
  config_sealed  TEXT    NOT NULL DEFAULT '',
  last_synced_at {{BIG}} NOT NULL DEFAULT 0,
  last_status    TEXT    NOT NULL DEFAULT '',
  last_error     TEXT    NOT NULL DEFAULT '',
  last_counts    TEXT    NOT NULL DEFAULT '',
  updated_at     {{BIG}} NOT NULL DEFAULT 0,
  updated_by     TEXT    NOT NULL DEFAULT '',
  PRIMARY KEY (base_id)
);
CREATE TABLE cmdb_conflicts (
  base_id     TEXT    NOT NULL,
  id          TEXT    NOT NULL,
  entity      TEXT    NOT NULL,
  subject     TEXT    NOT NULL,
  field       TEXT    NOT NULL,
  ours        TEXT    NOT NULL DEFAULT '',
  theirs      TEXT    NOT NULL DEFAULT '',
  found_at    {{BIG}} NOT NULL DEFAULT 0,
  resolved_at {{BIG}} NOT NULL DEFAULT 0,
  PRIMARY KEY (base_id, id)
);
CREATE UNIQUE INDEX cmdb_conflicts_what ON cmdb_conflicts(base_id, entity, subject, field, resolved_at);
`}
