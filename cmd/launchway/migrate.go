package main

import (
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

  launchway migrate [--config launchway.yaml]

It connects with the address in LAUNCHWAY_MIGRATION_DATABASE or database_migration_url (the table owner), or with the
server's own address when neither is set, checks the migration history, applies each missing migration (printing it with
its time) and repairs migrations an earlier build left empty. It builds the wall between Organizations only when the
bootstrap file says multi_base: true. It exits with a non-zero status on any refusal.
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
	return runMigrate(cfg.MultiBase, cfg.MigrationAddr(), wait, os.Stdout)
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
