package engine

// Schema 72: history. How long finished runs are kept, the one-bundle-per-run archive that a run is moved to before it
// is pruned, and the flag that keeps a run for good (see docs/guide/history.md).

// schemaHistory is the schema that brought it.
const schemaHistory = 72

func init() {
	if len(migrations) != schemaHistory-1 {
		panic("migration 72 must follow migrations 1 to 71")
	}
	migrations = append(migrations, historyMigration)
}

// 72: runs.kept is 1 for a run someone pinned; such a run is never pruned. history_policy has the installation's row
// (project is empty) and one row for each Flight that keeps its runs longer: run_days is how many days a finished run
// is kept (0 is the built-in 90), archive is "", "on" or "off" (empty: on when a blob store is configured), and
// audit_days how many days audit entries are kept (installation row only; 0 is the built-in 400). run_archive is the
// small searchable index of the runs whose bundle was written to the blob store; the bundle itself is the object at
// bundle_key. audit_target makes the audit entries of one run quick to find.
//
//	Compatibility: additive: a new column with a default and new tables and an index, ignored by an older server
//	  (which prunes nothing and so never needs them).
//	Downgrade: nothing to undo; archived bundles stay in the blob store and are readable again by a newer server.
var historyMigration = migration{additive, `
ALTER TABLE runs ADD COLUMN kept INTEGER NOT NULL DEFAULT 0;

CREATE TABLE history_policy (
  project    TEXT PRIMARY KEY,
  run_days   INTEGER NOT NULL DEFAULT 0,
  archive    TEXT    NOT NULL DEFAULT '',
  audit_days INTEGER NOT NULL DEFAULT 0,
  updated_at {{BIG}} NOT NULL DEFAULT 0,
  updated_by TEXT    NOT NULL DEFAULT ''
);

CREATE TABLE run_archive (
  run_id        TEXT PRIMARY KEY,
  project       TEXT    NOT NULL,
  number        INTEGER NOT NULL,
  pipeline_file TEXT    NOT NULL DEFAULT '',
  branch        TEXT    NOT NULL DEFAULT '',
  tag           TEXT    NOT NULL DEFAULT '',
  sha           TEXT    NOT NULL DEFAULT '',
  actor         TEXT    NOT NULL DEFAULT '',
  event         TEXT    NOT NULL DEFAULT '',
  status        TEXT    NOT NULL,
  created_at    {{BIG}} NOT NULL,
  started_at    {{BIG}} NOT NULL DEFAULT 0,
  finished_at   {{BIG}} NOT NULL DEFAULT 0,
  bundle_key    TEXT    NOT NULL,
  bundle_digest TEXT    NOT NULL,
  bundle_bytes  {{BIG}} NOT NULL DEFAULT 0,
  archived_at   {{BIG}} NOT NULL
);
CREATE INDEX run_archive_project ON run_archive(project, created_at DESC);
CREATE INDEX run_archive_created ON run_archive(created_at DESC);
CREATE INDEX audit_target ON audit(target);
`}
