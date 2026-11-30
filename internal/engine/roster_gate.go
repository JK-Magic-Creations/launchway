package engine

import (
	"hash/fnv"
	"strconv"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// What the roster was last told about each runner, so that a runner that polls or heartbeats steadily does not rewrite its
// row each time.
//
// The roster's last_seen is read to judge a runner alive (RunnerTimeout, 90 s by default) and to list it online (RunnerOffline).
// It need only be fresh to a fraction of that window. The interval is
//
//	interval = min(T/3, T - MaxLongPoll - 15 s)        (T = RunnerTimeout; a contact always writes if that is <= 0)
//
// 30 s at the default (T/3 = 30 s; T - 50 s - 15 s = 25 s: so 25 s). The argument:
//
//   - At every poll or heartbeat at time t, the server answering writes unless it wrote for that runner less than an interval
//     ago. Either it writes (last_seen = t) or its own last write, at L > t - interval, is in the database already (a later
//     write by another server only makes it newer). So at every contact, the stored last_seen is less than one interval old,
//     however many servers share the database and however the runner's polls are spread over them (each keeps its own map).
//   - A reader judges at some t' no later than the next contact, at most one long-poll wait (MaxLongPoll, 50 s, what the API
//     allows a runner to ask for) plus the answer time later. So the stored value is at worst interval + 50 s + answer time old
//     when judged: with the interval above, at most T - 15 s + answer time. The 15 s are the slack for the answer, the clocks of
//     the servers and a missed beat.
//   - A runner that stops polling is reaped on time: nothing is written for it, and its last_seen ages past the timeout.
//
// A change of any fact the roster holds (pool, labels, version, ...) writes at once, whatever the interval. (A label change
// made at one server is therefore seen by the others as soon as the roster is read; the in-memory gate only decides whether this
// server writes, so it does not delay that.)
//
// The map is bounded and holds a 64-bit hash of the facts, not the facts (labels come from a request body and can be large):
// an entry older than the interval says nothing (the next contact writes anyway), so they are swept at most once per interval;
// when the map still holds rosterGateCap entries a NEW runner is not remembered (it writes at every contact, as without a gate)
// rather than the map being emptied for everyone.

// MaxLongPollSeconds is the longest a runner may ask a poll to wait (the API cuts every wait_seconds to it).
const MaxLongPollSeconds = 50

// rosterGateCap is the most entries the map holds.
const rosterGateCap = 50000

type rosterKey struct {
	base store.BaseID
	id   string
}

// rosterFacts is a 64-bit hash (FNV-1a) of the facts a touch tells the roster, without the time.
type rosterFacts uint64

func hashFacts(row store.RosterRow, level int, identity bool) rosterFacts {
	h := fnv.New64a()
	for _, f := range []string{row.ID, row.Name, row.Executor, row.Version, row.Targets, row.Pool, row.Features, row.Kind, row.Auth, row.Labels, row.Accept, row.OS, row.Arch,
		strconv.Itoa(level), strconv.FormatBool(identity)} {
		_, _ = h.Write([]byte(f))
		_, _ = h.Write([]byte{0})
	}
	return rosterFacts(h.Sum64())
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
	t := e.runnerTimeout
	if t <= 0 {
		t = 90 * time.Second
	}
	return max(min(t/3, t-MaxLongPollSeconds*time.Second-15*time.Second), 0)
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
	if now-g.sweptAt >= interval.Milliseconds() || len(g.m) >= rosterGateCap {
		for key, v := range g.m {
			if now-v.at >= interval.Milliseconds() {
				delete(g.m, key)
			}
		}
		g.sweptAt = now
	}
	n, known := g.m[k]
	if !known && len(g.m) >= rosterGateCap {
		return // a new runner is not remembered while the map is full: it writes at every contact
	}
	n.at = now
	if f != nil {
		n.facts, n.hasFacts = *f, true
	}
	g.m[k] = n
}

func (g *rosterGate) forget(k rosterKey) {
	g.mu.Lock()
	delete(g.m, k)
	g.mu.Unlock()
}

// sawRunnerIn records, on a transaction of the engine's, that a runner was seen at now (log uploads), when its row is due.
// A runner that has no row is not added: rows are made by Lease, which knows the runner's name.
func (e *Engine) sawRunnerIn(tx *txx, sc store.Scope, id string, now time.Time) error {
	k, ms, iv := e.rosterKey(sc, id), now.UnixMilli(), e.rosterInterval()
	if !e.roster.due(k, nil, ms, iv) {
		return nil
	}
	t, err := e.rosterIn(tx, sc)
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
func (e *Engine) sawRunnerOwn(sc store.Scope, id string, now time.Time) error {
	k, iv := e.rosterKey(sc, id), e.rosterInterval()
	if !e.roster.due(k, nil, now.UnixMilli(), iv) {
		return nil
	}
	tx, err := e.beginFor(sc)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := e.sawRunnerIn(tx, sc, id, now); err != nil {
		return err
	}
	return tx.Commit()
}
