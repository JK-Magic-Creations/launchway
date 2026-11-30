package store

import (
	"context"
	"database/sql"
	"errors"
)

// ContractPullsKeys is the fifth part of the one-way step that turns on several Organizations, for the tables schema 88
// brought into stage S3: pull requests, their numbers, people, revisions, links to Flights, reviews, comments, merge
// queue entries, viewed marks and a repository's pull request settings. Their keys, which were an ID, a repository or a
// pull request for the whole installation, begin with base_id instead, and base_id loses its default. Like the others
// it is one way (undone only from a backup), checks the columns before it rebuilds, records itself (meta
// wall_keys_s3_pulls), raises the lowest schema a build may run against and is safe to call again and from several
// servers at once. The queue's seq is no longer generated: the statements of this package number the entries of an
// Organization (MAX + 1 inside the write transaction), which is what they do before the step too.
func (e *Env) ContractPullsKeys(_ context.Context, minSchema int) error {
	return e.contractTables("wall_keys_s3_pulls", LockContractPulls, contractPullsTables, "contractPullsTables", minSchema)
}

// PullsKeysAreComposite says whether ContractPullsKeys has run.
func (e *Env) PullsKeysAreComposite() (bool, error) {
	var v string
	err := e.DB.QueryRow(`SELECT value FROM meta WHERE key = 'wall_keys_s3_pulls'`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return v == "composite", err
}

// contractPullsTables are the tables ContractPullsKeys rebuilds.
var contractPullsTables = []rebuild{
	{name: "pull_counters", key: "repo_id", columns: []string{
		"repo_id     TEXT    NOT NULL", "next_number {{BIG}} NOT NULL DEFAULT 1"}},
	{name: "pull_requests", key: "id", columns: []string{
		"id                 TEXT    NOT NULL", "repo_id            TEXT    NOT NULL", "number             {{BIG}} NOT NULL", "title              TEXT    NOT NULL",
		"body               TEXT    NOT NULL DEFAULT ''", "author             TEXT    NOT NULL", "source_repo_id     TEXT    NOT NULL DEFAULT ''",
		"source_branch      TEXT    NOT NULL", "target_branch      TEXT    NOT NULL", "state              TEXT    NOT NULL DEFAULT 'open'",
		"draft              INTEGER NOT NULL DEFAULT 0", "labels             TEXT    NOT NULL DEFAULT '[]'", "head_sha           TEXT    NOT NULL DEFAULT ''",
		"base_sha           TEXT    NOT NULL DEFAULT ''", "merge_base         TEXT    NOT NULL DEFAULT ''", "merge_state        TEXT    NOT NULL DEFAULT 'unknown'",
		"merge_files        TEXT    NOT NULL DEFAULT '[]'", "merge_behind       {{BIG}} NOT NULL DEFAULT 0", "merge_ahead        {{BIG}} NOT NULL DEFAULT 0",
		"merge_reason       TEXT    NOT NULL DEFAULT ''", "merge_checked_head TEXT    NOT NULL DEFAULT ''", "merge_checked_base TEXT    NOT NULL DEFAULT ''",
		"merge_checked_at   {{BIG}} NOT NULL DEFAULT 0", "merge_commit       TEXT    NOT NULL DEFAULT ''", "merge_method       TEXT    NOT NULL DEFAULT ''",
		"merged_by          TEXT    NOT NULL DEFAULT ''", "reverts            {{BIG}} NOT NULL DEFAULT 0", "auto_merge         TEXT    NOT NULL DEFAULT ''",
		"auto_merge_by      TEXT    NOT NULL DEFAULT ''", "created_at         {{BIG}} NOT NULL DEFAULT 0", "updated_at         {{BIG}} NOT NULL DEFAULT 0",
		"merged_at          {{BIG}} NOT NULL DEFAULT 0", "closed_at          {{BIG}} NOT NULL DEFAULT 0", "closed_by          TEXT    NOT NULL DEFAULT ''",
		"allow_maintainer_edits INTEGER NOT NULL DEFAULT 0", "run_approved_head TEXT    NOT NULL DEFAULT ''"},
		indexes: []string{
			`CREATE UNIQUE INDEX pull_requests_base_number ON pull_requests(base_id, repo_id, number)`,
			`CREATE INDEX pull_requests_base_state ON pull_requests(base_id, repo_id, state, number)`,
			`CREATE INDEX pull_requests_base_author ON pull_requests(base_id, author)`,
			`CREATE INDEX pull_requests_base_branch ON pull_requests(base_id, repo_id, source_branch, state)`}},
	{name: "pull_people", key: "pull_id, kind, name", columns: []string{
		"pull_id  TEXT    NOT NULL", "kind     TEXT    NOT NULL", "name     TEXT    NOT NULL", "added_by TEXT    NOT NULL DEFAULT ''", "added_at {{BIG}} NOT NULL DEFAULT 0"},
		indexes: []string{`CREATE INDEX pull_people_base_name ON pull_people(base_id, kind, name)`}},
	{name: "pull_revisions", key: "pull_id, seq", columns: []string{
		"pull_id    TEXT    NOT NULL", "seq        {{BIG}} NOT NULL", "head_sha   TEXT    NOT NULL", "base_sha   TEXT    NOT NULL",
		"forced     INTEGER NOT NULL DEFAULT 0", "actor      TEXT    NOT NULL DEFAULT ''", "created_at {{BIG}} NOT NULL DEFAULT 0"}},
	{name: "pull_runs", key: "pull_id, run_id", columns: []string{
		"pull_id    TEXT    NOT NULL", "run_id     TEXT    NOT NULL", "head_sha   TEXT    NOT NULL DEFAULT ''", "created_at {{BIG}} NOT NULL DEFAULT 0"}},
	{name: "pull_reviews", key: "id", columns: []string{
		"id               TEXT    NOT NULL", "pull_id          TEXT    NOT NULL", "author           TEXT    NOT NULL", "verdict          TEXT    NOT NULL",
		"body             TEXT    NOT NULL DEFAULT ''", "commit_sha       TEXT    NOT NULL DEFAULT ''", "author_role      TEXT    NOT NULL DEFAULT ''",
		"state            TEXT    NOT NULL DEFAULT 'submitted'", "dismissed_by     TEXT    NOT NULL DEFAULT ''", "dismissed_reason TEXT    NOT NULL DEFAULT ''",
		"created_at       {{BIG}} NOT NULL DEFAULT 0", "reviewer_groups TEXT    NOT NULL DEFAULT '[]'"},
		indexes: []string{`CREATE INDEX pull_reviews_base_pull ON pull_reviews(base_id, pull_id, created_at)`}},
	{name: "pull_comments", key: "id", columns: []string{
		"id          TEXT    NOT NULL", "pull_id     TEXT    NOT NULL", "review_id   TEXT    NOT NULL DEFAULT ''", "thread_id   TEXT    NOT NULL DEFAULT ''",
		"author      TEXT    NOT NULL", "body        TEXT    NOT NULL", "path        TEXT    NOT NULL DEFAULT ''", "commit_sha  TEXT    NOT NULL DEFAULT ''",
		"side        TEXT    NOT NULL DEFAULT 'new'", "start_line  {{BIG}} NOT NULL DEFAULT 0", "line        {{BIG}} NOT NULL DEFAULT 0",
		"orig_line   {{BIG}} NOT NULL DEFAULT 0", "suggestion  TEXT    NOT NULL DEFAULT ''", "has_suggestion INTEGER NOT NULL DEFAULT 0",
		"applied_sha TEXT    NOT NULL DEFAULT ''", "outdated    INTEGER NOT NULL DEFAULT 0", "resolved    INTEGER NOT NULL DEFAULT 0",
		"resolved_by TEXT    NOT NULL DEFAULT ''", "deleted     INTEGER NOT NULL DEFAULT 0", "created_at  {{BIG}} NOT NULL DEFAULT 0", "updated_at  {{BIG}} NOT NULL DEFAULT 0"},
		indexes: []string{
			`CREATE INDEX pull_comments_base_pull ON pull_comments(base_id, pull_id, created_at)`,
			`CREATE INDEX pull_comments_base_thread ON pull_comments(base_id, pull_id, thread_id)`}},
	{name: "pull_queue", key: "seq", columns: []string{
		"seq        {{BIG}} NOT NULL", "pull_id    TEXT    NOT NULL", "repo_id    TEXT    NOT NULL", "branch     TEXT    NOT NULL",
		"method     TEXT    NOT NULL DEFAULT 'merge'", "queued_by  TEXT    NOT NULL DEFAULT ''", "queued_at  {{BIG}} NOT NULL DEFAULT 0",
		"priority   INTEGER NOT NULL DEFAULT 0", "state      TEXT    NOT NULL DEFAULT 'waiting'", "head_sha   TEXT    NOT NULL DEFAULT ''",
		"tested_sha TEXT    NOT NULL DEFAULT ''", "run_ids    TEXT    NOT NULL DEFAULT '[]'", "reason     TEXT    NOT NULL DEFAULT ''", "updated_at {{BIG}} NOT NULL DEFAULT 0"},
		indexes: []string{
			`CREATE UNIQUE INDEX pull_queue_base_pull ON pull_queue(base_id, pull_id)`,
			`CREATE INDEX pull_queue_base_branch ON pull_queue(base_id, repo_id, branch, seq)`}},
	{name: "pull_viewed", key: "pull_id, person, path", columns: []string{
		"pull_id   TEXT    NOT NULL", "person    TEXT    NOT NULL", "path      TEXT    NOT NULL", "blob      TEXT    NOT NULL DEFAULT ''", "viewed_at {{BIG}} NOT NULL DEFAULT 0"}},
	{name: "repo_pull_settings", key: "repo_id", columns: []string{
		"repo_id         TEXT    NOT NULL", "allow_merge     INTEGER NOT NULL DEFAULT 1", "allow_squash    INTEGER NOT NULL DEFAULT 1", "allow_rebase    INTEGER NOT NULL DEFAULT 1",
		"default_method  TEXT    NOT NULL DEFAULT 'merge'", "delete_branch   INTEGER NOT NULL DEFAULT 0", "dismiss_stale   INTEGER NOT NULL DEFAULT 1",
		"merge_template  TEXT    NOT NULL DEFAULT ''", "squash_template TEXT    NOT NULL DEFAULT ''", "updated_at      {{BIG}} NOT NULL DEFAULT 0",
		"updated_by      TEXT    NOT NULL DEFAULT ''", "extra           TEXT    NOT NULL DEFAULT '{}'"}},
}
