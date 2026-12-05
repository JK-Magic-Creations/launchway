package engine

// What an operator can decide about an online migration, offline, with `launchway doctor migrations`: release a contract migration
// (it never runs its destructive step until someone does), or try a parked step again. Each decision is a row of
// migration_actions, with who and why, and a server writes it to the audit log at its next start, as it does for an accepted
// checksum.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/store/online"
)

func actionID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return "ma_" + hex.EncodeToString(b)
}

func (i *Inspected) actions() online.Actions { return online.Actions{Q: i.d.DB, PG: i.d.pg} }

// ReleaseContract records that an operator released contract migration n: from then on, once the migrations it needs are complete
// and no older server is running, its steps run, and the database's minimum code schema is raised to n before the first. There is
// no way back past that point but a backup. It returns the builds that can no longer run afterwards, in words.
func (i *Inspected) ReleaseContract(n int, by, reason string) (string, error) {
	m := onlineOf(n)
	switch {
	case m == nil || m.kind != kindContract:
		return "", fmt.Errorf("migration %d is not a contract migration of this build", n)
	case strings.TrimSpace(reason) == "":
		return "", errors.New("give the reason (--reason)")
	case strings.TrimSpace(by) == "":
		return "", errors.New("say who releases it (--by)")
	}
	if ok, err := i.actions().Released(context.Background(), n); err != nil {
		return "", err
	} else if ok {
		return "", fmt.Errorf("migration %d is released already", n)
	}
	if err := i.actions().Record(context.Background(), actionID(), by, "release", n, "", reason); err != nil {
		return "", err
	}
	return fmt.Sprintf("the minimum code schema is raised to %[1]d as soon as the contract starts, which is when no older server is seen running and its needs are met; from then on older servers go unready and a build that knows less than schema %[1]d cannot start, and there is no rollback past it: "+
		"only a backup taken before it restores them. Servers of builds from before the roster are seen only through connections of the same database role; "+
		"one that connects as another role is not seen, so stop every older server yourself first", n), nil
}

// RetryStep puts a failed or parked step of an online migration back to waiting, with its failed attempts forgotten.
func (i *Inspected) RetryStep(n int, step, by, reason string) error {
	switch {
	case onlineOf(n) == nil:
		return fmt.Errorf("migration %d has no online steps in this build", n)
	case strings.TrimSpace(reason) == "":
		return errors.New("give the reason (--reason)")
	case strings.TrimSpace(by) == "":
		return errors.New("say who retries it (--by)")
	}
	ctx := context.Background()
	tx, err := i.d.DB.BeginTx(ctx, nil) // the job and the record of the decision change together, or not at all
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ok, err := (online.Jobs{Q: tx, PG: i.d.pg}).Retry(ctx, n, step)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("migration %d step %q is not failed or parked: there is nothing to retry", n, step)
	}
	if err := (online.Actions{Q: tx, PG: i.d.pg}).Record(ctx, actionID(), by, "retry", n, step, reason); err != nil {
		return err
	}
	return tx.Commit()
}

// auditOnlineActions writes to the audit log each operator decision that has not been written there yet. A row is claimed before its
// entry is written, so that servers starting together write it once; if the entry cannot be written the claim is given back.
func (e *Engine) auditOnlineActions(ctx context.Context) {
	a := online.Actions{Q: e.db.DB, PG: e.db.pg}
	rows, err := a.Unaudited(ctx)
	if err != nil {
		return
	}
	for _, r := range rows {
		if ok, err := a.ClaimAudit(ctx, r.ID); err != nil || !ok {
			continue
		}
		target := fmt.Sprintf("migration/%d", r.Migration)
		if r.Step != "" {
			target += "/" + r.Step
		}
		if err := e.Audit(AuditEntry{At: r.At, User: r.Actor, Source: "launchway doctor migrations", Action: "migration." + r.Action, Target: target,
			Outcome: "ok", Detail: r.Reason}); err != nil {
			_ = a.ReleaseAudit(ctx, r.ID)
			e.log.Warn("could not write an operator's decision about an online migration to the audit log; it will be tried again", "migration", r.Migration, "err", err)
		}
	}
}
