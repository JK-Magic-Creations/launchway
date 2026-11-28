package engine

// Schema 85: incidents (docs/guide/incidents.md). An incident is opened by a failed verification or a fault found after a
// Launch, or declared by a person; it is tied to a Project, a Repository and an Environment, may be tied to the change likely
// to have caused it, and has the times that give the time to restore.

// schemaIncidents is the schema that brought it.
const schemaIncidents = 85

func init() {
	if len(migrations) != schemaIncidents-1 {
		panic("migration 85 must follow migrations 1 to 84")
	}
	migrations = append(migrations, incidentsMigration)
}

// 85: incidents holds one row per incident (state open, mitigated or resolved; draft until a person confirms it or a second
// signal agrees); incident_events is its timeline; incident_changes holds the changes suggested as its cause, each with a
// score and whether a person confirmed it. The links of inventory_incidents are copied into incidents; the old table stays,
// unread, so that an older server still works.
//
//	Compatibility: additive: new tables and a copy of rows, ignored by an older server.
//	Downgrade: nothing to undo; the old table is never changed, and an older server goes on writing it (what it writes later is
//	not copied).
var incidentsMigration = migration{additive, `
CREATE TABLE incidents (
  base_id       TEXT    NOT NULL,
  id            TEXT    NOT NULL,
  external_id   TEXT    NOT NULL DEFAULT '',
  provider      TEXT    NOT NULL DEFAULT 'builtin',
  project       TEXT    NOT NULL DEFAULT '',
  repository    TEXT    NOT NULL DEFAULT '',
  component_id  TEXT    NOT NULL DEFAULT '',
  environment   TEXT    NOT NULL DEFAULT '',
  service       TEXT    NOT NULL DEFAULT '',
  title         TEXT    NOT NULL DEFAULT '',
  detail        TEXT    NOT NULL DEFAULT '',
  severity      TEXT    NOT NULL DEFAULT '',
  state         TEXT    NOT NULL DEFAULT 'open',
  draft         INTEGER NOT NULL DEFAULT 0,
  source        TEXT    NOT NULL DEFAULT 'manual',
  run_id        TEXT    NOT NULL DEFAULT '',
  deployment_id TEXT    NOT NULL DEFAULT '',
  change_id     TEXT    NOT NULL DEFAULT '',
  opened_at     {{BIG}} NOT NULL DEFAULT 0,
  mitigated_at  {{BIG}} NOT NULL DEFAULT 0,
  resolved_at   {{BIG}} NOT NULL DEFAULT 0,
  updated_at    {{BIG}} NOT NULL DEFAULT 0,
  created_by    TEXT    NOT NULL DEFAULT '',
  PRIMARY KEY (base_id, id)
);
CREATE INDEX incidents_project ON incidents(base_id, project, opened_at);
CREATE INDEX incidents_state ON incidents(base_id, state, opened_at);
CREATE INDEX incidents_deployment ON incidents(base_id, deployment_id);

CREATE TABLE incident_events (
  base_id     TEXT    NOT NULL,
  incident_id TEXT    NOT NULL,
  seq         INTEGER NOT NULL,
  at          {{BIG}} NOT NULL,
  kind        TEXT    NOT NULL,
  actor       TEXT    NOT NULL DEFAULT '',
  detail      TEXT    NOT NULL DEFAULT '',
  PRIMARY KEY (base_id, incident_id, seq)
);

CREATE TABLE incident_changes (
  base_id      TEXT    NOT NULL,
  incident_id  TEXT    NOT NULL,
  change_id    TEXT    NOT NULL,
  score        INTEGER NOT NULL DEFAULT 0,
  strong       INTEGER NOT NULL DEFAULT 0,
  reason       TEXT    NOT NULL DEFAULT '',
  state        TEXT    NOT NULL DEFAULT 'suggested',
  decided_by   TEXT    NOT NULL DEFAULT '',
  decided_at   {{BIG}} NOT NULL DEFAULT 0,
  PRIMARY KEY (base_id, incident_id, change_id)
);

INSERT INTO incidents(base_id, id, external_id, provider, project, component_id, title, severity, state, source, change_id, opened_at, resolved_at, updated_at, created_by)
  SELECT base_id, id, external_id, source, project, component_id, title, severity,
    CASE WHEN state = 'closed' THEN 'resolved' ELSE state END, source, caused_by, opened_at, closed_at,
    CASE WHEN closed_at > 0 THEN closed_at ELSE opened_at END, created_by
  FROM inventory_incidents;
`}
