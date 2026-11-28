package engine

// Schema 74: history. How long finished runs are kept, the one-bundle-per-run archive that a run is moved to before it
// is pruned, and the flag that keeps a run for good (see docs/guide/history.md).

// schemaHistory is the schema that brought it.
const schemaHistory = 74

func init() {
	if len(migrations) != schemaHistory-1 {
		panic("migration 74 must follow migrations 1 to 73")
	}
	migrations = append(migrations, historyMigration)
}

// 74: runs.kept is 1 for a run someone pinned; such a run is never pruned. runs.pruning_at marks a run whose removal began (and when), runs.prune_after is when a run that was found protected or could not be archived is looked at again. history_policy has the installation's row
// (project is empty) and one row for each Flight that keeps its runs longer: run_days is how many days a finished run
// is kept (0 is the built-in 90), archive is "", "on" or "off" (empty: on when a blob store is configured), and
// audit_days how many days audit entries are kept (installation row only; 0 is the built-in 400), pruning 0 when nothing is to be removed yet (written for an installation that already had Sorties or audit entries, so an upgrade deletes nothing until an administrator says so). run_archive is the
// small searchable index of the runs whose bundle was written to the blob store; the bundle itself is the object at
// bundle_key. audit_target makes the audit entries of one run quick to find.
//
//	Compatibility: additive: a new column with a default and new tables and an index, ignored by an older server
//	  (which prunes nothing and so never needs them).
//	Downgrade: nothing to undo; archived bundles stay in the blob store and are readable again by a newer server.
var historyMigration = migration{additive, `
ALTER TABLE runs ADD COLUMN kept INTEGER NOT NULL DEFAULT 0;
ALTER TABLE runs ADD COLUMN pruning_at {{BIG}} NOT NULL DEFAULT 0;
ALTER TABLE runs ADD COLUMN prune_after {{BIG}} NOT NULL DEFAULT 0;

CREATE TABLE history_policy (
  project    TEXT PRIMARY KEY,
  run_days   INTEGER NOT NULL DEFAULT 0,
  archive    TEXT    NOT NULL DEFAULT '',
  audit_days INTEGER NOT NULL DEFAULT 0,
  pruning    INTEGER NOT NULL DEFAULT 1,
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
  bundle_index  TEXT    NOT NULL DEFAULT '[]',
  archived_at   {{BIG}} NOT NULL
);
CREATE INDEX run_archive_sha ON run_archive(sha);
CREATE INDEX run_archive_project ON run_archive(project, created_at DESC);
CREATE INDEX run_archive_created ON run_archive(created_at DESC);
CREATE INDEX audit_target ON audit(target);
CREATE INDEX artifacts_run ON artifacts(run_id);
CREATE INDEX releases_run ON releases(run_id);
CREATE INDEX release_promotions_run ON release_promotions(run_id);
CREATE INDEX rollbacks_to_run ON rollbacks(to_run_id);
CREATE INDEX runs_actor ON runs(actor, created_at);
CREATE INDEX runs_tag ON runs(tag, created_at);
CREATE INDEX runs_sha ON runs(sha);

INSERT INTO history_policy(project, run_days, archive, audit_days, pruning, updated_at, updated_by)
  SELECT '', 0, '', 0, 0, 0, 'upgrade' WHERE EXISTS (SELECT 1 FROM runs) OR EXISTS (SELECT 1 FROM audit);
`}
