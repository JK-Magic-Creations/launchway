package engine

// The catalog fingerprint: what the database holds, listed in a canonical order, so that what the migrations say and what
// the database has can be compared, and a difference (an index dropped by hand, a column added outside a migration) seen.
//
// The listing has one line per object, in the schema the connection uses and no other: tables, columns (type, nullability,
// default), constraints and indexes. Each database lists itself in its own form (PostgreSQL from its catalog, SQLite from
// sqlite_master and its pragmas); the two listings are not meant to be compared with each other. The expected listing for
// this build's newest schema is checked in (catalog_expected_postgres.txt, catalog_expected_sqlite.txt) and written by
// TestCatalogExpectedIsCurrent with -update; a hash alone could not say whether an object is missing or extra.
//
// Row-level security policies, grants and functions are not listed: they are put on by the wall and the role setup, which an
// installation may run or not, and are checked by their own checks.

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"
)

//go:embed catalog_expected_postgres.txt
var expectedCatalogPostgres string

//go:embed catalog_expected_sqlite.txt
var expectedCatalogSQLite string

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

// catalogListing is the live catalog in canonical order: one line per object, sorted bytewise, spaces collapsed.
func catalogListing(d *dbx) ([]string, error) {
	q := catalogQuerySQLite
	if d.pg {
		q = catalogQueryPostgres
	}
	rows, err := d.Query(q)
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

// catalogSHA256 is the fingerprint: the checksum of the listing.
func catalogSHA256(lines []string) string {
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n") + "\n"))
	return hex.EncodeToString(sum[:])
}

// expectedCatalog is the listing of this build's newest schema on the database in use.
func expectedCatalog(pg bool) []string {
	text := expectedCatalogSQLite
	if pg {
		text = expectedCatalogPostgres
	}
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return out
}

// CatalogStatus says how the live catalog compares with what this build expects.
type CatalogStatus struct {
	// State is "ok", "drift" (objects missing or extra), or "skipped" (the database is not at this build's newest schema, so
	// there is nothing to compare: it is about to be migrated, or it was written by a newer build).
	State   string   `json:"state"`
	SHA256  string   `json:"sha256,omitempty"`
	Missing []string `json:"missing,omitempty"` // expected and absent
	Extra   []string `json:"extra,omitempty"`   // present and not expected
	Reason  string   `json:"reason,omitempty"`
	// MissingTotal and ExtraTotal count all of them when the lists were cut short (the health answers carry at most
	// catalogListed lines of each; `launchway doctor migrations` has them all).
	MissingTotal int `json:"missing_total,omitempty"`
	ExtraTotal   int `json:"extra_total,omitempty"`
}

// catalogListed is how many lines of each list the health answers carry.
const catalogListed = 20

// compareCatalog compares a live listing with the expected one.
func compareCatalog(live, want []string) (missing, extra []string) {
	have := map[string]bool{}
	for _, l := range live {
		have[l] = true
	}
	exp := map[string]bool{}
	for _, l := range want {
		exp[l] = true
		if !have[l] {
			missing = append(missing, l)
		}
	}
	for _, l := range live {
		if !exp[l] {
			extra = append(extra, l)
		}
	}
	return missing, extra
}

// catalogStatus compares the live catalog with the expected one when the database is at this build's newest schema. It reads
// the catalog once and writes nothing.
func catalogStatus(d *dbx, info SchemaInfo) (CatalogStatus, error) {
	if info.Database != len(migrations) || info.Database != info.Code {
		return CatalogStatus{State: "skipped", Reason: fmt.Sprintf(
			"the database is at schema %d and this build's newest is %d", info.Database, len(migrations))}, nil
	}
	// An installation with several Organizations on has had its keys rebuilt (the wall contractions), one way: the keys and the
	// base_id columns are then not the ones a fresh database has, and the expected listing does not describe it.
	var contracted int
	if err := d.QueryRow(`SELECT count(*) FROM meta WHERE key LIKE 'wall\_keys%' ESCAPE '\' AND value = 'composite'`).Scan(&contracted); err != nil {
		return CatalogStatus{}, err
	}
	if contracted > 0 {
		return CatalogStatus{State: "skipped", Reason: "the keys of this installation were rebuilt for several Organizations; " +
			"the expected listing is that of a database that was not"}, nil
	}
	live, err := catalogListing(d)
	if err != nil {
		return CatalogStatus{}, err
	}
	st := CatalogStatus{State: "ok", SHA256: catalogSHA256(live)}
	st.Missing, st.Extra = compareCatalog(live, expectedCatalog(d.pg))
	if len(st.Missing) > 0 || len(st.Extra) > 0 {
		st.State = "drift"
	}
	return st, nil
}

// checkCatalog is catalogStatus at start, and records the fingerprint in schema_state (one row written). It never refuses to
// start: see docs/development/migrations.md for why a difference is reported and not fatal.
func checkCatalog(d *dbx, info SchemaInfo) (CatalogStatus, error) {
	st, err := catalogStatus(d, info)
	if err != nil || st.SHA256 == "" {
		return st, err
	}
	if ok, err := tableExists(d, d.pg, "schema_state"); err == nil && ok {
		if _, err := d.Exec(`UPDATE schema_state SET catalog_sha256 = ?, catalog_checked_at = ? WHERE id = 1`, st.SHA256, time.Now().UnixMilli()); err != nil {
			return st, err
		}
	}
	return st, nil
}

// reportCatalog runs checkCatalog at start and says loudly what it finds. A catalog that cannot be read is reported as
// skipped, with the reason; it does not stop the server.
func reportCatalog(d *dbx, info SchemaInfo, log *slog.Logger) *CatalogStatus {
	st, err := checkCatalog(d, info)
	if st.State == "drift" {
		st.MissingTotal, st.ExtraTotal = len(st.Missing), len(st.Extra)
		st.Missing, st.Extra = st.Missing[:min(len(st.Missing), catalogListed)], st.Extra[:min(len(st.Extra), catalogListed)]
	}
	if err != nil {
		log.Warn("could not compare the database catalog with what this build expects", "err", err)
		return &CatalogStatus{State: "skipped", Reason: err.Error()}
	}
	if st.State == "drift" {
		log.Error("the database does not hold what this build's migrations create: the catalog differs from the expected one. "+
			"The server starts, but a missing object can fail a request. Run `launchway doctor migrations` for the full list",
			"missing", st.MissingTotal, "extra", st.ExtraTotal, "first_missing", firstOf(st.Missing), "first_extra", firstOf(st.Extra))
	}
	return &st
}

func firstOf(l []string) string {
	if len(l) == 0 {
		return ""
	}
	return l[0]
}
