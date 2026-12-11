// Package setup holds the SQL that prepares a database for the three logins of the data layer. An operator (the
// chart's setup job, a test helper) runs, as the database's administrator after the three logins exist and before
// the first migration, access.sql and then database.sql.
package setup

import "embed"

// Files holds the setup scripts, plain .sql files.
//
//go:embed *.sql
var Files embed.FS

// Access is the script that says who may use the database at all. It sets rights of the database itself, which a
// database cloned from a template does not inherit, so it runs on every database.
const Access = "access.sql"

// Database is the script that prepares one database: the owner login may create what it migrates, the application
// and read logins may only use it, and a trigger refuses any DDL from the application login.
const Database = "database.sql"
