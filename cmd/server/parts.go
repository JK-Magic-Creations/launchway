package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// Why the parts cannot start or are not ready. Each names the part.
var (
	// errKeyService: the key service cannot wrap and unwrap a key under the reference the server wraps new keys with.
	errKeyService = errors.New("server: the key service does not wrap and unwrap a key under -key-ref")
	// errStore: a blob store failed its self-check.
	errStore = errors.New("server: the blob store failed its self-check")
	// errBlobLate: the blob part's participant of deletion was asked before the part was made (compose makes it before the queue
	// starts, so a sweep can never meet this).
	errBlobLate = errors.New("server: the blob part is not made yet")
)

// lateBlob is the blob part's participant of deletion. The cell is made with its participants, and the blob part is made with the
// cell, so the cell is given this, which the part is put in when it is made.
type lateBlob struct {
	mu  sync.Mutex
	svc *blob.Service
}

func (*lateBlob) Name() string { return blob.ParticipantName }

func (l *lateBlob) inner() (tenancy.Participant, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.svc == nil {
		return nil, errBlobLate
	}
	return l.svc.DeletionParticipant(), nil
}

func (l *lateBlob) Refuse(ctx context.Context, scope tenancy.Scope) error {
	p, err := l.inner()
	if err != nil {
		return err
	}
	return p.Refuse(ctx, scope)
}

func (l *lateBlob) Erase(ctx context.Context, e *tenancy.Erasure) (bool, error) {
	p, err := l.inner()
	if err != nil {
		return false, err
	}
	return p.Erase(ctx, e)
}

func (l *lateBlob) set(svc *blob.Service) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.svc = svc
}

// forward hands the blob part the job queue, which is made after it (the queue needs the registry the part fills).
type forward struct {
	mu sync.Mutex
	q  *jobs.Queue
	// late is the queue as the modules are given it: they start before the queue exists.
	late *jobs.Late
}

func (f *forward) Enqueue(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind string, payload any, opts ...jobs.Option) (jobs.JobID, error) {
	f.mu.Lock()
	q := f.q
	f.mu.Unlock()
	if q == nil {
		return jobs.JobID{}, errBlobLate
	}
	return q.Enqueue(ctx, tx, scope, kind, payload, opts...)
}

// queueUp gives the blob part and the modules the queue once it is made, and checks the stores the blob part holds.
func queueUp(ctx context.Context, log *slog.Logger, f *forward, l *lateBlob, q *jobs.Queue, svc *blob.Service) error {
	if err := f.set(q); err != nil {
		return err
	}
	l.set(svc)
	return checkStores(ctx, log, svc)
}

// set gives the blob part and the modules the queue, once it is made.
func (f *forward) set(q *jobs.Queue) error {
	f.mu.Lock()
	f.q = q
	f.mu.Unlock()
	return f.late.Set(q)
}

// checkKeys wraps a fresh key under ref and unwraps it: the key service has the key the server wraps new keys with, and answers.
func checkKeys(ctx context.Context, p crypt.KeyProvider, ref crypt.KeyRef) error {
	probe := make([]byte, 32)
	if _, err := rand.Read(probe); err != nil {
		return err
	}
	defer clear(probe)
	bound := []byte("launchway-server-key-check")
	wrapped, err := p.Wrap(ctx, ref, probe, bound)
	if err != nil {
		return fmt.Errorf("%w: wrap: %w", errKeyService, err)
	}
	back, err := p.Unwrap(ctx, ref, wrapped, bound)
	if err != nil {
		return fmt.Errorf("%w: unwrap: %w", errKeyService, err)
	}
	defer clear(back)
	if !bytes.Equal(back, probe) {
		return fmt.Errorf("%w: the key unwrapped is not the key wrapped", errKeyService)
	}
	return nil
}

// checkStores runs the self-check of every blob store and refuses the start when one fails, naming what it did wrong.
func checkStores(ctx context.Context, log *slog.Logger, svc *blob.Service) error {
	reports, err := svc.CheckStores(ctx)
	if err != nil {
		return fmt.Errorf("the blob stores' self-check: %w", err)
	}
	for _, r := range reports {
		if !r.Passed {
			return fmt.Errorf("%w: %s: %s", errStore, r.ID, strings.Join(r.Failures, "; "))
		}
		for _, n := range r.Notes {
			log.LogAttrs(ctx, slog.LevelInfo, "blob store self-check note", slog.String("store", r.ID), slog.String("note", n))
		}
	}
	return nil
}

// storesPassed is the readiness of the blob stores: each passed its self-check.
func storesPassed(svc *blob.Service) func(context.Context) error {
	return func(context.Context) error {
		for _, r := range svc.StoreReports() {
			if !r.Passed {
				return fmt.Errorf("%w: %s", errStore, r.ID)
			}
		}
		return nil
	}
}

