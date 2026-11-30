package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// Run history (schema 72): how long finished runs are kept, the archive a run is moved to first, and the runs that are
// never pruned (see docs/guide/history.md). The statements are in internal/store/history.go.

const (
	// DefaultRunDays is how long a finished run is kept when nothing says otherwise.
	DefaultRunDays = 90
	// DefaultAuditDays is how long audit entries are kept when nothing says otherwise.
	DefaultAuditDays = 400
	// MaxHistoryDays bounds every retention setting.
	MaxHistoryDays = 3650
	minRunDays     = 7
	minAuditDays   = 30
)

// The values of the archive setting.
const (
	ArchiveAuto = "auto" // on when a blob store is configured
	ArchiveOn   = "on"
	ArchiveOff  = "off"
)

// HistoryPolicy is what the installation keeps of finished runs and of the audit trail.
type HistoryPolicy struct {
	// RunDays is how many days a finished run is kept, with its logs, events and test results.
	RunDays int `json:"run_days"`
	// Archive is auto, on or off; ArchiveActive says what it comes to on this server now.
	Archive       string `json:"archive"`
	ArchiveActive bool   `json:"archive_active"`
	// AuditDays is how many days audit entries are kept.
	AuditDays int `json:"audit_days"`
	// Pruning says whether anything is removed at all. It is on for a new installation; an installation that had
	// Sorties or audit entries before history came has it off until an administrator turns it on.
	Pruning bool `json:"pruning"`
	// Overrides are the Flights that keep their runs longer, with their days.
	Overrides []HistoryOverride `json:"overrides"`
	UpdatedAt int64             `json:"updated_at,omitempty"`
	UpdatedBy string            `json:"updated_by,omitempty"`
}

// HistoryOverride is a Flight that keeps its runs longer than the installation does.
type HistoryOverride struct {
	Project string `json:"project"`
	RunDays int    `json:"run_days"`
}

// HistoryChange is a change of the policy: of a Flight's override when Project is set (only RunDays, which may only be
// longer than the installation's; 0 removes the override), of the installation's otherwise. A field that is nil stays.
type HistoryChange struct {
	Project   string
	RunDays   *int
	Archive   *string
	AuditDays *int
	Pruning   *bool
}

func (e *Engine) archiveActive(setting string) bool {
	switch setting {
	case ArchiveOn:
		return e.arts.Store != nil
	case ArchiveOff:
		return false
	}
	return e.arts.Store != nil
}

// HistoryPolicy returns the policy.
func (e *Engine) HistoryPolicy(ctx context.Context) (HistoryPolicy, error) {
	if !e.knows(schemaHistory) {
		return HistoryPolicy{RunDays: DefaultRunDays, Archive: ArchiveOff, AuditDays: DefaultAuditDays, Overrides: []HistoryOverride{}}, nil
	}
	rows, err := store.HistoryPolicies(ctx, e.Database())
	if err != nil {
		return HistoryPolicy{}, err
	}
	p := HistoryPolicy{RunDays: DefaultRunDays, Archive: ArchiveAuto, AuditDays: DefaultAuditDays, Pruning: true, Overrides: []HistoryOverride{}}
	for _, r := range rows {
		if r.Project != "" {
			continue
		}
		if r.RunDays > 0 {
			p.RunDays = r.RunDays
		}
		if r.Archive != "" {
			p.Archive = r.Archive
		}
		if r.AuditDays > 0 {
			p.AuditDays = r.AuditDays
		}
		p.Pruning = r.Pruning
		p.UpdatedAt, p.UpdatedBy = r.UpdatedAt, r.UpdatedBy
	}
	for _, r := range rows {
		if r.Project != "" && r.RunDays > p.RunDays {
			p.Overrides = append(p.Overrides, HistoryOverride{Project: r.Project, RunDays: r.RunDays})
		}
	}
	p.ArchiveActive = e.archiveActive(p.Archive)
	return p, nil
}

func checkDays(name string, v *int, min int) error {
	if v != nil && *v != 0 && (*v < min || *v > MaxHistoryDays) {
		return fmt.Errorf("%w: %s is from %d to %d days (0 is the built-in default)", ErrInvalid, name, min, MaxHistoryDays)
	}
	return nil
}

