package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// ContractGitKeys is the third part of the one-way step that turns on several Organizations (after ContractKeys and
// ContractSettingsKeys): for the tables stage S3 moved (the Git hosting core) and stage S5 moved (the Runners'
// identities), the keys, which were a name, a path, a fingerprint or a hash for the whole installation, begin with
// base_id instead, and base_id loses its default, so that a statement that forgets it fails instead of landing in the
// default Organization. Like the others it is one way (undone only from a backup), records itself (meta wall_keys_s3),
// raises the lowest schema a build may run against and is safe to call again and from several servers at once.
func (e *Env) ContractGitKeys(_ context.Context, minSchema int) error {
	return e.doGlobal(true, func(q Querier) error {
		if e.PG {
			if _, err := q.Exec(`SELECT pg_advisory_xact_lock(7123404)`); err != nil {
				return err
			}
		}
		var v string
		err := q.QueryRow(`SELECT value FROM meta WHERE key = 'wall_keys_s3'`).Scan(&v)
		if err == nil && v == "composite" {
			return nil
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var names []string
		for _, t := range contractGitTables {
			names = append(names, t.name)
		}
		var grants []string
		if e.PG {
			if grants, err = grantsOf(q, names); err != nil {
				return err
			}
		}
		for _, t := range contractGitTables {
			if err := t.checkColumns(q, e.PG); err != nil {
				return err
			}
			for _, stmt := range t.statements() {
				if _, err := q.Exec(Render(e.PG, stmt)); err != nil {
					return fmt.Errorf("making the keys of %s begin with base_id: %w\n%s", t.name, err, stmt)
				}
			}
		}
		if err := regrant(q, grants); err != nil {
			return err
		}
		var cur string
		_ = q.QueryRow(`SELECT value FROM meta WHERE key = 'schema_min'`).Scan(&cur)
		have, _ := strconv.Atoi(cur)
		if _, err := q.Exec(`INSERT INTO meta(key, value) VALUES('schema_min', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
			strconv.Itoa(max(have, minSchema))); err != nil {
			return err
		}
		_, err = q.Exec(`INSERT INTO meta(key, value) VALUES('wall_keys_s3', 'composite') ON CONFLICT(key) DO UPDATE SET value = excluded.value`)
		return err
	})
}

// GitKeysAreComposite says whether ContractGitKeys has run.
func (e *Env) GitKeysAreComposite() (bool, error) {
	var v string
	err := e.DB.QueryRow(`SELECT value FROM meta WHERE key = 'wall_keys_s3'`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return v == "composite", err
}

// rebuild describes a table as it is after the contraction: its columns (without base_id, which comes first), its
// primary key (which begins with base_id) and its other keys and indexes.
type rebuild struct {
	name    string
	columns []string // "name TYPE ..." as in a CREATE TABLE
	key     string   // the primary key's columns, after base_id
	indexes []string // the statements that make the other keys
}

func (t rebuild) columnNames() string {
	var out []string
	for _, c := range t.columns {
		out = append(out, strings.Fields(c)[0])
	}
	return strings.Join(out, ", ")
}

// statements copy the table aside, drop it, make it again with base_id first in its keys and no default, copy the rows
// back and drop the copy.
func (t rebuild) statements() []string {
	out := []string{
		`CREATE TABLE ` + t.name + `_old AS SELECT * FROM ` + t.name,
		`DROP TABLE ` + t.name,
		`CREATE TABLE ` + t.name + " (\n  base_id TEXT NOT NULL,\n  " + strings.Join(t.columns, ",\n  ") + ",\n  PRIMARY KEY (base_id, " + t.key + ")\n)",
		`INSERT INTO ` + t.name + `(base_id, ` + t.columnNames() + `) SELECT base_id, ` + t.columnNames() + ` FROM ` + t.name + `_old`,
		`DROP TABLE ` + t.name + `_old`,
	}
	return append(out, t.indexes...)
}

// contractGitTables are the tables ContractGitKeys rebuilds.
var contractGitTables = []rebuild{
	{name: "forge_connections", key: "id", columns: []string{
		"id         TEXT    NOT NULL", "name       TEXT    NOT NULL", "kind       TEXT    NOT NULL", "base_url   TEXT    NOT NULL DEFAULT ''",
		"cred_env   TEXT    NOT NULL DEFAULT ''", "cred_file  TEXT    NOT NULL DEFAULT ''", "events     TEXT    NOT NULL DEFAULT ''",
		"enabled    INTEGER NOT NULL DEFAULT 1", "created_at {{BIG}} NOT NULL DEFAULT 0", "updated_at {{BIG}} NOT NULL DEFAULT 0",
		"created_by TEXT    NOT NULL DEFAULT ''", "auth_kind  TEXT    NOT NULL DEFAULT 'token'", "app_ref    TEXT    NOT NULL DEFAULT ''",
		"owners     TEXT    NOT NULL DEFAULT ''", "webhook_env  TEXT NOT NULL DEFAULT ''", "webhook_file TEXT NOT NULL DEFAULT ''",
		"upload_url TEXT    NOT NULL DEFAULT ''"},
		indexes: []string{`CREATE UNIQUE INDEX forge_connections_base_name ON forge_connections(base_id, name)`}},
	{name: "forge_repositories", key: "id", columns: []string{
		"id             TEXT    NOT NULL", "connection_id  TEXT    NOT NULL", "home           TEXT    NOT NULL DEFAULT ''", "name           TEXT    NOT NULL",
		"path           TEXT    NOT NULL", "project        TEXT    NOT NULL DEFAULT ''", "default_branch TEXT    NOT NULL DEFAULT ''",
		"visibility     TEXT    NOT NULL DEFAULT 'private'", "archived       INTEGER NOT NULL DEFAULT 0", "mirror         INTEGER NOT NULL DEFAULT 0",
		"clone_https    TEXT    NOT NULL DEFAULT ''", "clone_ssh      TEXT    NOT NULL DEFAULT ''", "created_at     {{BIG}} NOT NULL DEFAULT 0",
		"updated_at     {{BIG}} NOT NULL DEFAULT 0", "parent_id      TEXT    NOT NULL DEFAULT ''", "root_id        TEXT    NOT NULL DEFAULT ''",
		"fork_point     TEXT    NOT NULL DEFAULT ''", "forked_by      TEXT    NOT NULL DEFAULT ''", "forked_at      {{BIG}} NOT NULL DEFAULT 0",
		"allow_forks    INTEGER NOT NULL DEFAULT -1", "is_template    INTEGER NOT NULL DEFAULT 0"},
		indexes: []string{
			`CREATE UNIQUE INDEX forge_repositories_base_path ON forge_repositories(base_id, connection_id, path)`,
			`CREATE INDEX forge_repositories_base_project ON forge_repositories(base_id, project)`,
			`CREATE INDEX forge_repositories_base_parent ON forge_repositories(base_id, parent_id)`}},
	{name: "forge_events", key: "seq", columns: []string{
		"seq           {{BIG}} NOT NULL", "connection_id TEXT    NOT NULL", "repository_id TEXT    NOT NULL DEFAULT ''", "kind          TEXT    NOT NULL",
		"ref           TEXT    NOT NULL DEFAULT ''", "old_sha       TEXT    NOT NULL DEFAULT ''", "new_sha       TEXT    NOT NULL DEFAULT ''",
		"outcome       TEXT    NOT NULL DEFAULT ''", "detail        TEXT    NOT NULL DEFAULT ''", "at            {{BIG}} NOT NULL"},
		indexes: []string{`CREATE INDEX forge_events_base_connection ON forge_events(base_id, connection_id, seq)`}},
	{name: "forge_deliveries", key: "connection_id, delivery_id", columns: []string{
		"connection_id TEXT    NOT NULL", "delivery_id   TEXT    NOT NULL", "at            {{BIG}} NOT NULL"}},
	{name: "outside_hooks", key: "id", columns: []string{
		"id            TEXT    NOT NULL", "connection_id TEXT    NOT NULL", "repo_path     TEXT    NOT NULL", "state         TEXT    NOT NULL",
		"reason        TEXT    NOT NULL DEFAULT ''", "host_hook_id  TEXT    NOT NULL DEFAULT ''", "host_extra    TEXT    NOT NULL DEFAULT ''",
		"secret_sealed TEXT    NOT NULL DEFAULT ''", "events        TEXT    NOT NULL DEFAULT ''", "fails         INTEGER NOT NULL DEFAULT 0",
		"created_at    {{BIG}} NOT NULL DEFAULT 0", "verified_at   {{BIG}} NOT NULL DEFAULT 0", "rekeyed_at    {{BIG}} NOT NULL DEFAULT 0",
		"checked_at    {{BIG}} NOT NULL DEFAULT 0"},
		indexes: []string{`CREATE UNIQUE INDEX outside_hooks_base_repo ON outside_hooks(base_id, connection_id, repo_path)`}},
	{name: "repo_aliases", key: "path", columns: []string{
		"path       TEXT    NOT NULL", "repo_id    TEXT    NOT NULL", "created_at {{BIG}} NOT NULL DEFAULT 0", "created_by TEXT    NOT NULL DEFAULT ''"},
		indexes: []string{`CREATE INDEX repo_aliases_base_repo ON repo_aliases(base_id, repo_id)`}},
	{name: "repo_trash", key: "repo_id", columns: []string{
		"repo_id          TEXT    NOT NULL", "deleted_at       {{BIG}} NOT NULL DEFAULT 0", "deleted_by       TEXT    NOT NULL DEFAULT ''",
		"purge_started_at {{BIG}} NOT NULL DEFAULT 0"}},
	{name: "ssh_keys", key: "id", columns: []string{
		"id             TEXT    NOT NULL", "kind           TEXT    NOT NULL", "owner          TEXT    NOT NULL DEFAULT ''", "repo_id        TEXT    NOT NULL DEFAULT ''",
		"name           TEXT    NOT NULL", "key_type       TEXT    NOT NULL", "public         TEXT    NOT NULL", "fingerprint    TEXT    NOT NULL",
		"can_write      INTEGER NOT NULL DEFAULT 0", "groups         TEXT    NOT NULL DEFAULT '[]'", "created_at     {{BIG}} NOT NULL DEFAULT 0",
		"created_by     TEXT    NOT NULL DEFAULT ''", "expires_at     {{BIG}} NOT NULL DEFAULT 0", "last_used_at   {{BIG}} NOT NULL DEFAULT 0",
		"last_used_from TEXT    NOT NULL DEFAULT ''"},
		indexes: []string{
			`CREATE UNIQUE INDEX ssh_keys_base_fingerprint ON ssh_keys(base_id, fingerprint)`,
			`CREATE INDEX ssh_keys_base_owner ON ssh_keys(base_id, kind, owner)`,
			`CREATE INDEX ssh_keys_base_repo ON ssh_keys(base_id, repo_id)`}},
	{name: "runner_join_tokens", key: "id", columns: []string{
		"id           TEXT    NOT NULL", "hash         TEXT    NOT NULL", "pool         TEXT    NOT NULL", "labels       TEXT    NOT NULL DEFAULT ''",
		"description  TEXT    NOT NULL DEFAULT ''", "max_uses     INTEGER NOT NULL DEFAULT 1", "uses         INTEGER NOT NULL DEFAULT 0",
		"ephemeral    INTEGER NOT NULL DEFAULT 0", "created_by   TEXT    NOT NULL", "created_at   {{BIG}} NOT NULL", "expires_at   {{BIG}} NOT NULL",
		"last_used_at {{BIG}} NOT NULL DEFAULT 0", "revoked_by   TEXT    NOT NULL DEFAULT ''", "revoked_at   {{BIG}} NOT NULL DEFAULT 0"},
		indexes: []string{`CREATE UNIQUE INDEX runner_join_tokens_base_hash ON runner_join_tokens(base_id, hash)`}},
	{name: "runner_identities", key: "id", columns: []string{
		"id             TEXT    NOT NULL", "name           TEXT    NOT NULL", "pool           TEXT    NOT NULL", "public_key     TEXT    NOT NULL",
		"key_created_at {{BIG}} NOT NULL", "join_token     TEXT    NOT NULL DEFAULT ''", "enrolled_by    TEXT    NOT NULL DEFAULT ''",
		"enrolled_at    {{BIG}} NOT NULL", "labels         TEXT    NOT NULL DEFAULT ''", "hostname       TEXT    NOT NULL DEFAULT ''",
		"os             TEXT    NOT NULL DEFAULT ''", "arch           TEXT    NOT NULL DEFAULT ''", "version        TEXT    NOT NULL DEFAULT ''",
		"executor       TEXT    NOT NULL DEFAULT ''", "ephemeral      INTEGER NOT NULL DEFAULT 0", "last_seen      {{BIG}} NOT NULL DEFAULT 0",
		"revoked_at     {{BIG}} NOT NULL DEFAULT 0", "revoked_by     TEXT    NOT NULL DEFAULT ''", "revoke_reason  TEXT    NOT NULL DEFAULT ''",
		"rotate_asked   {{BIG}} NOT NULL DEFAULT 0"},
		indexes: []string{`CREATE INDEX runner_identities_base_pool ON runner_identities(base_id, pool)`}},
	{name: "runner_access_tokens", key: "hash", columns: []string{
		"hash       TEXT    NOT NULL", "runner     TEXT    NOT NULL", "expires_at {{BIG}} NOT NULL"},
		indexes: []string{`CREATE INDEX runner_access_tokens_base_runner ON runner_access_tokens(base_id, runner)`,
			`CREATE INDEX runner_access_tokens_base_expires ON runner_access_tokens(base_id, expires_at)`}},
	{name: "runner_assertions", key: "id", columns: []string{
		"id         TEXT    NOT NULL", "expires_at {{BIG}} NOT NULL"},
		indexes: []string{`CREATE INDEX runner_assertions_base_expires ON runner_assertions(base_id, expires_at)`}},
}

// checkColumns refuses to rebuild a table whose columns are not the ones this build knows: a column it would drop on the
// copy back is data lost, and a migration that added one must add it to the list here in the same change.
func (t rebuild) checkColumns(q Querier, pg bool) error {
	stmt := `SELECT name FROM pragma_table_info('` + t.name + `')`
	if pg {
		stmt = `SELECT column_name FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = '` + t.name + `'`
	}
	rows, err := q.Query(stmt)
	if err != nil {
		return err
	}
	defer rows.Close()
	have := map[string]bool{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return err
		}
		if n != "base_id" {
			have[n] = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	want := map[string]bool{}
	for _, c := range strings.Split(t.columnNames(), ", ") {
		want[c] = true
	}
	var diff []string
	for c := range have {
		if !want[c] {
			diff = append(diff, "the table has "+c)
		}
	}
	for c := range want {
		if !have[c] {
			diff = append(diff, "the list has "+c)
		}
	}
	if len(diff) > 0 {
		sort.Strings(diff)
		return fmt.Errorf("the columns of %s are not the ones the contraction knows (%s): add them to contractGitTables before turning several Organizations on", t.name, strings.Join(diff, "; "))
	}
	return nil
}
