package engine

// Schema 82: change records (docs/guide/changes.md). Every Launch to an Environment that asks for one makes a change
// record: what was launched, why, by whom, the evidence, and how it went.

// schemaChanges is the schema that brought it.
const schemaChanges = 82

func init() {
	if len(migrations) != schemaChanges-1 {
		panic("migration 82 must follow migrations 1 to 81")
	}
	migrations = append(migrations, changesMigration)
}

// 82: changes holds one record per change, with its type, risk, state, who and what, the evidence as JSON and the
// result; change_events is its timeline. The links of inventory_changes (the number a CMDB or a person gave a
// change) are copied into changes, in the state recorded, so that the one table answers for both; the old table stays
// where it is, unread, so that an older server still works.
//
//	Compatibility: additive: new tables and a copy of rows, ignored by an older server.
//	Downgrade: nothing to undo, and nothing is lost: the old table is never changed, and an older server goes on writing it. What
//	the older server writes after this migration is not copied; a newer server reads changes only.
var changesMigration = migration{additive, `
CREATE TABLE changes (
  base_id          TEXT    NOT NULL,
  id               TEXT    NOT NULL,
  external_id      TEXT    NOT NULL DEFAULT '',
  provider         TEXT    NOT NULL DEFAULT 'builtin',
  project          TEXT    NOT NULL,
  repository       TEXT    NOT NULL DEFAULT '',
  component_id     TEXT    NOT NULL DEFAULT '',
  environment      TEXT    NOT NULL DEFAULT '',
  service          TEXT    NOT NULL DEFAULT '',
  tier             TEXT    NOT NULL DEFAULT '',
  run_id           TEXT    NOT NULL DEFAULT '',
  run_number       INTEGER NOT NULL DEFAULT 0,
  step_id          TEXT    NOT NULL DEFAULT '',
  deployment_id    TEXT    NOT NULL DEFAULT '',
  version          TEXT    NOT NULL DEFAULT '',
  previous_version TEXT    NOT NULL DEFAULT '',
  commit_sha       TEXT    NOT NULL DEFAULT '',
  branch           TEXT    NOT NULL DEFAULT '',
  summary          TEXT    NOT NULL DEFAULT '',
  why              TEXT    NOT NULL DEFAULT '',
  change_type      TEXT    NOT NULL DEFAULT 'normal',
  mode             TEXT    NOT NULL DEFAULT 'record',
  receipt          INTEGER NOT NULL DEFAULT 0,
  state            TEXT    NOT NULL DEFAULT 'draft',
  risk_score       INTEGER NOT NULL DEFAULT 0,
  risk_level       TEXT    NOT NULL DEFAULT '',
  risk_reasons     TEXT    NOT NULL DEFAULT '',
  starter          TEXT    NOT NULL DEFAULT '',
  authors          TEXT    NOT NULL DEFAULT '',
  approved_by      TEXT    NOT NULL DEFAULT '',
  evidence         TEXT    NOT NULL DEFAULT '',
  back_out         TEXT    NOT NULL DEFAULT '',
  result           TEXT    NOT NULL DEFAULT '',
  result_detail    TEXT    NOT NULL DEFAULT '',
  rollback_run     TEXT    NOT NULL DEFAULT '',
  source           TEXT    NOT NULL DEFAULT 'launch',
  created_by       TEXT    NOT NULL DEFAULT '',
  created_at       {{BIG}} NOT NULL DEFAULT 0,
  updated_at       {{BIG}} NOT NULL DEFAULT 0,
  closed_at        {{BIG}} NOT NULL DEFAULT 0,
  PRIMARY KEY (base_id, id)
);
CREATE INDEX changes_project ON changes(base_id, project, created_at);
CREATE INDEX changes_state ON changes(base_id, state, created_at);
CREATE INDEX changes_run ON changes(base_id, run_id, step_id);

CREATE TABLE change_events (
  base_id   TEXT    NOT NULL,
  change_id TEXT    NOT NULL,
  seq       INTEGER NOT NULL,
  at        {{BIG}} NOT NULL,
  kind      TEXT    NOT NULL,
  actor     TEXT    NOT NULL DEFAULT '',
  detail    TEXT    NOT NULL DEFAULT '',
  PRIMARY KEY (base_id, change_id, seq)
);

INSERT INTO changes(base_id, id, external_id, provider, project, component_id, deployment_id, run_id, summary, change_type, mode,
    state, approved_by, source, created_by, created_at, updated_at)
  SELECT base_id, id, external_id, source, project, component_id, deployment_id, run_id, summary, 'normal', 'record',
    COALESCE(NULLIF(state, ''), 'recorded'), approved_by, 'link', created_by, created_at, created_at
  FROM inventory_changes;
`}
