package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
)

// ContractSettingsKeys is the second half of ContractKeys, for the tables stage S4 moved: the configuration objects
// and their history, the variables and their history, and the data keys. Their keys, which began with the Group slot
// (org) and the like, begin with base_id instead, and base_id loses its default. Like the first half it is one way
// (undone only from a backup), records itself (meta wall_keys_s4), raises the lowest schema a build may run against and
// is safe to call again and from several servers at once.
func (e *Env) ContractSettingsKeys(_ context.Context, minSchema int) error {
	return e.doGlobal(true, func(q Querier) error {
		if e.PG {
			if _, err := q.Exec(`SELECT pg_advisory_xact_lock(7123403)`); err != nil {
				return err
			}
		}
		var v string
		err := q.QueryRow(`SELECT value FROM meta WHERE key = 'wall_keys_s4'`).Scan(&v)
		if err == nil && v == "composite" {
			return nil
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var grants []string
		if e.PG {
			if grants, err = grantsOf(q, []string{"config_objects", "config_changes", "config_imports", "config_revisions", "variables", "variable_changes", "encryption_deks"}); err != nil {
				return err
			}
		}
		for _, stmt := range contractSettingsSQL {
			if _, err := q.Exec(Render(e.PG, stmt)); err != nil {
				return fmt.Errorf("making the keys of the configuration, variable and key tables begin with base_id: %w\n%s", err, stmt)
			}
		}
		if err := regrant(q, grants); err != nil {
			return err
		}
		var cur string
		_ = q.QueryRow(`SELECT value FROM meta WHERE key = 'schema_min'`).Scan(&cur)
		have, _ := strconv.Atoi(cur)
		if _, err := q.Exec(`INSERT INTO meta(key, value) VALUES('schema_min', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
			strconv.Itoa(max(have, minSchema))); err != nil {
			return err
		}
		_, err = q.Exec(`INSERT INTO meta(key, value) VALUES('wall_keys_s4', 'composite') ON CONFLICT(key) DO UPDATE SET value = excluded.value`)
		return err
	})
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

// contractSettingsSQL rebuilds each table: copy aside, drop, create with the new keys and no default for base_id,
// copy back, drop the copy.
var contractSettingsSQL = []string{
	`CREATE TABLE config_objects_old AS SELECT * FROM config_objects`,
	`DROP TABLE config_objects`,
	`CREATE TABLE config_objects (
  base_id    TEXT    NOT NULL,
  org        TEXT    NOT NULL DEFAULT '',
  kind       TEXT    NOT NULL,
  name       TEXT    NOT NULL,
  unit       TEXT    NOT NULL DEFAULT '',
  spec       TEXT    NOT NULL,
  version    {{BIG}} NOT NULL,
  managed_by TEXT    NOT NULL DEFAULT 'api',
  created_at {{BIG}} NOT NULL,
  created_by TEXT    NOT NULL DEFAULT '',
  updated_at {{BIG}} NOT NULL,
  updated_by TEXT    NOT NULL DEFAULT '',
  deleted_at {{BIG}} NOT NULL DEFAULT 0,
  deleted_by TEXT    NOT NULL DEFAULT '',
  PRIMARY KEY (base_id, org, kind, name)
)`,
	`INSERT INTO config_objects(base_id, org, kind, name, unit, spec, version, managed_by, created_at, created_by, updated_at, updated_by, deleted_at, deleted_by)
  SELECT base_id, org, kind, name, unit, spec, version, managed_by, created_at, created_by, updated_at, updated_by, deleted_at, deleted_by FROM config_objects_old`,
	`DROP TABLE config_objects_old`,

	`CREATE TABLE config_changes_old AS SELECT * FROM config_changes`,
	`DROP TABLE config_changes`,
	`CREATE TABLE config_changes (
  base_id     TEXT    NOT NULL,
  id          {{BIG}} NOT NULL,
  org         TEXT    NOT NULL DEFAULT '',
  revision    {{BIG}} NOT NULL,
  kind        TEXT    NOT NULL,
  name        TEXT    NOT NULL,
  version     {{BIG}} NOT NULL,
  action      TEXT    NOT NULL,
  actor       TEXT    NOT NULL DEFAULT '',
  at          {{BIG}} NOT NULL,
  managed_by  TEXT    NOT NULL DEFAULT '',
  unit_before TEXT    NOT NULL DEFAULT '',
  unit_after  TEXT    NOT NULL DEFAULT '',
  spec_before TEXT    NOT NULL DEFAULT '',
  spec_after  TEXT    NOT NULL DEFAULT '',
  import_id   TEXT    NOT NULL DEFAULT '',
  comment     TEXT    NOT NULL DEFAULT '',
  PRIMARY KEY (base_id, id)
)`,
	`INSERT INTO config_changes(base_id, id, org, revision, kind, name, version, action, actor, at, managed_by, unit_before, unit_after, spec_before, spec_after, import_id, comment)
  SELECT base_id, id, org, revision, kind, name, version, action, actor, at, managed_by, unit_before, unit_after, spec_before, spec_after, import_id, comment FROM config_changes_old`,
	`DROP TABLE config_changes_old`,
	`CREATE INDEX config_changes_object ON config_changes(base_id, org, kind, name, id)`,
	`CREATE INDEX config_changes_revision ON config_changes(base_id, org, revision)`,

	`CREATE TABLE config_imports_old AS SELECT * FROM config_imports`,
	`DROP TABLE config_imports`,
	`CREATE TABLE config_imports (
  base_id  TEXT    NOT NULL,
  id       TEXT    NOT NULL,
  org      TEXT    NOT NULL DEFAULT '',
  at       {{BIG}} NOT NULL,
  actor    TEXT    NOT NULL DEFAULT '',
  origin   TEXT    NOT NULL DEFAULT '',
  digest   TEXT    NOT NULL DEFAULT '',
  summary  TEXT    NOT NULL DEFAULT '',
  revision {{BIG}} NOT NULL DEFAULT 0,
  PRIMARY KEY (base_id, id)
)`,
	`INSERT INTO config_imports(base_id, id, org, at, actor, origin, digest, summary, revision)
  SELECT base_id, id, org, at, actor, origin, digest, summary, revision FROM config_imports_old`,
	`DROP TABLE config_imports_old`,

	`CREATE TABLE config_revisions_old AS SELECT * FROM config_revisions`,
	`DROP TABLE config_revisions`,
	`CREATE TABLE config_revisions (
  base_id    TEXT    NOT NULL,
  org        TEXT    NOT NULL,
  revision   {{BIG}} NOT NULL,
  updated_at {{BIG}} NOT NULL DEFAULT 0,
  PRIMARY KEY (base_id, org)
)`,
	`INSERT INTO config_revisions(base_id, org, revision, updated_at) SELECT base_id, org, revision, updated_at FROM config_revisions_old`,
	`DROP TABLE config_revisions_old`,

	`CREATE TABLE variables_old AS SELECT * FROM variables`,
	`DROP TABLE variables`,
	`CREATE TABLE variables (
  base_id     TEXT    NOT NULL,
  org         TEXT    NOT NULL DEFAULT 'default',
  level       TEXT    NOT NULL,
  scope       TEXT    NOT NULL DEFAULT '',
  name        TEXT    NOT NULL,
  environment TEXT    NOT NULL DEFAULT '',
  type        TEXT    NOT NULL,
  of_type     TEXT    NOT NULL DEFAULT '',
  value       TEXT    NOT NULL DEFAULT 'null',
  description TEXT    NOT NULL DEFAULT '',
  locked      INTEGER NOT NULL DEFAULT 0,
  lock_reason TEXT    NOT NULL DEFAULT '',
  locked_by   TEXT    NOT NULL DEFAULT '',
  locked_at   {{BIG}} NOT NULL DEFAULT 0,
  version     INTEGER NOT NULL DEFAULT 1,
  created_at  {{BIG}} NOT NULL DEFAULT 0,
  created_by  TEXT    NOT NULL DEFAULT '',
  updated_at  {{BIG}} NOT NULL DEFAULT 0,
  updated_by  TEXT    NOT NULL DEFAULT '',
  PRIMARY KEY (base_id, org, level, scope, name, environment)
)`,
	`INSERT INTO variables(base_id, org, level, scope, name, environment, type, of_type, value, description, locked, lock_reason, locked_by, locked_at,
  version, created_at, created_by, updated_at, updated_by)
  SELECT base_id, org, level, scope, name, environment, type, of_type, value, description, locked, lock_reason, locked_by, locked_at,
  version, created_at, created_by, updated_at, updated_by FROM variables_old`,
	`DROP TABLE variables_old`,

	`CREATE TABLE variable_changes_old AS SELECT * FROM variable_changes`,
	`DROP TABLE variable_changes`,
	`CREATE TABLE variable_changes (
  base_id     TEXT    NOT NULL,
  id          {{BIG}} NOT NULL,
  org         TEXT    NOT NULL DEFAULT 'default',
  at          {{BIG}} NOT NULL,
  actor       TEXT    NOT NULL DEFAULT '',
  level       TEXT    NOT NULL,
  scope       TEXT    NOT NULL DEFAULT '',
  name        TEXT    NOT NULL,
  environment TEXT    NOT NULL DEFAULT '',
  action      TEXT    NOT NULL,
  old_value   TEXT    NOT NULL DEFAULT '',
  new_value   TEXT    NOT NULL DEFAULT '',
  detail      TEXT    NOT NULL DEFAULT '',
  PRIMARY KEY (base_id, id)
)`,
	`INSERT INTO variable_changes(base_id, id, org, at, actor, level, scope, name, environment, action, old_value, new_value, detail)
  SELECT base_id, id, org, at, actor, level, scope, name, environment, action, old_value, new_value, detail FROM variable_changes_old`,
	`DROP TABLE variable_changes_old`,
	`CREATE INDEX variable_changes_by_name ON variable_changes (base_id, org, name, id)`,

	`CREATE TABLE encryption_deks_old AS SELECT * FROM encryption_deks`,
	`DROP TABLE encryption_deks`,
	`CREATE TABLE encryption_deks (
  base_id     TEXT    NOT NULL,
  purpose     TEXT    NOT NULL,
  org         TEXT    NOT NULL DEFAULT '',
  version     {{BIG}} NOT NULL,
  kek_version {{BIG}} NOT NULL,
  wrapped     TEXT    NOT NULL,
  created_at  {{BIG}} NOT NULL DEFAULT 0,
  PRIMARY KEY (base_id, purpose, org, version)
)`,
	`INSERT INTO encryption_deks(base_id, purpose, org, version, kek_version, wrapped, created_at)
  SELECT base_id, purpose, org, version, kek_version, wrapped, created_at FROM encryption_deks_old`,
	`DROP TABLE encryption_deks_old`,
}
