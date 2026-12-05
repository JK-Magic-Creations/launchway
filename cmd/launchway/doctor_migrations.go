package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/user"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/config"
	"github.com/jk-magic-creations/launchway/internal/engine"
)

func init() { engine.BuildVersion = version }

// doctorMigrations is `launchway doctor migrations`: the migration ledger, checked against this build, and the database's
// catalog compared with what this build's migrations create. It reads the database as it is and changes nothing; it exits 1
// when a migration was edited after it ran, the ledger is incomplete, or the catalog differs.
func doctorMigrations(args []string) error {
	fs := flag.NewFlagSet("doctor migrations", flag.ExitOnError)
	cfgPath := fs.String("config", "launchway.yaml", "configuration file")
	asJSON := fs.Bool("json", false, "print JSON")
	quiet := fs.Bool("summary", false, "print the findings only, not one line per migration")
	accept := fs.Int("accept", 0, "re-record the checksum of migration `N` from this build (needs --reason)")
	reason := fs.String("reason", "", "why the stored and the running text of the migration are equivalent (with --accept)")
	by := fs.String("by", "", "who accepts, releases or retries (default: the user running the command)")
	release := fs.Int("release", 0, "release contract migration `N`: it may then run its destructive step, which cannot be undone (needs --reason)")
	retry := fs.String("retry", "", "try a failed or parked online step `N/step` again (needs --reason)")
	_ = fs.Parse(args)
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	wait, _, err := cfg.Timings()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait+time.Minute)
	defer cancel()
	db, err := engine.OpenInspected(cfg.DatabaseAddr(), wait)
	if err != nil {
		return fmt.Errorf("the database cannot be reached: %w", err)
	}
	defer db.Close()
	if *accept != 0 {
		if err := acceptMigration(db, *accept, *by, *reason); err != nil {
			return err
		}
	}
	if *release != 0 || *retry != "" {
		if err := operateOnline(db, *release, *retry, *by, *reason); err != nil {
			return err
		}
	}
	rep, err := db.Ledger(ctx)
	if err != nil {
		return err
	}
	if *asJSON {
		if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"migrations": rep}); err != nil {
			return err
		}
	} else {
		for _, l := range ledgerLines(rep, *quiet) {
			fmt.Println(l)
		}
	}
	if !rep.Healthy() {
		return exitErr(1)
	}
	return nil
}

// operateOnline records an operator's decision about an online migration: the release of a contract, or a retry of a parked step.
// It prints what the decision means; the audit log gets it at the next start of a server.
func operateOnline(db *engine.Inspected, release int, retry, by, reason string) error {
	if by == "" {
		by = "unknown"
		if u, err := user.Current(); err == nil {
			by = u.Username
		}
	}
	if release != 0 {
		warn, err := db.ReleaseContract(release, by, reason)
		if err != nil {
			return err
		}
		fmt.Printf("WARNING: contract migration %d is released by %s (%q). %s.\nIt runs when the migrations it needs are complete and no server that does not know schema %d is running.\n", release, by, reason, warn, release)
	}
	if retry != "" {
		var n int
		var step string
		if c, err := fmt.Sscanf(strings.Replace(retry, "/", " ", 1), "%d %s", &n, &step); err != nil || c != 2 {
			return fmt.Errorf("--retry takes the migration and the step, as 97/fill-base")
		}
		if err := db.RetryStep(n, step, by, reason); err != nil {
			return err
		}
		fmt.Printf("Step %s of migration %d is waiting again (retried by %s: %q); a server tries it at its next look.\n", step, n, by, reason)
	}
	return nil
}

// acceptMigration records an operator's decision that the stored and the running text of migration n are equivalent. It writes
// a prominent log line to standard error (the audit log belongs to an Organization and is not reachable offline), and prints
// what changed.
func acceptMigration(db *engine.Inspected, n int, by, reason string) error {
	if by == "" {
		by = "unknown"
		if u, err := user.Current(); err == nil {
			by = u.Username
		}
	}
	was, err := db.AcceptMigration(n, by, reason)
	switch {
	case errors.Is(err, engine.ErrAlreadyMatches):
		return fmt.Errorf("migration %d: %w", n, err)
	case err != nil:
		return err
	}
	slog.New(slog.NewTextHandler(os.Stderr, nil)).Warn("AUDIT: a migration checksum was accepted by an operator; the ledger now holds this build's checksum",
		"migration", n, "by", by, "reason", reason, "was", was.SHA256, "was_origin", was.Origin)
	fmt.Printf("Accepted migration %d: the ledger held %s, it now holds this build's checksum. Recorded: %s, %q.\n"+
		"Nothing in the schema was changed. Start the servers; if the two texts were not equivalent, restore the database from a backup.\n", n, was.SHA256, by, reason)
	return nil
}

