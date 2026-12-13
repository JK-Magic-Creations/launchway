package api

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/internal/door"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// The kinds of entry the API part writes besides the call entry the Recorder writes for it (entry.CallKind).
const (
	// KindDenied is one denial of a caller inside an Organization.
	KindDenied entry.Kind = "api.denied"
	// KindDeniedCount is the number of denials of one caller and operation in one window that were not recorded one by one.
	KindDeniedCount entry.Kind = "api.denied_count"
	// KindRead is one read of an operation whose reads are recorded (x-launchway-recorded-read): the Organization's trail, or the
	// private fields of one of its entries.
	KindRead entry.Kind = "api.read"
)

// Kinds are the kinds of entry the API part declares.
func Kinds() []entry.Spec {
	return []entry.Spec{
		{Kind: KindDenied, Explain: "A caller was refused an operation inside the Organization."},
		{Kind: KindDeniedCount, Explain: "A caller was refused an operation more times in one minute than are recorded one by one.", Fields: []entry.Field{
			{Name: "count", Type: entry.FieldInt}, {Name: "from", Type: entry.FieldTime}, {Name: "until", Type: entry.FieldTime},
		}},
		{Kind: KindRead, Explain: "A caller read records of the Organization whose reading is itself recorded, such as its audit trail."},
	}
}

// DeclareKinds declares the API part's kinds in the registry the server's Recorder is made from. The wiring calls it before the
// Recorder is made, which freezes the registry.
func DeclareKinds(reg *entry.Registry) error { return reg.Declare("api", Kinds()...) }

// The limits of the record of denials. A caller that is refused an operation of an Organization has its first DeniedIndividually
// denials in a minute recorded one by one; the rest of that minute are counted, and the count is recorded once when the minute is
// over, so that a caller who is refused again and again cannot fill the Organization's ledger.
const (
	DeniedIndividually = 20
	denialWindow       = time.Minute
	// denialQueue is how many denials may wait to be recorded; a denial that finds the queue full is not recorded (DenialDropped).
	denialQueue = 1024
	// maxDenialWindows is how many callers, operations and Organizations are counted at once; a denial past it is not recorded.
	maxDenialWindows = 100_000
)

// DenialRecord says what became of one denial, or of one window's count, for the Metrics hook.
type DenialRecord string

// What became of a denial.
const (
	// DenialRecorded: an entry of KindDenied was written.
	DenialRecorded DenialRecord = "recorded"
	// DenialCounted: the denial was past the first DeniedIndividually of its window and is in the window's count.
	DenialCounted DenialRecord = "counted"
	// DenialCountRecorded: the count of a window was written as an entry of KindDeniedCount.
	DenialCountRecorded DenialRecord = "count_recorded"
	// DenialDropped: the queue or the table of windows was full, and the denial is in no entry.
	DenialDropped DenialRecord = "dropped"
	// DenialFailed: the Recorder refused the entry (or its count's), which is lost; the error is logged.
	DenialFailed DenialRecord = "failed"
	// DenialGone: the Organization is being deleted or is deleted, and its ledger takes no entry; the denial is in no entry.
	DenialGone DenialRecord = "gone"
)

// denial is one refusal waiting to be recorded.
type denial struct {
	scope  tenancy.Scope
	caller door.Caller
	at     time.Time
}

type denialKey struct {
	org, principal uuid.UUID
	operation      string
}

// denialCount is the window of one key: when it began, how many denials it has had, and whom and where they are about.
type denialCount struct {
	from   time.Time
	n      int
	scope  tenancy.Scope
	caller door.Caller
}

// denials records the denials of callers inside an Organization off the path of the request: the request only puts the denial on
// a queue, so a denial and an Organization that does not exist are answered after the same work (API-5), and the entry is written
// by a task of the server, in a transaction of its own. The windows are kept in the memory of one server: with several servers,
// each records its own first DeniedIndividually.
type denials struct {
	cfg   Config
	queue chan denial

	mu      sync.Mutex
	windows map[denialKey]*denialCount

	tasks []*spawn.Task

	// lost counts the denials that are in no entry since the last report: dropped (the queue or the table of windows was full)
	// and failed (the Recorder refused the entry), with the last refusal. reportLost logs them at most once a minute.
	lostMu  sync.Mutex
	dropped int64
	failed  int64
	lastErr error
}

// startDenials starts the two tasks of the record of denials for the life of the server: one writes each denial as it comes, the
// other writes the counts of the windows that have ended, once a minute.
func startDenials(life context.Context, cfg Config) *denials {
	d := &denials{cfg: cfg, queue: make(chan denial, denialQueue), windows: map[denialKey]*denialCount{}}
	d.tasks = []*spawn.Task{
		spawn.Go(life, "api-denials", func(ctx context.Context) error {
			for {
				select {
				case <-ctx.Done():
					return nil
				case one := <-d.queue:
					d.handle(ctx, one)
				}
			}
		}),
		spawn.Go(life, "api-denial-counts", func(ctx context.Context) error {
			return wait.EveryOn(ctx, cfg.DenialPacer, denialWindow, func(ctx context.Context) {
				d.flush(ctx, false)
				d.reportLost(ctx)
			})
		}),
	}
	return d
}

