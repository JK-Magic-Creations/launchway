package store

import (
	"context"
	"database/sql"
	"errors"
)

// ContractRunnersCachesKeys is the seventh part of the one-way step that turns on several Organizations, for the tables
// stage S5 moved with schema 90: the Runners' roster (a runner's ID) and the build caches (an entry's ID, a project's usage
// and policy). Their keys, which were an ID or a project name for the whole installation, begin with base_id instead, and
// base_id loses its default. Like the others it is one way (undone only from a backup), checks the columns before it
// rebuilds, records itself (meta wall_keys_s5_runners, its own advisory lock), raises the lowest schema a build may run
// against and is safe to call again and from several servers at once.
func (e *Env) ContractRunnersCachesKeys(_ context.Context, minSchema int) error {
	return e.contractTables("wall_keys_s5_runners", LockContractRunners, contractRunnersCachesTables, "contractRunnersCachesTables", minSchema)
}

// RunnersCachesKeysAreComposite says whether ContractRunnersCachesKeys has run.
func (e *Env) RunnersCachesKeysAreComposite() (bool, error) {
	var v string
	err := e.DB.QueryRow(`SELECT value FROM meta WHERE key = 'wall_keys_s5_runners'`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return v == "composite", err
}

// contractRunnersCachesTables are the tables ContractRunnersCachesKeys rebuilds.
var contractRunnersCachesTables = []rebuild{
	{name: "runners", key: "id", columns: []string{
		"id        TEXT    NOT NULL", "name      TEXT    NOT NULL", "executor  TEXT    NOT NULL DEFAULT ''", "version   TEXT    NOT NULL DEFAULT ''",
		"last_seen {{BIG}} NOT NULL", "targets   TEXT    NOT NULL DEFAULT ''", "pool      TEXT    NOT NULL DEFAULT ''", "features  TEXT    NOT NULL DEFAULT ''",
		"kind      TEXT    NOT NULL DEFAULT ''", "auth      TEXT    NOT NULL DEFAULT ''", "labels    TEXT    NOT NULL DEFAULT ''", "accept    TEXT    NOT NULL DEFAULT ''",
		"os        TEXT    NOT NULL DEFAULT ''", "arch      TEXT    NOT NULL DEFAULT ''"},
		indexes: []string{`CREATE INDEX runners_base_seen ON runners(base_id, last_seen)`}},
	{name: "caches", key: "id", columns: []string{
		"id              TEXT    NOT NULL", "project         TEXT    NOT NULL", "scope           TEXT    NOT NULL", "name            TEXT    NOT NULL",
		"key             TEXT    NOT NULL", "platform        TEXT    NOT NULL", "blob_key        TEXT    NOT NULL", "store           TEXT    NOT NULL DEFAULT ''",
		"sha256          TEXT    NOT NULL DEFAULT ''", "bytes           {{BIG}} NOT NULL DEFAULT 0", "files           INTEGER NOT NULL DEFAULT 0",
		"created_run     TEXT    NOT NULL DEFAULT ''", "created_step    TEXT    NOT NULL DEFAULT ''", "created_attempt INTEGER NOT NULL DEFAULT 0",
		"created_at      {{BIG}} NOT NULL DEFAULT 0", "last_used_at    {{BIG}} NOT NULL DEFAULT 0", "hits            {{BIG}} NOT NULL DEFAULT 0",
		"status          TEXT    NOT NULL", "ended_at        {{BIG}} NOT NULL DEFAULT 0", "ended_by        TEXT    NOT NULL DEFAULT ''",
		"upload_id       TEXT    NOT NULL DEFAULT ''", "received        {{BIG}} NOT NULL DEFAULT 0", "hash_state      TEXT    NOT NULL DEFAULT ''",
		"parts           TEXT    NOT NULL DEFAULT '[]'", "pipeline        TEXT    NOT NULL DEFAULT ''", "sensitive       INTEGER NOT NULL DEFAULT 0",
		"generation      INTEGER NOT NULL DEFAULT 1", "content         TEXT    NOT NULL DEFAULT ''", "born_at         {{BIG}} NOT NULL DEFAULT 0"},
		indexes: []string{
			`CREATE UNIQUE INDEX caches_base_entry ON caches(base_id, project, scope, pipeline, name, key, platform, generation) WHERE status IN ('uploading', 'kept')`,
			`CREATE INDEX caches_base_project ON caches(base_id, project, status, last_used_at)`,
			`CREATE INDEX caches_base_status ON caches(base_id, status, last_used_at)`,
			`CREATE INDEX caches_base_blob ON caches(base_id, blob_key)`}},
	{name: "cache_usage", key: "project", columns: []string{
		"project TEXT    NOT NULL", "bytes   {{BIG}} NOT NULL DEFAULT 0"}},
	{name: "cache_policy", key: "project", columns: []string{
		"project           TEXT    NOT NULL", "enabled           INTEGER NOT NULL DEFAULT 1", "max_project_bytes {{BIG}} NOT NULL DEFAULT 0",
		"max_entry_bytes   {{BIG}} NOT NULL DEFAULT 0", "idle_days         INTEGER NOT NULL DEFAULT 0", "updated_at        {{BIG}} NOT NULL DEFAULT 0",
		"updated_by        TEXT    NOT NULL DEFAULT ''", "max_age_days      INTEGER NOT NULL DEFAULT 0"}},
}
