package stations

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// The servers of a cell tell one another of work queued, so that a Station waiting on one server is woken by work queued on
// another. A signal inside each transaction that queues an item would hold every commit for the database's queue of signals,
// one at a time, at high rates; so each server has one Notifier, which gathers the pools that had work queued, and at most once
// a period (NotifyLimits.Every) sends one small signal for each of them, outside any transaction. A server that hears it wakes
// as many waiters of that pool as items were counted. A signal can be lost, and a listener that lost its connection misses the
// signals of the time it was away; the sweep of the waiters finds that work at the latest.

// Signals is the database's channel between the servers of a cell: data.Pool's Signal and Listen on one channel.
type Signals interface {
	// Signal sends text to every server listening at that moment.
	Signal(ctx context.Context, text string) error
	// Listen hands each text heard to heard, and calls listening each time it has (again) begun to listen, until ctx ends.
	Listen(ctx context.Context, heard func(text string), listening func()) error
}

// NotifyChannel is the channel of the database the servers signal work queued on.
const NotifyChannel = "launchway_station_work"

// NotifyLimits are the settings of a Notifier. A zero field takes its default.
type NotifyLimits struct {
	// Every is the period of the signals (default 50 ms): a pool that had work queued is signalled at most once a period.
	Every time.Duration
	// MaxPools is the most pools signalled in one period (default 1,024); the work of the others is found by the sweep.
	MaxPools int
	// MaxWake is the most waiters one signal heard wakes (default 64).
	MaxWake int
}

// NotifyDefaults are the settings a zero NotifyLimits takes.
func NotifyDefaults() NotifyLimits {
	return NotifyLimits{Every: 50 * time.Millisecond, MaxPools: 1024, MaxWake: 64}
}

func (l NotifyLimits) withDefaults() NotifyLimits {
	d := NotifyDefaults()
	if l.Every <= 0 {
		l.Every = d.Every
	}
	if l.MaxPools <= 0 {
		l.MaxPools = d.MaxPools
	}
	if l.MaxWake <= 0 {
		l.MaxWake = d.MaxWake
	}
	return l
}

// ErrNotifier is returned by NewNotifier without signals or waiters.
var ErrNotifier = errors.New("stations: a notifier needs signals and waiters")

// Notifier tells the other servers of the cell of work queued on this one, and wakes the waiters of this one for work queued on
// another.
type Notifier struct {
	sig     Signals
	waiters *Waiters
	limits  NotifyLimits
	self    string
	report  func(error)

	mu      sync.Mutex
	pending map[poolKey]int
}

// NewNotifier makes the notifier of one server. report, when set, is told of a signal that could not be sent.
func NewNotifier(sig Signals, waiters *Waiters, limits NotifyLimits, report func(error)) (*Notifier, error) {
	if sig == nil || waiters == nil {
		return nil, ErrNotifier
	}
	return &Notifier{sig: sig, waiters: waiters, limits: limits.withDefaults(), self: uuid.NewString(), report: report,
		pending: map[poolKey]int{}}, nil
}

// Queued is told of an item queued and committed on this server; it has the shape of Config.Wake. The pool is signalled at the
// end of the period.
func (n *Notifier) Queued(org, pool uuid.UUID, _ []string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	k := poolKey{org, pool}
	if _, ok := n.pending[k]; ok || len(n.pending) < n.limits.MaxPools {
		n.pending[k]++
	}
}

// Send sends the signals of each period on the pacer until ctx ends.
func (n *Notifier) Send(ctx context.Context, p wait.Pacer) error {
	return wait.EveryOn(ctx, p, n.limits.Every, func(ctx context.Context) { n.flush(ctx) })
}

// flush sends one signal for each pool that had work queued since the last.
func (n *Notifier) flush(ctx context.Context) {
	n.mu.Lock()
	pending := n.pending
	n.pending = make(map[poolKey]int, len(pending))
	n.mu.Unlock()
	for k, count := range pending {
		text := n.self + " " + k.org.String() + " " + k.pool.String() + " " + strconv.Itoa(count)
		if err := n.sig.Signal(ctx, text); err != nil && n.report != nil {
			n.report(err)
		}
	}
}

// Hear listens for the signals of the other servers until ctx ends. Each time it (again) begins to listen it sweeps the
// waiters, for the work queued while it was not listening.
func (n *Notifier) Hear(ctx context.Context) error {
	return n.sig.Listen(ctx, n.heard, n.waiters.Sweep)
}

// heard wakes, for a signal of another server, as many waiters of its pool as items were counted, up to MaxWake. A signal that
// is not one is ignored.
func (n *Notifier) heard(text string) {
	parts := strings.Split(text, " ")
	if len(parts) != 4 || parts[0] == n.self {
		return
	}
	org, oerr := uuid.Parse(parts[1])
	pool, perr := uuid.Parse(parts[2])
	count, cerr := strconv.Atoi(parts[3])
	if oerr != nil || perr != nil || cerr != nil || count < 1 {
		return
	}
	for range min(count, n.limits.MaxWake) {
		n.waiters.Wake(org, pool, nil)
	}
}
