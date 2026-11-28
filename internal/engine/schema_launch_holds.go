package engine

// Schema 84: freezes (docs/guide/changes.md). A freeze is a span of time in which Launches to an Environment (or to every
// Environment) wait, with the reason: a holiday, an audit, an event.

// schemaChangeFreezes is the schema that brought it.
const schemaChangeFreezes = 84

func init() {
	if len(migrations) != schemaChangeFreezes-1 {
		panic("migration 84 must follow migrations 1 to 83")
	}
	migrations = append(migrations, changeFreezesMigration)
}

// 83: change_freezes holds each freeze: the Environment it is for ("" for every Environment), when it starts and ends (Unix
// milliseconds), and why.
//
//	Compatibility: additive: a new table, ignored by an older server.
//	Downgrade: nothing to undo.
var changeFreezesMigration = migration{additive, `
CREATE TABLE change_freezes (
  base_id     TEXT    NOT NULL,
  id          TEXT    NOT NULL,
  environment TEXT    NOT NULL DEFAULT '',
  starts_at   {{BIG}} NOT NULL,
  ends_at     {{BIG}} NOT NULL,
  reason      TEXT    NOT NULL DEFAULT '',
  created_by  TEXT    NOT NULL DEFAULT '',
  created_at  {{BIG}} NOT NULL DEFAULT 0,
  PRIMARY KEY (base_id, id)
);
CREATE INDEX change_freezes_span ON change_freezes(base_id, ends_at);
`}
