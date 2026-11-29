package engine

import (
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"
)

// Stations waiting in Lease are woken one kind at a time, not all together.
//
// A waiting Station used to be woken by every step queued anywhere, and each
// one then ran the lease queries again, so the cost of a step grew with the
// number of Stations. Now a waiter is a record in a registry, in groups of
// Stations that the lease query treats alike (same pool, labels, features and
// accept: section). Queuing steps wakes as many waiters as there are steps,
// taken from the groups that may take them, longest-waiting first; and the
// Station that holds the run is the only one woken for a held run's step,
// because no other runner may take it while the holder is seen.
//
// A woken Station that finds nothing passes the wake on to the next waiter, a
// few times (leaseHops), and goes to the back of its group, so that no waiter
// is asked again before the others of its group. Whatever this misses is found
// by a sweep every recheckEvery, which wakes the longest-waiting Station of
// each group (and at the time a retry becomes due): a bounded cost for each
// kind of Station, not for each Station, and the only thing that is needed for
// work queued by another server, for a holder that has gone, and for a Station
// that can take a step the hint did not predict. A waiter that is woken
// before it sleeps keeps its wake in a channel of one, so a wake is never lost.

// leaseHops is how many times a woken Station that finds nothing passes the
// wake on.
const leaseHops = 3

// leaseScan is how many waiters of a group are looked at to find an idle one.
const leaseScan = 64

// leaseTicket is what a wake carries: who may take the work (nil for a
// sweep, which carries no hint) and how many more times to pass it on.
type leaseTicket struct {
	hint *wakeHint
	hops int
}

type leaseWaiter struct {
	ch    chan struct{}
	info  RunnerInfo
	sig   string
	elem  *list.Element
	seq   uint64
	woken bool
	tk    leaseTicket
}

type leaseWaiters struct {
	mu       sync.Mutex
	seq      uint64
	groups   map[string]*list.List
	byRunner map[string]map[*leaseWaiter]struct{}
	n        int
	// busy is the runners known to hold a lease: the sweep reads it from the database, and a Station
	// that was just given a step is added at once. It only orders the waiters (idle ones first); a
	// stale entry costs a little time and never excludes a Station.
	busy    map[string]bool
	sweeper sync.Once
}

// leaseSignature names the group a waiter is in: Stations the lease query treats alike. It covers
// everything a refusal depends on, and an accept: section however long it is.
func leaseSignature(r RunnerInfo) string {
	labels := slices.Clone(r.Labels)
	slices.Sort(labels)
	feats := strings.Fields(r.Features)
	slices.Sort(feats)
	acc, _ := json.Marshal(r.Accept)
	if len(acc) > 64 {
		sum := sha256.Sum256(acc)
		acc = sum[:]
	}
	return fmt.Sprintf("%s|%s|%s|%v|%x|%s", runnerPoolName(r), r.Auth, strings.Join(feats, " "), labels, acc, r.Kind)
}

func (l *leaseWaiters) add(w *leaseWaiter) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.addLocked(w)
}

func (l *leaseWaiters) addLocked(w *leaseWaiter) {
	if l.groups == nil {
		l.groups, l.byRunner = map[string]*list.List{}, map[string]map[*leaseWaiter]struct{}{}
	}
	l.seq++
	w.seq = l.seq
	g := l.groups[w.sig]
	if g == nil {
		g = list.New()
		l.groups[w.sig] = g
	}
	w.elem = g.PushBack(w)
	if l.byRunner[w.info.ID] == nil {
		l.byRunner[w.info.ID] = map[*leaseWaiter]struct{}{}
	}
	l.byRunner[w.info.ID][w] = struct{}{}
	l.n++
}

// remove takes a waiter out when its Lease call ends. If it had been woken and has not looked
// (its client went away, say), the wake goes to another waiter, so that it is not lost.
func (l *leaseWaiters) remove(e *Engine, w *leaseWaiter) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.removeLocked(w)
	if w.woken {
		w.woken = false
		l.passOn(e, w, w.tk, 1)
	}
}

