package engine

// Schema 95: the jobs of online migrations.
//
// migration_jobs holds one row for each step of each online or contract migration (online_kinds.go): which migration and step,
// who runs it (the role that owns the tables, or the server's own), where it stands, how far a batched step has got (cursor and
// rows_done), which server holds it and until when (holder, fence, lease_until, heartbeat_at), and why the last try failed. A row
// is written when the migration's own transaction commits, and updated by the server that holds the step's lease; the fence grows
// each time the step changes hands, and every write the holder makes names it, so a server that was too slow cannot overwrite the
// one that took over. The table describes the installation, not an Organization, so it carries no base_id.
//
// It is an ordinary migration of the first kind: the table is new and empty, and no step exists yet in this build (the first
// online migration is a later one).
//
//	Compatibility: additive: one new table that older servers do not read.
//	Downgrade: nothing to undo; an older server ignores the table.

// schemaJobs is the schema that brought the jobs of online migrations.
const schemaJobs = 95

// jobsSQL creates the jobs table: the SQL of migration 95.
const jobsSQL = `
CREATE TABLE migration_jobs (
  job          TEXT PRIMARY KEY,
  migration    INTEGER NOT NULL REFERENCES schema_migrations(number),
  step         TEXT    NOT NULL,
  ordinal      INTEGER NOT NULL,
  runs_as      TEXT    NOT NULL,
  state        TEXT    NOT NULL DEFAULT 'waiting',
  cursor       TEXT    NOT NULL DEFAULT '',
  rows_done    {{BIG}} NOT NULL DEFAULT 0,
  holder       TEXT    NOT NULL DEFAULT '',
  fence        {{BIG}} NOT NULL DEFAULT 0,
  lease_until  {{BIG}} NOT NULL DEFAULT 0,
  heartbeat_at {{BIG}} NOT NULL DEFAULT 0,
  started_at   {{BIG}} NOT NULL DEFAULT 0,
  finished_at  {{BIG}} NOT NULL DEFAULT 0,
  last_error   TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX migration_jobs_open_idx ON migration_jobs (state) WHERE state <> 'done';
`

// jobsMigration is migration 95.
var jobsMigration = migration{additive, jobsSQL}
