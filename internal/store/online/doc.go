// Package online holds what an online migration step does to a PostgreSQL database while servers keep serving: build an index
// without blocking writes, switch a primary key or a unique constraint to an index that already exists, add a constraint
// NOT VALID and validate it later, set NOT NULL from a validated check, and backfill a column in bounded batches. Each helper
// is idempotent and can be run again after a crash from wherever it stopped: it looks at the catalog first, and does only what is
// left.
//
// The package also keeps the table of the jobs (migration_jobs): which online step is running, where its cursor is, and which
// server holds it, with a lease that another server takes over when the holder's heartbeat stops (jobs.go).
//
// Nothing here runs inside a migration's transaction: CREATE INDEX CONCURRENTLY cannot, and a batch that is its own short
// transaction must not wait on one. The helpers take a *sql.DB and open the connection they need themselves.
package online
