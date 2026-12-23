package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/observe"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// errNoOperatorFlag: a recovery code is issued for an operator named by id, with a reason.
var errNoOperatorFlag = errors.New("server: recovery-code needs -reason and either -operator id, or -organization slug with -member id or -owner")

// hostCode is the host's command that prints a one-time code: setup-code for the first operator (refused once one exists) and
// recovery-code for an operator who lost every passkey. It runs on the host, with the same files as the server, so only who can
// read the database's address and the keyring can run it; the code goes to standard output and nowhere else (not the log, not the
// trail). The issue is recorded in the installation's trail as the system's, with the reason of a recovery. A recovery code for a
// member (-organization and -member) lets the person who is that member register a new passkey at the page /recover, which ends
// every passkey and session they had: the way back, on a self-hosted installation, for a person who lost every passkey.
func hostCode(ctx context.Context, which string, args []string, out, errOut io.Writer, w wiring) int {
	fs := flag.NewFlagSet(which, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	a := hostCommandFlags(fs)
	operator := fs.String("operator", "", "recovery-code: the id of the operator")
	org := fs.String("organization", "", "recovery-code: the slug of the Organization of the member")
	member := fs.String("member", "", "recovery-code: the id of the member whose person lost every passkey")
	owner := fs.Bool("owner", false, "recovery-code: the Organization's Owner, when it has exactly one")
	reason := fs.String("reason", "", "recovery-code: why, kept in the installation's trail: for a member, lost_passkeys, compromised_passkey or other; for an operator, at most 200 characters")
	note := fs.String("note", "", "recovery-code for a member: an optional note, at most 200 characters, sealed with the code and gone with it")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		return fail(errOut, "server: will not run", errUsage)
	}
	if err := checkHostFlags(a); err != nil {
		return fail(errOut, "server: will not run", err)
	}
	var t target
	if which == "recovery-code" {
		var err error
		if t, err = targetOf(*operator, *org, *member, *owner); err != nil || *reason == "" {
			return fail(errOut, "server: will not run", errNoOperatorFlag)
		}
	}
	code, err := issueCode(ctx, *a, w, t, *reason, *note, errOut)
	if err != nil {
		return fail(errOut, "server: no code was issued", err)
	}
	if _, err = fmt.Fprintln(out, code); err != nil {
		return 1
	}
	return 0
}

// hostCommandFlags are the flags every command of the host that reads the keys takes.
func hostCommandFlags(fs *flag.FlagSet) *serveArgs {
	a := &serveArgs{}
	fs.StringVar(&a.cell, "cell", "main", "the name of this cell")
	fs.StringVar(&a.dbFile, "database-url-file", "", "a file that holds the database address (the application login)")
	fs.StringVar(&a.keyringFile, "keyring-file", "", "a keyring file (readable by its owner only) that holds the key-encryption keys")
	fs.StringVar(&a.keyRef, "key-ref", "", "the reference of the key-encryption key that wraps new keys")
	fs.StringVar(&a.origin, "public-origin", "", "the installation's public origin, https://host[:port], as browsers reach it")
	return a
}

func checkHostFlags(a *serveArgs) error {
	switch {
	case a.dbFile == "":
		return errNoDatabase
	case a.keyringFile == "" || a.keyRef == "":
		return errNoKeyService
	case a.origin == "":
		return errNoOrigin
	}
	return nil
}

// rotatePeerKey is the host's command that gives the cell's servers a new key to prove themselves to one another with. They read it
// when they start, and go on accepting the one before it: restart every server after it, and after a theft run both twice. A second
// rotation is refused unless it is told that every server has restarted since the first.
func rotatePeerKey(ctx context.Context, args []string, out, errOut io.Writer, w wiring) int {
	fs := flag.NewFlagSet("rotate-peer-key", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	a := hostCommandFlags(fs)
	restarted := fs.Bool("servers-restarted", false, "every server has started again since the key was last rotated")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		return fail(errOut, "server: will not run", errUsage)
	}
	if err := checkHostFlags(a); err != nil {
		return fail(errOut, "server: will not run", err)
	}
	ids, _, _, done, err := onHost(ctx, *a, w, errOut)
	if err != nil {
		return fail(errOut, "server: the key was not rotated", err)
	}
	defer done()
	version, err := ids.RotatePeerKey(ctx, *restarted)
	if err != nil {
		return fail(errOut, "server: the key was not rotated", err)
	}
	if _, err = fmt.Fprintf(out, "The cell's peer key is at version %d. Restart every server so that each reads it, before the key is rotated again: a second rotation is refused until it is run with -servers-restarted.\n", version); err != nil {
		return 1
	}
	return 0
}

