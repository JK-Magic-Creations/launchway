package engine

// Schema 94: the migration ledger and the schema state.
//
// schema_migrations holds one row per migration that has been applied: its number, a checksum of the statements that were
// run (rendered for the database in use), when, by which build, how long it took, and its compatibility class. schema_state
// holds one row: the schema version, the minimum code schema, and the fingerprint of the live catalog as it was when a
// server last compared it with what this build expects, with the kind of server it was listed on (ledger.go, catalog.go). Both describe the installation, not an
// Organization, so neither carries base_id.
//
// The tables do not exist before this migration, whatever database it is run on, so the rows of the migrations before it are
// written by this migration itself (migrateOne calls backfillLedger): the checksum of what this build would have run on the
// database in use, with the origin "backfilled". That holds for a new database too, whose first 93 migrations ran in the same
// start. Every migration from 94 on is written in its own transaction, with the origin "applied", its duration and its build.
//
// meta keeps schema_version and schema_min: an older build reads them, so this build writes them as before and mirrors them
// into schema_state. They are the version of record until a later release moves the last readers.
//
// It is registered in migrations_list.go.
//
//	Compatibility: additive: two new tables; the older server ignores them.
//	Downgrade: nothing to undo.

// schemaLedger is the schema that brought the ledger.
const schemaLedger = 94

// ledgerSQL creates the ledger tables: the SQL of migration 94.
const ledgerSQL = `
CREATE TABLE schema_state (
  id                 INTEGER PRIMARY KEY CHECK (id = 1),
  schema_version     INTEGER NOT NULL,
  schema_min         INTEGER NOT NULL,
  catalog_sha256     TEXT    NOT NULL DEFAULT '',
  catalog_checked_at {{BIG}} NOT NULL DEFAULT 0,
  catalog_server     TEXT    NOT NULL DEFAULT '',
  updated_at         {{BIG}} NOT NULL
);
CREATE TABLE schema_migrations (
  number      INTEGER PRIMARY KEY,
  kind        TEXT    NOT NULL DEFAULT 'startup',
  compat      TEXT    NOT NULL,
  sql_sha256  TEXT    NOT NULL,
  origin      TEXT    NOT NULL DEFAULT 'applied',
  build       TEXT    NOT NULL DEFAULT '',
  applied_at  {{BIG}} NOT NULL,
  duration_ms {{BIG}} NOT NULL DEFAULT 0,
  repaired_at {{BIG}} NOT NULL DEFAULT 0,
  accepted_at {{BIG}} NOT NULL DEFAULT 0,
  accepted_by TEXT    NOT NULL DEFAULT '',
  accepted_from TEXT  NOT NULL DEFAULT '',
  accepted_reason TEXT NOT NULL DEFAULT '',
  audited_at  {{BIG}} NOT NULL DEFAULT 0
);
`

// ledgerMigration is migration 94; the rows it backfills are written by migrateOne (ledger.go), which knows the build.
var ledgerMigration = migration{additive, ledgerSQL}
