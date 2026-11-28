package engine

import (
	"context"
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
	p := HistoryPolicy{RunDays: DefaultRunDays, Archive: ArchiveAuto, AuditDays: DefaultAuditDays, Overrides: []HistoryOverride{}}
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
		if c.Archive != nil || c.AuditDays != nil || c.RunDays == nil {
			return cur, fmt.Errorf("%w: a Flight's override sets run_days only", ErrInvalid)
		}
		defer e.writeLock()()
		if *c.RunDays == 0 {
			err = store.HistoryPolicyDelete(ctx, e.Database(), c.Project)
		} else if *c.RunDays < cur.RunDays {
			return cur, fmt.Errorf("%w: a Flight can only keep its runs longer than the installation's %d days, not shorter", ErrInvalid, cur.RunDays)
		} else {
			err = store.HistoryPolicyPut(ctx, e.Database(), store.HistoryPolicyRow{Project: c.Project, RunDays: *c.RunDays, UpdatedAt: now, UpdatedBy: actor})
		}
		if err != nil {
			return cur, err
		}
		return e.HistoryPolicy(ctx)
	}
	row := store.HistoryPolicyRow{RunDays: cur.RunDays, Archive: cur.Archive, AuditDays: cur.AuditDays, UpdatedAt: now, UpdatedBy: actor}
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
	// historyBatch is how many runs one step of the pruning looks at.
	historyBatch = 25
	// historyBudget bounds one pass, so a first pass over years of runs is spread over many.
	historyBudget = 20 * time.Second
	// historyChunk is how many rows of a run's logs, events or test results one statement removes: never a long lock.
	historyChunk = 2000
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

// pruneStored is what the reaper does every minute to remove what has outlived its keeping: artifacts, then old runs
// and audit entries.
func (e *Engine) pruneStored(ctx context.Context) {
	e.pruneArtifacts()
	e.pruneHistory(ctx)
	e.chainAudit(ctx)
}

// pruneHistory removes finished runs past their retention (after archiving them, when that is on), then audit entries
// past theirs. It runs on the reaper's minute, off the reaper's own loop, and one pass at a time on a server.
func (e *Engine) pruneHistory(ctx context.Context) {
	if !e.knows(schemaHistory) || !e.begin("prune") {
		return
	}
	e.bg.Add(1)
	go func() {
		defer e.bg.Done()
		defer e.end("prune")
		pctx, cancel := context.WithTimeout(ctx, 2*historyBudget)
		defer cancel()
		if err := e.pruneRuns(pctx); err != nil && ctx.Err() == nil {
			e.log.Warn("pruning old runs; trying again later", "err", err)
		}
		if err := e.pruneAudit(pctx); err != nil && ctx.Err() == nil {
			e.log.Warn("pruning old audit entries; trying again later", "err", err)
		}
	}()
}

func (e *Engine) pruneRuns(ctx context.Context) error {
	pol, err := e.HistoryPolicy(ctx)
	if err != nil {
		return err
	}
	oldest, err := store.OldestAudit(ctx, e.Database())
	if err != nil {
		return err
	}
	params := store.PruneParams{Now: e.now().UnixMilli(), DefaultDays: pol.RunDays, AuditCutoff: oldest, Archiving: pol.ArchiveActive}
	deadline := time.Now().Add(historyBudget)
	removed := 0
	for time.Now().Before(deadline) && ctx.Err() == nil {
		due, err := store.DueRuns(ctx, e.Database(), params, historyBatch)
		if err != nil {
			return err
		}
		done := 0
		for _, c := range due {
			if pol.ArchiveActive {
				if _, err := e.archiveRun(ctx, c.ID); err != nil {
					e.log.Warn("archiving a run before it is pruned; it is kept for now", "run", c.ID, "err", err)
					continue
				}
			}
			if err := e.removeRun(ctx, c.ID); err != nil {
				return err
			}
			done++
		}
		removed += done
		if done == 0 {
			break
		}
	}
	if removed > 0 {
		e.log.Info("pruned runs past their retention", "runs", removed, "days", pol.RunDays, "archived", pol.ArchiveActive)
	}
	return nil
}

// removeRun removes a run's rows: the big tables in chunks, each its own short write, then the rest in one transaction.
func (e *Engine) removeRun(ctx context.Context, runID string) error {
	for _, table := range []string{"logs", "events", "test_cases"} {
		for {
			unlock := e.writeLock()
			n, err := store.PruneChunk(ctx, e.Database(), table, runID, historyChunk)
			unlock()
			if err != nil {
				return fmt.Errorf("removing the %s of run %s: %w", table, runID, err)
			}
			if n < historyChunk {
				break
			}
			if err := ctx.Err(); err != nil {
				return err
			}
		}
	}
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
}

// The rows the history API hands out, named here so that callers need not reach into the store.
type (
	ArchiveRow    = store.ArchiveRow
	ArchiveFilter = store.ArchiveFilter
	AuditRow      = store.AuditRow
	AuditCheck    = store.AuditCheck
)
