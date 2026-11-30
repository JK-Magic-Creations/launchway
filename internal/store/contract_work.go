package store

import (
	"context"
	"database/sql"
	"errors"
)

// ContractWorkKeys is the part of the one-way step that turns on several Organizations for the tables schema 93 moved (work
// items and what hangs on them, the scopes' numbering, comments, links, reactions, time entries and decision records). Their
// keys, which were an id, a project's name or an item's id for the whole installation (and, for numbering, one number
// sequence for each project name), begin with base_id instead, and base_id loses its default. Like the others it is one way
// (undone only from a backup), checks the columns before it rebuilds, records itself (meta wall_keys_s4_work, its own
// advisory lock), raises the lowest schema a build may run against and is safe to call again and from several servers at once.
// It runs before EnsureRLS, which puts the row-level policy back on the rebuilt tables.
func (e *Env) ContractWorkKeys(_ context.Context, minSchema int) error {
	return e.contractTables("wall_keys_s4_work", LockContractWork, contractWorkTables, "contractWorkTables", minSchema)
}

// WorkKeysAreComposite says whether ContractWorkKeys has run.
func (e *Env) WorkKeysAreComposite() (bool, error) {
	var v string
	err := e.DB.QueryRow(`SELECT value FROM meta WHERE key = 'wall_keys_s4_work'`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return v == "composite", err
}

// contractWorkTables are the tables ContractWorkKeys rebuilds.
var contractWorkTables = []rebuild{
	{name: "work_scopes", key: "scope_kind, scope_id", columns: []string{
		"scope_kind TEXT NOT NULL", "scope_id TEXT NOT NULL", "prefix TEXT NOT NULL DEFAULT ''", "next_number {{BIG}} NOT NULL DEFAULT 1", "settings TEXT NOT NULL DEFAULT '{}'", "created_at {{BIG}} NOT NULL DEFAULT 0"},
		indexes: []string{
			`CREATE UNIQUE INDEX work_scopes_base_prefix ON work_scopes(base_id, prefix) WHERE prefix <> ''`,
		}},
	{name: "work_items", key: "id", columns: []string{
		"id TEXT NOT NULL", "scope_kind TEXT NOT NULL", "scope_id TEXT NOT NULL", "number {{BIG}} NOT NULL", "type TEXT NOT NULL DEFAULT 'issue'", "title TEXT NOT NULL", "body TEXT NOT NULL DEFAULT ''", "state TEXT NOT NULL DEFAULT 'backlog'", "resolution TEXT NOT NULL DEFAULT ''", "priority TEXT NOT NULL DEFAULT 'normal'", "estimate_milli {{BIG}} NOT NULL DEFAULT 0", "parent_id TEXT NOT NULL DEFAULT ''", "milestone_id TEXT NOT NULL DEFAULT ''", "sprint_id TEXT NOT NULL DEFAULT ''", "rank {{BIG}} NOT NULL DEFAULT 0", "start_at {{BIG}} NOT NULL DEFAULT 0", "due_at {{BIG}} NOT NULL DEFAULT 0", "reporter TEXT NOT NULL DEFAULT ''", "reporter_kind TEXT NOT NULL DEFAULT 'person'", "confidential INTEGER NOT NULL DEFAULT 0", "difficulty TEXT NOT NULL DEFAULT ''", "custom TEXT NOT NULL DEFAULT '{}'", "source_key TEXT NOT NULL DEFAULT ''", "version INTEGER NOT NULL DEFAULT 1", "created_at {{BIG}} NOT NULL DEFAULT 0", "updated_at {{BIG}} NOT NULL DEFAULT 0", "closed_at {{BIG}} NOT NULL DEFAULT 0"},
		indexes: []string{
			`CREATE UNIQUE INDEX work_items_base_number ON work_items(base_id, scope_kind, scope_id, number)`,
			`CREATE INDEX work_items_base_rank ON work_items(base_id, scope_kind, scope_id, rank)`,
			`CREATE INDEX work_items_base_state ON work_items(base_id, scope_kind, scope_id, state)`,
			`CREATE INDEX work_items_base_parent ON work_items(base_id, parent_id)`,
			`CREATE INDEX work_items_base_sprint ON work_items(base_id, sprint_id)`,
			`CREATE INDEX work_items_base_milestone ON work_items(base_id, milestone_id)`,
			`CREATE INDEX work_items_base_source ON work_items(base_id, scope_kind, scope_id, source_key)`,
			`CREATE INDEX work_items_base_updated ON work_items(base_id, updated_at)`,
		}},
	{name: "work_labels", key: "item_id, label", columns: []string{
		"item_id TEXT NOT NULL", "label TEXT NOT NULL"},
		indexes: []string{
			`CREATE INDEX work_labels_base_label ON work_labels(base_id, label, item_id)`,
		}},
	{name: "work_assignees", key: "item_id, who", columns: []string{
		"item_id TEXT NOT NULL", "who TEXT NOT NULL", "kind TEXT NOT NULL DEFAULT 'person'"},
		indexes: []string{
			`CREATE INDEX work_assignees_base_who ON work_assignees(base_id, who, item_id)`,
		}},
	{name: "work_watchers", key: "item_id, who", columns: []string{
		"item_id TEXT NOT NULL", "who TEXT NOT NULL"}},
	{name: "work_links", key: "id", columns: []string{
		"id TEXT NOT NULL", "from_id TEXT NOT NULL", "to_id TEXT NOT NULL", "kind TEXT NOT NULL", "created_by TEXT NOT NULL DEFAULT ''", "created_at {{BIG}} NOT NULL DEFAULT 0"},
		indexes: []string{
			`CREATE UNIQUE INDEX work_links_base_pair ON work_links(base_id, from_id, to_id, kind)`,
			`CREATE INDEX work_links_base_to ON work_links(base_id, to_id, kind)`,
		}},
	{name: "work_code_links", key: "id", columns: []string{
		"id TEXT NOT NULL", "item_id TEXT NOT NULL", "kind TEXT NOT NULL", "repo TEXT NOT NULL DEFAULT ''", "ref TEXT NOT NULL", "title TEXT NOT NULL DEFAULT ''", "state TEXT NOT NULL DEFAULT ''", "closes INTEGER NOT NULL DEFAULT 0", "source TEXT NOT NULL DEFAULT ''", "created_at {{BIG}} NOT NULL DEFAULT 0", "updated_at {{BIG}} NOT NULL DEFAULT 0"},
		indexes: []string{
			`CREATE UNIQUE INDEX work_code_links_base_unique ON work_code_links(base_id, item_id, kind, repo, ref)`,
			`CREATE INDEX work_code_links_base_ref ON work_code_links(base_id, kind, repo, ref)`,
		}},
	{name: "work_comments", key: "id", columns: []string{
		"id TEXT NOT NULL", "item_id TEXT NOT NULL", "author TEXT NOT NULL DEFAULT ''", "author_kind TEXT NOT NULL DEFAULT 'person'", "body TEXT NOT NULL DEFAULT ''", "created_at {{BIG}} NOT NULL DEFAULT 0", "edited_at {{BIG}} NOT NULL DEFAULT 0"},
		indexes: []string{
			`CREATE INDEX work_comments_base_item ON work_comments(base_id, item_id, created_at)`,
		}},
	{name: "work_comment_edits", key: "comment_id, rev", columns: []string{
		"comment_id TEXT NOT NULL", "rev INTEGER NOT NULL", "body TEXT NOT NULL DEFAULT ''", "edited_by TEXT NOT NULL DEFAULT ''", "at {{BIG}} NOT NULL DEFAULT 0"}},
	{name: "work_criteria", key: "id", columns: []string{
		"id TEXT NOT NULL", "item_id TEXT NOT NULL", "pos INTEGER NOT NULL DEFAULT 0", "text TEXT NOT NULL DEFAULT ''", "done INTEGER NOT NULL DEFAULT 0"},
		indexes: []string{
			`CREATE INDEX work_criteria_base_item ON work_criteria(base_id, item_id, pos)`,
		}},
	{name: "work_reactions", key: "target_kind, target_id, who, reaction", columns: []string{
		"target_kind TEXT NOT NULL", "target_id TEXT NOT NULL", "who TEXT NOT NULL", "reaction TEXT NOT NULL", "created_at {{BIG}} NOT NULL DEFAULT 0"}},
	{name: "work_time_entries", key: "id", columns: []string{
		"id TEXT NOT NULL", "item_id TEXT NOT NULL", "who TEXT NOT NULL", "kind TEXT NOT NULL DEFAULT 'manual'", "day TEXT NOT NULL DEFAULT ''", "started_at {{BIG}} NOT NULL DEFAULT 0", "ended_at {{BIG}} NOT NULL DEFAULT 0", "minutes INTEGER NOT NULL DEFAULT 0", "note TEXT NOT NULL DEFAULT ''", "created_at {{BIG}} NOT NULL DEFAULT 0", "updated_at {{BIG}} NOT NULL DEFAULT 0"},
		indexes: []string{
			`CREATE INDEX work_time_base_item ON work_time_entries(base_id, item_id, day)`,
			`CREATE INDEX work_time_base_who ON work_time_entries(base_id, who, day)`,
			`CREATE UNIQUE INDEX work_time_base_one_timer ON work_time_entries(base_id, who) WHERE kind = 'timer' AND ended_at = 0`,
		}},
	{name: "work_decisions", key: "item_id", columns: []string{
		"item_id TEXT NOT NULL", "status TEXT NOT NULL DEFAULT 'accepted'", "answer TEXT NOT NULL DEFAULT ''", "decided_by TEXT NOT NULL DEFAULT ''", "decided_at {{BIG}} NOT NULL DEFAULT 0", "superseded_by TEXT NOT NULL DEFAULT ''", "superseded_at {{BIG}} NOT NULL DEFAULT 0"},
		indexes: []string{
			`CREATE INDEX work_decisions_base_by ON work_decisions(base_id, superseded_by)`,
		}},
}