// SetHistoryPolicy changes the policy and returns it as it is now.
func (e *Engine) SetHistoryPolicy(ctx context.Context, c HistoryChange, actor string) (HistoryPolicy, error) {
	if !e.knows(schemaHistory) {
		return HistoryPolicy{}, fmt.Errorf("%w: this database has not been brought to the schema that keeps run history", ErrConflict)
	}
	cur, err := e.HistoryPolicy(ctx)
	if err != nil {
		return cur, err
	}
	if err := checkDays("run_days", c.RunDays, minRunDays); err != nil {
		return cur, err
	}
	if err := checkDays("audit_days", c.AuditDays, minAuditDays); err != nil {
		return cur, err
	}
	now := e.now().UnixMilli()
	if c.Project != "" {
		if c.Archive != nil || c.AuditDays != nil || c.Pruning != nil || c.RunDays == nil {
			return cur, fmt.Errorf("%w: a Repository's override sets run_days only", ErrInvalid)
		}
		defer e.writeLock()()
		if *c.RunDays == 0 {
			err = store.HistoryPolicyDelete(ctx, e.Database(), c.Project)
		} else if *c.RunDays < cur.RunDays {
			return cur, fmt.Errorf("%w: a Repository can only keep its runs longer than the installation's %d days, not shorter", ErrInvalid, cur.RunDays)
		} else {
			err = store.HistoryPolicyPut(ctx, e.Database(), store.HistoryPolicyRow{Project: c.Project, RunDays: *c.RunDays, Pruning: true, UpdatedAt: now, UpdatedBy: actor})
		}
		if err != nil {
			return cur, err
		}
		return e.HistoryPolicy(ctx)
	}
	row := store.HistoryPolicyRow{RunDays: cur.RunDays, Archive: cur.Archive, AuditDays: cur.AuditDays, Pruning: cur.Pruning, UpdatedAt: now, UpdatedBy: actor}
	if c.Pruning != nil {
		row.Pruning = *c.Pruning
	}
	if c.RunDays != nil {
		row.RunDays = *c.RunDays
	}
	if c.AuditDays != nil {
		row.AuditDays = *c.AuditDays
	}
	if c.Archive != nil {
		if !slices.Contains([]string{ArchiveAuto, ArchiveOn, ArchiveOff}, *c.Archive) {
			return cur, fmt.Errorf("%w: archive is auto, on or off", ErrInvalid)
		}
		if *c.Archive == ArchiveOn && e.arts.Store == nil {
			return cur, fmt.Errorf("%w: no blob store is configured on this server, so there is nowhere to archive to", ErrConflict)
		}
		row.Archive = *c.Archive
	}
	defer e.writeLock()()
	if err := store.HistoryPolicyPut(ctx, e.Database(), row); err != nil {
		return cur, err
	}
	return e.HistoryPolicy(ctx)
}

// KeepRun pins a run (kept true) so that it is never pruned, or unpins it.
func (e *Engine) KeepRun(ctx context.Context, runID string, kept bool) error {
	if !e.knows(schemaHistory) {
		return fmt.Errorf("%w: this database has not been brought to the schema that keeps run history", ErrConflict)
	}
	defer e.writeLock()()
	ok, err := store.SetRunKept(ctx, e.Database(), runID, kept)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: run %s", ErrNotFound, runID)
	}
	return nil
}

// RunKept says whether a run is pinned.
func (e *Engine) RunKept(ctx context.Context, runID string) (bool, error) {
	if !e.knows(schemaHistory) {
		return false, nil
	}
	return store.RunKept(ctx, e.Database(), runID)
}

// ---- pruning ----

const (
	// historyBatch is how many Sorties one step of the pruning looks at.
	historyBatch = 25
	// historyBudget bounds one pass, so a first pass over years of Sorties is spread over many.
	historyBudget = 20 * time.Second
	// historyChunk is how many rows of a Sortie's logs, events or test results one statement removes: never a long lock.
	historyChunk = 2000
	// lookAgainProtected is how long a Sortie that something refers to is left alone before it is looked at again.
	lookAgainProtected = 7 * 24 * time.Hour
	// lookAgainFailed is the same for one that could not be archived (too large, or the store failed).
	lookAgainFailed = time.Hour
)

// historyBusy says, for each engine, which passes of the history work (pruning, chaining) are running.
var historyBusy sync.Map // pass key -> struct{}

type busyKey struct {
	e    *Engine
	pass string
}

// begin marks a pass as running and says whether it was not already.
func (e *Engine) begin(pass string) bool {
	_, loaded := historyBusy.LoadOrStore(busyKey{e, pass}, struct{}{})
	return !loaded
}

func (e *Engine) end(pass string) { historyBusy.Delete(busyKey{e, pass}) }

// leaderLock makes one server of several the one that does a pass of work. On PostgreSQL it takes a session lock that
// is held until release; a server that does not get it skips the pass. On SQLite there is one server.
func (e *Engine) leaderLock(ctx context.Context, key int64) (release func(), ok bool) {
	if !e.db.pg {
		return func() {}, true
	}
	conn, err := e.db.DB.Conn(ctx)
	if err != nil {
		return nil, false
	}
	if got, err := store.TryLeader(ctx, conn, key); err != nil || !got {
		conn.Close()
		return nil, false
	}
	return func() {
		_ = store.ReleaseLeader(context.WithoutCancel(ctx), conn, key)
		conn.Close()
	}, true
}

