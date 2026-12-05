package store

// The SQL of the migration ledger (schema_migrations), the schema state (schema_state) and the catalog listing. What a migration's
// checksum is, and what the listing is compared with, is the engine's (internal/engine/ledger.go, catalog.go); this file
// only reads and writes. Both tables describe the installation, not an Organization, and are Global in the registry.

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// LedgerRow is one applied migration.
type LedgerRow struct {
	Number     int    `json:"number"`
	Kind       string `json:"kind"`
	Compat     string `json:"compat"`
	SHA256     string `json:"sql_sha256"`
	Origin     string `json:"origin"`
	Build      string `json:"build"`
	AppliedAt  int64  `json:"applied_at_ms"`
	DurationMs int64  `json:"duration_ms"`
	RepairedAt int64  `json:"repaired_at_ms,omitempty"`
	// An operator accepted this migration's checksum (launchway doctor migrations --accept): who, when, the checksum it had, why.
	AcceptedAt     int64  `json:"accepted_at_ms,omitempty"`
	AcceptedBy     string `json:"accepted_by,omitempty"`
	AcceptedFrom   string `json:"accepted_from_sha256,omitempty"`
	AcceptedReason string `json:"accepted_reason,omitempty"`
	// AuditedAt is when a server wrote the acceptance to the audit log (it was made offline); 0 until then.
	AuditedAt int64 `json:"audited_at_ms,omitempty"`
}

// TableExists reports whether the table is in the schema the connection uses.
func TableExists(q Querier, pg bool, table string) (bool, error) {
	query := `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`
	if pg {
		query = `SELECT count(*) FROM pg_class c WHERE c.relname = ? AND c.relkind IN ('r', 'p') AND
			c.relnamespace = (SELECT oid FROM pg_namespace WHERE nspname = current_schema())`
	}
	var n int
	if err := q.QueryRow(query, table).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// CreateMeta makes the meta table of a new database. It is the only table a server creates outside a migration, and only in
// the transaction of the first one.
func CreateMeta(q Querier) error {
	_, err := q.Exec(`CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
	return err
}

// SetSchemaMeta records the schema version and the minimum code schema in meta, where older builds read them.
func SetSchemaMeta(q Querier, version, minimum int) error {
	for key, v := range map[string]int{"schema_version": version, "schema_min": minimum} {
		if _, err := q.Exec(`INSERT INTO meta(key, value) VALUES(?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, fmt.Sprint(v)); err != nil {
			return err
		}
	}
	return nil
}

// MetaValue reads one meta key ("" when it is not there).
func MetaValue(q Querier, key string) (string, error) {
	var v string
	if err := q.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&v); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	return v, nil
}

// InsertLedgerRow writes a row. With keep, a row that is there already is left as it is; without, a row that is there is an error.
func InsertLedgerRow(q Querier, r LedgerRow, keep bool) error {
	stmt := `INSERT INTO schema_migrations(number, kind, compat, sql_sha256, origin, build, applied_at, duration_ms, repaired_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`
	if keep {
		stmt += ` ON CONFLICT(number) DO NOTHING`
	}
	_, err := q.Exec(stmt, r.Number, r.Kind, r.Compat, r.SHA256, r.Origin, r.Build, r.AppliedAt, r.DurationMs, r.RepairedAt)
	return err
}

// MirrorSchemaState writes the version and the minimum into schema_state.
func MirrorSchemaState(q Querier, version, minimum int, now int64) error {
	_, err := q.Exec(`INSERT INTO schema_state(id, schema_version, schema_min, updated_at) VALUES(1, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET schema_version = excluded.schema_version, schema_min = excluded.schema_min,
		updated_at = excluded.updated_at`, version, minimum, now)
	return err
}

