package engine

// Schema 89: the rest of the Git hosting stage (S3) of the wall between Organizations (internal/store,
// docs/development/the-wall.md): the mirrors of a repository, the storage ledger of its Git objects (refs, packs,
// generation, maintenance leases), the issues imported from outside with their comments, the languages and
// contributors of the Overview, and an owner's fork switch belong to an Organization.
//
// The migration file sorts after schema_wall_pulls.go (88) because init functions run in file-name order (Go hands
// the compiler the files of a package sorted by name, bytewise): "schema_wall_pulls.go" < "schema_wall_rest_of_git.go"
// because 'p' < 'r'. migrations_order_test.go fails the build of the tests, naming the file, if a migration lands out
// of order.
// To renumber: change schemaWallRestOfGit here, the two lists in migrations_order_test.go and upgrade_33_final_test.go
// (schemaLast and its literal), the literals in compat_releases_test.go, the minimum asserted in wall_test.go, the
// minSchema passed to ContractGitRestKeys in wall.go, the schema constant of schema_markers_wallrest.go, the
// "raises the lowest schema" sentence of docs/development/the-wall.md and the tests of schema 88 that name 89.

// schemaWallRestOfGit is the schema that brought it.
const schemaWallRestOfGit = 89

func init() {
	if len(migrations) != schemaWallRestOfGit-1 {
		panic("migration 89 must follow migrations 1 to 88")
	}
	migrations = append(migrations, wallRestOfGitMigration)
}

// 89: base_id on each of those tables, with a default naming the default Organization, and indexes that begin with it
// beside the old keys, so that an older server which knows no Organizations goes on reading and writing the same
// tables. The unique indexes are the keys the new statements upsert on (a conflict target must be a unique index that
// exists before and after the keys are rebuilt). The old keys become keys that begin with base_id only when several
// Organizations are turned on, by store.ContractGitRestKeys (one way, never part of a migration, so that upgrading
// takes away no way back). The partial unique index of a pull mirror (one per repository) gets its twin that begins
// with base_id.
//
//	Compatibility: additive: new columns with defaults, new indexes.
//	Downgrade: nothing to undo; the older server ignores base_id.
var wallRestOfGitMigration = migration{additive, `
ALTER TABLE repo_mirrors ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE repo_generation ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE repo_refs ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE repo_packs ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE repo_maintenance ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE imported_issues ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE imported_comments ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE repo_languages ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE repo_contributors ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE owner_fork_settings ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';

CREATE UNIQUE INDEX repo_mirrors_base_id ON repo_mirrors(base_id, id);
CREATE UNIQUE INDEX repo_mirrors_base_key ON repo_mirrors(base_id, repo_id, direction, url);
CREATE UNIQUE INDEX repo_mirrors_base_one_pull ON repo_mirrors(base_id, repo_id) WHERE direction = 'pull';
CREATE INDEX repo_mirrors_base_due ON repo_mirrors(base_id, next_at);
CREATE INDEX repo_mirrors_base_repo ON repo_mirrors(base_id, repo_id);
CREATE UNIQUE INDEX repo_generation_base_repo ON repo_generation(base_id, repo_id);
CREATE UNIQUE INDEX repo_refs_base_key ON repo_refs(base_id, repo_id, name);
CREATE UNIQUE INDEX repo_packs_base_key ON repo_packs(base_id, repo_id, pack_id);
CREATE INDEX repo_packs_base_state ON repo_packs(base_id, repo_id, state);
CREATE INDEX repo_packs_base_blob ON repo_packs(base_id, blob_key);
CREATE UNIQUE INDEX repo_maintenance_base_repo ON repo_maintenance(base_id, repo_id);
CREATE UNIQUE INDEX imported_issues_base_key ON imported_issues(base_id, repo_id, number);
CREATE INDEX imported_issues_base_state ON imported_issues(base_id, repo_id, state, number);
CREATE UNIQUE INDEX imported_comments_base_key ON imported_comments(base_id, repo_id, issue_number, position);
CREATE UNIQUE INDEX repo_languages_base_repo ON repo_languages(base_id, repo_id);
CREATE UNIQUE INDEX repo_contributors_base_key ON repo_contributors(base_id, repo_id, period);
CREATE UNIQUE INDEX owner_fork_settings_base_owner ON owner_fork_settings(base_id, owner);
`}
