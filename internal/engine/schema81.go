package engine

// Schema 81: application configuration (docs/guide/configuration-and-toggles.md). Typed settings for each
// application in each environment, the changes made to them, the keys applications read live values with, and what
// was delivered where. Every table is a Base table.

// schemaAppConfig is the schema that brought it.
const schemaAppConfig = 81

func init() {
	if len(migrations) != schemaAppConfig-1 {
		panic("migration 81 must follow migrations 1 to 80")
	}
	migrations = append(migrations, appConfigMigration)
	schemaMarkers = append(schemaMarkers, schemaMarker{
		schema: schemaAppConfig, feature: "application configuration",
		tables: []string{"appcfg_defs", "appcfg_layers", "appcfg_changes", "appcfg_keys", "appcfg_deliveries"},
	})
}

// 81: appcfg_defs defines a setting (type, mode, rules, safe value) of one application; appcfg_layers holds its values,
// each for an environment and zone (” is any) and owned by the application or, with an empty service, by its
// Repository; appcfg_changes is the history, with changes waiting for approval; appcfg_keys are the keys a running
// application reads live values with (only a hash is kept); appcfg_deliveries is the settings last asked of a
// runtime and what a runner saw there.
//
//	Compatibility: additive: new tables, ignored by an older server.
//	Downgrade: nothing to undo.
var appConfigMigration = migration{additive, `
CREATE TABLE appcfg_defs (
  base_id     TEXT    NOT NULL,
  project     TEXT    NOT NULL,
  service     TEXT    NOT NULL,
  name        TEXT    NOT NULL,
  type        TEXT    NOT NULL,
  mode        TEXT    NOT NULL DEFAULT 'static',
  description TEXT    NOT NULL DEFAULT '',
  rules       TEXT    NOT NULL DEFAULT '{}',
  safe        TEXT    NOT NULL DEFAULT '',
  version     INTEGER NOT NULL DEFAULT 1,
  updated_at  {{BIG}} NOT NULL DEFAULT 0,
  updated_by  TEXT    NOT NULL DEFAULT '',
  PRIMARY KEY (base_id, project, service, name)
);
CREATE TABLE appcfg_layers (
  base_id     TEXT    NOT NULL,
  project     TEXT    NOT NULL,
  service     TEXT    NOT NULL,
  name        TEXT    NOT NULL,
  environment TEXT    NOT NULL DEFAULT '',
  zone        TEXT    NOT NULL DEFAULT '',
  value       TEXT    NOT NULL,
  version     INTEGER NOT NULL DEFAULT 1,
  updated_at  {{BIG}} NOT NULL DEFAULT 0,
  updated_by  TEXT    NOT NULL DEFAULT '',
  PRIMARY KEY (base_id, project, service, name, environment, zone)
);
CREATE TABLE appcfg_changes (
  base_id     TEXT    NOT NULL,
  id          {{BIG}} NOT NULL,
  at          {{BIG}} NOT NULL,
  project     TEXT    NOT NULL,
  service     TEXT    NOT NULL,
  environment TEXT    NOT NULL DEFAULT '',
  zone        TEXT    NOT NULL DEFAULT '',
  name        TEXT    NOT NULL,
  action      TEXT    NOT NULL,
  old_value   TEXT    NOT NULL DEFAULT '',
  new_value   TEXT    NOT NULL DEFAULT '',
  actor       TEXT    NOT NULL,
  reason      TEXT    NOT NULL DEFAULT '',
  via         TEXT    NOT NULL DEFAULT '',
  status      TEXT    NOT NULL,
  retreat     INTEGER NOT NULL DEFAULT 0,
  approvals   TEXT    NOT NULL DEFAULT '{}',
  decided_by  TEXT    NOT NULL DEFAULT '',
  decided_at  {{BIG}} NOT NULL DEFAULT 0,
  version     INTEGER NOT NULL DEFAULT 0,
  change_ref  TEXT    NOT NULL DEFAULT '',
  PRIMARY KEY (base_id, id)
);
CREATE INDEX appcfg_changes_place ON appcfg_changes (base_id, project, service, environment, id);
CREATE TABLE appcfg_keys (
  base_id     TEXT    NOT NULL,
  id          TEXT    NOT NULL,
  project     TEXT    NOT NULL,
  service     TEXT    NOT NULL,
  environment TEXT    NOT NULL,
  kind        TEXT    NOT NULL DEFAULT 'server',
  name        TEXT    NOT NULL DEFAULT '',
  prefix      TEXT    NOT NULL DEFAULT '',
  secret_hash TEXT    NOT NULL,
  created_at  {{BIG}} NOT NULL,
  created_by  TEXT    NOT NULL DEFAULT '',
  expires_at  {{BIG}} NOT NULL DEFAULT 0,
  revoked_at  {{BIG}} NOT NULL DEFAULT 0,
  rotated_to  TEXT    NOT NULL DEFAULT '',
  last_used_at {{BIG}} NOT NULL DEFAULT 0,
  PRIMARY KEY (base_id, id)
);
CREATE TABLE appcfg_deliveries (
  base_id     TEXT    NOT NULL,
  project     TEXT    NOT NULL,
  service     TEXT    NOT NULL,
  environment TEXT    NOT NULL,
  zone        TEXT    NOT NULL DEFAULT '',
  runtime     TEXT    NOT NULL,
  target      TEXT    NOT NULL DEFAULT '',
  spec        TEXT    NOT NULL DEFAULT '{}',
  desired     TEXT    NOT NULL DEFAULT '{}',
  hash        TEXT    NOT NULL DEFAULT '',
  state       TEXT    NOT NULL DEFAULT 'idle',
  taken_until {{BIG}} NOT NULL DEFAULT 0,
  result      TEXT    NOT NULL DEFAULT '',
  delivered_hash TEXT NOT NULL DEFAULT '',
  delivered_at   {{BIG}} NOT NULL DEFAULT 0,
  observed    TEXT    NOT NULL DEFAULT '',
  observed_hash  TEXT NOT NULL DEFAULT '',
  observed_at    {{BIG}} NOT NULL DEFAULT 0,
  updated_at  {{BIG}} NOT NULL DEFAULT 0,
  PRIMARY KEY (base_id, project, service, environment, zone)
);
`}
