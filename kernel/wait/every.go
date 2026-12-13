package wait

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// ErrNoPeriod is returned by Every when the period is not more than zero.
var ErrNoPeriod = errors.New("wait: a period must be more than zero")

// Beat is the rhythm of one Every: a channel that carries one tick for each period, and a way to end it.
type Beat interface {
	// Ticks carries a tick each period. A tick that nobody is ready for is dropped, never queued.
	Ticks() <-chan time.Time
	// Stop ends the rhythm.
	Stop()
}

// Pacer makes the rhythms of Every. Real is the machine's clock; NewFakePacer is one a test moves by hand.
type Pacer interface {
	// Beat starts a rhythm of the given period.
	Beat(period time.Duration) Beat
}

type realPacer struct{}

// Real returns the Pacer of the machine's clock.
func Real() Pacer { return realPacer{} }

type realBeat struct{ t *time.Ticker }

func (realPacer) Beat(period time.Duration) Beat { return realBeat{t: time.NewTicker(period)} }

func (b realBeat) Ticks() <-chan time.Time { return b.t.C }

func (b realBeat) Stop() { b.t.Stop() }

// Every runs fn once each period until ctx ends, on the machine's clock, and returns why it ended. It is for periodic work (the
// heartbeat of a stream) and cannot express a retry: fn returns nothing, so it cannot ask to be run again, and the period is
// fixed, so there is no back-off. A fn that takes longer than the period makes the ticks it missed be skipped, not queued, and a
// panic in fn is not caught. Work that tries again after a failure is a job, not a loop.
func Every(ctx context.Context, period time.Duration, fn func(context.Context)) error {
	return EveryOn(ctx, Real(), period, fn)
}

// EveryOn is Every on the rhythm of a Pacer, so that a test moves time by hand.
func EveryOn(ctx context.Context, p Pacer, period time.Duration, fn func(context.Context)) error {
	if period <= 0 {
		return ErrNoPeriod
	}
	b := p.Beat(period)
	defer b.Stop()
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait: every %s ended: %w", period, ctx.Err())
		case <-b.Ticks():
			if ctx.Err() != nil {
				return fmt.Errorf("wait: every %s ended: %w", period, ctx.Err())
			}
			fn(ctx)
		}
	}
}

// FakePacer is a Pacer whose time moves only when Advance says so.
type FakePacer struct {
	mu    sync.Mutex
	beats []*fakeBeat
}

// NewFakePacer returns a FakePacer.
func NewFakePacer() *FakePacer { return &FakePacer{} }

type fakeBeat struct {
	period  time.Duration
	elapsed time.Duration
	ticks   chan time.Time
	p       *FakePacer
}

// Beat starts a rhythm that ticks as Advance passes its period.
func (p *FakePacer) Beat(period time.Duration) Beat {
	b := &fakeBeat{period: period, ticks: make(chan time.Time, 1), p: p}
	p.mu.Lock()
	p.beats = append(p.beats, b)
	p.mu.Unlock()
	return b
}

// Beats says how many rhythms are running, so a test can wait for one to start without sleeping.
func (p *FakePacer) Beats() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.beats)
}

// Advance moves the time by d: each running rhythm gets one tick for each period that passed (a tick nobody is ready for is
// dropped, as with the real clock).
func (p *FakePacer) Advance(d time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, b := range p.beats {
		b.elapsed += d
		for b.elapsed >= b.period {
			b.elapsed -= b.period
			select {
			case b.ticks <- time.Time{}:
			default:
			}
		}
	}
}

func (b *fakeBeat) Ticks() <-chan time.Time { return b.ticks }

func (b *fakeBeat) Stop() {
	b.p.mu.Lock()
	defer b.p.mu.Unlock()
	for i, x := range b.p.beats {
		if x == b {
			b.p.beats = append(b.p.beats[:i], b.p.beats[i+1:]...)
			return
		}
	}
}
