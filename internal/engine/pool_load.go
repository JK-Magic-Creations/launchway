package engine

import (
	"sort"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// PoolLoad is how much work a Station pool has and how much of its capacity is in use. The pool
// autoscaler reads it; it names no repository, branch or person.
type PoolLoad struct {
	Pool   string
	Queued int // steps waiting in the holding pattern for a Station of this pool
	Busy   int // Stations holding at least one step
	Leases int // steps Stations hold
	Online int // Stations that reported in recently
}

// PoolLoads reports the load of every pool that has queued steps or Stations.
func (e *Engine) PoolLoads() ([]PoolLoad, error) {
	byPool := map[string]*PoolLoad{}
	get := func(name string) *PoolLoad {
		if byPool[name] == nil {
			byPool[name] = &PoolLoad{Pool: name}
		}
		return byPool[name]
	}
	queues, err := e.queueByPool()
	if err != nil {
		return nil, err
	}
	for pool, q := range queues {
		get(pool).Queued = q.N
	}
	err = e.rosterMetrics(e.scope0(), func(q *store.Q) error {
		rows, err := store.StationsByPool(q, e.now().Add(-RunnerOffline).UnixMilli())
		if err != nil {
			return err
		}
		for _, r := range rows {
			get(r.Pool).Online = int(r.N)
		}
		if rows, err = store.BusyStationsByPool(q); err != nil {
			return err
		}
		for _, r := range rows {
			get(r.Pool).Busy = int(r.N)
		}
		if rows, err = store.LeasesByPool(q); err != nil {
			return err
		}
		for _, r := range rows {
			get(r.Pool).Leases = int(r.N)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]PoolLoad, 0, len(byPool))
	for _, l := range byPool {
		out = append(out, *l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Pool < out[j].Pool })
	return out, nil
}

// PoolQueue is the steps that wait for a new Station of a pool and how long the oldest has waited.
type PoolQueue struct {
	N        int
	OldestMS int64
}

// queueByPool counts the steps that call for a Station, by pool. A step does not count while it is a
// retry that is not due, or while its Sortie is held by a live Station (only that Station takes it).
// A step that asked for a pool waits for that pool. Any other waits for one pool, the first (by name)
// of the build pools that serve its Flight and event: that is where the lease goes first, and counting
// it for every pool that could take it would grow them all for one step.
func (e *Engine) queueByPool() (map[string]PoolQueue, error) {
	out := map[string]PoolQueue{}
	add := func(pool string, n int64, oldest int64) {
		q := out[pool]
		q.N += int(n)
		if oldest > 0 && (q.OldestMS == 0 || oldest < q.OldestMS) {
			q.OldestMS = oldest
		}
		out[pool] = q
	}
	if !e.knows(schemaPools) {
		rows, err := store.QueuedStepsAll(e.db)
		for _, r := range rows {
			add(DefaultPool, r.N, r.OldestMS)
		}
		return out, err
	}
	f := store.QueuedFilter{StepPools: e.knows(schemaParity2), HeldSince: e.now().Add(-e.runnerTimeout).UnixMilli()}
	if e.knows(schemaFlow) {
		f.DueBy = e.now().UnixMilli()
	}
	var combos []store.QueuedCombo
	err := e.rosterMetrics(e.scope0(), func(q *store.Q) (err error) {
		combos, err = store.QueuedCombos(q, f)
		return err
	})
	if err != nil {
		return nil, err
	}
	pools := e.Pools()
	for _, c := range combos {
		if c.Pool != "" {
			add(c.Pool, c.N, c.OldestMS)
			continue
		}
		for _, p := range pools {
			if p.Kind == PoolBuild && e.poolServes(p, c.Project, c.Event) == "" {
				add(p.Name, c.N, c.OldestMS)
				break
			}
		}
	}
	return out, nil
}

// stationScalingLock is the PostgreSQL advisory lock whose holder is the one server that changes
// Station counts (the others compute the same numbers and only report them).
const stationScalingLock = store.LockScaling

// ScalingLeader returns the check that says whether this server is the one that changes Station
// counts. On PostgreSQL the lock goes with a connection, so a server that dies or loses the database
// hands the work over by itself; with SQLite there is one server, which always leads.
func (e *Engine) ScalingLeader() *store.Leader {
	if !e.db.pg {
		return store.AlwaysLeader()
	}
	return store.NewLeader(e.db.DB, stationScalingLock, store.LockScalingLegacy)
}