// rewrapKeys is the host's command that wraps every key the database holds under the key -key-ref: the keys of the installation
// and of every Organization. It runs with a keyring that holds both the new key-encryption key and the old ones; once it has
// ended, and every server has been restarted with -key-ref at the new one, the old keys can be taken out of the keyring. It can
// be run again: a key already under -key-ref is left as it is.
func rewrapKeys(ctx context.Context, args []string, out, errOut io.Writer, w wiring) int {
	fs := flag.NewFlagSet("rewrap-keys", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	a := hostCommandFlags(fs)
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		return fail(errOut, "server: will not run", errUsage)
	}
	if err := checkHostFlags(a); err != nil {
		return fail(errOut, "server: will not run", err)
	}
	ids, cell, keys, done, err := onHost(ctx, *a, w, errOut)
	if err != nil {
		return fail(errOut, "server: no key was moved", err)
	}
	defer done()
	installation, err := ids.RewrapDirectory(ctx)
	if err != nil {
		return fail(errOut, "server: the keys of the installation were not moved", err)
	}
	organizations, err := rewrapOrganizations(ctx, cell, keys)
	if err != nil {
		return fail(errOut, "server: not every key was moved; run the command again, and keep the old keys until it ends well", err)
	}
	if _, err = fmt.Fprintf(out, "%d keys of the installation and %d of Organizations are now wrapped under %s. Restart every server with -key-ref=%s before the old key leaves the keyring.\n", installation, organizations, a.keyRef, a.keyRef); err != nil {
		return 1
	}
	return 0
}

// rewrapOrganizations moves the keys of every Organization of the cell, suspended ones too, and returns how many it changed. An
// Organization that is being deleted or is deleted has no key that is still needed.
func rewrapOrganizations(ctx context.Context, cell *admin.Cell, keys *crypt.Service) (int, error) {
	total := 0
	for after := uuid.Nil; ; {
		page, err := cell.Walk(ctx, after, 0)
		if err != nil {
			return total, fmt.Errorf("list the Organizations: %w", err)
		}
		for _, o := range page.Items {
			scope := admin.OrgScope(o)
			n, err := keys.RewrapThrough(ctx, scope, func(ctx context.Context, fn func(ctx context.Context, tx tenancy.Tx) error) error {
				return admin.Operate(ctx, scope, tenancy.Options{}, fn)
			})
			switch {
			case errors.Is(err, tenancy.ErrGone), errors.Is(err, tenancy.ErrNotFound):
			case err != nil:
				return total, fmt.Errorf("organization %s: %w", o.ID(), err)
			}
			total += n
		}
		if after = page.Next; after == uuid.Nil {
			return total, nil
		}
	}
}

// target is whom a recovery code is for: an operator, or a member of an Organization, or its one Owner; the zero value is the
// first operator.
type target struct {
	operator, member uuid.UUID
	org              string
	owner            bool
}

// targetOf reads the flags of a recovery code: an operator, or an Organization's slug with either a member or -owner; never two.
func targetOf(operator, org, member string, owner bool) (target, error) {
	switch {
	case operator != "" && org == "" && member == "" && !owner:
		id, err := uuid.Parse(operator)
		return target{operator: id}, err
	case operator == "" && org != "" && member != "" && !owner:
		id, err := uuid.Parse(member)
		return target{member: id, org: org}, err
	case operator == "" && org != "" && member == "" && owner:
		return target{org: org, owner: true}, nil
	}
	return target{}, errNoOperatorFlag
}

// onHost is the identity part and the cell as a command of the host uses them, with the server's files; done closes the database.
func onHost(ctx context.Context, a serveArgs, w wiring, errOut io.Writer) (ids *access.Service, cell *admin.Cell, keys *crypt.Service, done func(), err error) {
	url, err := readSecret(a.dbFile)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	clk := w.clock
	if clk == nil {
		clk = clock.Real()
	}
	log := slog.New(observe.Scrub(slog.NewJSONHandler(errOut, nil)))
	pool, err := data.Open(ctx, data.Config{URL: string(url), Name: "launchway-host-code"})
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("open the database: %w", err)
	}
	defer func() {
		if err != nil {
			pool.Close()
		}
	}()
	sources, err := servedSources()
	if err != nil {
		return nil, nil, nil, nil, err
	}
	if _, err = pool.CheckSchema(ctx, sources...); err != nil {
		return nil, nil, nil, nil, fmt.Errorf("the schema: %w", err)
	}
	keys, err = keyService(log, clk, a)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	cell, err = admin.New(admin.Config{Name: a.cell, Pool: pool, Clock: clk, Participants: participants(keys, &lateBlob{})})
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("the cell: %w", err)
	}
	ids, err = identity(log, clk, a, cell, keys, wait.Real(), identityParts{})
	if err != nil {
		return nil, nil, nil, nil, err
	}
	return ids, cell, keys, pool.Close, nil
}

func issueCode(ctx context.Context, a serveArgs, w wiring, t target, reason, note string, errOut io.Writer) (string, error) {
	ids, cell, _, done, err := onHost(ctx, a, w, errOut)
	if err != nil {
		return "", err
	}
	defer done()
	switch {
	case t.org != "":
		o, gerr := cell.GetBySlug(ctx, t.org)
		if gerr != nil {
			return "", gerr
		}
		member := t.member
		if t.owner {
			if member, gerr = ids.SoleOwner(ctx, o.ID()); gerr != nil {
				return "", gerr
			}
		}
		return ids.IssuePersonRecoveryCode(ctx, o.ID(), member, reason, note)
	case t.operator != uuid.Nil:
		return ids.IssueRecoveryCode(ctx, t.operator, reason)
	}
	return ids.IssueSetupCode(ctx)
}
