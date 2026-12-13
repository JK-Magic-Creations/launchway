package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// errNoOperatorFlag: a recovery code is issued for an operator named by id, with a reason.
var errNoOperatorFlag = errors.New("server: recovery-code needs -operator id and -reason text")

// hostCode is the host's command that prints a one-time code: setup-code for the first operator (refused once one exists) and
// recovery-code for an operator who lost every passkey. It runs on the host, with the same files as the server, so only who can
// read the database's address and the keyring can run it; the code goes to standard output and nowhere else (not the log, not the
// trail). The issue is recorded in the installation's trail as the system's, with the reason of a recovery.
func hostCode(ctx context.Context, which string, args []string, out, errOut io.Writer, w wiring) int {
	fs := flag.NewFlagSet(which, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var a serveArgs
	fs.StringVar(&a.cell, "cell", "main", "the name of this cell")
	fs.StringVar(&a.dbFile, "database-url-file", "", "a file that holds the database address (the application login)")
	fs.StringVar(&a.keyringFile, "keyring-file", "", "a keyring file (readable by its owner only) that holds the key-encryption keys")
	fs.StringVar(&a.keyRef, "key-ref", "", "the reference of the key-encryption key that wraps new keys")
	fs.StringVar(&a.origin, "public-origin", "", "the installation's public origin, https://host[:port], as browsers reach it")
	operator := fs.String("operator", "", "recovery-code: the id of the operator")
	reason := fs.String("reason", "", "recovery-code: why, in at most 200 characters; it is kept in the installation's trail")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		return fail(errOut, "server: will not run", errUsage)
	}
	switch {
	case a.dbFile == "":
		return fail(errOut, "server: will not run", errNoDatabase)
	case a.keyringFile == "" || a.keyRef == "":
		return fail(errOut, "server: will not run", errNoKeyService)
	case a.origin == "":
		return fail(errOut, "server: will not run", errNoOrigin)
	}
	var who uuid.UUID
	if which == "recovery-code" {
		id, err := uuid.Parse(*operator)
		if err != nil || *reason == "" {
			return fail(errOut, "server: will not run", errNoOperatorFlag)
		}
		who = id
	}
	code, err := issueCode(ctx, a, w, who, *reason, errOut)
	if err != nil {
		return fail(errOut, "server: no code was issued", err)
	}
	if _, err = fmt.Fprintln(out, code); err != nil {
		return 1
	}
	return 0
}

func issueCode(ctx context.Context, a serveArgs, w wiring, operator uuid.UUID, reason string, errOut io.Writer) (string, error) {
	url, err := readSecret(a.dbFile)
	if err != nil {
		return "", err
	}
	clk := w.clock
	if clk == nil {
		clk = clock.Real()
	}
	log := slog.New(slog.NewJSONHandler(errOut, nil))
	pool, err := data.Open(ctx, data.Config{URL: string(url), Name: "launchway-host-code"})
	if err != nil {
		return "", fmt.Errorf("open the database: %w", err)
	}
	defer pool.Close()
	if _, err = pool.CheckSchema(ctx); err != nil {
		return "", fmt.Errorf("the schema: %w", err)
	}
	keys, err := keyService(log, clk, a)
	if err != nil {
		return "", err
	}
	cell, err := admin.New(admin.Config{Name: a.cell, Pool: pool, Clock: clk, Participants: participants(keys, &lateBlob{})})
	if err != nil {
		return "", fmt.Errorf("the cell: %w", err)
	}
	ids, err := identity(log, clk, a, cell, keys, wait.Real())
	if err != nil {
		return "", err
	}
	if operator == uuid.Nil {
		return ids.IssueSetupCode(ctx)
	}
	return ids.IssueRecoveryCode(ctx, operator, reason)
}
