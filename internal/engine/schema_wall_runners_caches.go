package engine

// Schema 90: the first part of stage S5 of the wall between Organizations (internal/store,
// docs/development/the-wall.md): the Runners' roster (runners) and the build caches (caches, cache_usage, cache_policy)
// belong to an Organization.
//
// The migration file sorts after schema_wall_rest_of_git.go (89) because init functions run in file-name order (Go hands
// the compiler the files of a package sorted by name, bytewise): "schema_wall_rest_of_git.go" < "schema_wall_runners_caches.go"
// because 'e' < 'u'. migrations_order_test.go fails the build of the tests, naming the file, if a migration lands out
// of order.
//
// To renumber: change schemaWallRunnersCaches here, the two lists in migrations_order_test.go and upgrade_33_final_test.go
// (schemaLast and its literal), the literals in compat_releases_test.go (the test name, the literals and the loop bound),
// the minimum asserted in wall_test.go, the minSchema passed to ContractRunnersCachesKeys in wall.go, the schema constant of
// schema_markers_wallrunners.go, the "raises the lowest schema" sentence of docs/development/the-wall.md and the tests of
// schema 89 that name 90 (wall_rest_test.go).

// schemaWallRunnersCaches is the schema that brought it.
const schemaWallRunnersCaches = 90

func init() {
	if len(migrations) != schemaWallRunnersCaches-1 {
		panic("migration 90 must follow migrations 1 to 89")
	}
	migrations = append(migrations, wallRunnersCachesMigration)
}

// 90: base_id on the caches, their usage and their policy, with a default naming the default Organization, and indexes that
// begin with it beside the old keys, so that an older server which knows no Organizations goes on reading and writing the
// same tables. runners has had base_id since schema 82 (and its unique (base_id, id) index); it gets the index its
// liveness queries use. The unique indexes are the keys the new statements upsert on (a conflict target must be a unique
// index that exists before and after the keys are rebuilt). The old keys become keys that begin with base_id only when
// several Organizations are turned on, by store.ContractRunnersCachesKeys (one way, never part of a migration, so that
// upgrading takes away no way back).
//
// Cost on a large installation: every ALTER is an addition of a column with a constant default (metadata only on
// PostgreSQL 11 and later and on SQLite). The caches table holds one row per cache entry (thousands, not millions), so its
// index builds are cheap; none of these statements touches a table that holds object bytes. Each statement runs under the
// ten-second lock timeout of beginMigration.
//
//	Compatibility: additive: new columns with defaults, new indexes.
//	Downgrade: nothing to undo; the older server ignores base_id.
var wallRunnersCachesMigration = migration{additive, `
ALTER TABLE caches ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE cache_usage ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE cache_policy ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';

CREATE UNIQUE INDEX caches_base_id ON caches(base_id, id);
CREATE UNIQUE INDEX caches_base_entry ON caches(base_id, project, scope, pipeline, name, key, platform, generation) WHERE status IN ('uploading', 'kept');
CREATE INDEX caches_base_project ON caches(base_id, project, status, last_used_at);
CREATE INDEX caches_base_status ON caches(base_id, status, last_used_at);
CREATE INDEX caches_base_blob ON caches(base_id, blob_key);
CREATE UNIQUE INDEX cache_usage_base_project ON cache_usage(base_id, project);
CREATE UNIQUE INDEX cache_policy_base_project ON cache_policy(base_id, project);
CREATE INDEX runners_base_seen ON runners(base_id, last_seen);
`}
