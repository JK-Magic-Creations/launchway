package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/jk-magic-creations/launchway/internal/config"
	"github.com/jk-magic-creations/launchway/internal/engine"
)

const migrateHelp = `launchway migrate: bring the database to the schema this build needs, as the role that owns the tables.

  launchway migrate [--config launchway.yaml] [--require-postgres]

It connects with the address in LAUNCHWAY_MIGRATION_DATABASE or database_migration_url (the table owner), or with the
server's own address when neither is set, checks the migration history, applies each missing migration (printing it with
its time) and repairs migrations an earlier build left empty. It builds the wall between Organizations only when the
bootstrap file says multi_base: true. It exits with a non-zero status on any refusal. A variable
LAUNCHWAY_MIGRATION_DATABASE that is set but empty is a refusal. --require-postgres refuses any address that is not a PostgreSQL URL
(the chart's Job passes it, so that a missing credential cannot send the command to a throwaway SQLite file).
A server started with "server.migrate: never" runs none of this and refuses to start while the database is behind; run this
command first, from a Job or by hand, as the table owner.
`

func cmdMigrate(args []string) error {
	for _, a := range args {
		if a == "-h" || a == "--help" {
			fmt.Print(migrateHelp)
			return nil
		}
	}
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	cfgPath := fs.String("config", "launchway.yaml", "the server's bootstrap file")
	needPG := fs.Bool("require-postgres", false, "refuse an address that is not a PostgreSQL URL")
	if err := fs.Parse(args); err != nil {
		return usageErr("%v", err)
	}
	if fs.NArg() > 0 {
		return usageErr("migrate takes no words; got %q", fs.Arg(0))
	}
	cfg, err := config.LoadBootstrap(*cfgPath)
	if err != nil {
		return err
	}
	wait, _, err := cfg.Timings()
	if err != nil {
		return err
	}
	addr, err := cfg.MigrationAddr()
	if err != nil {
		return err
	}
	if *needPG && !isPostgresAddr(addr) {
		return errors.New("--require-postgres: the migration address is not a PostgreSQL URL (is the migration credential missing?), so nothing was migrated")
	}
	return runMigrate(cfg.MultiBase, addr, wait, os.Stdout)
}

// consoleOptions is how the console commands open the engine: on the server's address, and, like the server, without migrating
// when server.migrate is never (they then refuse a database that is behind, and `launchway migrate` is what migrates).
func consoleOptions(cfg *config.Config, wait time.Duration) engine.Options {
	return engine.Options{Database: cfg.DatabaseAddr(), ConnectWait: wait, NoMigrate: cfg.MigrateNever(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

// runMigrate is `launchway migrate`: the migrate phase on the database at addr, narrated on out.
func runMigrate(multiBase bool, addr string, wait time.Duration, out io.Writer) error {
	log := slog.New(slog.NewTextHandler(out, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := engine.MigrateAs(addr, multiBase, wait, log); err != nil {
		return fmt.Errorf("migrating: %w", err)
	}
	fmt.Fprintln(out, "The database is at the schema this build needs.")
	return nil
}
