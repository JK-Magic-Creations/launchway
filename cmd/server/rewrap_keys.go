package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// rewrapKeys is the host's command that wraps every key of the installation and of the cell's Organizations under the key
// -key-ref, and then looks at every key the database holds, in every cell. It runs with a keyring that holds the new
// key-encryption key and the old ones, and it can be run again. It says that an old key may leave the keyring only when it
// found nothing to move and nothing left: a server still on the old -key-ref can make new keys under it until it is restarted.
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
	ids, at, done, err := onHost(ctx, *a, w, errOut)
	if err != nil {
		return fail(errOut, "server: no key was moved", err)
	}
	defer done()
	if err = ids.RewrapStarted(ctx, a.keyRef); err != nil {
		return fail(errOut, "server: no key was moved", err)
	}
	var failed []error
	organizations := 0
	if err = eachOrganization(ctx, at.Cell, func(o tenancy.Organization) error {
		n, merr := moveKeys(ctx, at.keys, o)
		organizations += n
		return merr
	}); err != nil {
		failed = append(failed, err)
	}
	installation, err := ids.RewrapDirectory(ctx, a.keyRef, organizations)
	if err != nil {
		failed = append(failed, fmt.Errorf("the keys of the installation: %w", err))
	}
	left, err := keysLeft(ctx, ids, at, a.keyRef)
	if err != nil {
		failed = append(failed, err)
	}
	why := errors.Join(failed...)
	if why != nil {
		fail(errOut, "server: the rewrap of keys failed", why)
	}
	said, code := rewrapReport(a.keyRef, installation, organizations, left, why != nil)
	to := out
	if code != 0 {
		to = errOut
	}
	if _, err = fmt.Fprint(to, said+orderNote); err != nil {
		return 1
	}
	return code
}

// orderNote ends every report: the order of the steps is what keeps running servers serving.
const orderNote = "Load both keys on every server first: the order is in the guide Back up and restore, under Changing the root key.\n"

// rewrapReport is what a run says and ends with.
func rewrapReport(ref string, installation, organizations int, left []string, failed bool) (string, int) {
	moved := fmt.Sprintf("Keys moved under %s: %d of the installation, %d of Organizations.\n", ref, installation, organizations)
	switch {
	case failed || len(left) > 0:
		said := "server: not every key is under " + ref + ": keep every old key in the keyring.\n" + moved
		if len(left) > 0 {
			said += "Still under another key: " + strings.Join(left, "; ") + ". Run the command with -cell for each cell named.\n"
		}
		return said, 1
	case installation+organizations > 0:
		return moved + "Do not take the old key out yet: restart every server with -key-ref=" + ref + ", then run this command again.\n", 0
	}
	return "No key had to be moved: every key the database holds is under " + ref + " and opens.\n" +
		"Once every server has been restarted with -key-ref=" + ref + ", the old key may leave the keyring of the servers.\n" +
		"A backup made before the change opens only with the old key: keep that key, away from the servers, until the last such backup has expired.\n", 0
}

// eachOrganization runs do for every Organization of the cell, going on past one it fails for, and returns every failure. One
// that is being deleted or is deleted has no key that is still needed.
func eachOrganization(ctx context.Context, cell *admin.Cell, do func(tenancy.Organization) error) error {
	var failed []error
	for after := uuid.Nil; ; {
		page, err := cell.Walk(ctx, after, 0)
		if err != nil {
			return errors.Join(append(failed, fmt.Errorf("list the Organizations: %w", err))...)
		}
		for _, o := range page.Items {
			if err = do(o); err != nil && !errors.Is(err, tenancy.ErrGone) && !errors.Is(err, tenancy.ErrNotFound) {
				failed = append(failed, fmt.Errorf("organization %s (%s): %w", o.Slug(), o.ID(), err))
			}
		}
		if after = page.Next; after == uuid.Nil {
			return errors.Join(failed...)
		}
	}
}

// moveKeys moves the keys of one Organization, a suspended one too.
func moveKeys(ctx context.Context, keys *crypt.Service, o tenancy.Organization) (int, error) {
	scope := admin.OrgScope(o)
	return keys.RewrapThrough(ctx, scope, func(ctx context.Context, fn func(ctx context.Context, tx tenancy.Tx) error) error {
		return admin.Operate(ctx, scope, tenancy.Options{}, fn)
	})
}

// keysLeft says where keys that are not under ref are: the installation's own, and by cell those of Organizations.
func keysLeft(ctx context.Context, ids *access.Service, at hostCell, ref string) (left []string, err error) {
	var failed []error
	n, err := ids.DirectoryKeysLeft(ctx, ref)
	if err != nil {
		failed = append(failed, fmt.Errorf("look at the keys of the installation: %w", err))
	}
	if n > 0 {
		left = append(left, fmt.Sprintf("%d of the installation", n))
	}
	names, err := at.HomeCells(ctx)
	if err != nil {
		return left, errors.Join(append(failed, fmt.Errorf("list the cells: %w", err))...)
	}
	for _, name := range names {
		cell, cerr := at.named(name)
		if cerr != nil {
			failed = append(failed, fmt.Errorf("cell %s: %w", name, cerr))
			continue
		}
		total := 0
		if err = eachOrganization(ctx, cell, func(o tenancy.Organization) error {
			n, lerr := at.keys.Left(ctx, admin.OrgScope(o), crypt.KeyRef(ref))
			total += n
			return lerr
		}); err != nil {
			failed = append(failed, fmt.Errorf("cell %s: %w", name, err))
		}
		if total > 0 {
			left = append(left, fmt.Sprintf("%d of Organizations of cell %s", total, name))
		}
	}
	return left, errors.Join(failed...)
}