// ledgerLines prints the report in plain words.
func ledgerLines(r engine.LedgerReport, summary bool) []string {
	out := []string{
		fmt.Sprintf("Database ............... %s, schema %d recorded (this build knows %d, build %s); oldest build that may run against it: schema %d",
			r.Database, r.Recorded, r.Code, r.Build, r.Minimum),
	}
	switch {
	case !r.HasLedger && r.Recorded == 0:
		out = append(out, "Ledger ................. none: the database has no schema yet")
	case !r.HasLedger:
		out = append(out, "Ledger ................. none: this database was migrated by a build before the ledger; the first start of a build that has it writes one")
	default:
		backfilled := 0
		for _, m := range r.Migrations {
			if m.Origin == "backfilled" {
				backfilled++
			}
		}
		out = append(out, fmt.Sprintf("Ledger ................. %d migrations (%d recorded by backfill when the ledger was made, %d applied and recorded since)",
			len(r.Migrations), backfilled, len(r.Migrations)-backfilled))
	}
	if !summary {
		for _, m := range r.Migrations {
			line := fmt.Sprintf("  %3d  %-8s %-10s %s  %s  %6d ms  build %s", m.Number, m.Compat, m.Origin, short12(m.SHA256),
				time.UnixMilli(m.AppliedAt).UTC().Format("2006-01-02 15:04"), m.DurationMs, m.Build)
			if m.Kind != "" && m.Kind != "startup" {
				line += "  " + m.Kind + " migration"
			}
			if m.Origin == "accepted" {
				line += fmt.Sprintf("  accepted by %s on %s (was %s): %s", m.AcceptedBy, time.UnixMilli(m.AcceptedAt).UTC().Format("2006-01-02"), short12(m.AcceptedFrom), m.AcceptedReason)
			}
			if m.RepairedAt > 0 {
				line += "  repaired " + time.UnixMilli(m.RepairedAt).UTC().Format("2006-01-02")
			}
			out = append(out, line)
		}
	}
	accepted := 0
	for _, m := range r.Migrations {
		if m.Origin == "accepted" {
			accepted++
		}
	}
	if len(r.Problems) == 0 && r.HasLedger {
		if accepted == 0 {
			out = append(out, "Checksums .............. every stored checksum matches this build's text of the migration (none was accepted by an operator)")
		} else {
			out = append(out, fmt.Sprintf("Checksums .............. every stored checksum matches this build's text of the migration, but %d of them %s because an operator accepted it, not because the migration ran with that text:", accepted, map[bool]string{true: "is", false: "are"}[accepted == 1]))
		}
	}
	for _, m := range r.Migrations {
		if m.Origin == "accepted" {
			out = append(out, fmt.Sprintf("  ACCEPTED %3d  by %s on %s; the checksum was %s; reason: %s%s", m.Number, m.AcceptedBy,
				time.UnixMilli(m.AcceptedAt).UTC().Format("2006-01-02 15:04 UTC"), m.AcceptedFrom, m.AcceptedReason,
				map[bool]string{true: "; written to the audit log", false: "; not yet written to the audit log (a server writes it at its next start)"}[m.AuditedAt != 0]))
		}
	}
	for _, p := range r.Problems {
		out = append(out, "PROBLEM ................ "+p.Detail)
	}
	if len(r.Problems) > 0 {
		out = append(out, "  A migration that has been applied must never be edited. Restore its text to what ran, or run the build that applied it;",
			"  to change the schema, add a new migration. A server will not start until this is right (docs/development/migrations.md).",
			"  Only if the two texts are known to be equivalent: launchway doctor migrations --accept N --reason \"...\" (servers stopped).")
	}
	out = append(out, onlineLines(r)...)
	c := r.Catalog
	switch c.State {
	case "ok":
		out = append(out, "Catalog ................ the tables, columns, constraints and indexes are what this build's migrations create (fingerprint "+short12(c.SHA256)+")")
	case "skipped":
		out = append(out, "Catalog ................ not compared: "+c.Reason)
	case "drift":
		out = append(out, fmt.Sprintf("Catalog ................ DIFFERS from what this build's migrations create (fingerprint %s): %d missing, %d extra",
			short12(c.SHA256), len(c.Missing), len(c.Extra)))
		for _, l := range c.Missing {
			out = append(out, "  missing  "+l)
		}
		for _, l := range c.Extra {
			out = append(out, "  extra    "+l)
		}
		out = append(out, "  Something changed the database outside the migrations (or a newer build added what this one does not know).",
			"  A missing object can fail a request; restore it from a backup or from the migration that creates it.")
	}
	if r.StoredCatalogSHA256 != "" {
		out = append(out, "Last start's fingerprint  "+short12(r.StoredCatalogSHA256)+" at "+r.CheckedAtTime().UTC().Format("2006-01-02 15:04 UTC"))
	}
	return out
}

func short12(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

// onlineLines says where the online part of the migrations stands: what is still to run, and why a step waits or failed.
func onlineLines(r engine.LedgerReport) []string {
	switch r.Online {
	case "":
		return nil
	case "complete":
		return []string{fmt.Sprintf("Online steps ........... all %d are done", len(r.Jobs))}
	}
	open := 0
	for _, j := range r.Jobs {
		if j.State != "done" {
			open++
		}
	}
	head := "running: the server serves while they run"
	if r.Online == "attention" {
		head = "NEED ATTENTION: a step failed or waits for a server that can run it"
	}
	out := []string{fmt.Sprintf("Online steps ........... %d of %d still to run (%s)", open, len(r.Jobs), head)}
	for _, j := range r.Jobs {
		if j.State == "done" {
			continue
		}
		line := fmt.Sprintf("  migration %d, step %s (%s, runs as %s)  %s", j.Migration, j.Step, j.State, j.RunsAs, "rows "+fmt.Sprint(j.RowsDone))
		if j.Attempts > 0 {
			line += fmt.Sprintf(", %d failed attempts", j.Attempts)
		}
		if j.State == "parked" {
			line += fmt.Sprintf("\n      parked: after the cause is fixed, `launchway doctor migrations --retry %d/%s --reason \"...\"`", j.Migration, j.Step)
		}
		if j.Holder != "" {
			line += ", held by " + j.Holder + " until " + time.UnixMilli(j.LeaseUntil).UTC().Format("15:04:05 UTC")
		}
		if j.LastError != "" {
			line += "\n      " + j.LastError
		}
		out = append(out, line)
	}
	return out
}
