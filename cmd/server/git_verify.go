package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// The presence check: every repository the database lists on the platform's Git server must be on the root, as a directory that is a
// repository the server made. The records are behind the wall, so the walk goes through the Organizations of the cell in the order
// they were made (a page of a hundred at a time), and through each one's repositories in id order (a page of a thousand a
// transaction, each transaction the Organization's own and read-only), looking for each directory outside the transaction. It holds
// no more than one page of ids, so its memory does not grow with the installation, and it keeps its place (the Organization and the
// repository it is at) in the progress it logs, so a start that was cut can be read to see how far it got.
//
// The cost is one lookup of a directory for each repository and one short transaction for each thousand: for a million repositories
// a thousand transactions and a million lookups, which is minutes on a warm disk and not hours; the transport answers "storage not
// verified" until it is done.
const (
	censusOrgPage  = 100
	censusRepoPage = 1000
	// censusProgress is how often the walk says where it is.
	censusProgress = 10 * time.Second
	// censusNamed is how many missing repositories the log names; the count is complete.
	censusNamed = 5
	// censusGrace is how long a repository's record must have stood before its directory is looked for: a record made just before the
	// server stopped may still wait for the job that makes its directory, and that job runs only after the check. A repository made
	// after the walk began is never looked for; one made in the hour before is left to its job.
	censusGrace = time.Hour
	// defaultVerifyBudget is how long the check may run before the transport gives up on it.
	defaultVerifyBudget = 30 * time.Minute
)

// gitCensus is what the server gives the start check: the cell to walk, the bound on its time, and the clock and log it reports by.
type gitCensus struct {
	cell   *admin.Cell
	budget time.Duration
	clock  clock.Clock
	log    *slog.Logger
	// grace is how long a record must have stood before the check looks for its directory; zero is censusGrace.
	grace time.Duration
	// pacer gives the beat on which the search for leftovers looks again at what it found; nil is the machine's clock.
	pacer wait.Pacer
	// repoPage is how many repositories one transaction reads; zero is censusRepoPage (the tests make it small).
	repoPage int32
}

// presence is the check for the root whose directories exists looks for.
func (c *gitCensus) presence(exists func(org, repo uuid.UUID) (bool, error)) data.StoragePresence {
	return &presenceWalk{gitCensus: *c, exists: exists}
}

// presenceWalk is one run of the walk.
type presenceWalk struct {
	gitCensus
	exists func(org, repo uuid.UUID) (bool, error)
	// the progress of the run
	started, reported, cutoff time.Time
	orgs                      int64
	report                    data.PresenceReport
	named                     []string
}

// Check walks every Organization and reports how many repositories it looked for and how many were missing. It stops at the budget
// (Truncated), and at the end of ctx (an error).
func (p *presenceWalk) Check(ctx context.Context) (data.PresenceReport, error) {
	p.started = p.clock.Now()
	p.reported = p.started
	grace := p.grace
	if grace == 0 {
		grace = censusGrace
	}
	p.cutoff = p.started.Add(-grace)
	for after := uuid.Nil; ; {
		page, err := p.cell.Walk(ctx, after, censusOrgPage)
		if err != nil {
			return p.report, fmt.Errorf("list the Organizations: %w", err)
		}
		for _, o := range page.Items {
			if p.over() {
				return p.finish(ctx, true), nil
			}
			if !o.CreatedAt().Before(p.cutoff) {
				continue // made after the cutoff: it has no repository the check may look for
			}
			if err = p.organization(ctx, o); err != nil {
				return p.report, err
			}
		}
		if page.Next == uuid.Nil {
			return p.finish(ctx, false), nil
		}
		after = page.Next
	}
}

func (p *presenceWalk) page() int32 {
	if p.repoPage > 0 {
		return p.repoPage
	}
	return censusRepoPage
}

// over says the budget is spent.
func (p *presenceWalk) over() bool {
	return p.budget > 0 && p.clock.Since(p.started) >= p.budget
}

