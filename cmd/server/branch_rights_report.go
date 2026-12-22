package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// errNoBranchRightsFlag: the report needs the database and nothing else.
var errNoBranchRightsFlag = errors.New("usage: server branch-rights-report -database-url-file file [-cell name]")

// branchRightsReport is the host's command that says, before or after the upgrade to the build in which developers push, whom and what it
// changes: the tokens, service accounts and agents that gain a right, the deploy keys that lose the default branch, and the refs that
// only maintainers and Owners may then push because they may use the secrets of a pipeline. It only reads, needs no key and no other file, and does not ask whether the schema is
// this build's, because it is for the time before the upgrade: every table and column it reads is there in the build before. It prints ids
// and roles, one line each, and no name a person chose. A line starts with a word that is stable, so that it can be counted.
func branchRightsReport(ctx context.Context, args []string, out, errOut io.Writer, w wiring) int {
	fs := flag.NewFlagSet("branch-rights-report", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	cell := fs.String("cell", "main", "the name of this cell")
	file := fs.String("database-url-file", "", "a file that holds the database address as the application login")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || *file == "" {
		return fail(errOut, "server: will not run", errNoBranchRightsFlag)
	}
	if err := reportBranchRights(ctx, *cell, *file, out, w); err != nil {
		return fail(errOut, "server: the report is not complete", err)
	}
	return 0
}

func reportBranchRights(ctx context.Context, name, file string, out io.Writer, w wiring) error {
	clk := w.clock
	if clk == nil {
		clk = clock.Real()
	}
	url, err := readSecret(file)
	if err != nil {
		return err
	}
	pool, err := data.Open(ctx, data.Config{URL: string(url), Name: "launchway-branch-rights"})
	clear(url)
	if err != nil {
		return fmt.Errorf("open the database: %w", err)
	}
	defer pool.Close()
	cell, err := admin.New(admin.Config{Name: name, Pool: pool, Clock: clk})
	if err != nil {
		return fmt.Errorf("the cell: %w", err)
	}
	looked, lines := 0, 0
	for after := uuid.Nil; ; {
		page, err := cell.Walk(ctx, after, resweepPage)
		if err != nil {
			return fmt.Errorf("list the Organizations: %w", err)
		}
		for _, o := range page.Items {
			found, err := branchRightsOf(ctx, admin.OrgScope(o), clk.Now())
			switch {
			case errors.Is(err, tenancy.ErrGone), errors.Is(err, tenancy.ErrNotFound): // being deleted
				continue
			case err != nil:
				return fmt.Errorf("organization %s: %w", o.ID(), err)
			}
			looked, lines = looked+1, lines+len(found)
			for _, line := range found {
				if _, err = fmt.Fprintf(out, "%s organization=%s\n", line, o.ID()); err != nil {
					return err
				}
			}
		}
		if page.Next == uuid.Nil {
			_, err = fmt.Fprintf(out, "looked at %d Organizations, %d lines\n", looked, lines)
			return err
		}
		after = page.Next
	}
}

// branchRightsOf are the lines of one Organization, read in one read-only transaction.
func branchRightsOf(ctx context.Context, scope tenancy.Scope, now time.Time) (lines []string, err error) {
	org := scope.Organization().ID()
	err = tenancy.InOrg(ctx, scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		lines = nil
		holders, err := access.BranchHolders(ctx, tx, org, now)
		if err != nil {
			return err
		}
		for _, h := range holders {
			switch {
			case h.Kind == "deploy_key":
				lines = append(lines, fmt.Sprintf("loses-default-branch deploy_key=%s", h.ID))
			case h.Role == access.RoleMaintainer:
				lines = append(lines, fmt.Sprintf("gains-default-branch %s=%s role=%s", h.Kind, h.ID, h.Role))
			default:
				lines = append(lines, fmt.Sprintf("gains-push %s=%s role=%s", h.Kind, h.ID, h.Role))
			}
		}
		open, err := secretRefLines(ctx, tx, org)
		lines = append(lines, open...)
		return err
	})
	return lines, err
}

// secretRefLines names the refs of pipelines, besides the default branch, that a maintainer or an Owner alone may make and move from this build
// on, because whoever may can use the secrets. Whatever pushes them today and is neither, a deploy key say, is refused after the upgrade.
func secretRefLines(ctx context.Context, tx tenancy.Tx, org uuid.UUID) ([]string, error) {
	var lines []string
	found, err := pipelines.SecretRefPipelines(ctx, tx, org)
	for _, p := range found {
		for _, pattern := range p.Refs {
			lines = append(lines, fmt.Sprintf("needs-maintainer pipeline=%s repository=%s ref=%q", p.ID, p.Repository, pattern))
		}
	}
	return lines, err
}