const (
	pruneLockKey = store.LockPrune
	chainLockKey = store.LockChain
)

// pruneStored is what the reaper does every minute to remove what has outlived its keeping: artifacts, then old
// Sorties and audit entries.
func (e *Engine) pruneStored(ctx context.Context) {
	e.pruneArtifacts()
	e.pruneHistory(ctx)
	e.chainAudit(ctx)
}

// pruneHistory removes finished Sorties past their retention (after archiving them, when that is on), then audit
// entries past theirs. It runs on the reaper's minute, off the reaper's own loop, one pass at a time, and only on the
// server that holds the pruning lock.
func (e *Engine) pruneHistory(ctx context.Context) {
	if !e.knows(schemaHistory) || !e.begin("prune") {
		return
	}
	e.bg.Add(1)
	go func() {
		defer e.bg.Done()
		defer e.end("prune")
		release, ok := e.leaderLock(ctx, pruneLockKey)
		if !ok {
			return
		}
		defer release()
		pctx, cancel := context.WithTimeout(ctx, 2*historyBudget)
		defer cancel()
		pol, err := e.HistoryPolicy(pctx)
		if err != nil || !pol.Pruning {
			return
		}
		if err := e.pruneRuns(pctx, pol); err != nil && ctx.Err() == nil {
			e.log.Warn("pruning old Flights; trying again later", "err", err)
		}
		if err := e.pruneAudit(pctx, pol); err != nil && ctx.Err() == nil {
			e.log.Warn("pruning old audit entries; trying again later", "err", err)
		}
	}()
}

// mayRemoveRuns says whether Sorties may be removed under the policy: not when they would be removed with no copy,
// unless the administrator set archive off.
func mayRemoveRuns(pol HistoryPolicy) bool { return pol.ArchiveActive || pol.Archive == ArchiveOff }

func (e *Engine) pruneRuns(ctx context.Context, pol HistoryPolicy) error {
	if !mayRemoveRuns(pol) {
		e.log.Warn("old Flights are not removed: archive is auto but there is no blob store to archive to; set archive off to remove them without a copy")
		return nil
	}
	oldest, err := store.OldestAudit(ctx, e.Database())
	if err != nil {
		return err
	}
	params := store.PruneParams{Now: e.now().UnixMilli(), DefaultDays: pol.RunDays}
	deadline := time.Now().Add(historyBudget)
	removed := 0
	for time.Now().Before(deadline) && ctx.Err() == nil {
		due, err := store.DueRuns(ctx, e.Database(), params, historyBatch)
		if err != nil {
			return err
		}
		for _, c := range due {
			if ctx.Err() != nil {
				break
			}
			done, err := e.pruneOne(ctx, c, pol, oldest)
			if err != nil {
				return err
			}
			if done {
				removed++
			}
		}
		if len(due) < historyBatch {
			break
		}
	}
	if removed > 0 {
		e.log.Info("pruned Flights past their retention", "sorties", removed, "days", pol.RunDays, "archived", pol.ArchiveActive)
	}
	return nil
}

// pruneOne archives one Sortie that is past its retention and removes it, or leaves it for later, and says whether it
// removed it.
func (e *Engine) pruneOne(ctx context.Context, c store.PruneCandidate, pol HistoryPolicy, auditOldest int64) (bool, error) {
	now := e.now().UnixMilli()
	later := func(d time.Duration) error {
		unlock := e.writeLock()
		defer unlock()
		return store.LookAgainAt(ctx, e.Database(), c.ID, now+d.Milliseconds())
	}
	prot, err := store.Protected(ctx, e.Database(), c.ID, c.CreatedAt, auditOldest, pol.ArchiveActive)
	if err != nil {
		return false, err
	}
	if prot {
		return false, later(lookAgainProtected)
	}
	if pol.ArchiveActive {
		if _, err := e.archiveRun(ctx, c.ID); err != nil {
			e.log.Warn("archiving a Flight before it is pruned; it is kept for now", "run", c.ID, "err", err)
			if errors.Is(err, ErrBundleTooLarge) {
				return false, later(lookAgainProtected)
			}
			return false, later(lookAgainFailed)
		}
	}
	unlock := e.writeLock()
	claimed, err := store.ClaimRun(ctx, e.Database(), c.ID, now)
	unlock()
	if err != nil || !claimed {
		return false, err
	}
	err = e.removeRun(ctx, c.ID)
	if errors.Is(err, errPinned) {
		e.log.Info("a Flight was kept while it was being pruned; what remains of it stays", "run", c.ID)
		return false, nil
	}
	return err == nil, err
}

