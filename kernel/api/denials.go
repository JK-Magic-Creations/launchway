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
	// private fields of one of its entries. Its facts say what was searched.
	KindRead entry.Kind = "api.read"
	// KindReadCount is the number of reads of one caller and operation in one window that were not recorded one by one.
	KindReadCount entry.Kind = "api.read_count"
)

// countFields are the facts of an entry that counts what was not recorded one by one in a window.
func countFields() []entry.Field {
	return []entry.Field{{Name: "count", Type: entry.FieldInt}, {Name: "from", Type: entry.FieldTime}, {Name: "until", Type: entry.FieldTime}}
}

// ReadFields are the facts an entry of KindRead may carry: what the read searched, in ids and declared values only (the kind,
// actor, target or request it filtered by, its window and its page size), never text a caller wrote. The filters are named
// filter_*, apart from the kind, actor and target every entry has.
func ReadFields() []entry.Field {
	return []entry.Field{
		{Name: "filter_kind", Type: entry.FieldString, Max: 64}, {Name: "filter_actor", Type: entry.FieldUUID},
		{Name: "filter_target", Type: entry.FieldUUID}, {Name: "filter_request", Type: entry.FieldUUID}, {Name: "from", Type: entry.FieldTime}, {Name: "until", Type: entry.FieldTime},
		{Name: "limit", Type: entry.FieldInt},
	}
}

// Kinds are the kinds of entry the API part declares.
func Kinds() []entry.Spec {
	return []entry.Spec{
		{Kind: KindDenied, Explain: "A caller was refused an operation inside the Organization."},
		{Kind: KindDeniedCount, Explain: "A caller was refused an operation more times in one minute than are recorded one by one.", Fields: countFields()},
		{Kind: KindRead, Explain: "A caller read records of the Organization whose reading is itself recorded, such as its audit trail.", Fields: ReadFields()},
		{Kind: KindReadCount, Explain: "A caller read records whose reading is recorded more times in one minute than are recorded one by one.", Fields: countFields()},
	}
}

// DeclareKinds declares the API part's kinds in the registry the server's Recorder is made from. The wiring calls it before the
// Recorder is made, which freezes the registry.
func DeclareKinds(reg *entry.Registry) error { return reg.Declare("api", Kinds()...) }