// ReadLedger reads every row of the ledger in order of number.
func ReadLedger(q Querier) ([]LedgerRow, error) {
	rows, err := q.Query(`SELECT number, kind, compat, sql_sha256, origin, build, applied_at, duration_ms, repaired_at,
		accepted_at, accepted_by, accepted_from, accepted_reason, audited_at FROM schema_migrations ORDER BY number`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LedgerRow
	for rows.Next() {
		var r LedgerRow
		if err := rows.Scan(&r.Number, &r.Kind, &r.Compat, &r.SHA256, &r.Origin, &r.Build, &r.AppliedAt, &r.DurationMs, &r.RepairedAt,
			&r.AcceptedAt, &r.AcceptedBy, &r.AcceptedFrom, &r.AcceptedReason, &r.AuditedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// AdoptLedgerRow replaces the checksum of a row that holds one of the given checksums, and records the repair time: the row a
// stand-in left behind now describes the migration that was rebuilt.
func AdoptLedgerRow(q Querier, number int, sha string, was []string, now int64) error {
	marks := strings.TrimSuffix(strings.Repeat("?, ", len(was)), ", ")
	args := []any{sha, now, number}
	for _, w := range was {
		args = append(args, w)
	}
	_, err := q.Exec(`UPDATE schema_migrations SET sql_sha256 = ?, repaired_at = ? WHERE number = ? AND sql_sha256 IN (`+marks+`)`, args...)
	return err
}

// AcceptLedgerRow re-records a migration's checksum by an operator's decision. It returns the row as it was; it changes nothing
// and returns false when the stored checksum already is sha.
func AcceptLedgerRow(q Querier, number int, sha, by, reason string, now int64) (was LedgerRow, changed bool, err error) {
	rows, err := ReadLedger(q)
	if err != nil {
		return was, false, err
	}
	found := false
	for _, r := range rows {
		if r.Number == number {
			was, found = r, true
		}
	}
	if !found {
		return was, false, fmt.Errorf("the ledger has no row for migration %d", number)
	}
	if was.SHA256 == sha {
		return was, false, nil
	}
	_, err = q.Exec(`UPDATE schema_migrations SET sql_sha256 = ?, origin = 'accepted', accepted_at = ?, accepted_by = ?, accepted_from = ?,
		accepted_reason = ? WHERE number = ?`, sha, now, by, was.SHA256, reason, number)
	return was, err == nil, err
}

// ClaimAcceptedAudit marks an accepted row as written to the audit log, and reports whether this caller made the mark: of servers
// starting together, one claims it and writes the entry. ReleaseAcceptedAudit undoes the mark when the entry could not be written.
func ClaimAcceptedAudit(q Querier, number int, now int64) (bool, error) {
	res, err := q.Exec(`UPDATE schema_migrations SET audited_at = ? WHERE number = ? AND origin = 'accepted' AND audited_at = 0`, now, number)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// ReleaseAcceptedAudit clears the mark ClaimAcceptedAudit made.
func ReleaseAcceptedAudit(q Querier, number int) error {
	_, err := q.Exec(`UPDATE schema_migrations SET audited_at = 0 WHERE number = ?`, number)
	return err
}

// CatalogFingerprint reads the fingerprint a server stored, when, and on which kind of server it was listed.
func CatalogFingerprint(q Querier) (sha string, at int64, server string, err error) {
	err = q.QueryRow(`SELECT catalog_sha256, catalog_checked_at, catalog_server FROM schema_state WHERE id = 1`).Scan(&sha, &at, &server)
	return sha, at, server, err
}

// SetCatalogFingerprint stores the fingerprint of the live catalog and the kind of server it was listed on.
func SetCatalogFingerprint(q Querier, sha string, at int64, server string) error {
	_, err := q.Exec(`UPDATE schema_state SET catalog_sha256 = ?, catalog_checked_at = ?, catalog_server = ? WHERE id = 1`, sha, at, server)
	return err
}

// ServerKind names the kind of database server, with the major version on PostgreSQL ("postgresql 17", "sqlite"): the catalog
// listing of one major version is not claimed to equal another's.
func ServerKind(q Querier, pg bool) (string, error) {
	if !pg {
		return "sqlite", nil
	}
	var n int
	if err := q.QueryRow(`SELECT current_setting('server_version_num')::int / 10000`).Scan(&n); err != nil {
		return "", err
	}
	return fmt.Sprintf("postgresql %d", n), nil
}

// MirrorSchemaMin writes the minimum code schema into schema_state, when the database has it (from schema 94). The contractions
// raise the minimum in meta; both are written until the readers of meta have moved.
func MirrorSchemaMin(q Querier, pg bool, minimum int) error {
	ok, err := TableExists(q, pg, "schema_state")
	if err != nil || !ok {
		return err
	}
	_, err = q.Exec(`UPDATE schema_state SET schema_min = ? WHERE id = 1`, minimum)
	return err
}

// KeysContracted counts the wall contractions that have been run: they rebuild keys and add base_id, one way.
func KeysContracted(q Querier) (int, error) {
	var n int
	err := q.QueryRow(`SELECT count(*) FROM meta WHERE key LIKE 'wall\_keys%' ESCAPE '\' AND value = 'composite'`).Scan(&n)
	return n, err
}

// catalogQueryPostgres lists the catalog of the current schema. Not-null constraints (PostgreSQL 18 lists them as constraints)
// are left out: nullability is on the column line, so the listing does not depend on the server's version.
const catalogQueryPostgres = `
WITH s AS (SELECT oid FROM pg_namespace WHERE nspname = current_schema()),
t AS (SELECT c.oid, c.relname FROM pg_class c, s WHERE c.relnamespace = s.oid AND c.relkind IN ('r', 'p'))
SELECT 'T ' || t.relname FROM t
UNION ALL
SELECT 'C ' || t.relname || '.' || a.attname || ' ' || format_type(a.atttypid, a.atttypmod)
  || CASE WHEN a.attnotnull THEN ' NOT NULL' ELSE '' END
  || COALESCE(' DEFAULT ' || pg_get_expr(d.adbin, d.adrelid), '')
  || CASE a.attidentity WHEN 'a' THEN ' IDENTITY ALWAYS' WHEN 'd' THEN ' IDENTITY DEFAULT' ELSE '' END
FROM t JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum > 0 AND NOT a.attisdropped
LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
UNION ALL
SELECT 'K ' || t.relname || '.' || k.conname || ' ' || pg_get_constraintdef(k.oid)
FROM t JOIN pg_constraint k ON k.conrelid = t.oid AND k.contype IN ('p', 'u', 'f', 'c', 'x')
UNION ALL
SELECT 'I ' || t.relname || '.' || i.relname || ' ' || replace(pg_get_indexdef(x.indexrelid), current_schema() || '.', '')
FROM t JOIN pg_index x ON x.indrelid = t.oid JOIN pg_class i ON i.oid = x.indexrelid`

// catalogQuerySQLite lists the same for SQLite: a table's columns from its pragma, its keys and unique indexes (also the ones
// SQLite makes for a primary key), foreign keys, and the indexes made by name.
const catalogQuerySQLite = `
SELECT 'T ' || name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite\_%' ESCAPE '\'
UNION ALL
SELECT 'C ' || m.name || '.' || p.name || ' ' || p.type || CASE WHEN p."notnull" = 1 THEN ' NOT NULL' ELSE '' END
  || COALESCE(' DEFAULT ' || p.dflt_value, '') || CASE WHEN p.pk > 0 THEN ' PK' || p.pk ELSE '' END
FROM sqlite_master m, pragma_table_info(m.name) p WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite\_%' ESCAPE '\'
UNION ALL
SELECT 'K ' || m.name || ' ' || CASE l.origin WHEN 'pk' THEN 'PRIMARY KEY' ELSE 'UNIQUE' END || ' ('
  || (SELECT group_concat(i.name, ', ') FROM (SELECT name FROM pragma_index_info(l.name) ORDER BY seqno) i) || ')'
FROM sqlite_master m, pragma_index_list(m.name) l WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite\_%' ESCAPE '\' AND l."unique" = 1 AND l.origin IN ('pk', 'u')
UNION ALL
SELECT 'F ' || m.name || '.' || f."from" || ' -> ' || f."table" || '.' || COALESCE(f."to", '') || ' ON DELETE ' || f.on_delete || ' ON UPDATE ' || f.on_update
FROM sqlite_master m, pragma_foreign_key_list(m.name) f WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite\_%' ESCAPE '\'
UNION ALL
SELECT 'I ' || tbl_name || '.' || name || ' ' || sql FROM sqlite_master WHERE type = 'index' AND sql IS NOT NULL`

// CatalogListing is the live catalog of the connection's schema in canonical order: one line per object (tables, columns with
// their type, nullability and default, constraints, indexes), spaces collapsed, sorted bytewise. Each database lists itself in
// its own form; the two are not comparable with each other.
func CatalogListing(q Querier, pg bool) ([]string, error) {
	query := catalogQuerySQLite
	if pg {
		query = catalogQueryPostgres
	}
	rows, err := q.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return nil, err
		}
		out = append(out, strings.Join(strings.Fields(line), " "))
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Strings(out)
	return out, nil
}

// RaiseMinimum raises the oldest code schema that may run against the database to at least minimum, in meta (where older builds
// read it) and in schema_state. It never lowers it, and running it again changes nothing: a contract migration calls it when its
// last step is done.
func RaiseMinimum(q Querier, minimum int, now int64) error {
	if _, err := q.Exec(`UPDATE meta SET value = ? WHERE key = 'schema_min' AND CAST(value AS INTEGER) < ?`, fmt.Sprint(minimum), minimum); err != nil {
		return err
	}
	_, err := q.Exec(`UPDATE schema_state SET schema_min = ?, updated_at = ? WHERE id = 1 AND schema_min < ?`, minimum, now, minimum)
	return err
}