var errPinned = errors.New("the Flight was kept")

// removeRun removes a claimed Sortie's rows: the big tables in chunks, each its own short write and each after a look
// at whether someone has kept the Sortie meanwhile, then the rest in one transaction.
func (e *Engine) removeRun(ctx context.Context, runID string) error {
	stop := func() error {
		kept, err := store.RunKept(ctx, e.Database(), runID)
		if err != nil {
			return err
		}
		if kept {
			unlock := e.writeLock()
			defer unlock()
			if err := store.ReleaseRun(ctx, e.Database(), runID); err != nil {
				return err
			}
			return errPinned
		}
		return nil
	}
	for _, table := range []string{"logs", "events", "test_cases"} {
		for {
			if err := stop(); err != nil {
				return err
			}
			unlock := e.writeLock()
			n, err := store.PruneChunk(ctx, e.Database(), table, runID, historyChunk)
			if err == nil {
				err = store.RenewClaim(ctx, e.Database(), runID, e.now().UnixMilli())
			}
			unlock()
			if err != nil {
				return fmt.Errorf("removing the %s of Flight %s: %w", table, runID, err)
			}
			if n < historyChunk {
				break
			}
			if err := ctx.Err(); err != nil {
				return err
			}
		}
	}
	if err := stop(); err != nil {
		return err
	}
	if err := func() error {
		unlock := e.writeLock()
		defer unlock()
		tx, err := e.Database().Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := store.PruneRunRows(ctx, tx, runID); err != nil {
			return err
		}
		return tx.Commit()
	}(); err != nil {
		return err
	}
	e.unlinkPullRuns(runID) // takes the write lock itself, one Organization at a time
	return nil
}

// ---- what a pass would do ----

// HistoryPreview says what pruning would do now, without doing it.
type HistoryPreview struct {
	Pruning bool `json:"pruning"`
	// Blocked says why nothing would be removed, when so.
	Blocked string `json:"blocked,omitempty"`
	Runs    struct {
		Count    int   `json:"count"`
		Oldest   int64 `json:"oldest_created_at,omitempty"`
		Archive  bool  `json:"would_archive"`
		Examined int   `json:"examined"`
		AtLeast  bool  `json:"at_least"` // the count stopped at the most that is looked at
		RunDays  int   `json:"run_days"`
	} `json:"sorties"`
	Audit struct {
		Count  int64 `json:"count"`
		Oldest int64 `json:"oldest_at,omitempty"`
		Days   int   `json:"audit_days"`
	} `json:"audit"`
}

const previewMax = 5000

// PreviewHistory counts what the policy would remove now: Sorties past their retention that nothing protects, and
// audit entries past theirs.
func (e *Engine) PreviewHistory(ctx context.Context) (HistoryPreview, error) {
	var out HistoryPreview
	if !e.knows(schemaHistory) {
		return out, fmt.Errorf("%w: this database has not been brought to the schema that keeps run history", ErrConflict)
	}
	pol, err := e.HistoryPolicy(ctx)
	if err != nil {
		return out, err
	}
	out.Pruning = pol.Pruning
	out.Runs.Archive, out.Runs.RunDays, out.Audit.Days = pol.ArchiveActive, pol.RunDays, pol.AuditDays
	switch {
	case !pol.Pruning:
		out.Blocked = "pruning is off: turn it on with the policy (pruning on) once you have read this"
	case !mayRemoveRuns(pol):
		out.Blocked = "archive is auto and there is no blob store: Flights would be removed with no copy; set archive off to allow that"
	}
	oldest, err := store.OldestAudit(ctx, e.Database())
	if err != nil {
		return out, err
	}
	n, first, err := store.DueSummary(ctx, e.Database(), store.PruneParams{Now: e.now().UnixMilli(), DefaultDays: pol.RunDays}, oldest, pol.ArchiveActive, previewMax)
	if err != nil {
		return out, err
	}
	out.Runs.Count, out.Runs.Oldest, out.Runs.AtLeast = n, first, n >= previewMax
	if e.knows(schemaAuditChain) {
		cutoff := e.now().Add(-time.Duration(pol.AuditDays) * 24 * time.Hour).UnixMilli()
		out.Audit.Count, out.Audit.Oldest, err = store.AuditDue(ctx, e.Database(), cutoff)
	}
	return out, err
}

// The rows the history API hands out, named here so that callers need not reach into the store.
type (
	ArchiveRow    = store.ArchiveRow
	ArchiveFilter = store.ArchiveFilter
	AuditRow      = store.AuditRow
	AuditCheck    = store.AuditCheck
)
