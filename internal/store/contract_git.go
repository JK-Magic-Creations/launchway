package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ContractGitKeys is the third part of the one-way step that turns on several Organizations (after ContractKeys and
// ContractSettingsKeys): for the tables stage S3 moved (the Git hosting core) and stage S5 moved (the Runners'
// identities), the keys, which were a name, a path, a fingerprint or a hash for the whole installation, begin with
// base_id instead, and base_id loses its default, so that a statement that forgets it fails instead of landing in the
// default Organization. Like the others it is one way (undone only from a backup), records itself (meta wall_keys_s3),
// raises the lowest schema a build may run against and is safe to call again and from several servers at once.
func (e *Env) ContractGitKeys(_ context.Context, minSchema int) error {
	return e.contractTables("wall_keys_s3", LockContractGit, contractGitTables, "contractGitTables", minSchema)
}

// contractTables rebuilds the tables so that their keys begin with base_id, once (recorded under the meta key), in one
// transaction, raising the lowest schema a build may run against to minSchema. list names the group's own table list, for the
// error that says a table has a column the list does not know.
//
// On PostgreSQL the group's tables are locked against writers (EXCLUSIVE MODE) for the whole transaction, and each table
// against readers too from its turn (the rebuild drops it) until the commit; a table is rebuilt by copying it aside and back,
// so the time is that of two copies of the group's data. The locks are waited for at most lockTimeout, and the whole
// transaction is tried again a few times, so that a long-running transaction cannot hold the contraction (and with it the
// writers it has already blocked) for good; when it gives up, the error says so and the server does not start.
//
// Row-level security that was on for a table (enabled and forced) is put back before the transaction ends. A table that has it
// enabled but not forced ends up with it off after the rebuild, until EnsureRLS runs, which is what every start does next.
func (e *Env) contractTables(metaKey string, lock int, tables []rebuild, list string, minSchema int) error {
	var err error
	for attempt := 1; attempt <= contractAttempts; attempt++ {
		if contractAttemptHook != nil {
			contractAttemptHook(attempt)
		}
		if err = e.contractOnce(metaKey, lock, tables, list, minSchema); err == nil || !e.PG || !isLockTimeout(err) {
			return err
		}
		if attempt < contractAttempts {
			time.Sleep(contractPause)
		}
	}
	return fmt.Errorf("the keys of %s could not be made to begin with base_id: a transaction that has been running a long time holds a lock on one of its tables, and %d tries of %s each did not get them; end that transaction (see pg_stat_activity) and start the server again; nothing was changed: %w",
		list, contractAttempts, contractLockTimeout, err)
}

// How long one try waits for the group's locks, how many tries, and the pause between them (a test lowers them).
var (
	contractLockTimeout = 15 * time.Second
	contractAttempts    = 5
	contractPause       = 5 * time.Second
	// contractAttemptHook is called before each try (a test uses it).
	contractAttemptHook func(attempt int)
)

func isLockTimeout(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "lock timeout") || strings.Contains(err.Error(), "55P03"))
}

