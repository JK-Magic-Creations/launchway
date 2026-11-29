package engine

// Schema 93: the first part of stage S4.1 of the wall between Organizations (internal/store, docs/development/the-wall.md):
// work items and what hangs on them (their labels, assignees, watchers and acceptance criteria), the numbering and settings of
// each scope (work_scopes), comments and their edits, the links between items and to code, reactions, time entries and decision records belong to an Organization.
// What stays for later is named in internal/store/tables.go.
//
// The migration file sorts after schema_x_path_bases.go (92) because init functions run in file-name order:
// "schema_x_path_bases.go" < "schema_x_work_wall.go" because 'p' < 'w'.
//
// NUMBER. Written as 93 after the commit-per-step migration (92); renumber here, in the lists and literals of
// migrations_order_test.go, upgrade_33_final_test.go and compat_releases_test.go, and in docs/development/migrations.md if
// another migration lands first. The marker (schema_markers_workwall.go) names the constant, not the number.

// schemaWorkWall is the schema that brought it.
const schemaWorkWall = 93

func init() {
	if len(migrations) != schemaWorkWall-1 {
		panic("migration 93 must follow migrations 1 to 92")
	}
	migrations = append(migrations, workWallMigration)
}

// 93: base_id on the work tables named above, with a default naming the default Organization, and unique indexes that begin
// with it beside the old keys, so that an older server which knows no Organizations goes on reading and writing the same
// tables. The old keys become keys that begin with base_id only when several Organizations are turned on, by
// store.ContractWorkKeys (one way, never part of a migration, so that upgrading takes away no way back).
//
// Cost on a large installation: every ALTER adds a column with a constant default (metadata only on PostgreSQL 11 and later
// and on SQLite). The tables are people's work, thousands of rows and not millions, so the index builds are cheap; none of
// these statements touches a table that holds object bytes. Each statement runs under the ten-second lock timeout of
// beginMigration.
//
//	Compatibility: additive: new columns with defaults, new indexes.
//	Downgrade: nothing to undo; the older server ignores base_id.
var workWallMigration = migration{additive, `
ALTER TABLE work_scopes ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE work_items ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE work_labels ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE work_assignees ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE work_watchers ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE work_criteria ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE work_comments ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE work_comment_edits ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE work_links ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE work_code_links ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE work_reactions ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE work_time_entries ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';
ALTER TABLE work_decisions ADD COLUMN base_id TEXT NOT NULL DEFAULT 'bs_default';

CREATE UNIQUE INDEX work_scopes_base_scope ON work_scopes(base_id, scope_kind, scope_id);
CREATE UNIQUE INDEX work_scopes_base_prefix ON work_scopes(base_id, prefix) WHERE prefix <> '';

CREATE UNIQUE INDEX work_items_base_id ON work_items(base_id, id);
CREATE UNIQUE INDEX work_items_base_number ON work_items(base_id, scope_kind, scope_id, number);
CREATE INDEX work_items_base_rank ON work_items(base_id, scope_kind, scope_id, rank);
CREATE INDEX work_items_base_state ON work_items(base_id, scope_kind, scope_id, state);
CREATE INDEX work_items_base_parent ON work_items(base_id, parent_id);
CREATE INDEX work_items_base_sprint ON work_items(base_id, sprint_id);
CREATE INDEX work_items_base_milestone ON work_items(base_id, milestone_id);
CREATE INDEX work_items_base_source ON work_items(base_id, scope_kind, scope_id, source_key);
CREATE INDEX work_items_base_updated ON work_items(base_id, updated_at);

CREATE UNIQUE INDEX work_labels_base_item ON work_labels(base_id, item_id, label);
CREATE INDEX work_labels_base_label ON work_labels(base_id, label, item_id);
CREATE UNIQUE INDEX work_assignees_base_item ON work_assignees(base_id, item_id, who);
CREATE INDEX work_assignees_base_who ON work_assignees(base_id, who, item_id);
CREATE UNIQUE INDEX work_watchers_base_item ON work_watchers(base_id, item_id, who);
CREATE UNIQUE INDEX work_criteria_base_id ON work_criteria(base_id, id);
CREATE INDEX work_criteria_base_item ON work_criteria(base_id, item_id, pos);

CREATE UNIQUE INDEX work_comments_base_id ON work_comments(base_id, id);
CREATE INDEX work_comments_base_item ON work_comments(base_id, item_id, created_at);
CREATE UNIQUE INDEX work_comment_edits_base_rev ON work_comment_edits(base_id, comment_id, rev);

CREATE UNIQUE INDEX work_links_base_id ON work_links(base_id, id);
CREATE UNIQUE INDEX work_links_base_pair ON work_links(base_id, from_id, to_id, kind);
CREATE INDEX work_links_base_to ON work_links(base_id, to_id, kind);
CREATE UNIQUE INDEX work_code_links_base_id ON work_code_links(base_id, id);
CREATE UNIQUE INDEX work_code_links_base_unique ON work_code_links(base_id, item_id, kind, repo, ref);
CREATE INDEX work_code_links_base_ref ON work_code_links(base_id, kind, repo, ref);

CREATE UNIQUE INDEX work_reactions_base_key ON work_reactions(base_id, target_kind, target_id, who, reaction);
CREATE UNIQUE INDEX work_time_base_id ON work_time_entries(base_id, id);
CREATE INDEX work_time_base_item ON work_time_entries(base_id, item_id, day);
CREATE INDEX work_time_base_who ON work_time_entries(base_id, who, day);
CREATE UNIQUE INDEX work_time_base_one_timer ON work_time_entries(base_id, who) WHERE kind = 'timer' AND ended_at = 0;
CREATE UNIQUE INDEX work_decisions_base_item ON work_decisions(base_id, item_id);
CREATE INDEX work_decisions_base_by ON work_decisions(base_id, superseded_by);
`}
