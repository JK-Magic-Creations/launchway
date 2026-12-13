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
var errNoOperatorFlag = errors.New("server: recovery-code needs -reason text and either -operator id or -organization slug with -member id")

// hostCode is the host's command that prints a one-time code: setup-code for the first operator (refused once one exists) and
// recovery-code for an operator who lost every passkey. It runs on the host, with the same files as the server, so only who can
// read the database's address and the keyring can run it; the code goes to standard output and nowhere else (not the log, not the
// trail). The issue is recorded in the installation's trail as the system's, with the reason of a recovery. A recovery code for a
// member (-organization and -member) lets the person who is that member register a new passkey at the page /recover, which ends
// every passkey and session they had: the way back, on a self-hosted installation, for a person who lost every passkey.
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
	org := fs.String("organization", "", "recovery-code: the slug of the Organization of the member")
	member := fs.String("member", "", "recovery-code: the id of the member whose person lost every passkey")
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
	var t target
	if which == "recovery-code" {
		var err error
		if t, err = targetOf(*operator, *org, *member); err != nil || *reason == "" {
			return fail(errOut, "server: will not run", errNoOperatorFlag)
		}
	}
	code, err := issueCode(ctx, a, w, t, *reason, errOut)
	if err != nil {
		return fail(errOut, "server: no code was issued", err)
	}
	if _, err = fmt.Fprintln(out, code); err != nil {
		return 1
	}
	return 0
}

// target is whom a recovery code is for: an operator, or a member of an Organization; the zero value is the first operator.
type target struct {
	operator, member uuid.UUID
	org              string
}

// targetOf reads the flags of a recovery code: an operator, or an Organization's slug with a member, never both.
func targetOf(operator, org, member string) (target, error) {
	if operator != "" && org == "" && member == "" {
		id, err := uuid.Parse(operator)
		return target{operator: id}, err
	}
	if operator == "" && org != "" && member != "" {
		id, err := uuid.Parse(member)
		return target{member: id, org: org}, err
	}
	return target{}, errNoOperatorFlag
}

func issueCode(ctx context.Context, a serveArgs, w wiring, t target, reason string, errOut io.Writer) (string, error) {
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
	ids, err := identity(log, clk, a, cell, keys, wait.Real(), identityParts{})
	if err != nil {
		return "", err
	}
	switch {
	case t.member != uuid.Nil:
		o, gerr := cell.GetBySlug(ctx, t.org)
		if gerr != nil {
			return "", gerr
		}
		return ids.IssuePersonRecoveryCode(ctx, o.ID(), t.member, reason)
	case t.operator != uuid.Nil:
		return ids.IssueRecoveryCode(ctx, t.operator, reason)
	}
	return ids.IssueSetupCode(ctx)
}
