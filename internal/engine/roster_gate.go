package engine

import (
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// What the roster was last told about each runner, so that a runner that polls or heartbeats steadily does not rewrite its
// row each time.
//
// The roster's last_seen is read to judge a runner alive (RunnerTimeout, 90 s by default) and to list it online (RunnerOffline).
// It need only be fresh to a fraction of that window. The interval is a third of RunnerTimeout (30 s by default):
//
//   - At every poll or heartbeat at time t, the server answering writes unless it wrote for that runner less than an interval
//     ago. Either it writes (last_seen = t) or its own last write, at L > t - interval, is in the database already (a later
//     write by another server only makes it newer). So at every contact, the stored last_seen is less than one interval old,
//     however many servers share the database and however the runner's polls are spread over them (each keeps its own map).
//   - A reader judges at some t' no later than the next contact, at most one long-poll wait (25 s) plus the answer time later.
//     So the stored value is at worst interval + 25 s + answer time old when judged: 30 + 25 + a few seconds, under the 90 s
//     timeout. (A timeout under about 45 s, which only tests set, would not leave room; the interval then is a third of it
//     and the long-poll wait is cut by the caller.)
//   - A runner that stops polling is reaped on time: nothing is written for it, and its last_seen ages past the timeout.
//
// A change of any fact the roster holds (pool, labels, version, ...) writes at once, whatever the interval.
//
// The map is bounded: an entry older than the interval says nothing (the next contact writes anyway), so they are swept at most
// once per interval, and when the map still holds more than rosterGateCap entries (made-up ids from a shared-token client,
// crashed ephemeral runners) it is emptied; the cost of emptying is one extra write per live runner.

// rosterGateCap is the most entries the map holds.
const rosterGateCap = 50000

type rosterKey struct {
	base store.BaseID
	id   string
}

// rosterFacts are the facts a touch tells the roster, without the time.
type rosterFacts struct {
	row      store.RosterRow
	level    int
	identity bool
}

type rosterNote struct {
	facts    rosterFacts
	hasFacts bool
	at       int64
}

type rosterGate struct {
	mu      sync.Mutex
	m       map[rosterKey]rosterNote
	sweptAt int64
}

// rosterKey is the key of a runner of an Organization.
func (e *Engine) rosterKey(sc store.Scope, id string) rosterKey { return rosterKey{sc.ID(), id} }

// rosterInterval is how often a runner's row is rewritten when nothing about it changed (see above).
func (e *Engine) rosterInterval() time.Duration {
	if e.runnerTimeout <= 0 {
		return 5 * time.Second
	}
	return max(e.runnerTimeout/3, time.Second)
}

// due says whether a contact at now must write: the facts changed (when given), or the interval has gone by, or the runner
// is not known to this server.
func (g *rosterGate) due(k rosterKey, f *rosterFacts, now int64, interval time.Duration) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	n, ok := g.m[k]
	switch {
	case !ok, now < n.at, now-n.at >= interval.Milliseconds():
		return true
	case f != nil && (!n.hasFacts || n.facts != *f):
		return true
	}
	return false
}

// record notes a write at now (with its facts, when it had them).
func (g *rosterGate) record(k rosterKey, f *rosterFacts, now int64, interval time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.m == nil {
		g.m = map[rosterKey]rosterNote{}
	}
	n := g.m[k]
	n.at = now
	if f != nil {
		n.facts, n.hasFacts = *f, true
	}
	g.m[k] = n
	if now-g.sweptAt >= interval.Milliseconds() || len(g.m) > rosterGateCap {
		for key, v := range g.m {
			if now-v.at >= interval.Milliseconds() {
				delete(g.m, key)
			}
		}
		g.sweptAt = now
		if len(g.m) > rosterGateCap {
			g.m = map[rosterKey]rosterNote{}
		}
	}
}

func (g *rosterGate) forget(k rosterKey) {
	g.mu.Lock()
	delete(g.m, k)
	g.mu.Unlock()
}

// sawRunnerIn records, on a transaction of the engine's, that a runner was seen at now (log uploads), when its row is due.
// A runner that has no row is not added: rows are made by Lease, which knows the runner's name.
func (e *Engine) sawRunnerIn(tx *txx, id string, now time.Time) error {
	k, ms, iv := e.rosterKey(e.scope0(), id), now.UnixMilli(), e.rosterInterval()
	if !e.roster.due(k, nil, ms, iv) {
		return nil
	}
	t, err := e.rosterIn(tx, e.scope0())
	if err != nil {
		return err
	}
	if err := t.Seen(id, ms, now.Add(-iv).UnixMilli()); err != nil {
		return err
	}
	e.roster.record(k, nil, ms, iv)
	return nil
}

// sawRunnerOwn is sawRunnerIn for a caller that holds the SQLite write lock and has no transaction (the heartbeat): the write
// is one short transaction of its own, and only when the row is due.
func (e *Engine) sawRunnerOwn(id string, now time.Time) error {
	k, iv := e.rosterKey(e.scope0(), id), e.rosterInterval()
	if !e.roster.due(k, nil, now.UnixMilli(), iv) {
		return nil
	}
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := e.sawRunnerIn(tx, id, now); err != nil {
		return err
	}
	return tx.Commit()
}