// offer puts a denial on the queue without waiting; a full queue drops it.
func (d *denials) offer(one denial) {
	select {
	case d.queue <- one:
	default:
		d.drop()
	}
}

// drop counts a denial that is in no entry because the queue or the table of windows was full.
func (d *denials) drop() {
	d.lostMu.Lock()
	d.dropped++
	d.lostMu.Unlock()
	d.cfg.Metrics.ObserveDenial(DenialDropped)
}

// reportLost writes one log line with the denials dropped and failed since the last report, when there were any. The task of the
// counts calls it once a minute, and stop once more, so a flood of lost denials is one line a minute, not one a denial.
func (d *denials) reportLost(ctx context.Context) {
	d.lostMu.Lock()
	dropped, failed, last := d.dropped, d.failed, d.lastErr
	d.dropped, d.failed, d.lastErr = 0, 0, nil
	d.lostMu.Unlock()
	if dropped == 0 && failed == 0 {
		return
	}
	d.cfg.Logger.LogAttrs(ctx, slog.LevelError, "denials were not recorded", slog.Int64("dropped", dropped), slog.Int64("failed", failed), slog.Any("last_error", last))
}

// handle writes one denial, or counts it when its window has had DeniedIndividually already. A denial of a new window first writes
// the count of the window before it, when that had any.
func (d *denials) handle(ctx context.Context, one denial) {
	key := denialKey{org: one.scope.Organization().ID(), principal: one.caller.Actor.Ref, operation: one.caller.Call.Operation}
	from := one.at.Truncate(denialWindow)
	d.mu.Lock()
	var ended *denialCount
	w := d.windows[key]
	if w != nil && !w.from.Equal(from) {
		ended, w = w, nil
		delete(d.windows, key)
	}
	if w == nil && len(d.windows) >= maxDenialWindows {
		d.mu.Unlock()
		d.writeCount(ctx, ended)
		d.drop()
		return
	}
	if w == nil {
		w = &denialCount{from: from, scope: one.scope, caller: one.caller}
		w.caller.Call.Request = ""
		d.windows[key] = w
	}
	w.n++
	individual := w.n <= DeniedIndividually
	d.mu.Unlock()
	d.writeCount(ctx, ended)
	if !individual {
		d.cfg.Metrics.ObserveDenial(DenialCounted)
		return
	}
	e := entry.Entry{Kind: KindDenied, Target: entry.TargetOfCall(key.org), Outcome: entry.Denied}
	d.result(door.Record(ctx, one.scope, d.cfg.Recorder, one.caller, e), DenialRecorded)
}

// flush writes the counts of the windows that have ended (all of them when the server stops) and forgets those windows.
func (d *denials) flush(ctx context.Context, all bool) {
	now := d.cfg.Clock.Now()
	var ended []*denialCount
	d.mu.Lock()
	for k, w := range d.windows {
		if all || !now.Before(w.from.Add(denialWindow)) {
			ended = append(ended, w)
			delete(d.windows, k)
		}
	}
	d.mu.Unlock()
	for _, w := range ended {
		d.writeCount(ctx, w)
	}
}

// writeCount writes the count of a window that has ended, when more denials came in it than were recorded one by one.
func (d *denials) writeCount(ctx context.Context, w *denialCount) {
	if w == nil || w.n <= DeniedIndividually {
		return
	}
	org := w.scope.Organization().ID()
	e := entry.Entry{Kind: KindDeniedCount, Target: entry.TargetOfCall(org), Outcome: entry.Denied, Facts: map[string]any{
		"count": int64(w.n - DeniedIndividually), "from": w.from, "until": w.from.Add(denialWindow),
	}}
	d.result(door.Record(ctx, w.scope, d.cfg.Recorder, w.caller, e), DenialCountRecorded)
}

func (d *denials) result(err error, ok DenialRecord) {
	if errors.Is(err, tenancy.ErrGone) {
		d.cfg.Metrics.ObserveDenial(DenialGone)
		return
	}
	if err != nil {
		d.lostMu.Lock()
		d.failed++
		d.lastErr = err
		d.lostMu.Unlock()
		d.cfg.Metrics.ObserveDenial(DenialFailed)
		return
	}
	d.cfg.Metrics.ObserveDenial(ok)
}

// stop waits for the tasks to end (the server's life has ended), records the denials still queued, and writes the count of every
// window, ended or not, with the context of the shutdown.
func (d *denials) stop(ctx context.Context) {
	for _, t := range d.tasks {
		if err := t.Wait(ctx); err != nil {
			d.cfg.Logger.LogAttrs(ctx, slog.LevelError, "a task of the record of denials failed", slog.String("task", t.Name()), slog.Any("error", err))
		}
	}
	for {
		select {
		case one := <-d.queue:
			d.handle(ctx, one)
		default:
			d.flush(ctx, true)
			d.reportLost(ctx)
			return
		}
	}
}
