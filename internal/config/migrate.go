package config

import (
	"fmt"
	"os"
	"strings"
)

// The settings of who migrates the database. database_migration_url is the address of the role that owns the tables, used
// only by `launchway migrate`; the server never connects with it. server.migrate is auto (the default: the server brings the
// schema up to its own as it starts, as the role it serves with) or never (it runs no migration and refuses to start when the
// schema is behind; `launchway migrate` is what migrates).

// MigrateNever reports whether the server must not migrate the database itself (server.migrate: never).
func (c *Config) MigrateNever() bool { return c.Server.Migrate == "never" }

// validateMigrate checks server.migrate.
func (c *Config) validateMigrate() error {
	switch c.Server.Migrate {
	case "", "auto", "never":
		return nil
	}
	return fmt.Errorf("server.migrate: %q is not auto or never", c.Server.Migrate)
}

// MigrationAddr returns the database address `launchway migrate` uses: LAUNCHWAY_MIGRATION_DATABASE if set, else the
// database_migration_url setting, else the address the server uses (DatabaseAddr).
func (c *Config) MigrationAddr() string {
	if v := strings.TrimSpace(os.Getenv("LAUNCHWAY_MIGRATION_DATABASE")); v != "" {
		return v
	}
	if c.DatabaseMigrationURL != "" {
		return c.DatabaseMigrationURL
	}
	return c.DatabaseAddr()
}