// organization looks for the repositories of one Organization, a page of ids a transaction.
func (p *presenceWalk) organization(ctx context.Context, o tenancy.Organization) error {
	p.orgs++
	for after := uuid.Nil; ; {
		var ids []uuid.UUID
		err := admin.Operate(ctx, admin.OrgScope(o), tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
			ids, err = gitmodule.PlatformRepositories(ctx, tx, o.ID(), after, p.cutoff, p.page())
			return err
		})
		if errors.Is(err, tenancy.ErrGone) {
			return nil // an Organization being deleted has no repositories to serve
		}
		if err != nil {
			return fmt.Errorf("read the repositories of %s: %w", o.ID(), err)
		}
		for _, id := range ids {
			if err = p.look(o.ID(), id); err != nil {
				return err
			}
		}
		p.progress(o.ID())
		if len(ids) < int(p.page()) || p.over() {
			return nil
		}
		after = ids[len(ids)-1]
	}
}

// look counts one repository, and names it when it is missing. A directory that is there and is not as the server made it is
// missing too: it cannot be served.
func (p *presenceWalk) look(org, repo uuid.UUID) error {
	p.report.Listed++
	ok, err := p.exists(org, repo)
	if err != nil && errors.Is(err, gitmodule.ErrDiskNotReady) {
		return err
	}
	if err != nil || !ok {
		p.report.Missing++
		if len(p.named) < censusNamed {
			p.named = append(p.named, org.String()+"/"+repo.String())
		}
	}
	return nil
}

func (p *presenceWalk) progress(at uuid.UUID) {
	if now := p.clock.Now(); now.Sub(p.reported) >= censusProgress {
		p.reported = now
		p.log.Info("the Git storage is being checked against the records", "organizations", p.orgs, "repositories", p.report.Listed,
			"missing", p.report.Missing, "at", at.String(), "elapsed", p.clock.Since(p.started).Round(time.Second).String())
	}
}

// finish logs the result and the time it took, and returns the report. A run cut at the budget says so, with how far it got.
func (p *presenceWalk) finish(ctx context.Context, truncated bool) data.PresenceReport {
	p.report.Truncated = truncated
	level := slog.LevelInfo
	if p.report.Missing > 0 || truncated {
		level = slog.LevelError
	}
	p.log.Log(ctx, level, "the Git storage was checked against the records", "organizations", p.orgs, "repositories", p.report.Listed,
		"missing", p.report.Missing, "first_missing", p.named, "truncated", truncated, "elapsed", p.clock.Since(p.started).Round(time.Millisecond).String())
	return p.report
}

// verifyGate holds back the transport until the storage is verified: until then, and for good if the check fails, every request is
// answered 503 with the reason and nothing is read from the root. The gate is open at once when there is no check to wait for.
type verifyGate struct {
	state atomic.Int32
	// settled is closed once the check has ended, either way; once closes it.
	settled chan struct{}
	once    sync.Once
}

const (
	gateChecking int32 = iota
	gateOpen
	gateFailed
)

func newVerifyGate(open bool) *verifyGate {
	g := &verifyGate{settled: make(chan struct{})}
	if open {
		g.open()
	}
	return g
}

func (g *verifyGate) open() {
	g.state.Store(gateOpen)
	g.settle()
}

func (g *verifyGate) settle() { g.once.Do(func() { close(g.settled) }) }

func (g *verifyGate) isOpen() bool { return g.state.Load() == gateOpen }

// fail closes the gate for good. The reason is the log's (the check logs its error), and what a client is told does not carry it.
func (g *verifyGate) fail() {
	g.state.Store(gateFailed)
	g.settle()
}

// wrap puts the gate before a handler.
func (g *verifyGate) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch g.state.Load() {
		case gateOpen:
			next.ServeHTTP(w, r)
		case gateFailed:
			w.Header().Set("Retry-After", "300")
			http.Error(w, "Storage not verified: the Git storage failed its check at start and serves nothing until an operator has looked at it and the server is started again.", http.StatusServiceUnavailable)
		default:
			w.Header().Set("Retry-After", "30")
			http.Error(w, "Storage not verified: the Git storage is being checked against the records and serves nothing until that is done.", http.StatusServiceUnavailable)
		}
	})
}
