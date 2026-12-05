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
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/store/online"
)

//go:embed catalog_expected_postgres.txt
var expectedCatalogPostgres string

//go:embed catalog_expected_sqlite.txt
var expectedCatalogSQLite string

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
		if strings.TrimSpace(l) != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}

// expectedServer is the kind of server the expected listing was written on: the first line of the file, "# postgresql 17" or
// "# sqlite". The listing of one PostgreSQL major version is not claimed to equal another's (the catalog's text of a default or
// a constraint differs between them), so a server of another major version is not compared until its listing is checked in.
func expectedServer(pg bool) string {
	text := expectedCatalogSQLite
	if pg {
		text = expectedCatalogPostgres
	}
	first, _, _ := strings.Cut(text, "\n")
	return strings.TrimSpace(strings.TrimPrefix(first, "#"))
}

// CatalogStatus says how the live catalog compares with what this build expects.
type CatalogStatus struct {
	// State is "ok", "drift" (objects missing or extra), or "skipped" (the database is not at this build's newest schema, so
	// there is nothing to compare: it is about to be migrated, or it was written by a newer build).
	State   string   `json:"state"`
	Server  string   `json:"server,omitempty"` // the kind of server it was listed on
	SHA256  string   `json:"sha256,omitempty"`
	Missing []string `json:"missing,omitempty"` // expected and absent
	Extra   []string `json:"extra,omitempty"`   // present and not expected
	Reason  string   `json:"reason,omitempty"`
	// MissingTotal and ExtraTotal count all of them when the lists were cut short (the log carries at most catalogListed
	// lines of each; `launchway doctor migrations` has them all).
	MissingTotal int `json:"missing_total,omitempty"`
	ExtraTotal   int `json:"extra_total,omitempty"`
}

// catalogListed is how many lines of each list the log carries.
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
	// While online steps are still to run, the catalog is not the one the migrations end with: an index may be missing or invalid
	// on purpose. It is compared once they are done.
	if info.Database >= schemaHardening {
		if st, err := (online.Jobs{Q: d.DB, PG: d.pg}).Summary(context.Background(), 0, 0); err == nil && st.Open > 0 {
			return CatalogStatus{State: "skipped", Reason: fmt.Sprintf("%d online migration step(s) are still to run", st.Open)}, nil
		}
	}
	// An installation with several Organizations on has had its keys rebuilt (the wall contractions), one way: the keys and the
	// base_id columns are then not the ones a fresh database has, and the expected listing does not describe it.
	q := dbxConn{d}
	kind, err := store.ServerKind(q, d.pg)
	if err != nil {
		return CatalogStatus{}, err
	}
	st := CatalogStatus{Server: kind}
	if want := expectedServer(d.pg); kind != want {
		st.State, st.Reason = "skipped", "the catalog listing is for "+want+", and this server is "+kind
		return st, nil
	}
	contracted, err := store.KeysContracted(q)
	if err != nil {
		return CatalogStatus{}, err
	}
	if contracted > 0 {
		st.State, st.Reason = "skipped", "the keys of this installation were rebuilt for several Organizations; "+
			"the expected listing is that of a database that was not"
		return st, nil
	}
	live, err := store.CatalogListing(q, d.pg)
	if err != nil {
		return CatalogStatus{}, err
	}
	st.State, st.SHA256 = "ok", catalogSHA256(live)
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
	if ok, err := store.TableExists(dbxConn{d}, d.pg, "schema_state"); err == nil && ok {
		if err := store.SetCatalogFingerprint(dbxConn{d}, st.SHA256, time.Now().UnixMilli(), st.Server); err != nil {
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
		return &CatalogStatus{State: "unknown", Reason: err.Error()}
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
