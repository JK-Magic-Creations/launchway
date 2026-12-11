// Package setup holds the SQL that prepares an empty database for the three logins of the data layer. An operator (the
// chart's setup job, a test helper) runs database.sql once, as the database's administrator, after the three logins
// exist and before the first migration.
package setup

import "embed"

// Files holds the setup scripts, plain .sql files.
//
//go:embed *.sql
var Files embed.FS

// Database is the name of the script that prepares one database: the owner login may create what it migrates, the
// application and read logins may only use it, and a trigger refuses any DDL from the application login.
const Database = "database.sql"