func (l *leaseWaiters) removeLocked(w *leaseWaiter) {
	if w.elem == nil {
		return
	}
	g := l.groups[w.sig]
	g.Remove(w.elem)
	if g.Len() == 0 {
		delete(l.groups, w.sig)
	}
	w.elem = nil
	delete(l.byRunner[w.info.ID], w)
	if len(l.byRunner[w.info.ID]) == 0 {
		delete(l.byRunner, w.info.ID)
	}
	l.n--
}

// signal gives a waiter its wake. The channel holds one, so a waiter that is
// not asleep yet finds it when it is.
func (l *leaseWaiters) signal(w *leaseWaiter, tk leaseTicket) {
	w.woken = true
	w.tk = tk
	select {
	case w.ch <- struct{}{}:
	default:
	}
}

// pick returns the waiter of a group to wake: the longest-waiting one that is not woken already
// and is not known to be busy, else the longest-waiting one that is not woken; never skip.
func (l *leaseWaiters) pick(g *list.List, skip *leaseWaiter) *leaseWaiter {
	var first *leaseWaiter
	i := 0
	for el := g.Front(); el != nil && i < leaseScan; el, i = el.Next(), i+1 {
		w := el.Value.(*leaseWaiter)
		if w.woken || w == skip {
			continue
		}
		if !l.busy[w.info.ID] {
			return w
		}
		if first == nil {
			first = w
		}
	}
	return first
}

// wakeOnePerKind wakes one Station of each group, idle ones first. busy, if not nil, replaces what
// is known of which runners hold a lease.
func (l *leaseWaiters) wakeOnePerKind(busy map[string]bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if busy != nil {
		l.busy = busy
	}
	for _, g := range l.groups {
		if w := l.pick(g, nil); w != nil {
			l.signal(w, leaseTicket{nil, leaseHops})
		}
	}
}

// wakeFor wakes up to h.N waiters that may take the steps h describes.
func (l *leaseWaiters) wakeFor(e *Engine, h wakeHint, hops int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.wakeLocked(e, h, hops, h.N, nil)
}

func (l *leaseWaiters) wakeLocked(e *Engine, h wakeHint, hops, n int, skip *leaseWaiter) {
	n = min(n, l.n)
	if h.Holder != "" {
		for w := range l.byRunner[h.Holder] {
			if n == 0 {
				break
			}
			if !w.woken && w != skip {
				l.signal(w, leaseTicket{&h, hops})
				n--
			}
		}
		if !h.Any {
			return // no other runner may take a held run's step while its holder is seen
		}
	}
	// The groups whose Stations may take the steps, worked out once.
	sel := h.selector()
	var ok []*list.List
	for _, g := range l.groups {
		if e.refusesRun(g.Front().Value.(*leaseWaiter).info, h.Project, h.Event, sel) == "" {
			ok = append(ok, g)
		}
	}
	for ; n > 0; n-- {
		var best *leaseWaiter
		for _, g := range ok {
			if w := l.pick(g, skip); w != nil && (best == nil || l.better(w, best)) {
				best = w
			}
		}
		if best == nil {
			return
		}
		l.signal(best, leaseTicket{&h, hops})
	}
}

// better says whether waiter a should be woken before b: an idle one before a busy one, then the
// longer-waiting.
func (l *leaseWaiters) better(a, b *leaseWaiter) bool {
	if ab, bb := l.busy[a.info.ID], l.busy[b.info.ID]; ab != bb {
		return !ab
	}
	return a.seq < b.seq
}

// passOn gives a wake that found nothing to another waiter: by the hint if there is one, else to
// the next of the same group (a sweep's wake). skip is the waiter that is passing it on.
func (l *leaseWaiters) passOn(e *Engine, w *leaseWaiter, tk leaseTicket, atLeast int) {
	hops := max(tk.hops, atLeast)
	if hops <= 0 {
		return
	}
	switch {
	case tk.hint != nil:
		l.wakeLocked(e, *tk.hint, hops-1, 1, w)
	case l.groups[w.sig] != nil:
		if x := l.pick(l.groups[w.sig], w); x != nil {
			l.signal(x, leaseTicket{nil, hops - 1})
		}
	}
}

