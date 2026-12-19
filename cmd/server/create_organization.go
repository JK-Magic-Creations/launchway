package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"
)

// errNoCreateOrganizationFlag: an Organization is made as the owner login, with a slug, a name and a reason.
var errNoCreateOrganizationFlag = errors.New("server: create-organization needs -owner-database-url-file, -owner-login, -keyring-file, -key-ref, " +
	"-public-origin, -slug, -name and -reason (at most 200 characters); -no-token leaves out the Owner's token")

// createOrganization is the host's command that makes an Organization and its first Owner with no browser: the way to a first run
// that a script drives. It does what an operator's creation does (the same steps: the row and the trail, the notice for the
// Organization's ledger, its keys and its name), and in place of the invitation that only a browser can accept it makes the Owner as
// a person with no sign-in method yet, and prints the Owner's token once (the one owner-token makes, named bootstrap, which lives 24
// hours unless -life says up to 7 days), unless -no-token says the host wants none. It is run as the owner login and refuses any other
// (the same handling as owner-token); the database takes a member made by the host and a token made by the host from the owner login
// alone, so the server's own login cannot do either by any flaw. The reason is kept in the installation's trail.
func createOrganization(ctx context.Context, args []string, out, errOut io.Writer, w wiring) int {
	fs := flag.NewFlagSet("create-organization", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var a serveArgs
	fs.StringVar(&a.cell, "cell", "main", "the name of this cell")
	var f ownerTokenFlags
	fs.StringVar(&f.urlFile, "owner-database-url-file", "", "a file that holds the database address as the owner login")
	fs.StringVar(&f.login, "owner-login", "", "the owner login, which owns the kernel's schema")
	fs.StringVar(&a.keyringFile, "keyring-file", "", "a keyring file (readable by its owner only) that holds the key-encryption keys")
	fs.StringVar(&a.keyRef, "key-ref", "", "the reference of the key-encryption key that wraps new keys")
	fs.StringVar(&a.origin, "public-origin", "", "the installation's public origin, https://host[:port], as browsers reach it")
	slug := fs.String("slug", "", "the Organization's slug")
	name := fs.String("name", "", "the Organization's display name")
	reason := fs.String("reason", "", "why, 1 to 200 characters, kept in the installation's trail")
	noToken := fs.Bool("no-token", false, "make no token for the Owner")
	life := fs.Duration("life", 24*time.Hour, "how long the Owner's token lives: from 24h to 168h")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		return fail(errOut, "server: will not run", errNoCreateOrganizationFlag)
	}
	if err := checkCreateOrganizationFlags(a, f, *slug, *name, *reason); err != nil {
		return fail(errOut, "server: will not run", err)
	}
	h, closeHost, err := openHost(ctx, a, f.urlFile, f.login, w, errOut)
	if err != nil {
		return fail(errOut, "server: no Organization was made", err)
	}
	defer closeHost()
	text, err := makeHostOrganization(ctx, h, *slug, *name, *reason, *life, *noToken)
	if err != nil {
		return fail(errOut, "server: no Organization was made", err)
	}
	if _, err = fmt.Fprintf(errOut, "server: the Organization %s was made, with its Owner and no way for the Owner to sign in yet\n", *slug); err != nil {
		return 1
	}
	if text == "" {
		return 0
	}
	if _, err = fmt.Fprintln(out, text); err != nil {
		return 1
	}
	return 0
}

func makeHostOrganization(ctx context.Context, h hostParts, slug, name, reason string, life time.Duration, noToken bool) (string, error) {
	org, _, err := h.orgs.CreateByHost(ctx, slug, name, reason)
	if err != nil {
		return "", err
	}
	if noToken {
		return "", nil
	}
	text, err := h.ids.IssueOwnerToken(ctx, org.ID(), reason, life, false)
	if err != nil {
		return "", fmt.Errorf("the Organization %s and its Owner were made and the token was not (run owner-token): %w", slug, err)
	}
	return text, nil
}

// checkCreateOrganizationFlags says which flag the command lacks.
func checkCreateOrganizationFlags(a serveArgs, f ownerTokenFlags, slug, name, reason string) error {
	switch {
	case f.urlFile == "" || f.login == "":
		return errNoCreateOrganizationFlag
	case a.keyringFile == "" || a.keyRef == "":
		return errNoKeyService
	case a.origin == "":
		return errNoOrigin
	case slug == "" || name == "" || reason == "":
		return errNoCreateOrganizationFlag
	}
	return nil
}
