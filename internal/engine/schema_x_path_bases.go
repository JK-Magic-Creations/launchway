package engine

// Schema 92: path_bases, the commit each step of a pipeline is known good at, kept per Organization, project, branch,
// pipeline file and step, so that a path rule can compare a push with what was really tested and not only with the
// push before it. A row says the newest commit the step covers, where it last actually passed, a fingerprint of the
// step's definition, and the Flight order that wrote it (a row never moves to a lower one). The step id "" is the
// pipeline as a whole.
//
// The migration file sorts after schema_x_credential_source.go because init functions run in file-name order.
//
// NUMBER. Written as 92 after the credential source migration (91); renumber here, in the lists and literals of
// migrations_order_test.go, upgrade_33_final_test.go and compat_releases_test.go, and in docs/development/migrations.md
// if another migration lands first. The marker (schema_markers_pathbases.go) names the constant, not the number.

// schemaPathBases is the schema that brought it.
const schemaPathBases = 92

func init() {
	if len(migrations) != schemaPathBases-1 {
		panic("migration 92 must follow migrations 1 to 91")
	}
	migrations = append(migrations, pathBasesMigration)
}

// 92: one new table, empty. It is an Organization table from the start (base_id leads the key and the only other index),
// so row-level security is put on it by the same step as for every other Organization table. The key is
// (Organization, project, branch, pipeline file, step) so that one push reads one contiguous range of it. The second
// index serves the age sweep only. Nothing existing is touched, and nothing older code reads or writes changes.
//
//	Compatibility: additive: a new table.
//	Downgrade: nothing to undo; the older server ignores the table.
var pathBasesMigration = migration{additive, `
CREATE TABLE path_bases (
  base_id        TEXT    NOT NULL,
  project        TEXT    NOT NULL,
  branch         TEXT    NOT NULL,
  pipeline_file  TEXT    NOT NULL,
  step_id        TEXT    NOT NULL,
  covered_sha    TEXT    NOT NULL,
  covered_run    TEXT    NOT NULL DEFAULT '',
  covered_number INTEGER NOT NULL DEFAULT 0,
  passed_sha     TEXT    NOT NULL DEFAULT '',
  passed_run     TEXT    NOT NULL DEFAULT '',
  passed_number  INTEGER NOT NULL DEFAULT 0,
  fingerprint    TEXT    NOT NULL DEFAULT '',
  flight_order   INTEGER NOT NULL DEFAULT 0,
  updated_at     {{BIG}} NOT NULL,
  PRIMARY KEY (base_id, project, branch, pipeline_file, step_id)
);
CREATE INDEX path_bases_base_updated ON path_bases(base_id, updated_at);
`}
