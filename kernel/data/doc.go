// Package data is the kernel part for the database: connections, transactions, migrations and the conventions every
// table follows. PostgreSQL is the only database. Every statement the code runs is written in a .sql file beside its
// package and generated into typed Go by sqlc; no SQL text is written in Go.
//
// # Connections and transactions
//
// Open makes a Pool with a statement timeout, a lock timeout and an idle-in-transaction timeout, so no statement,
// wait for a lock or forgotten transaction can hold a connection for ever. Pool.InTx runs a function in one
// transaction: it takes the context first, rolls back when the function fails or panics, retries a serialization
// failure or a deadlock a bounded number of times (so the function must be safe to run again), and turns the
// reasons a transaction can end into errors a caller can tell apart: ErrCanceled, ErrDeadline, ErrStatementTimeout,
// ErrLockTimeout, ErrIdleInTransaction, ErrConflict and ErrReadOnly. Each still wraps the driver's own error. The
// reason is the same over TCP and over a Unix socket: when the server ends a session, the error message it sent
// before closing is read even where the client's next write fails first.
//
// # The seam for tenancy
//
// Pool.InTx knows nothing about Organizations, on purpose. The tenancy part is the next layer: it wraps a Pool,
// begins every transaction through InTx, binds the Organization as the first statement of the function it passes
// on, and hands modules only that bound handle. It is the only package that is meant to import this one; the
// import rules refuse a module that does. A module's generated queries take the small DBTX interface (Exec, Query,
// QueryRow), which the handle satisfies.
//
// # Migrations and logins
//
// Migrate applies the plain .sql files of each registered Source, in order, as the owner login, and records them
// in a ledger; see migrate.go. Three logins exist: the owner (migrates, owns every table), the application (reads
// and writes rows, runs no DDL) and a read-only one. The application refuses to start under a login that owns
// tables, is a superuser or can run DDL. The scripts that prepare a database for them are in package setup.
package data
