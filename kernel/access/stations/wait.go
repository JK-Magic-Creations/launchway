package stations

import (
	"container/list"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// A Station that finds nothing to claim waits in a registry of waiters, not in a loop of claims: a claim it would make again and
// again, for every Station, would cost the database in proportion to the Stations that wait, not to the work.
//
// The waiters are in groups of Stations the claim treats alike: one Organization, one pool, one set of labels. Each item queued
// on this server wakes one waiter of the groups that may claim it (the same Organization and pool, labels that cover the item's),
// the longest-waiting first. A woken waiter that finds nothing looks once more after a short settle (the item is woken before the
// transaction that queues it commits), then passes the wake on to the next waiter a bounded number of times and goes to the back
// of its group, so that no waiter is asked again before the others of its group. Whatever this misses (work queued on another
// server, a lease that ended, a wake passed on to no one) is found by the sweep, which wakes the longest-waiting waiter of each
// group once a period: a cost for each kind of Station, not for each Station. A wake that comes before the waiter sleeps is kept
// in a channel of one, so a wake is never lost.

// WaitLimits are the settings of the waiters. A zero field takes its default.
type WaitLimits struct {
	// MaxWait is the longest one wait lasts (default 30 seconds); a Station asks again when it ends.
	MaxWait time.Duration
	// Hops is how many times a wake that found nothing is passed on (default 3).
	Hops int
	// Scan is how many waiters of a group are looked at to find one not woken already (default 64).
	Scan int
	// Settle is how long a woken waiter that found nothing waits before it looks once more (default 50 milliseconds): the time a
	// queuing transaction takes to commit after its item woke the waiter.
	Settle time.Duration
	// SweepEvery is the period of the sweep (default 5 seconds): the longest a Station waits for work this server was not told of.
	SweepEvery time.Duration
}

// WaitDefaults are the settings a zero WaitLimits takes.
func WaitDefaults() WaitLimits {
	return WaitLimits{MaxWait: 30 * time.Second, Hops: 3, Scan: 64, Settle: 50 * time.Millisecond, SweepEvery: 5 * time.Second}
}

func (l WaitLimits) withDefaults() WaitLimits {
	d := WaitDefaults()
	if l.MaxWait <= 0 {
		l.MaxWait = d.MaxWait
	}
	if l.Hops <= 0 {
		l.Hops = d.Hops
	}
	if l.Scan <= 0 {
		l.Scan = d.Scan
	}
	if l.Settle <= 0 {
		l.Settle = d.Settle
	}
	if l.SweepEvery <= 0 {
		l.SweepEvery = d.SweepEvery
	}
	return l
}

// Want is what a waiting Station may claim: its Organization, its pool and its labels.
type Want struct {
	Org, Pool, Station uuid.UUID
	Labels             []string
}

// ErrWaiting is returned by Wait for a Want with no Organization, pool or Station.
var ErrWaiting = errors.New("stations: a wait needs an Organization, a pool and a Station")

// wakeTicket is what a wake carries: the labels of the item it is for (nil for a sweep's) and how many more times it is passed on.
type wakeTicket struct {
	labels []string
	item   bool
	hops   int
}

type waiter struct {
	ch    chan struct{}
	want  Want
	key   groupKey
	elem  *list.Element
	seq   uint64
	woken bool
	tk    wakeTicket
}

// poolKey is an Organization's pool; groupKey is a pool and a set of labels.
type poolKey struct{ org, pool uuid.UUID }

type groupKey struct {
	poolKey
	labels string
}

// Waiters is the registry of the Stations waiting on one server.
type Waiters struct {
	limits WaitLimits
	mu     sync.Mutex
	seq    uint64
	pools  map[poolKey]map[string]*list.List
	n      int
}

// NewWaiters makes an empty registry.
func NewWaiters(l WaitLimits) *Waiters {
	return &Waiters{limits: l.withDefaults(), pools: map[poolKey]map[string]*list.List{}}
}

// Limits are the settings the registry runs with.
func (w *Waiters) Limits() WaitLimits { return w.limits }

// Waiting is the number of Stations waiting.
func (w *Waiters) Waiting() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.n
}