// schemaWatch checks the schema against the build, the kernel's migrations and every module's, and logs what is not exactly the
// build's (migrations ahead, schemas left behind, removing migrations waiting) once each time that changes: at the start, and when the readiness check
// finds the next rollout's migrations applied.
type schemaWatch struct {
	pool *data.Pool
	log  *slog.Logger
	// sources are the modules' migrations (sourcesOf); the kernel's are always checked.
	sources []data.Source
	mu      sync.Mutex
	last    string
}

// read is the check of the schema, the modules' migrations included, without the log.
func (s *schemaWatch) read(ctx context.Context) (data.SchemaState, error) {
	return s.pool.CheckSchema(ctx, s.sources...)
}

func (s *schemaWatch) check(ctx context.Context) (data.SchemaState, error) {
	state, err := s.read(ctx)
	if err != nil {
		return state, err
	}
	if len(state.Ahead) == 0 && len(state.Waiting) == 0 && len(state.Left) == 0 {
		return state, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if text := state.String(); text != s.last {
		s.last = text
		s.log.LogAttrs(ctx, slog.LevelWarn, "the schema is not exactly this build's", slog.String("schema", text))
	}
	return state, nil
}

// readyChecks are the checks of readiness, the database first: the server is ready when both logins answer, the schema fits the
// build, the key service wraps and unwraps, and every blob store passed its self-check at the start.
func readyChecks(pool, erase *data.Pool, schema *schemaWatch, p *parts) []api.ReadyCheck {
	return append([]api.ReadyCheck{
		{Name: "database", Check: pool.Ping},
		{Name: "erase-database", Check: erase.Ping},
		{Name: "schema", Check: func(ctx context.Context) error {
			_, err := schema.check(ctx)
			return err
		}},
		{Name: "key-service", Check: func(ctx context.Context) error { return checkKeys(ctx, p.ring, p.keyRef) }},
		{Name: "blob-stores", Check: storesPassed(p.blob)},
	}, p.started.Ready()...)
}

// leftoverListed is how many left-over values a log line or a line of -check names; the count says how many there are.
const leftoverListed = 20

// leftoverBudget is the time the search for left-over values has, at the start and in -check, whatever the size of the trail: it
// reads the installation's trail a page at a time, and a cell whose operator wrote a great many values may not finish. It is
// advisory: a search that does not finish, or fails, is reported as incomplete, and the server starts and -check passes.
const leftoverBudget = 10 * time.Second

// leftoverSettings searches for the values Organizations hold for settings this build does not declare, within the budget, and
// names them: how many, then the first leftoverListed as organization-id module.name. The operator clears one with the cell's
// ClearModuleSetting. A search that did not finish returns what it had found and the reason.
func leftoverSettings(ctx context.Context, cell *admin.Cell, budget time.Duration) (count int, named string, incomplete error) {
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	scan, err := cell.LeftoverSettings(ctx)
	left := scan.Found
	names := make([]string, 0, min(len(left), leftoverListed))
	for _, l := range left[:min(len(left), leftoverListed)] {
		names = append(names, fmt.Sprintf("%s %s.%s", l.Org, l.Module, l.Name))
	}
	if len(left) > leftoverListed {
		names = append(names, fmt.Sprintf("and %d more", len(left)-leftoverListed))
	}
	return len(left), strings.Join(names, ", "), err
}

// warnLeftoverSettings logs, once at the start, the values Organizations hold for settings this build does not declare (a module
// that left the build, a setting it dropped), or that the search for them did not finish. Nothing reads them, and the search is
// advisory: whatever it finds, or does not, the server starts.
func warnLeftoverSettings(ctx context.Context, log *slog.Logger, cell *admin.Cell, budget time.Duration) {
	n, named, err := leftoverSettings(ctx, cell, budget)
	switch {
	case err != nil:
		log.LogAttrs(ctx, slog.LevelWarn, "the search for values left over from settings this build does not declare is incomplete; the server starts",
			slog.Int("found", n), slog.String("settings", named), slog.Duration("budget", budget), slog.Any("error", err))
	case n > 0:
		log.LogAttrs(ctx, slog.LevelWarn, "Organizations hold values for settings this build does not declare; the operator clears them", slog.Int("count", n), slog.String("settings", named))
	}
}

// settingsLine is the line of -check about the values left over (see leftoverSettings). They are for the operator to look at, and
// neither they nor a search that does not finish fail the check.
func settingsLine(ctx context.Context, cell *admin.Cell, budget time.Duration) string {
	n, named, err := leftoverSettings(ctx, cell, budget)
	switch {
	case err != nil:
		why := "the database could not be read"
		if errors.Is(err, context.DeadlineExceeded) {
			why = "its time ran out"
		}
		return fmt.Sprintf("settings: scan incomplete (%s), %d values left over from settings this build does not declare found so far: %s", why, n, named)
	case n == 0:
		return "settings: no value left over from a setting this build does not declare"
	default:
		return fmt.Sprintf("settings: %d values left over from settings this build does not declare, to clear: %s", n, named)
	}
}

// report is the answer of -check: the schema, then each check of readiness, one line each. It fails when one fails.
func report(ctx context.Context, out io.Writer, state data.SchemaState, p *parts, budget time.Duration, checks []api.ReadyCheck) error {
	lines := []string{"schema: " + state.String()}
	line, failed := operatorsLine(ctx, p.access)
	lines = append(lines, line)
	line, err := noticesLine(ctx, p.access)
	lines, failed = append(lines, line), errors.Join(failed, err)
	lines = append(lines, settingsLine(ctx, p.cell, budget), versionsLine(ctx, p.cell, budget))
	switch h, err := p.rec.CheckHorizon(ctx); {
	case err == nil || errors.Is(err, records.ErrHorizon):
		lines = append(lines, fmt.Sprintf("ledger: months ahead end %s (%s), warn %t", h.End.UTC().Format(time.DateOnly), h.Table, h.Warn))
		failed = errors.Join(failed, err)
	default:
		lines = append(lines, "FAILED ledger")
		failed = errors.Join(failed, fmt.Errorf("ledger: %w", err))
	}
	for _, c := range checks {
		if err := c.Check(ctx); err != nil {
			failed = errors.Join(failed, fmt.Errorf("%s: %w", c.Name, err))
			lines = append(lines, "FAILED "+c.Name)
			continue
		}
		lines = append(lines, "ok "+c.Name)
	}
	if _, err := io.WriteString(out, strings.Join(lines, "\n")+"\n"); err != nil {
		return err
	}
	return failed
}

// jobsLog is the job queue's observer: what the queue could not do, a schedule that ran late and handlers that ignore their
// cancellation go to the log. The trips to the database are told to the wiring's round, for a test that waits for them.
type jobsLog struct {
	log   *slog.Logger
	round func(string)
	// missing says when to tell what jobs wait for a server that has it; nil tells every time.
	missing *missingNeeds
}

func (j jobsLog) Round(name string) {
	if j.round != nil {
		j.round(name)
	}
}
func (jobsLog) Claimed(string, time.Duration)                   {}
func (jobsLog) Finished(string, operate.Outcome, time.Duration) {}
func (jobsLog) Backlog(int64, time.Duration, int64)             {}

func (j jobsLog) Error(op string, err error) {
	j.log.LogAttrs(context.Background(), slog.LevelError, "job queue", slog.String("op", op), slog.Any("error", err))
}

// Counts tells the operator what ready jobs wait for that no running server has, in words that say what to do.
func (j jobsLog) Counts(v operate.View) {
	for _, u := range v.Unserved {
		if !j.missing.due(u) {
			continue
		}
		j.log.LogAttrs(context.Background(), slog.LevelWarn, needWords(u.Need), slog.String("needs", u.Need), slog.Int64("organizations", u.Organizations), slog.Duration("for", u.For))
	}
}

// needWords says what is missing and what to do about it.
func needWords(need string) string {
	if need == git.NeedsRepositories {
		return "jobs wait for a server that has the Git repositories, and none that is running has them: new repositories are not made and pushes are not followed. The jobs keep all their attempts and run once one has them. Start the server with the Git transport (-git-listen), or read its log if it runs: it takes these jobs once it has verified its storage"
	}
	return "jobs wait for a server that has what they need, and none that is running has it. The jobs keep all their attempts and run once one has it"
}

const (
	// missingAfter is how long a need goes unserved before it is told: a server that is replaced is away for less.
	missingAfter = time.Minute
	// missingEvery is how often it is told again.
	missingEvery = 10 * time.Minute
)

// missingNeeds remembers when each need was last told. The queue tells the counts from one task, so nothing guards it.
type missingNeeds struct {
	clock clock.Clock
	told  map[string]time.Time
}

func (m *missingNeeds) due(u operate.Unserved) bool {
	if m == nil {
		return true
	}
	if u.For < missingAfter {
		return false
	}
	now := m.clock.Now()
	// A need that was served and is missing again is told at once: what was told before began is of another time.
	if last, ok := m.told[u.Need]; ok && last.After(now.Add(-min(missingEvery, u.For))) {
		return false
	}
	if m.told == nil {
		m.told = map[string]time.Time{}
	}
	m.told[u.Need] = now
	return true
}

func (j jobsLog) Late(name string, late time.Duration, reason string) {
	j.log.LogAttrs(context.Background(), slog.LevelWarn, "schedule ran late", slog.String("schedule", name), slog.Duration("late", late), slog.String("reason", reason))
}

func (j jobsLog) Leaked(kind string, running int) {
	j.log.LogAttrs(context.Background(), slog.LevelWarn, "job handlers ignore their cancellation", slog.String("kind", kind), slog.Int("running", running))
}
