package engine

// Schema 88: the pull request part of the Git hosting stage (S3) of the wall between Organizations (internal/store,
// docs/development/the-wall.md): pull requests, their numbers, people, revisions, links to Flights, reviews, comments,
// merge queue entries, viewed marks and a repository's pull request settings belong to an Organization.
//
// The migration file sorts after schema_wall_git_rules.go (87) because init functions run in file-name order.
// To renumber: change schemaWallPulls here, the two lists in migrations_order_test.go and upgrade_33_final_test.go
// (schemaLast and its literal), the literals in compat_releases_test.go and wall_test.go, ContractPullsKeys's minSchema
// in wall.go, and the "raises the lowest schema" sentence of docs/development/the-wall.md.

// schemaWallPulls is the schema that brought it.
const schemaWallPulls = 88

func init() {
	if len(migrations) != schemaWallPulls-1 {
		panic("migration 88 must follow migrations 1 to 87")
	}
	migrations = append(migrations, wallPullsMigration)
}

// 88: base_id on each of those tables, with a default naming the default Organization, and indexes that begin with it
// beside the old keys, so that an older server which knows no Organizations goes on reading and writing the same
// tables. The unique indexes are the keys the new statements upsert on (a conflict target must be a unique index that
// exists before and after the keys are rebuilt). The old keys become keys that begin with base_id only when several
// Organizations are turned on, by store.ContractPullsKeys (one way, never part of a migration, so that upgrading takes
// away no way back). pull_runs.run_id stays a plain id: the run tables are not in this stage (S2).
//
//	Compatibility: additive: new columns with defaults, new indexes.
//	Downgrade: nothing to undo; the older server ignores base_id.
var wallPullsMigration = migration{additive, `
ALTER TABLE pull_counters ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE pull_requests ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE pull_people ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE pull_revisions ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE pull_runs ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE pull_reviews ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE pull_comments ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE pull_queue ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE pull_viewed ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE repo_pull_settings ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';

CREATE UNIQUE INDEX pull_counters_base_repo ON pull_counters(base_id, repo_id);
CREATE UNIQUE INDEX pull_requests_base_id ON pull_requests(base_id, id);
CREATE UNIQUE INDEX pull_requests_base_number ON pull_requests(base_id, repo_id, number);
CREATE INDEX pull_requests_base_state ON pull_requests(base_id, repo_id, state, number);
CREATE INDEX pull_requests_base_author ON pull_requests(base_id, author);
CREATE INDEX pull_requests_base_branch ON pull_requests(base_id, repo_id, source_branch, state);
CREATE UNIQUE INDEX pull_people_base_key ON pull_people(base_id, pull_id, kind, name);
CREATE INDEX pull_people_base_name ON pull_people(base_id, kind, name);
CREATE UNIQUE INDEX pull_revisions_base_key ON pull_revisions(base_id, pull_id, seq);
CREATE UNIQUE INDEX pull_runs_base_key ON pull_runs(base_id, pull_id, run_id);
CREATE UNIQUE INDEX pull_reviews_base_id ON pull_reviews(base_id, id);
CREATE INDEX pull_reviews_base_pull ON pull_reviews(base_id, pull_id, created_at);
CREATE UNIQUE INDEX pull_comments_base_id ON pull_comments(base_id, id);
CREATE INDEX pull_comments_base_pull ON pull_comments(base_id, pull_id, created_at);
CREATE INDEX pull_comments_base_thread ON pull_comments(base_id, pull_id, thread_id);
CREATE UNIQUE INDEX pull_queue_base_seq ON pull_queue(base_id, seq);
CREATE UNIQUE INDEX pull_queue_base_pull ON pull_queue(base_id, pull_id);
CREATE INDEX pull_queue_base_branch ON pull_queue(base_id, repo_id, branch, seq);
CREATE UNIQUE INDEX pull_viewed_base_key ON pull_viewed(base_id, pull_id, person, path);
CREATE UNIQUE INDEX repo_pull_settings_base_repo ON repo_pull_settings(base_id, repo_id);
`}