// Wait claims for the Station with claim, and when there was nothing, waits until a wake or the end of the wait (at most MaxWait,
// or less when within is shorter and above zero) and claims again. It returns what a claim took, or nothing when the wait ended
// empty. claim opens its own transaction: none is held while the Station waits. The wait ends early, with the context's error, when
// ctx ends.
func (w *Waiters) Wait(ctx context.Context, want Want, within time.Duration, claim func(context.Context) ([]Claim, error)) ([]Claim, error) {
	if want.Org == uuid.Nil || want.Pool == uuid.Nil || want.Station == uuid.Nil {
		return nil, ErrWaiting
	}
	labels, ok := Labels(want.Labels, len(want.Labels))
	if !ok {
		return nil, ErrItem
	}
	want.Labels = labels
	if got, err := claim(ctx); err != nil || len(got) > 0 {
		return got, err
	}
	if within <= 0 || within > w.limits.MaxWait {
		within = w.limits.MaxWait
	}
	me := &waiter{ch: make(chan struct{}, 1), want: want, key: groupKey{poolKey{want.Org, want.Pool}, strings.Join(labels, ",")}}
	w.add(me)
	defer w.remove(me)
	return w.sleep(ctx, me, within, claim)
}

// sleep is a registered waiter's wait: until a wake, the end of within or the end of ctx.
func (w *Waiters) sleep(parent context.Context, me *waiter, within time.Duration, claim func(context.Context) ([]Claim, error)) ([]Claim, error) {
	ctx, cancel := context.WithTimeout(parent, within)
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return nil, parent.Err() // nil when the wait ran its time
		case <-me.ch:
		}
		got, err := w.woken(ctx, me, claim)
		if err != nil && ctx.Err() != nil {
			return nil, parent.Err() // a claim cut short by the end of the wait is an empty wait
		}
		if err != nil || len(got) > 0 {
			return got, err
		}
	}
}

// woken is what a waiter does with a wake: claim; for an item's wake that found nothing, settle and claim once more; then pass the
// wake on and go to the back of its group.
func (w *Waiters) woken(ctx context.Context, me *waiter, claim func(context.Context) ([]Claim, error)) ([]Claim, error) {
	tk := w.take(me)
	got, err := claim(ctx)
	if err != nil || len(got) > 0 {
		return got, err
	}
	if tk.item {
		if !w.settle(ctx) {
			w.fruitless(me, tk)
			return nil, nil // the wait ended while it settled: Wait returns why
		}
		if got, err = claim(ctx); err != nil || len(got) > 0 {
			return got, err
		}
	}
	w.fruitless(me, tk)
	return nil, nil
}

// settle waits the settle time, and says whether it ran its time rather than end with the wait.
func (w *Waiters) settle(ctx context.Context) bool {
	return wait.For(ctx, "the transaction that queued an item to commit", w.limits.Settle) == nil
}

func (w *Waiters) add(me *waiter) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.seq++
	me.seq = w.seq
	groups := w.pools[me.key.poolKey]
	if groups == nil {
		groups = map[string]*list.List{}
		w.pools[me.key.poolKey] = groups
	}
	g := groups[me.key.labels]
	if g == nil {
		g = list.New()
		groups[me.key.labels] = g
	}
	me.elem = g.PushBack(me)
	w.n++
}

// remove takes a waiter out when its wait ends. A wake it had and did not act on goes to another waiter, so that it is not lost.
func (w *Waiters) remove(me *waiter) {
	w.mu.Lock()
	defer w.mu.Unlock()
	groups := w.pools[me.key.poolKey]
	g := groups[me.key.labels]
	g.Remove(me.elem)
	if g.Len() == 0 {
		delete(groups, me.key.labels)
		if len(groups) == 0 {
			delete(w.pools, me.key.poolKey)
		}
	}
	w.n--
	if me.woken {
		me.woken = false
		w.passOn(me, me.tk, 1)
	}
}