// settle is called by a waiter as it starts a round of looking: it takes the
// ticket of the wake that brought it, and clears the wake.
func (l *leaseWaiters) settle(w *leaseWaiter) leaseTicket {
	l.mu.Lock()
	defer l.mu.Unlock()
	tk := w.tk
	w.tk, w.woken = leaseTicket{}, false
	select {
	case <-w.ch:
	default:
	}
	return tk
}

// foundNothing is called by a waiter that was woken and found no step: it
// passes the wake on, and goes to the back of its group.
func (l *leaseWaiters) foundNothing(e *Engine, w *leaseWaiter, tk leaseTicket, woken bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !woken {
		return
	}
	l.removeLocked(w)
	l.addLocked(w)
	l.passOn(e, w, tk, 0)
}

// gotJob is called when a runner was given a step.
func (l *leaseWaiters) gotJob(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.busy == nil {
		l.busy = map[string]bool{}
	}
	l.busy[id] = true
}

// Lease hands the oldest queued step a runner may take to it, waiting up to
// wait for one to become available. It returns nil, nil if there is none. It
// stops waiting when ctx ends, for example because the runner disconnected.
//
// The steps of a run share a workspace, which lives on one runner. So once a
// runner has taken a step of a run, it holds the run: the run's later steps
// are given only to it, for as long as it is seen (it leases, heartbeats or
// sends logs) at least every RunnerTimeout. After that, or once it has said
// it is leaving, any runner may take the run over and carries on in a fresh
// workspace. All of this is decided from the database, so it holds however
// many servers there are.
//
// Steps of runs nobody holds go to any runner, but a runner that is already
// working leaves them to a runner that is doing nothing, if one has been
// seen within the lease TTL, so that runs spread across runners.
func (e *Engine) Lease(ctx context.Context, r RunnerInfo, wait time.Duration) (*Job, error) {
	select {
	case <-e.stop:
		return nil, ErrClosed
	default:
	}
	if !r.Scope.Valid() {
		// A Runner whose Organization the caller did not say is refused, never served as some other Organization's.
		return nil, fmt.Errorf("%w: the runner has no Organization (RunnerInfo.Scope)", ErrInvalid)
	}
	// The identity is read once for the poll's first look: touchRunner and the first tryLease take it as checked.
	if r.Auth == AuthIdentity && e.knows(schemaIdentity) {
		if err := e.identityUsable(r.ID); err != nil {
			return nil, err
		}
	}
	e.touchRunnerChecked(r, true)
	w := &leaseWaiter{ch: make(chan struct{}, 1), info: r, sig: leaseSignature(r)}
	e.leases.add(w) // before the first look, so that nothing queued from now on is missed
	defer e.leases.remove(e, w)
	e.leases.sweeper.Do(func() { go e.sweepLeases() })
	timer := time.NewTimer(wait)
	defer timer.Stop()
	woken, checked := false, true
	for {
		tk := e.leases.settle(w)
		job, err := e.tryLease(r, checked)
		checked = false
		if err != nil {
			return nil, err
		}
		if job != nil {
			e.leases.gotJob(r.ID)
			return job, nil
		}
		e.leases.foundNothing(e, w, tk, woken)
		select {
		case <-w.ch:
			woken = true
		case <-timer.C:
			return nil, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-e.stop:
			return nil, ErrClosed
		}
	}
}

// sweepLeases wakes one Station of each group, idle ones first, about every recheckEvery (a little
// earlier or later, so that servers do not sweep together) and when a retry that waits becomes
// due. It does nothing while no step is queued. It runs until the engine stops.
func (e *Engine) sweepLeases() {
	for {
		next := recheckEvery*3/4 + rand.N(recheckEvery/2)
		e.leases.mu.Lock()
		waiting := e.leases.n > 0
		e.leases.mu.Unlock()
		if waiting {
			if due := e.nextRetryDue(e.now().UnixMilli()); due > 0 {
				next = min(next, time.Duration(due-e.now().UnixMilli())*time.Millisecond+10*time.Millisecond)
			}
		}
		t := time.NewTimer(max(next, 10*time.Millisecond))
		select {
		case <-e.stop:
			t.Stop()
			return
		case <-t.C:
		}
		if busy, any := e.sweepFacts(); any {
			e.leases.wakeOnePerKind(busy)
		}
	}
}
