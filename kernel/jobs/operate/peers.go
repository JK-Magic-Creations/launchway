package operate

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/claimdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// forgetServersAfter is how many times PeerEvery a server's row may be old before the servers that live remove it: a killed server
// leaves its row behind, and the table holds no more than the servers of the last forgetServersAfter periods.
const forgetServersAfter = 10

// refreshPeers says this server is alive and learns which servers are, and takes the part of the round its place among them names:
// with n servers alive and this one the k-th by name, it visits the Organizations whose id names k modulo n, so two servers do not
// visit the same Organization at once. A server that is not in the list (its row is old) takes all of the round.
func (q *Queue) refreshPeers(ctx context.Context, saturated bool) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	var live []claimdb.LiveServersRow
	err = admin.Global(ctx, q.cell, reasonServer, func(ctx context.Context, tx tenancy.Tx) (err error) {
		cq := claimdb.New(tx)
		if err = cq.RegisterServer(ctx, claimdb.RegisterServerParams{ID: id, Name: q.name, Now: q.now(), IsSaturated: saturated}); err != nil {
			return err
		}
		if err = cq.ForgetStaleServers(ctx, claimdb.ForgetStaleServersParams{Now: q.now(), OlderMs: (forgetServersAfter * q.cfg.PeerEvery).Milliseconds()}); err != nil {
			return err
		}
		live, err = cq.LiveServers(ctx, claimdb.LiveServersParams{Now: q.now(), WithinMs: (3 * q.cfg.PeerEvery).Milliseconds()})
		return err
	})
	if err != nil {
		return err
	}
	names := unsaturated(live)
	if rank := slices.Index(names, q.name); rank >= 0 {
		q.useShare(rank, len(names))
	} else {
		q.useShare(0, 1)
	}
	return nil
}

// unsaturated is the names of the servers that share the round: those not saturated (every worker busy for a while), so that the part
// of a server that cannot visit is shared out by the others as a dead server's is. When all are saturated, all share it.
func unsaturated(live []claimdb.LiveServersRow) []string {
	var free, all []string
	for _, s := range live {
		all = append(all, s.Name)
		if !s.IsSaturated {
			free = append(free, s.Name)
		}
	}
	if len(free) == 0 {
		return all
	}
	return free
}

// forgetServer takes this server's row away when it stops, so the others take its part of the round at once.
func (q *Queue) forgetServer(ctx context.Context) {
	err := admin.Global(ctx, q.cell, reasonServer, func(ctx context.Context, tx tenancy.Tx) error {
		return claimdb.New(tx).ForgetServer(ctx, q.name)
	})
	if err != nil {
		q.obs.Error("forget server", err)
	}
}
