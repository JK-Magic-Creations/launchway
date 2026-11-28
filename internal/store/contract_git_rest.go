package store

import (
	"context"
	"database/sql"
	"errors"
)

// ContractGitRestKeys is the sixth part of the one-way step that turns on several Organizations, for the tables schema
// 89 brought into stage S3: the mirrors of a repository, the storage ledger of its Git objects (generation, refs,
// packs, maintenance leases), the issues imported from outside with their comments, the languages and contributors of
// the Overview, and an owner's fork switch. Their keys, which were a repository, a pack or an owner for the whole
// installation, begin with base_id instead, and base_id loses its default. Like the others it is one way (undone only
// from a backup), checks the columns before it rebuilds, records itself (meta wall_keys_s3_rest, its own advisory
// lock), raises the lowest schema a build may run against and is safe to call again and from several servers at once.
func (e *Env) ContractGitRestKeys(_ context.Context, minSchema int) error {
	return e.contractTables("wall_keys_s3_rest", 7123407, contractGitRestTables, minSchema)
}

// GitRestKeysAreComposite says whether ContractGitRestKeys has run.
func (e *Env) GitRestKeysAreComposite() (bool, error) {
	var v string
	err := e.DB.QueryRow(`SELECT value FROM meta WHERE key = 'wall_keys_s3_rest'`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return v == "composite", err
}

// contractGitRestTables are the tables ContractGitRestKeys rebuilds.
var contractGitRestAll = []rebuild{
	{name: "repo_mirrors", key: "id", columns: []string{
		"id            TEXT    NOT NULL", "repo_id       TEXT    NOT NULL", "direction     TEXT    NOT NULL", "url           TEXT    NOT NULL",
		"username      TEXT    NOT NULL DEFAULT ''", "cred_env      TEXT    NOT NULL DEFAULT ''", "cred_file     TEXT    NOT NULL DEFAULT ''",
		"interval_secs {{BIG}} NOT NULL DEFAULT 3600", "enabled       INTEGER NOT NULL DEFAULT 1", "prune         INTEGER NOT NULL DEFAULT 1",
		"state         TEXT    NOT NULL DEFAULT 'pending'", "last_try_at   {{BIG}} NOT NULL DEFAULT 0", "last_ok_at    {{BIG}} NOT NULL DEFAULT 0",
		"last_error    TEXT    NOT NULL DEFAULT ''", "failures      INTEGER NOT NULL DEFAULT 0", "next_at       {{BIG}} NOT NULL DEFAULT 0",
		"synced_gen    {{BIG}} NOT NULL DEFAULT 0", "dirty_since   {{BIG}} NOT NULL DEFAULT 0", "ref_count     INTEGER NOT NULL DEFAULT 0",
		"lease_holder  TEXT    NOT NULL DEFAULT ''", "lease_until   {{BIG}} NOT NULL DEFAULT 0", "created_at    {{BIG}} NOT NULL DEFAULT 0",
		"created_by    TEXT    NOT NULL DEFAULT ''", "publish_releases INTEGER NOT NULL DEFAULT 0", "outside_api   TEXT    NOT NULL DEFAULT ''"},
		indexes: []string{
			`CREATE UNIQUE INDEX repo_mirrors_base_key ON repo_mirrors(base_id, repo_id, direction, url)`,
			`CREATE UNIQUE INDEX repo_mirrors_base_one_pull ON repo_mirrors(base_id, repo_id) WHERE direction = 'pull'`,
			`CREATE INDEX repo_mirrors_base_due ON repo_mirrors(base_id, next_at)`,
			`CREATE INDEX repo_mirrors_base_repo ON repo_mirrors(base_id, repo_id)`}},
	{name: "repo_generation", key: "repo_id", columns: []string{
		"repo_id    TEXT    NOT NULL", "gen        {{BIG}} NOT NULL DEFAULT 0", "flagged    TEXT    NOT NULL DEFAULT ''", "created_at {{BIG}} NOT NULL DEFAULT 0"}},
	{name: "repo_refs", key: "repo_id, name", columns: []string{
		"repo_id     TEXT    NOT NULL", "name        TEXT    NOT NULL", "target      TEXT    NOT NULL", "updated_gen {{BIG}} NOT NULL"}},
	{name: "repo_packs", key: "repo_id, pack_id", columns: []string{
		"repo_id    TEXT    NOT NULL", "pack_id    TEXT    NOT NULL", "blob_key   TEXT    NOT NULL", "bytes      {{BIG}} NOT NULL",
		"objects    {{BIG}} NOT NULL DEFAULT 0", "state      TEXT    NOT NULL", "born_gen   {{BIG}} NOT NULL DEFAULT 0", "died_gen   {{BIG}} NOT NULL DEFAULT 0",
		"created_at {{BIG}} NOT NULL DEFAULT 0", "retired_at {{BIG}} NOT NULL DEFAULT 0"},
		indexes: []string{
			`CREATE INDEX repo_packs_base_state ON repo_packs(base_id, repo_id, state)`,
			`CREATE INDEX repo_packs_base_blob ON repo_packs(base_id, blob_key)`}},
	{name: "repo_maintenance", key: "repo_id", columns: []string{
		"repo_id  TEXT    NOT NULL", "holder   TEXT    NOT NULL", "until_at {{BIG}} NOT NULL"}},
	{name: "imported_issues", key: "repo_id, number", columns: []string{
		"repo_id       TEXT    NOT NULL", "number        {{BIG}} NOT NULL", "title         TEXT    NOT NULL DEFAULT ''", "state         TEXT    NOT NULL DEFAULT 'open'",
		"author        TEXT    NOT NULL DEFAULT ''", "body          TEXT    NOT NULL DEFAULT ''", "labels        TEXT    NOT NULL DEFAULT '[]'",
		"milestone     TEXT    NOT NULL DEFAULT ''", "assignees     TEXT    NOT NULL DEFAULT '[]'", "url           TEXT    NOT NULL DEFAULT ''",
		"is_pull       INTEGER NOT NULL DEFAULT 0", "created_at    {{BIG}} NOT NULL DEFAULT 0", "updated_at    {{BIG}} NOT NULL DEFAULT 0",
		"closed_at     {{BIG}} NOT NULL DEFAULT 0", "comment_count INTEGER NOT NULL DEFAULT 0", "source        TEXT    NOT NULL DEFAULT ''",
		"imported_at   {{BIG}} NOT NULL DEFAULT 0", "imported_by   TEXT    NOT NULL DEFAULT ''"},
		indexes: []string{`CREATE INDEX imported_issues_base_state ON imported_issues(base_id, repo_id, state, number)`}},
	{name: "imported_comments", key: "repo_id, issue_number, position", columns: []string{
		"repo_id      TEXT    NOT NULL", "issue_number {{BIG}} NOT NULL", "position     INTEGER NOT NULL", "source_id    TEXT    NOT NULL DEFAULT ''",
		"author       TEXT    NOT NULL DEFAULT ''", "body         TEXT    NOT NULL DEFAULT ''", "created_at   {{BIG}} NOT NULL DEFAULT 0", "updated_at   {{BIG}} NOT NULL DEFAULT 0"}},
	{name: "repo_languages", key: "repo_id", columns: []string{
		"repo_id     TEXT    NOT NULL", "commit_sha  TEXT    NOT NULL", "data        TEXT    NOT NULL DEFAULT '{}'", "computed_at {{BIG}} NOT NULL DEFAULT 0"}},
	{name: "repo_contributors", key: "repo_id, period", columns: []string{
		"repo_id      TEXT    NOT NULL", "period       TEXT    NOT NULL", "commit_sha   TEXT    NOT NULL", "state        TEXT    NOT NULL DEFAULT 'pending'",
		"data         TEXT    NOT NULL DEFAULT '{}'", "requested_at {{BIG}} NOT NULL DEFAULT 0", "computed_at  {{BIG}} NOT NULL DEFAULT 0"}},
	{name: "owner_fork_settings", key: "owner", columns: []string{
		"owner       TEXT    NOT NULL", "allow_forks INTEGER NOT NULL", "updated_by  TEXT    NOT NULL DEFAULT ''", "updated_at  {{BIG}} NOT NULL DEFAULT 0"}},
}

// contractGitRestTables are the tables ContractGitRestKeys rebuilds: the ones whose statements name base_id.
var contractGitRestTables = pick(contractGitRestAll, "imported_issues", "imported_comments", "repo_languages", "repo_contributors", "owner_fork_settings", "repo_mirrors")

func pick(all []rebuild, names ...string) []rebuild {
	var out []rebuild
	for _, t := range all {
		for _, n := range names {
			if t.name == n {
				out = append(out, t)
			}
		}
	}
	return out
}
