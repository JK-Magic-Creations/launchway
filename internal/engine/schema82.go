package engine

// Schema 82: stages S3 and S5 of the wall between Organizations (internal/store, docs/development/the-wall.md): the Git
// hosting core (connections, repositories, events, deliveries, the hooks on outside hosts, old addresses, the trash, SSH
// keys) and the Runners' identities (join tokens, identities, access tokens, assertions, the roster) belong to an
// Organization, and an Organization has limits of its own.

// schemaWallGit is the schema that brought it.
const schemaWallGit = 82

func init() {
	if len(migrations) != schemaWallGit-1 {
		panic("migration 82 must follow migrations 1 to 81")
	}
	migrations = append(migrations, wallGitMigration)
}

// 82: base_id on each of those tables, with a default naming the default Organization, and a unique index that begins
// with it beside the old key, so that an older server which knows no Organizations goes on reading and writing the same
// tables. The old keys (a connection's name, a repository's path, a key's fingerprint, a token's hash, ...) become keys
// that begin with base_id only when several Organizations are turned on, by store.ContractGitKeys (one way, never part of
// a migration, so that upgrading takes away no way back). New: base_limits, an Organization's ceilings and its weight in
// the share of the Runners.
//
//	Compatibility: additive: a new table, new columns with defaults, new indexes.
//	Downgrade: nothing to undo; the older server ignores base_id and the new table.
var wallGitMigration = migration{additive, `
ALTER TABLE forge_connections ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE forge_repositories ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE forge_events ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE forge_deliveries ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE outside_hooks ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE repo_aliases ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE repo_trash ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE ssh_keys ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE runners ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE runner_join_tokens ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE runner_identities ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE runner_access_tokens ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE runner_assertions ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';

CREATE UNIQUE INDEX forge_connections_base_id ON forge_connections(base_id, id);
CREATE UNIQUE INDEX forge_connections_base_name ON forge_connections(base_id, name);
CREATE UNIQUE INDEX forge_repositories_base_id ON forge_repositories(base_id, id);
CREATE UNIQUE INDEX forge_repositories_base_path ON forge_repositories(base_id, connection_id, path);
CREATE INDEX forge_repositories_base_project ON forge_repositories(base_id, project);
CREATE INDEX forge_events_base_connection ON forge_events(base_id, connection_id, seq);
CREATE UNIQUE INDEX forge_deliveries_base_key ON forge_deliveries(base_id, connection_id, delivery_id);
CREATE UNIQUE INDEX outside_hooks_base_id ON outside_hooks(base_id, id);
CREATE UNIQUE INDEX outside_hooks_base_repo ON outside_hooks(base_id, connection_id, repo_path);
CREATE UNIQUE INDEX repo_aliases_base_path ON repo_aliases(base_id, path);
CREATE INDEX repo_aliases_base_repo ON repo_aliases(base_id, repo_id);
CREATE UNIQUE INDEX repo_trash_base_repo ON repo_trash(base_id, repo_id);
CREATE UNIQUE INDEX ssh_keys_base_id ON ssh_keys(base_id, id);
CREATE UNIQUE INDEX ssh_keys_base_fingerprint ON ssh_keys(base_id, fingerprint);
CREATE INDEX ssh_keys_base_owner ON ssh_keys(base_id, kind, owner);
CREATE INDEX ssh_keys_base_repo ON ssh_keys(base_id, repo_id);
CREATE UNIQUE INDEX runners_base_id ON runners(base_id, id);
CREATE UNIQUE INDEX runner_join_tokens_base_id ON runner_join_tokens(base_id, id);
CREATE UNIQUE INDEX runner_join_tokens_base_hash ON runner_join_tokens(base_id, hash);
CREATE UNIQUE INDEX runner_identities_base_id ON runner_identities(base_id, id);
CREATE INDEX runner_identities_base_pool ON runner_identities(base_id, pool);
CREATE UNIQUE INDEX runner_access_tokens_base_hash ON runner_access_tokens(base_id, hash);
CREATE INDEX runner_access_tokens_base_runner ON runner_access_tokens(base_id, runner);
CREATE UNIQUE INDEX runner_assertions_base_id ON runner_assertions(base_id, id);

CREATE TABLE base_limits (
  base_id     TEXT    NOT NULL,
  weight      INTEGER NOT NULL DEFAULT 1,
  max_running INTEGER NOT NULL DEFAULT 0,
  max_repos   INTEGER NOT NULL DEFAULT 0,
  updated_at  {{BIG}} NOT NULL DEFAULT 0,
  updated_by  TEXT    NOT NULL DEFAULT '',
  PRIMARY KEY (base_id)
);
`}
