package engine

import (
	"container/list"
	"context"
	"fmt"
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
	sweeper  sync.Once
}

func leaseSignature(r RunnerInfo) string {
	return fmt.Sprintf("%s|%s|%s|%v|%s|%s", runnerPoolName(r), r.Auth, r.Features, r.Labels, encodeAccept(r), r.Kind)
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

func (l *leaseWaiters) remove(w *leaseWaiter) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.removeLocked(w)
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

// frontOf returns the longest-waiting waiter of a group that is not already woken.
func frontOf(g *list.List) *leaseWaiter {
	for el := g.Front(); el != nil; el = el.Next() {
		if w := el.Value.(*leaseWaiter); !w.woken {
			return w
		}
	}
	return nil
}

// wakeOnePerKind wakes the longest-waiting Station of each group.
func (l *leaseWaiters) wakeOnePerKind() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, g := range l.groups {
		if w := frontOf(g); w != nil {
			l.signal(w, leaseTicket{})
		}
	}
}

// wakeFor wakes up to h.N waiters that may take the steps h describes.
func (l *leaseWaiters) wakeFor(e *Engine, h wakeHint, hops int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.wakeLocked(e, h, hops, h.N)
}

func (l *leaseWaiters) wakeLocked(e *Engine, h wakeHint, hops, n int) {
	if h.Holder != "" {
		for w := range l.byRunner[h.Holder] {
			if n == 0 {
				break
			}
			if !w.woken {
				l.signal(w, leaseTicket{&h, hops})
				n--
			}
		}
		if !h.Any {
			return // no other runner may take a held run's step while its holder is seen
		}
	}
	sel := h.selector()
	for ; n > 0; n-- {
		var best *leaseWaiter
		for _, g := range l.groups {
			w := frontOf(g)
			if w == nil || (best != nil && best.seq < w.seq) {
				continue
			}
			if e.refusesRun(w.info, h.Project, h.Event, sel) != "" {
				continue
			}
			best = w
		}
		if best == nil {
			return
		}
		l.signal(best, leaseTicket{&h, hops})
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
	if tk.hint != nil && tk.hops > 0 {
		l.wakeLocked(e, *tk.hint, tk.hops-1, 1)
	}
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
	e.touchRunner(r)
	w := &leaseWaiter{ch: make(chan struct{}, 1), info: r, sig: leaseSignature(r)}
	e.leases.add(w) // before the first look, so that nothing queued from now on is missed
	defer e.leases.remove(w)
	e.leases.sweeper.Do(func() { go e.sweepLeases() })
	timer := time.NewTimer(wait)
	defer timer.Stop()
	woken := false
	for {
		tk := e.leases.settle(w)
		job, err := e.tryLease(r)
		if err != nil || job != nil {
			return job, err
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

// sweepLeases wakes the longest-waiting Station of each group every
// recheckEvery, and when a retry that waits becomes due. It runs until the
// engine stops.
func (e *Engine) sweepLeases() {
	for {
		next := recheckEvery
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
		e.leases.wakeOnePerKind()
	}
}
