package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	dbsetup "github.com/jk-magic-creations/launchway-kernel/kernel/data/setup"
)

// The commands besides serving:
//
//	server migrate -owner-database-url-file file -owner-login name -app-login name -read-login name -erase-login name [-removing -older-builds-stopped]
//	server database-script -owner-login name -app-login name -read-login name -erase-login name [-backup-login name]
//
// migrate applies the migrations as the owner login, the only command that holds it: the kernel's, then each module's of this
// build (sourcesOf), each in the one schema named after its module and recorded in the ledger under that name. Without -removing it is the run before a
// rollout: it applies the expanding migrations and holds back the removing ones (NNNN_contract_name.sql) and whatever follows them
// in their source, so the build still serving keeps working. With -removing it is the run after the rollout and applies the rest;
// it is refused unless -older-builds-stopped says no server of an older build is running. The command cannot see that for itself
// (the servers do not record their build), so it is the operator's word: a removing migration applied while an older build serves
// breaks the reads and writes of that build.
// A database that holds no migration yet gets every file either way. It grants the application, read and erase logins their rights
// after each file, by the rule of the setup scripts, and refuses to run as any login but the owner, a gap, an edited migration and
// a login that does not exist. It prints what it applied and what it held back. Running it again applies nothing.
//
// database-script prints the scripts the database's administrator runs once, after making the four logins and before the first
// migration: access.sql (who may connect, and the limits of each login) and database.sql (the schema rights and the guard that
// refuses DDL from every login but the owner). With -backup-login it prints backup.sql too: the rights of the backup job's login, a
// fifth login the administrator makes, which reads every row of every table and writes nothing.

// errMigrateUsage: the command line of migrate or database-script is not one the server reads, or leaves out a login.
var errMigrateUsage = errors.New("usage: server migrate -owner-database-url-file file -owner-login name -app-login name -read-login name " +
	"-erase-login name [-removing -older-builds-stopped] | server database-script -owner-login name -app-login name -read-login name -erase-login name [-backup-login name]")

// commandArgs are what the command line of migrate or database-script says.
type commandArgs struct {
	logins   dbsetup.Logins
	urlFile  string
	removing bool
	// stopped is the operator's word that no server of an older build is running, which -removing needs.
	stopped bool
}

// parseCommand reads the command line of migrate or database-script, and refuses one that leaves out a login or the owner's address.
func parseCommand(name string, args []string) (commandArgs, error) {
	fs := flag.NewFlagSet("server "+name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var c commandArgs
	fs.StringVar(&c.logins.Owner, "owner-login", "", "the owner login, which migrates and owns every table")
	fs.StringVar(&c.logins.App, "app-login", "", "the application login, which the server connects as")
	fs.StringVar(&c.logins.Read, "read-login", "", "the read-only login")
	fs.StringVar(&c.logins.Erase, "erase-login", "", "the erase login, which removes the ledger of a deleted Organization")
	if name == "database-script" {
		fs.StringVar(&c.logins.Backup, "backup-login", "", "the login of the backup job (optional): prints the script that makes it a reader of every row")
	}
	if name == "migrate" {
		fs.StringVar(&c.urlFile, "owner-database-url-file", "", "a file that holds the database address as the owner login")
		fs.BoolVar(&c.removing, "removing", false, "apply the removing migrations too: the run after a rollout")
		fs.BoolVar(&c.stopped, "older-builds-stopped", false, "no server of an older build is running: -removing needs this")
	}
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || (name == "migrate" && c.urlFile == "") || c.removing != c.stopped {
		return commandArgs{}, errMigrateUsage
	}
	if err := c.logins.Validate(); err != nil {
		return commandArgs{}, errors.Join(errMigrateUsage, err)
	}
	return c, nil
}

func command(ctx context.Context, name string, args []string, out, errOut io.Writer) int {
	c, err := parseCommand(name, args)
	if err != nil {
		return fail(errOut, "server: "+name, err)
	}
	if name == "database-script" {
		return databaseScript(out, errOut, c.logins)
	}
	sources, err := servedSources()
	if err != nil {
		return fail(errOut, "server: migrate", err)
	}
	url, err := readSecret(c.urlFile)
	if err != nil {
		return fail(errOut, "server: migrate", err)
	}
	res, err := data.Apply(ctx, data.MigrateConfig{URL: string(url), Logins: c.logins, Clock: clock.Real(), HoldRemoving: !c.removing}, sources...)
	clear(url)
	if werr := writeApplied(out, res); werr != nil {
		err = errors.Join(err, werr)
	}
	if err != nil {
		return fail(errOut, "server: migrate", err)
	}
	return 0
}

// writeApplied says what a run of the migrations did, one line for each file.
func writeApplied(out io.Writer, res data.Applied) error {
	var b strings.Builder
	for _, m := range res.Done {
		fmt.Fprintf(&b, "applied %s/%s\n", m.Source, m.File())
	}
	for _, m := range res.Held {
		fmt.Fprintf(&b, "held for the run after the rollout (-removing) %s/%s\n", m.Source, m.File())
	}
	if len(res.Done) == 0 && len(res.Held) == 0 {
		b.WriteString("the schema holds every migration of this build\n")
	}
	_, err := io.WriteString(out, b.String())
	return err
}

func databaseScript(out, errOut io.Writer, l dbsetup.Logins) int {
	var b strings.Builder
	scripts := []string{dbsetup.Access, dbsetup.Database}
	if l.Backup != "" {
		scripts = append(scripts, dbsetup.Backup)
	}
	for _, name := range scripts {
		text, err := dbsetup.Render(name, l, dbsetup.Vars{})
		if err != nil {
			return fail(errOut, "server: database-script", err)
		}
		fmt.Fprintf(&b, "-- %s\n%s\n", name, text)
	}
	if _, err := io.WriteString(out, b.String()); err != nil {
		return 1
	}
	return 0
}