// take is a waiter's acceptance of its wake: it is no longer woken, and the ticket is its to pass on.
func (w *Waiters) take(me *waiter) wakeTicket {
	w.mu.Lock()
	defer w.mu.Unlock()
	me.woken = false
	return me.tk
}

// fruitless puts a waiter whose wake found nothing at the back of its group and passes the wake on.
func (w *Waiters) fruitless(me *waiter, tk wakeTicket) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if g := w.pools[me.key.poolKey][me.key.labels]; g != nil {
		g.MoveToBack(me.elem)
		w.seq++
		me.seq = w.seq
	}
	w.passOn(me, tk, 0)
}

// signal gives a waiter its wake. The channel holds one, so a waiter that is not asleep yet finds it when it is.
func signal(me *waiter, tk wakeTicket) {
	me.woken = true
	me.tk = tk
	select {
	case me.ch <- struct{}{}:
	default:
	}
}

// pick is the waiter of a group to wake: the longest-waiting one not woken already and not skip.
func (w *Waiters) pick(g *list.List, skip *waiter) *waiter {
	i := 0
	for el := g.Front(); el != nil && i < w.limits.Scan; el, i = el.Next(), i+1 {
		if x, ok := el.Value.(*waiter); ok && !x.woken && x != skip {
			return x
		}
	}
	return nil
}

// Wake is told of an item queued for an Organization's pool with its labels, and wakes one waiter that may claim it. It has the
// shape of Config.Wake.
func (w *Waiters) Wake(org, pool uuid.UUID, labels []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.wakeOne(poolKey{org, pool}, wakeTicket{labels: labels, item: true, hops: w.limits.Hops}, nil)
}

// wakeOne wakes the longest-waiting waiter of the groups of the pool whose labels cover the ticket's.
func (w *Waiters) wakeOne(pk poolKey, tk wakeTicket, skip *waiter) {
	var best *waiter
	for _, g := range w.pools[pk] {
		front, ok := g.Front().Value.(*waiter)
		if !ok || !covers(front.want.Labels, tk.labels) {
			continue
		}
		if x := w.pick(g, skip); x != nil && (best == nil || x.seq < best.seq) {
			best = x
		}
	}
	if best != nil {
		signal(best, tk)
	}
}

// covers says whether a Station's labels hold every label an item needs; both are in canonical order.
func covers(station, item []string) bool {
	for _, l := range item {
		if _, found := slices.BinarySearch(station, l); !found {
			return false
		}
	}
	return true
}

// passOn gives a wake that found nothing to another waiter: one that may claim the item for an item's wake, else the next of the
// same group (a sweep's). me is the waiter passing it on.
func (w *Waiters) passOn(me *waiter, tk wakeTicket, atLeast int) {
	hops := max(tk.hops, atLeast)
	if hops <= 0 {
		return
	}
	tk.hops = hops - 1
	if tk.item {
		w.wakeOne(me.key.poolKey, tk, me)
		return
	}
	if g := w.pools[me.key.poolKey][me.key.labels]; g != nil {
		if x := w.pick(g, me); x != nil {
			signal(x, tk)
		}
	}
}

// Sweep wakes the longest-waiting waiter of each group, for the work no item's wake reached.
func (w *Waiters) Sweep() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, groups := range w.pools {
		for _, g := range groups {
			if x := w.pick(g, nil); x != nil {
				signal(x, wakeTicket{hops: w.limits.Hops})
			}
		}
	}
}

// Run sweeps once each SweepEvery on the pacer until ctx ends.
func (w *Waiters) Run(ctx context.Context, p wait.Pacer) error {
	return wait.EveryOn(ctx, p, w.limits.SweepEvery, func(context.Context) { w.Sweep() })
}
