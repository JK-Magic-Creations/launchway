package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// errNoBranchRightsFlag: the report needs the database and nothing else.
var errNoBranchRightsFlag = errors.New("usage: server branch-rights-report -database-url-file file [-cell name]")

// branchRightsReport is the host's command that says, before or after the upgrade to the build in which developers push, whom and what it
// changes: the tokens, service accounts and agents that gain a right, the deploy keys that lose the default branch, and the refs that
// only maintainers and Owners may then push because they may use the secrets of a pipeline; and the pipelines that kept a credential when
// their address changed. It only reads, needs no key and no other file, and does not ask whether the schema is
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
			found, ferr := branchRightsOf(ctx, admin.OrgScope(o), clk.Now())
			switch {
			case errors.Is(ferr, tenancy.ErrGone), errors.Is(ferr, tenancy.ErrNotFound): // being deleted
				continue
			case ferr != nil:
				return fmt.Errorf("organization %s: %w", o.ID(), ferr)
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
		holders, herr := access.BranchHolders(ctx, tx, org, now)
		if herr != nil {
			return herr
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
		open, rerr := secretRefLines(ctx, tx, org)
		if rerr != nil {
			return rerr
		}
		moved, merr := movedCredentialLines(ctx, tx, scope, now)
		lines = append(append(lines, open...), moved...)
		return merr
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

// movedCredentialLines names the pipelines whose address was changed after their credential was named. From this build on such a change takes
// the credential off; one made before kept it, so it is sent to an address that nobody named it for.
func movedCredentialLines(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, now time.Time) ([]string, error) {
	var lines []string
	found, err := pipelines.CredentialPipelines(ctx, tx, scope.Organization().ID())
	if err != nil {
		return nil, err
	}
	for _, p := range found {
		last, lerr := lastPlaceChange(ctx, tx, scope, p, now)
		if lerr != nil {
			return nil, lerr
		}
		if last == "repository_url" {
			lines = append(lines, fmt.Sprintf("credential-kept-after-move pipeline=%s", p.ID))
		}
	}
	return lines, nil
}

// lastPlaceChange is which of the address and the credential of a pipeline the ledger says changed last, or nothing when neither did. It reads
// back to when the pipeline was made, some months at a time.
func lastPlaceChange(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, p pipelines.CredentialPipeline, now time.Time) (string, error) {
	const months = 6
	for until := now.AddDate(0, 0, 1); until.After(p.CreatedAt); until = until.AddDate(0, -months, 0) {
		q := records.Query{Target: p.ID, From: until.AddDate(0, -months, 0), Until: until, Limit: records.MaxPageSize}
		for {
			page, err := records.Read(ctx, tx, scope, q)
			if err != nil {
				return "", err
			}
			for _, row := range page.Rows {
				var facts struct {
					Field string `json:"field"`
				}
				if row.Kind != pipelines.KindChanged {
					continue
				}
				if err = json.Unmarshal(row.Facts, &facts); err != nil {
					return "", err
				}
				if facts.Field == "repository_url" || facts.Field == "credential" {
					return facts.Field, nil
				}
			}
			if page.Next == nil {
				break
			}
			q.After = page.Next
		}
	}
	return "", nil
}
