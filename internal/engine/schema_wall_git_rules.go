package engine

// Schema 87: the rest of the Git hosting stage (S3) of the wall between Organizations (internal/store,
// docs/development/the-wall.md), in part: the rules of a repository's branches (and their merge rules), the pipeline
// writers of a branch, the protected tags, and a repository's or an owner's webhooks with their log of deliveries belong
// to an Organization.

// schemaWallGitRules is the schema that brought it.
const schemaWallGitRules = 87

func init() {
	if len(migrations) != schemaWallGitRules-1 {
		panic("migration 87 must follow migrations 1 to 86")
	}
	migrations = append(migrations, wallGitRulesMigration)
}

// 87: base_id on each of those tables, with a default naming the default Organization, and indexes that begin with it
// beside the old keys, so that an older server which knows no Organizations goes on reading and writing the same
// tables. The old keys become keys that begin with base_id only when several Organizations are turned on, by
// store.ContractGitRulesKeys (one way, never part of a migration, so that upgrading takes away no way back).
//
//	Compatibility: additive: new columns with defaults, new indexes.
//	Downgrade: nothing to undo; the older server ignores base_id.
var wallGitRulesMigration = migration{additive, `
ALTER TABLE branch_rules ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE branch_writers ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE tag_rules ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE repo_webhooks ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE repo_hook_deliveries ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';

CREATE UNIQUE INDEX branch_rules_base_id ON branch_rules(base_id, id);
CREATE INDEX branch_rules_base_repo ON branch_rules(base_id, repo_id);
CREATE UNIQUE INDEX branch_writers_base_id ON branch_writers(base_id, id);
CREATE INDEX branch_writers_base_repo ON branch_writers(base_id, repo_id);
CREATE UNIQUE INDEX tag_rules_base_id ON tag_rules(base_id, id);
CREATE UNIQUE INDEX tag_rules_base_repo_pattern ON tag_rules(base_id, repo_id, pattern);
CREATE UNIQUE INDEX repo_webhooks_base_id ON repo_webhooks(base_id, id);
CREATE INDEX repo_webhooks_base_repo ON repo_webhooks(base_id, repo_id);
CREATE INDEX repo_webhooks_base_owner ON repo_webhooks(base_id, owner);
CREATE UNIQUE INDEX repo_hook_deliveries_base_id ON repo_hook_deliveries(base_id, id);
CREATE INDEX repo_hook_deliveries_base_hook ON repo_hook_deliveries(base_id, hook_id, created_at);
CREATE INDEX repo_hook_deliveries_base_due ON repo_hook_deliveries(base_id, state, next_attempt_at);
`}