func (e *Env) contractOnce(metaKey string, lock int, tables []rebuild, list string, minSchema int) error {
	return e.doGlobal(true, func(q Querier) error {
		if e.PG {
			if _, err := q.Exec(`SELECT pg_advisory_xact_lock(` + strconv.Itoa(lock) + `)`); err != nil {
				return err
			}
			// After the advisory lock: waiting for another server that is contracting the same group is not a stall.
			if _, err := q.Exec(`SET LOCAL lock_timeout = ` + strconv.FormatInt(contractLockTimeout.Milliseconds(), 10)); err != nil {
				return err
			}
		}
		var v string
		err := q.QueryRow(`SELECT value FROM meta WHERE key = ?`, metaKey).Scan(&v)
		if err == nil && v == "composite" {
			return nil
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var names []string
		for _, t := range tables {
			names = append(names, t.name)
		}
		if e.PG {
			// Nobody writes to any table of the group from here to the commit: a row another server commits between the copy and
			// the drop would be lost with every count agreeing. Readers go on. The tables are locked in one fixed order; the
			// advisory lock above already serialises two servers contracting the same group, so they cannot wait on each other.
			locked := append([]string(nil), names...)
			sort.Strings(locked)
			if _, err := q.Exec(`LOCK TABLE ` + strings.Join(locked, ", ") + ` IN EXCLUSIVE MODE`); err != nil {
				return err
			}
		}
		var grants []string
		if e.PG {
			if grants, err = grantsOf(q, names); err != nil {
				return err
			}
		}
		for _, t := range tables {
			if err := t.checkColumns(q, e.PG, list); err != nil {
				return err
			}
			if err := t.rebuild(q, e.PG); err != nil {
				return err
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
		if err := e.mirrorSchemaMin(q, max(have, minSchema)); err != nil {
			return err
		}
		_, err = q.Exec(`INSERT INTO meta(key, value) VALUES(?, 'composite') ON CONFLICT(key) DO UPDATE SET value = excluded.value`, metaKey)
		return err
	})
}

// ContractGitRulesKeys is the fourth part of that step, for the tables schema 87 brought into stage S3 (the rules of a
// repository's branches and tags, its webhooks and their deliveries). It is separate from ContractGitKeys so that a
// database that was contracted by an earlier build gets these too. One way, recorded as meta wall_keys_s3_rules.
func (e *Env) ContractGitRulesKeys(_ context.Context, minSchema int) error {
	return e.contractTables("wall_keys_s3_rules", LockContractGitRules, contractGitRulesTables, "contractGitRulesTables", minSchema)
}

// GitRulesKeysAreComposite says whether ContractGitRulesKeys has run.
func (e *Env) GitRulesKeysAreComposite() (bool, error) {
	var v string
	err := e.DB.QueryRow(`SELECT value FROM meta WHERE key = 'wall_keys_s3_rules'`).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return v == "composite", err
}

// contractGitRulesTables are the tables ContractGitRulesKeys rebuilds.
var contractGitRulesTables = []rebuild{
	{name: "branch_rules", key: "id", columns: []string{
		"id         TEXT    NOT NULL", "repo_id    TEXT    NOT NULL", "pattern    TEXT    NOT NULL", "push_role  TEXT    NOT NULL DEFAULT 'admin'",
		"created_at {{BIG}} NOT NULL DEFAULT 0", "created_by TEXT    NOT NULL DEFAULT ''", "extra      TEXT    NOT NULL DEFAULT '{}'",
		"required_approvals {{BIG}} NOT NULL DEFAULT 0", "approval_role TEXT NOT NULL DEFAULT 'operator'", "required_checks TEXT NOT NULL DEFAULT '[]'",
		"require_up_to_date INTEGER NOT NULL DEFAULT 0", "require_resolved INTEGER NOT NULL DEFAULT 0", "no_self_approval INTEGER NOT NULL DEFAULT 1",
		"require_signed INTEGER NOT NULL DEFAULT 0", "bypass_admins INTEGER NOT NULL DEFAULT 0"},
		indexes: []string{`CREATE INDEX branch_rules_base_repo ON branch_rules(base_id, repo_id)`}},
	{name: "branch_writers", key: "id", columns: []string{
		"id         TEXT    NOT NULL", "repo_id    TEXT    NOT NULL", "branch     TEXT    NOT NULL", "projects   TEXT    NOT NULL", "files      TEXT    NOT NULL",
		"created_at {{BIG}} NOT NULL", "created_by TEXT    NOT NULL DEFAULT ''"},
		indexes: []string{`CREATE INDEX branch_writers_base_repo ON branch_writers(base_id, repo_id)`}},
	{name: "tag_rules", key: "id", columns: []string{
		"id          TEXT    NOT NULL", "repo_id     TEXT    NOT NULL", "pattern     TEXT    NOT NULL", "create_role TEXT    NOT NULL DEFAULT 'admin'",
		"change_role TEXT    NOT NULL DEFAULT ''", "pipelines   TEXT    NOT NULL DEFAULT '[]'", "created_at  {{BIG}} NOT NULL DEFAULT 0", "created_by  TEXT    NOT NULL DEFAULT ''"},
		indexes: []string{`CREATE UNIQUE INDEX tag_rules_base_repo_pattern ON tag_rules(base_id, repo_id, pattern)`}},
	{name: "repo_webhooks", key: "id", columns: []string{
		"id              TEXT    NOT NULL", "repo_id         TEXT    NOT NULL DEFAULT ''", "owner           TEXT    NOT NULL DEFAULT ''", "name            TEXT    NOT NULL",
		"url             TEXT    NOT NULL", "events          TEXT    NOT NULL DEFAULT '[]'", "secret_sealed   TEXT    NOT NULL DEFAULT ''", "active          INTEGER NOT NULL DEFAULT 1",
		"failures        INTEGER NOT NULL DEFAULT 0", "disabled_reason TEXT    NOT NULL DEFAULT ''", "disabled_at     {{BIG}} NOT NULL DEFAULT 0",
		"created_at      {{BIG}} NOT NULL DEFAULT 0", "created_by      TEXT    NOT NULL DEFAULT ''"},
		indexes: []string{`CREATE INDEX repo_webhooks_base_repo ON repo_webhooks(base_id, repo_id)`, `CREATE INDEX repo_webhooks_base_owner ON repo_webhooks(base_id, owner)`}},
	{name: "repo_hook_deliveries", key: "id", columns: []string{
		"id              TEXT    NOT NULL", "hook_id         TEXT    NOT NULL", "event           TEXT    NOT NULL", "payload         TEXT    NOT NULL",
		"created_at      {{BIG}} NOT NULL", "test            INTEGER NOT NULL DEFAULT 0", "state           TEXT    NOT NULL DEFAULT 'pending'",
		"attempts        INTEGER NOT NULL DEFAULT 0", "next_attempt_at {{BIG}} NOT NULL DEFAULT 0", "claimed_until   {{BIG}} NOT NULL DEFAULT 0",
		"status          INTEGER NOT NULL DEFAULT 0", "duration_ms     {{BIG}} NOT NULL DEFAULT 0", "error           TEXT    NOT NULL DEFAULT ''",
		"response        TEXT    NOT NULL DEFAULT ''", "redelivery_of   TEXT    NOT NULL DEFAULT ''"},
		indexes: []string{`CREATE INDEX repo_hook_deliveries_base_hook ON repo_hook_deliveries(base_id, hook_id, created_at)`,
			`CREATE INDEX repo_hook_deliveries_base_due ON repo_hook_deliveries(base_id, state, next_attempt_at)`}},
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
	// constraints are the table's other keys written inside CREATE TABLE (UNIQUE (base_id, …)).
	constraints []string
}

func (t rebuild) constraintSQL() string {
	if len(t.constraints) == 0 {
		return ""
	}
	return ",\n  " + strings.Join(t.constraints, ",\n  ")
}

func (t rebuild) columnNames() string {
	var out []string
	for _, c := range t.columns {
		out = append(out, strings.Fields(c)[0])
	}
	return strings.Join(out, ", ")
}

// rebuildHook, when set by a test, is called after the copy has been checked and before the table is dropped.
var rebuildHook func(table string)

// rebuild copies the table aside, drops it, makes it again with base_id first in its keys and no default, copies the rows
// back and drops the copy. Nothing is dropped unless the copy holds as many rows as the table. On PostgreSQL forced
// row-level security is lifted from the table first: with it on and no Organization named, the owner would see no rows,
// copy none and then drop them all. (They come back before the transaction ends, for a table that had them.)
// Everything runs in the caller's transaction, so a failure leaves every table as it was.
func (t rebuild) rebuild(q Querier, pg bool) error {
	run := func(stmt string) error {
		if _, err := q.Exec(Render(pg, stmt)); err != nil {
			return fmt.Errorf("making the keys of %s begin with base_id: %w\n%s", t.name, err, stmt)
		}
		return nil
	}
	count := func(table string) (n int64, err error) {
		err = q.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n)
		return n, err
	}
	// Row-level security that was on for the table (policy, enabled and forced) goes back inside this transaction, so that no
	// other server serves the rebuilt table without the second lock; it is not switched on where it was off.
	wasOn := false
	if pg {
		if err := q.QueryRow(`SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid = '` + t.name + `'::regclass`).Scan(&wasOn); err != nil {
			return err
		}
		if err := run(`ALTER TABLE ` + t.name + ` NO FORCE ROW LEVEL SECURITY`); err != nil {
			return err
		}
		var forced bool
		if err := q.QueryRow(`SELECT relforcerowsecurity FROM pg_class WHERE oid = '` + t.name + `'::regclass`).Scan(&forced); err != nil {
			return err
		}
		if forced {
			return fmt.Errorf("making the keys of %s begin with base_id: forced row-level security could not be lifted; nothing was changed", t.name)
		}
	}
	if err := run(`CREATE TABLE ` + t.name + `_old AS SELECT * FROM ` + t.name); err != nil {
		return err
	}
	src, err := count(t.name)
	if err != nil {
		return err
	}
	if cp, err := count(t.name + "_old"); err != nil {
		return err
	} else if cp != src {
		return fmt.Errorf("making the keys of %s begin with base_id: the copy holds %d rows and the table %d; nothing was changed", t.name, cp, src)
	}
	if rebuildHook != nil {
		rebuildHook(t.name)
	}
	for _, stmt := range []string{
		`DROP TABLE ` + t.name,
		`CREATE TABLE ` + t.name + " (\n  base_id TEXT NOT NULL,\n  " + strings.Join(t.columns, ",\n  ") + ",\n  PRIMARY KEY (base_id, " + t.key + ")" + t.constraintSQL() + "\n)",
		`INSERT INTO ` + t.name + `(base_id, ` + t.columnNames() + `) SELECT base_id, ` + t.columnNames() + ` FROM ` + t.name + `_old`,
	} {
		if err := run(stmt); err != nil {
			return err
		}
	}
	if n, err := count(t.name); err != nil {
		return err
	} else if n != src {
		return fmt.Errorf("making the keys of %s begin with base_id: %d rows were kept of %d; nothing was changed", t.name, n, src)
	}
	if err := run(`DROP TABLE ` + t.name + `_old`); err != nil {
		return err
	}
	for _, stmt := range t.indexes {
		if err := run(stmt); err != nil {
			return err
		}
	}
	if pg {
		if wasOn && slices.Contains(Names(Scoped), t.name) {
			for _, stmt := range RLSStatements(t.name) {
				if err := run(stmt); err != nil {
					return err
				}
			}
		}
		return run(`ANALYZE ` + t.name)
	}
	return nil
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
		"last_used_from TEXT    NOT NULL DEFAULT ''", "source         TEXT    NOT NULL DEFAULT ''"},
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
func (t rebuild) checkColumns(q Querier, pg bool, list string) error {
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
		return fmt.Errorf("the columns of %s are not the ones the contraction knows (%s): add them to %s before turning several Organizations on", t.name, strings.Join(diff, "; "), list)
	}
	return nil
}

// mirrorSchemaMin writes the minimum code schema, which meta holds, into schema_state too, when the database has it (from
// schema 94): the two are written together until the readers of meta have moved.
func (e *Env) mirrorSchemaMin(q Querier, minimum int) error {
	check := `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'schema_state'`
	if e.PG {
		check = `SELECT count(*) FROM pg_class WHERE relname = 'schema_state' AND relkind = 'r' AND
			relnamespace = (SELECT oid FROM pg_namespace WHERE nspname = current_schema())`
	}
	var n int
	if err := q.QueryRow(check).Scan(&n); err != nil || n == 0 {
		return err
	}
	_, err := q.Exec(`UPDATE schema_state SET schema_min = ? WHERE id = 1`, minimum)
	return err
}
