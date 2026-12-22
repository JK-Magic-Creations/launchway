package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/observe"
	"github.com/jk-magic-creations/launchway-kernel/kernel/orgs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/profile"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// errNoOwnerTokenFlag: an Owner's token is made as the owner login, for an Organization named by its slug, with a reason.
var errNoOwnerTokenFlag = errors.New("server: owner-token needs -owner-database-url-file, -owner-login, -keyring-file, -key-ref, " +
	"-public-origin, -organization slug and -reason (at most 200 characters); -break-glass says the Owner already has a way in")

// ownerToken is the host's command that prints a token of the Owner's grant for an Organization's one Owner, once: the way in for
// automation, with no browser, on an installation that has just been set up. It is run as the owner login, the one login the
// server never holds (the file of its address is the one migrate reads), and refuses any other login, one that owns no schema of the
// kernel included; the database itself takes a token made by the host from no login but the owner, so a server's own login cannot
// make one by any flaw. The token goes to standard output and nowhere else (not the log, not the trail); the row holds only its
// verifier. It lives 24 hours unless -life says up to 7 days, is named bootstrap in the Owner's tokens, and is refused while the
// Owner has a live token of the Owner's grant or a passkey, unless -break-glass says the host needs one anyway: such a token lives
// 24 hours at most, and the installation's trail says it was break-glass. The issue, with the reason, is recorded in the
// installation's trail and in the Organization's ledger. It is never run in a pipeline step: its output is a credential.
func ownerToken(ctx context.Context, args []string, out, errOut io.Writer, w wiring) int {
	fs := flag.NewFlagSet("owner-token", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var a serveArgs
	fs.StringVar(&a.cell, "cell", "main", "the name of this cell")
	var f ownerTokenFlags
	fs.StringVar(&f.urlFile, "owner-database-url-file", "", "a file that holds the database address as the owner login")
	fs.StringVar(&f.login, "owner-login", "", "the owner login, which owns the kernel's schema")
	fs.StringVar(&a.keyringFile, "keyring-file", "", "a keyring file (readable by its owner only) that holds the key-encryption keys")
	fs.StringVar(&a.keyRef, "key-ref", "", "the reference of the key-encryption key that wraps new keys")
	fs.StringVar(&a.origin, "public-origin", "", "the installation's public origin, https://host[:port], as browsers reach it")
	org := fs.String("organization", "", "the slug of the Organization whose one Owner the token is for")
	reason := fs.String("reason", "", "why, 1 to 200 characters, kept in the installation's trail")
	fs.BoolVar(&f.breakGlass, "break-glass", false, "make the token although the Owner has a live token or a passkey")
	life := fs.Duration("life", 24*time.Hour, "how long the token lives: from 24h to 168h")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		return fail(errOut, "server: will not run", errNoOwnerTokenFlag)
	}
	switch {
	case f.urlFile == "" || f.login == "":
		return fail(errOut, "server: will not run", errNoOwnerTokenFlag)
	case a.keyringFile == "" || a.keyRef == "":
		return fail(errOut, "server: will not run", errNoKeyService)
	case a.origin == "":
		return fail(errOut, "server: will not run", errNoOrigin)
	case *org == "" || *reason == "":
		return fail(errOut, "server: will not run", errNoOwnerTokenFlag)
	}
	text, err := issueOwnerToken(ctx, a, f, w, *org, *reason, *life, errOut)
	if err != nil {
		return fail(errOut, "server: no token was issued", err)
	}
	if _, err = fmt.Fprintln(out, text); err != nil {
		return 1
	}
	return 0
}

// ownerTokenFlags are the flags only this command has: the owner login and its address, and the host's word for a break-glass token.
type ownerTokenFlags struct {
	urlFile, login string
	breakGlass     bool
}

func issueOwnerToken(ctx context.Context, a serveArgs, f ownerTokenFlags, w wiring, org, reason string, life time.Duration, errOut io.Writer) (string, error) {
	h, closeHost, err := openHost(ctx, a, f.urlFile, f.login, w, errOut)
	if err != nil {
		return "", err
	}
	defer closeHost()
	o, err := h.cell.GetBySlug(ctx, org)
	if err != nil {
		return "", err
	}
	return h.ids.IssueOwnerToken(ctx, o.ID(), reason, life, f.breakGlass)
}

// hostParts are what a host command that runs as the owner login works with: the cell on the owner login's pool, the identity part
// and the operators' part on Organizations, built as the server builds them.
type hostParts struct {
	cell *admin.Cell
	ids  *access.Service
	orgs *orgs.Service
}

// openHost opens the database as the owner login, from the file of its address, and builds the parts a host command needs. It
// refuses any other login (data.OpenOwner). closeHost closes the pool.
func openHost(ctx context.Context, a serveArgs, urlFile, login string, w wiring, errOut io.Writer) (h hostParts, closeHost func(), err error) {
	url, err := readSecret(urlFile)
	if err != nil {
		return hostParts{}, nil, err
	}
	pool, err := data.OpenOwner(ctx, data.Config{URL: string(url), Name: "launchway-host-owner"}, login)
	clear(url)
	if err != nil {
		return hostParts{}, nil, fmt.Errorf("open the database: %w", err)
	}
	if h, err = hostPartsOn(ctx, pool, a, w, errOut); err != nil {
		pool.Close()
		return hostParts{}, nil, err
	}
	return h, pool.Close, nil
}

// hostPartsOn builds the parts a host command works with on a pool that is open (the owner login's, for a command). The pool is the
// caller's to close.
func hostPartsOn(ctx context.Context, pool *data.Pool, a serveArgs, w wiring, errOut io.Writer) (h hostParts, err error) {
	clk := w.clock
	if clk == nil {
		clk = clock.Real()
	}
	log := slog.New(observe.Scrub(slog.NewJSONHandler(errOut, nil)))
	set, err := module.Load(modules(nil, "", "")...)
	if err != nil {
		return hostParts{}, fmt.Errorf("the modules: %w", err)
	}
	if _, err = pool.CheckSchema(ctx, sourcesOf(set)...); err != nil {
		return hostParts{}, fmt.Errorf("the schema: %w", err)
	}
	keys, err := keyService(log, clk, a)
	if err != nil {
		return hostParts{}, err
	}
	h.cell, err = admin.New(admin.Config{Name: a.cell, Pool: pool, Clock: clk, Participants: participants(keys, &lateBlob{})})
	if err != nil {
		return hostParts{}, fmt.Errorf("the cell: %w", err)
	}
	_, rec, _, err := ledger(ctx, log, clk, h.cell, set)
	if err != nil {
		return hostParts{}, err
	}
	h.ids, err = identity(log, clk, a, h.cell, keys, wait.Real(), identityParts{rec: rec})
	if err != nil {
		return hostParts{}, err
	}
	profiles, err := profile.New(keys)
	if err != nil {
		return hostParts{}, err
	}
	h.orgs, err = orgs.New(orgs.Config{Cell: h.cell, Keys: keys, Profiles: profiles, Access: h.ids, Recorder: rec, Origin: a.origin, Logger: log})
	if err != nil {
		return hostParts{}, fmt.Errorf("the Organizations: %w", err)
	}
	return h, nil
}
