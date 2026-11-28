package engine

// Schema 79: changes and incidents on the same records as Squadrons and components (docs/guide/projects.md).

// schemaChangesIncidents is the schema that brought it.
const schemaChangesIncidents = 79

func init() {
	if len(migrations) != schemaChangesIncidents-1 {
		panic("migration 79 must follow migrations 1 to 78")
	}
	migrations = append(migrations, changesIncidentsMigration)
}

// 79: inventory_changes ties a change record (the number the CMDB or a person gave it) to a Squadron, a component and
// the Launch it covered; inventory_incidents holds an incident with the same links and the change it was likely
// caused by.
//
//	Compatibility: additive: new tables, ignored by an older server.
//	Downgrade: nothing to undo.
var changesIncidentsMigration = migration{additive, `
CREATE TABLE inventory_changes (
  base_id       TEXT    NOT NULL,
  id            TEXT    NOT NULL,
  external_id   TEXT    NOT NULL DEFAULT '',
  project       TEXT    NOT NULL,
  component_id  TEXT    NOT NULL DEFAULT '',
  deployment_id TEXT    NOT NULL DEFAULT '',
  run_id        TEXT    NOT NULL DEFAULT '',
  summary       TEXT    NOT NULL DEFAULT '',
  state         TEXT    NOT NULL DEFAULT '',
  approved_by   TEXT    NOT NULL DEFAULT '',
  source        TEXT    NOT NULL DEFAULT 'manual',
  created_by    TEXT    NOT NULL DEFAULT '',
  created_at    {{BIG}} NOT NULL DEFAULT 0,
  PRIMARY KEY (base_id, id)
);
CREATE INDEX inventory_changes_project ON inventory_changes(base_id, project, created_at);
CREATE TABLE inventory_incidents (
  base_id      TEXT    NOT NULL,
  id           TEXT    NOT NULL,
  external_id  TEXT    NOT NULL DEFAULT '',
  title        TEXT    NOT NULL DEFAULT '',
  severity     TEXT    NOT NULL DEFAULT '',
  state        TEXT    NOT NULL DEFAULT 'open',
  project      TEXT    NOT NULL,
  component_id TEXT    NOT NULL DEFAULT '',
  caused_by    TEXT    NOT NULL DEFAULT '',
  source       TEXT    NOT NULL DEFAULT 'manual',
  opened_at    {{BIG}} NOT NULL DEFAULT 0,
  closed_at    {{BIG}} NOT NULL DEFAULT 0,
  created_by   TEXT    NOT NULL DEFAULT '',
  PRIMARY KEY (base_id, id)
);
CREATE INDEX inventory_incidents_project ON inventory_incidents(base_id, project, opened_at);
`}
