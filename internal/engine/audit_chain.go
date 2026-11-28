package engine

import (
	"context"
	"fmt"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// The audit trail as a hash chain (schema 73; the statements are in internal/store/auditchain.go), its export, its
// verification and its retention.

const (
	// auditCatchUp is how many entries without a hash an append chains before its own.
	auditCatchUp = 500
	// auditBatch is how many entries one transaction of the backfill or the pruning handles.
	auditBatch = 1000
)

// appendAudit writes an entry at the end of the chain.
func (e *Engine) appendAudit(a AuditEntry) error {
	ctx := context.Background()
	tx, err := e.Database().Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	row := store.AuditRow{At: a.At, User: a.User, Source: a.Source, Action: a.Action, Project: a.Project, Target: a.Target,
		Outcome: a.Outcome, Detail: a.Detail, TokenID: a.TokenID, TokenName: a.TokenName}
	if err := store.AuditAppend(ctx, tx, e.db.pg, row, auditCatchUp); err != nil {
		return err
	}
	return tx.Commit()
}

// chainAudit chains the entries that were written before schema 73 (or by a server that did not know it), a batch at a
// time, off the reaper's loop.
func (e *Engine) chainAudit(ctx context.Context) {
	if !e.knows(schemaAuditChain) || !e.begin("chain") {
		return
	}
	e.bg.Add(1)
	go func() {
		defer e.bg.Done()
		defer e.end("chain")
		if release, ok := e.leaderLock(ctx, chainLockKey); ok {
			defer release()
		} else {
			return
		}
		deadline := time.Now().Add(historyBudget)
		total := 0
		for time.Now().Before(deadline) && ctx.Err() == nil {
			n, more, err := e.chainBatch(ctx)
			if err != nil {
				e.log.Warn("chaining old audit entries; trying again later", "err", err)
				return
			}
			total += n
			if !more {
				break
			}
		}
		if total > 0 {
			e.log.Info("chained audit entries", "count", total)
		}
	}()
}

func (e *Engine) chainBatch(ctx context.Context) (int, bool, error) {
	unlock := e.writeLock()
	defer unlock()
	tx, err := e.Database().Begin(ctx)
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()
	n, more, err := store.AuditBackfill(ctx, tx, e.db.pg, auditBatch)
	if err != nil {
		return 0, false, err
	}
	return n, more, tx.Commit()
}

// ChainAuditNow chains every entry that has no hash yet and returns how many it chained (for the start of a server and
// for tests).
func (e *Engine) ChainAuditNow(ctx context.Context) (int, error) {
	if !e.knows(schemaAuditChain) {
		return 0, nil
	}
	total := 0
	for {
		n, more, err := e.chainBatch(ctx)
		total += n
		if err != nil || !more {
			return total, err
		}
	}
}

// pruneAudit removes audit entries older than the policy's days, from the start of the trail.
func (e *Engine) pruneAudit(ctx context.Context, pol HistoryPolicy) error {
	if !e.knows(schemaAuditChain) {
		return nil
	}
	cutoff := e.now().Add(-time.Duration(pol.AuditDays) * 24 * time.Hour).UnixMilli()
	deadline := time.Now().Add(historyBudget)
	var removed int64
	for time.Now().Before(deadline) && ctx.Err() == nil {
		n, err := e.pruneAuditBatch(ctx, cutoff)
		if err != nil {
			return err
		}
		removed += n
		if n < auditBatch {
			break
		}
	}
	if removed > 0 {
		e.log.Info("pruned audit entries past their retention", "entries", removed, "days", pol.AuditDays)
	}
	return nil
}

func (e *Engine) pruneAuditBatch(ctx context.Context, cutoff int64) (int64, error) {
	unlock := e.writeLock()
	defer unlock()
	tx, err := e.Database().Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	n, err := store.AuditPrune(ctx, tx, e.db.pg, cutoff, auditBatch)
	if err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

// VerifyAudit reads the whole trail and reports the first entry where the chain does not hold.
func (e *Engine) VerifyAudit(ctx context.Context) (store.AuditCheck, error) {
	if !e.knows(schemaAuditChain) {
		return store.AuditCheck{}, fmt.Errorf("%w: this database has not been brought to the schema that chains the audit trail", ErrConflict)
	}
	// One snapshot, so entries appended while the check reads are not part of it.
	tx, err := e.Database().Begin(ctx)
	if err != nil {
		return store.AuditCheck{}, err
	}
	defer tx.Rollback()
	if e.db.pg {
		if _, err := tx.Exec(ctx, `SET TRANSACTION ISOLATION LEVEL REPEATABLE READ READ ONLY`); err != nil {
			return store.AuditCheck{}, err
		}
	}
	return store.AuditVerify(ctx, tx)
}

// ExportAudit calls fn with each entry written in [from, to) (Unix ms; 0 is no bound), oldest first.
func (e *Engine) ExportAudit(ctx context.Context, from, to int64, fn func(store.AuditRow) error) error {
	if !e.knows(schemaAuditChain) {
		return fmt.Errorf("%w: this database has not been brought to the schema that chains the audit trail", ErrConflict)
	}
	return store.AuditEach(ctx, e.Database(), store.AuditExportFilter{From: from, To: to}, fn)
}
