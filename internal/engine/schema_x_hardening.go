package engine

// Schema 96: what an online migration needs to be run safely by several servers of different builds.
//
// cell_servers is the roster of the servers that are running: each writes its own row at start and every ten seconds (its build,
// the newest schema it knows, when it started and when it was last seen, on the database's clock), so that a contract migration can
// tell whether a server that does not know its schema is still alive, whatever role it connects as. Its shape is that of the cell's
// server roster, which a later change adopts; it holds no more than a migration needs. Rows of servers silent for a day are removed
// by the servers that write it.
//
// migration_actions is the record of what an operator decided about an online migration: releasing a contract step, or trying a
// parked step again. A server writes each to the audit log at its next start, as it does for an accepted checksum.
//
// migration_jobs gains attempts: how many times a step has failed in a row, which sets how long it waits to try again and when it is
// parked for a person to look at.
//
//	Compatibility: additive: two new tables and a column with a default; the older server ignores them.
//	Downgrade: nothing to undo.

// schemaHardening is the schema that brought the server roster, the operator actions and the attempt count.
const schemaHardening = 96

// hardeningSQL is the SQL of migration 96.
const hardeningSQL = `
CREATE TABLE cell_servers (
  server_id    TEXT PRIMARY KEY,
  build        TEXT    NOT NULL,
  schema_known INTEGER NOT NULL,
  roles        TEXT    NOT NULL DEFAULT '',
  started_at   {{BIG}} NOT NULL,
  seen_at      {{BIG}} NOT NULL
);
CREATE TABLE migration_actions (
  id        TEXT PRIMARY KEY,
  at        {{BIG}} NOT NULL,
  actor     TEXT    NOT NULL,
  action    TEXT    NOT NULL,
  migration INTEGER NOT NULL,
  step      TEXT    NOT NULL DEFAULT '',
  reason    TEXT    NOT NULL,
  audited_at {{BIG}} NOT NULL DEFAULT 0
);
ALTER TABLE migration_jobs ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0;
`

var hardeningMigration = migration{additive, hardeningSQL}
