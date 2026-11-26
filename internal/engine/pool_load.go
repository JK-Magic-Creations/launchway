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
	if err := e.queuedByPool(get); err != nil {
		return nil, err
	}
	rows, err := store.StationsByPool(e.db, e.now().Add(-RunnerOffline).UnixMilli())
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		get(r.Pool).Online = int(r.N)
	}
	if rows, err = store.BusyStationsByPool(e.db); err != nil {
		return nil, err
	}
	for _, r := range rows {
		get(r.Pool).Busy = int(r.N)
	}
	out := make([]PoolLoad, 0, len(byPool))
	for _, l := range byPool {
		out = append(out, *l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Pool < out[j].Pool })
	return out, nil
}

// queuedByPool counts the steps waiting for each pool. A run that asked for a pool waits for that one;
// any other waits for every build pool that serves its Flight and event (the pools' own rules), so a
// pool is never shown idle while work that only it may take is waiting.
func (e *Engine) queuedByPool(get func(string) *PoolLoad) error {
	if !e.knows(schemaPools) {
		rows, err := store.QueuedStepsAll(e.db)
		for _, r := range rows {
			get(DefaultPool).Queued += int(r.N)
		}
		return err
	}
	combos, err := store.QueuedCombos(e.db, e.knows(schemaParity2))
	if err != nil {
		return err
	}
	for _, c := range combos {
		if c.Pool != "" {
			get(c.Pool).Queued += int(c.N)
			continue
		}
		for _, p := range e.Pools() {
			if p.Kind == PoolBuild && e.poolServes(p, c.Project, c.Event) == "" {
				get(p.Name).Queued += int(c.N)
			}
		}
	}
	return nil
}

// stationScalingLock is the PostgreSQL advisory lock whose holder is the one server that changes
// Station counts (the others compute the same numbers and only report them).
const stationScalingLock = 7123403

// ScalingLeader returns the check that says whether this server is the one that changes Station
// counts. On PostgreSQL the lock goes with a connection, so a server that dies or loses the database
// hands the work over by itself; with SQLite there is one server, which always leads.
func (e *Engine) ScalingLeader() *store.Leader {
	if !e.db.pg {
		return store.AlwaysLeader()
	}
	return store.NewLeader(e.db.DB, stationScalingLock)
}