// The limits of the record of denials and of windowed reads. A caller that is refused an operation of an Organization has its first
// DeniedIndividually denials in a minute recorded one by one; the rest of that minute are counted, and the count is recorded once
// when the minute is over, so that a caller who is refused again and again cannot fill the Organization's ledger. A read recorded
// windowed (x-launchway-recorded-read: windowed) follows the same rule with ReadIndividually.
const (
	DeniedIndividually = 20
	ReadIndividually   = DeniedIndividually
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

type windowKey struct {
	org, principal uuid.UUID
	operation      string
}

// window is the minute of one key: when it began, how many it has had, and whom and where they are about.
type window struct {
	from   time.Time
	n      int
	scope  tenancy.Scope
	caller door.Caller
}

// tally keeps the windows of one kind of record (denials, or windowed reads): the first `individually` of a caller, operation and
// Organization in a minute are entries, the rest are counted, and the count is one entry of countKind once the minute is over.
type tally struct {
	countKind    entry.Kind
	outcome      entry.Outcome
	individually int

	mu      sync.Mutex
	windows map[windowKey]*window
}

func newTally(countKind entry.Kind, outcome entry.Outcome, individually int) *tally {
	return &tally{countKind: countKind, outcome: outcome, individually: individually, windows: map[windowKey]*window{}}
}

// admit counts one more at `at` for the caller in the scope: individual says it is among the first of its window, ended is the
// window of the same key that ended before it (its count is due), and full says the table of windows had no room, so it is in no
// window at all.
func (t *tally) admit(scope tenancy.Scope, caller door.Caller, at time.Time) (individual bool, ended *window, full bool) {
	key := windowKey{org: scope.Organization().ID(), principal: caller.Actor.Ref, operation: caller.Call.Operation}
	from := at.Truncate(denialWindow)
	t.mu.Lock()
	defer t.mu.Unlock()
	w := t.windows[key]
	if w != nil && !w.from.Equal(from) {
		ended, w = w, nil
		delete(t.windows, key)
	}
	if w == nil && len(t.windows) >= maxDenialWindows {
		return false, ended, true
	}
	if w == nil {
		w = &window{from: from, scope: scope, caller: caller}
		w.caller.Call.Request = ""
		t.windows[key] = w
	}
	w.n++
	return w.n <= t.individually, ended, false
}

// due removes and returns the windows that have ended at now (all of them when all is set).
func (t *tally) due(now time.Time, all bool) []*window {
	var ended []*window
	t.mu.Lock()
	for k, w := range t.windows {
		if all || !now.Before(w.from.Add(denialWindow)) {
			ended = append(ended, w)
			delete(t.windows, k)
		}
	}
	t.mu.Unlock()
	return ended
}

// count is the entry of a window that has ended, when more came in it than were recorded one by one; nil when none was counted.
func (t *tally) count(w *window) *entry.Entry {
	if w == nil || w.n <= t.individually {
		return nil
	}
	return &entry.Entry{Kind: t.countKind, Target: entry.TargetOfCall(w.scope.Organization().ID()), Outcome: t.outcome, Facts: map[string]any{
		"count": int64(w.n - t.individually), "from": w.from, "until": w.from.Add(denialWindow),
	}}
}

// denials records the denials of callers inside an Organization off the path of the request: the request only puts the denial on
// a queue, so a denial and an Organization that does not exist are answered after the same work (API-5), and the entry is written
// by a task of the server, in a transaction of its own. The windows are kept in the memory of one server: with several servers,
// each records its own first DeniedIndividually.
type denials struct {
	cfg   Config
	queue chan denial

	denied *tally
	// reads are the windows of the reads recorded windowed; their counts are written by the same task as the counts of denials.
	reads *tally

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
	d := &denials{
		cfg: cfg, queue: make(chan denial, denialQueue),
		denied: newTally(KindDeniedCount, entry.Denied, DeniedIndividually), reads: newTally(KindReadCount, entry.Succeeded, ReadIndividually),
	}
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
	d.cfg.Logger.LogAttrs(ctx, slog.LevelError, "denials or counts of reads were not recorded", slog.Int64("dropped", dropped), slog.Int64("failed", failed), slog.Any("last_error", last))
}

// handle writes one denial, or counts it when its window has had DeniedIndividually already. A denial of a new window first writes
// the count of the window before it, when that had any.
func (d *denials) handle(ctx context.Context, one denial) {
	individual, ended, full := d.denied.admit(one.scope, one.caller, one.at)
	d.writeCount(ctx, d.denied, ended)
	switch {
	case full:
		d.drop()
	case !individual:
		d.cfg.Metrics.ObserveDenial(DenialCounted)
	default:
		e := entry.Entry{Kind: KindDenied, Target: entry.TargetOfCall(one.scope.Organization().ID()), Outcome: entry.Denied}
		d.result(door.Record(ctx, one.scope, d.cfg.Recorder, one.caller, e), DenialRecorded)
	}
}

// refused writes an entry of a refusal that says more than a denial does, now and not by the task, or counts it when the caller's window has had
// DeniedIndividually already; one that finds the table of windows full is written.
func (d *denials) refused(ctx context.Context, scope tenancy.Scope, caller door.Caller, e entry.Entry) error {
	individual, ended, full := d.denied.admit(scope, caller, d.cfg.Clock.Now())
	d.writeCount(ctx, d.denied, ended)
	if !individual && !full {
		d.cfg.Metrics.ObserveDenial(DenialCounted)
		return nil
	}
	err := door.Record(ctx, scope, d.cfg.Recorder, caller, e)
	d.result(err, DenialRecorded)
	return err
}

// read says whether a windowed read at `at` is recorded one by one, and returns the caller's window that ended before it, whose
// count the caller writes (writeCount) once its own transaction is over. A read that finds the table of windows full is recorded
// one by one: a read is never left out of the record.
func (d *denials) read(scope tenancy.Scope, caller door.Caller, at time.Time) (bool, *window) {
	individual, ended, full := d.reads.admit(scope, caller, at)
	return individual || full, ended
}

// flush writes the counts of the windows that have ended (all of them when the server stops) and forgets those windows.
func (d *denials) flush(ctx context.Context, all bool) {
	now := d.cfg.Clock.Now()
	for _, t := range []*tally{d.denied, d.reads} {
		for _, w := range t.due(now, all) {
			d.writeCount(ctx, t, w)
		}
	}
}

// writeCount writes the count of a window that has ended, when more came in it than were recorded one by one.
func (d *denials) writeCount(ctx context.Context, t *tally, w *window) {
	e := t.count(w)
	if e == nil {
		return
	}
	err := door.Record(ctx, w.scope, d.cfg.Recorder, w.caller, *e)
	if t == d.denied {
		d.result(err, DenialCountRecorded)
		return
	}
	if err != nil && !errors.Is(err, tenancy.ErrGone) {
		d.lostMu.Lock()
		d.failed++
		d.lastErr = err
		d.lostMu.Unlock()
	}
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
