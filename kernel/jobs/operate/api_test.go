package operate

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

func TestARegistryRefusesWhatItCannotRun(t *testing.T) {
	r := NewRegistry()
	h := func(context.Context, tenancy.Tx, Lease, []byte) error { return nil }
	run := func(context.Context, Lease) error { return nil }
	for name, err := range map[string]error{
		"empty kind":           r.register("", h, KindOptions{}),
		"no handler":           r.register("a", nil, KindOptions{}),
		"bad versions":         r.register("b", h, KindOptions{Version: 1, MinVersion: 2}),
		"a name with a space":  r.register("a b", h, KindOptions{}),
		"short period":         r.Every("fast", time.Millisecond, run),
		"no function":          r.Every("nofunc", time.Minute, nil),
		"singleton no func":    r.Singleton("single", nil),
		"unknown kind":         r.EveryOrganization("nothing", time.Minute),
		"overlong name":        r.register(strings.Repeat("x", 200), h, KindOptions{}),
		"uppercase kind":       r.register("Kind", h, KindOptions{}),
		"another bad":          r.Every("", time.Minute, run),
		"singleton empty name": r.Singleton("", run),
	} {
		if !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrUnknownKind) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := r.register("ok", h, KindOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := r.register("ok", h, KindOptions{}); !errors.Is(err, ErrDuplicateName) {
		t.Errorf("a kind twice: %v", err)
	}
	if err := r.EveryOrganization("ok", time.Millisecond); !errors.Is(err, ErrInvalid) {
		t.Errorf("a short period: %v", err)
	}
	if err := r.Every("s", time.Minute, run); err != nil {
		t.Fatal(err)
	}
	if err := r.Every("s", time.Minute, run); !errors.Is(err, ErrDuplicateName) {
		t.Errorf("a schedule twice: %v", err)
	}
	if err := r.Singleton("s", run); err != nil {
		t.Errorf("a singleton may share the name of a schedule: %v", err)
	}
	if err := r.Singleton("s", run); !errors.Is(err, ErrDuplicateName) {
		t.Errorf("a singleton twice: %v", err)
	}
}

func TestAQueueNeedsItsPartsAndSealsTheRegistry(t *testing.T) {
	w := newWorld(t, nil, nil)
	rec := recordtest.Memory()
	for name, cfg := range map[string]Config{
		"no cell":        {Registry: w.reg, Crypt: w.keys, Clock: w.clock, Recorder: rec, Units: w.units},
		"no registry":    {Cell: w.cell, Crypt: w.keys, Clock: w.clock, Recorder: rec, Units: w.units},
		"no keys":        {Cell: w.cell, Registry: w.reg, Clock: w.clock, Recorder: rec, Units: w.units},
		"no clock":       {Cell: w.cell, Registry: w.reg, Crypt: w.keys, Recorder: rec, Units: w.units},
		"no recorder":    {Cell: w.cell, Registry: w.reg, Crypt: w.keys, Clock: w.clock, Units: w.units},
		"no end checker": {Cell: w.cell, Registry: w.reg, Crypt: w.keys, Clock: w.clock, Recorder: rec},
	} {
		if _, err := NewQueue(cfg); err == nil {
			t.Errorf("%s: a queue was made", name)
		}
	}
	if err := w.reg.register("late", func(context.Context, tenancy.Tx, Lease, []byte) error { return nil }, KindOptions{}); !errors.Is(err, ErrSealed) {
		t.Errorf("registering after the queue was made: %v", err)
	}
	if err := w.reg.EveryOrganization("late", time.Minute); !errors.Is(err, ErrSealed) {
		t.Errorf("a schedule after the queue was made: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r, err := w.q.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.q.Start(ctx); !errors.Is(err, ErrStarted) {
		t.Errorf("a second start: %v", err)
	}
	if err = r.Stop(ctx); err != nil {
		t.Errorf("stopping an idle server: %v", err)
	}
}

func TestEnqueueRefusesWhatCannotBeRun(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{}) }, nil)
	a := w.org("enq-a")
	try := func(kind string, payload any, opts ...Option) error {
		return tenancy.InOrg(t.Context(), a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			_, err := w.q.Enqueue(ctx, tx, a, kind, payload, opts...)
			return err
		})
	}
	big := strings.Repeat("x", MaxPayloadBytes)
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"a payload over the cap", try("note", big), ErrPayloadTooLarge},
		{"a payload that is not JSON", try("note", make(chan int)), ErrInvalid},
		{"raw bytes that are not JSON", try("note", json.RawMessage("{nope")), ErrInvalid},
		{"no attempts", try("note", nil, MaxAttempts(0)), ErrInvalid},
		{"a negative timeout", try("note", nil, Timeout(-time.Second)), ErrInvalid},
		{"a timeout over what a handler in a transaction may take", try("note", nil, Timeout(time.Minute)), ErrInvalid},
		{"a negative delay", try("note", nil, Delay(-time.Second)), ErrInvalid},
		{"an empty dedup key", try("note", nil, DedupKey("")), ErrInvalid},
		{"a bad kind", try("Bad Kind", nil), ErrInvalid},
		{"version zero", try("note", nil, PayloadVersion(0)), ErrInvalid},
	}
	for _, c := range cases {
		if !errors.Is(c.err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, c.err, c.want)
		}
	}
	if s := w.stats(a); s != (Stats{}) {
		t.Errorf("a refused enqueue left %+v", s)
	}
	err := tenancy.InOrg(t.Context(), a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := w.q.EnqueueMany(ctx, tx, a, "note", []any{1}, DedupKey("k"))
		return err
	})
	if !errors.Is(err, ErrInvalid) {
		t.Errorf("many jobs with one key: %v", err)
	}
	if _, err = w.q.Enqueue(t.Context(), nil, tenancy.Scope{}, "note", nil); err == nil {
		t.Error("an enqueue with no Organization was accepted")
	}
}

func TestADelayedOrScheduledJobWaitsForItsTimeAndAPriorityJobGoesFirst(t *testing.T) {
	var order []string
	w := newWorld(t, func(w *world) {
		register(t, w, "tag", func(_ context.Context, _ tenancy.Tx, _ Lease, payload []byte) error {
			order = append(order, string(payload))
			return nil
		}, KindOptions{})
	}, nil)
	a := w.org("when-a")
	w.enqueue(a, "tag", "later", Delay(time.Hour))
	w.enqueue(a, "tag", "at", RunAt(start.Add(2*time.Hour)))
	w.enqueue(a, "tag", "low")
	w.enqueue(a, "tag", "high", Priority(9))
	w.drain(w.q)
	if len(order) != 2 || order[0] != `"high"` || order[1] != `"low"` {
		t.Fatalf("ran %v, want the ready jobs, the higher priority first", order)
	}
	w.clock.Advance(90 * time.Minute)
	w.drain(w.q)
	w.clock.Advance(time.Hour)
	w.drain(w.q)
	if len(order) != 4 || order[2] != `"later"` || order[3] != `"at"` {
		t.Errorf("ran %v", order)
	}
}

func TestAWaitingJobCanBeCancelledAndAFailedJobRetried(t *testing.T) {
	var fail atomic.Bool
	fail.Store(true)
	w := newWorld(t, func(w *world) {
		register(t, w, "maybe", func(context.Context, tenancy.Tx, Lease, []byte) error {
			if fail.Load() {
				return errBoom
			}
			return nil
		}, KindOptions{})
	}, nil)
	a := w.org("cancel-a")
	waiting := w.enqueue(a, "maybe", nil, Delay(time.Hour))
	doomed := w.enqueue(a, "maybe", nil, MaxAttempts(1))
	w.drain(w.q)
	var cancelled, again, missing bool
	err := tenancy.InOrg(t.Context(), a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		if cancelled, err = w.q.Cancel(ctx, tx, a, waiting); err != nil {
			return err
		}
		if again, err = w.q.Cancel(ctx, tx, a, waiting); err != nil {
			return err
		}
		missing, err = w.q.Retry(ctx, tx, a, waiting)
		return err
	})
	if err != nil || !cancelled || again || missing {
		t.Fatalf("cancel: %v %v %v, %v", cancelled, again, missing, err)
	}
	if st := w.stuck(a); len(st) != 1 || st[0].ID != doomed || st[0].State != "failed" {
		t.Fatalf("stuck: %+v", st)
	}
	fail.Store(false)
	var retried bool
	err = tenancy.InOrg(t.Context(), a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		retried, err = w.q.Retry(ctx, tx, a, doomed)
		return err
	})
	if err != nil || !retried {
		t.Fatalf("retry: %v %v", retried, err)
	}
	if n := w.drain(w.q); n != 1 {
		t.Errorf("the retried job ran %d times", n)
	}
	if s := w.stats(a); s != (Stats{}) {
		t.Errorf("left behind %+v", s)
	}
}

func TestStatsSayHowManyJobsAreInEachStateAndHowLongTheOldestReadyOneWaited(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{}) }, nil)
	a := w.org("stats-a")
	w.enqueue(a, "note", `"x"`)
	w.enqueue(a, "note", `"y"`)
	w.enqueue(a, "note", `"z"`, Delay(time.Hour))
	w.clock.Advance(30 * time.Second)
	s := w.stats(a)
	if s.Pending != 2 || s.Scheduled != 1 || s.OldestReady < 29*time.Second || s.OldestReady > 31*time.Second {
		t.Errorf("stats %+v", s)
	}
}

// digestWorld is a world with a per-Organization schedule of the kind "digest"; the handler counts its runs and returns
// ErrStopSchedule once stop is set.
func digestWorld(t *testing.T) (w *world, runs *atomic.Int64, stop *atomic.Bool) {
	t.Helper()
	runs, stop = &atomic.Int64{}, &atomic.Bool{}
	w = newWorld(t, func(w *world) {
		register(t, w, "digest", func(context.Context, tenancy.Tx, Lease, []byte) error {
			runs.Add(1)
			if stop.Load() {
				return ErrStopSchedule
			}
			return nil
		}, KindOptions{})
		register(t, w, "plain", func(context.Context, tenancy.Tx, Lease, []byte) error { return nil }, KindOptions{})
		if err := w.reg.EveryOrganization("digest", time.Minute); err != nil {
			t.Fatal(err)
		}
	}, nil)
	return w, runs, stop
}

func (w *world) subscribe(scope tenancy.Scope, kind string) error {
	w.t.Helper()
	return tenancy.InOrg(w.t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return w.q.Subscribe(ctx, tx, scope, kind)
	})
}

const scheduleStep = time.Minute // a period of the digest schedule

// spreadMargin is more than the longest spread an Organization is given for a period of a minute.
const spreadMargin = 7 * time.Second

func TestAnOrganizationsOwnScheduleRunsEachPeriodAndMissedPeriodsAreNotMadeUp(t *testing.T) {
	w, runs, _ := digestWorld(t)
	a, idle := w.org("digest-a"), w.org("digest-idle")
	if err := w.subscribe(a, "digest"); err != nil {
		t.Fatal(err)
	}
	if err := w.subscribe(a, "digest"); err != nil {
		t.Fatalf("subscribing twice: %v", err)
	}
	if err := w.subscribe(a, "missing"); !errors.Is(err, ErrUnknownKind) {
		t.Errorf("an unknown kind: %v", err)
	}
	if n := w.drain(w.q); n != 0 {
		t.Fatalf("the schedule ran before its first period (%d)", n)
	}
	for period := 1; period <= 3; period++ {
		w.clock.Advance(scheduleStep + spreadMargin)
		if n := w.drain(w.q); n != 1 {
			t.Fatalf("period %d ran %d times", period, n)
		}
	}
	w.clock.Advance(10 * time.Minute)
	if n := w.drain(w.q); n != 1 || runs.Load() != 4 {
		t.Fatalf("after a gap: %d runs this time, %d in all", n, runs.Load())
	}
	if s := w.stats(idle); s != (Stats{}) {
		t.Errorf("an Organization that never subscribed has %+v", s)
	}
}

func TestAnOrganizationsOwnScheduleEndsWhenItIsUnsubscribedOrTheHandlerSaysStop(t *testing.T) {
	w, _, stop := digestWorld(t)
	a := w.org("digest-b")
	if err := w.subscribe(a, "plain"); !errors.Is(err, ErrNotPeriodic) {
		t.Errorf("a kind with no schedule: %v", err)
	}
	if err := w.subscribe(a, "digest"); err != nil {
		t.Fatal(err)
	}
	err := tenancy.InOrg(t.Context(), a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return w.q.Unsubscribe(ctx, tx, a, "digest")
	})
	if err != nil {
		t.Fatal(err)
	}
	w.clock.Advance(scheduleStep + spreadMargin)
	if n := w.drain(w.q); n != 0 {
		t.Errorf("an ended schedule ran %d times", n)
	}
	if err = w.subscribe(a, "digest"); err != nil {
		t.Fatal(err)
	}
	stop.Store(true)
	w.clock.Advance(scheduleStep + spreadMargin)
	w.drain(w.q)
	w.clock.Advance(scheduleStep + spreadMargin)
	if n := w.drain(w.q); n != 0 {
		t.Errorf("a schedule that said stop ran again")
	}
}

func TestALeaseOfNoQueueIsNeverAccepted(t *testing.T) {
	w := newWorld(t, nil, nil)
	a := w.org("lease-a")
	err := tenancy.InOrg(t.Context(), a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return Fenced(ctx, tx, Lease{})
	})
	if !errors.Is(err, ErrLeaseLost) {
		t.Errorf("an empty lease: %v", err)
	}
}

func TestAQueueWithNoStateClockUsesTheDatabasesTime(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{}) }, func(c *Config) {
		c.StateClock = nil
	})
	a := w.org("dbtime-a")
	w.enqueue(a, "note", `"x"`)
	w.enqueue(a, "note", `"later"`, Delay(time.Hour))
	if n := w.drain(w.q); n != 1 {
		t.Fatalf("ran %d jobs by the database's clock, want the one that is ready", n)
	}
}

func TestAnOrganizationsScheduleGoesOnWhenLeaseExpiriesUseUpTheAttempts(t *testing.T) {
	w, runs, _ := digestWorld(t)
	w.q.cfg.Retry = Retry{Base: time.Second, Limit: time.Second}
	a := w.org("digest-crash")
	if err := w.subscribe(a, "digest"); err != nil {
		t.Fatal(err)
	}
	w.clock.Advance(scheduleStep + spreadMargin)
	// Every worker that takes the run goes away before its handler is done, until the attempts are used up.
	for attempt := 1; attempt <= DefaultMaxAttempts; attempt++ {
		if c := claimFrom(t, w.q); c == nil || c.attempt != attempt {
			t.Fatalf("attempt %d: claimed %+v", attempt, c)
		}
		w.clock.Advance(31 * time.Second)
		if attempt < DefaultMaxAttempts {
			claimFrom(t, w.q) // finds the lease ended and makes the job wait for its back-off
			w.clock.Advance(2 * time.Second)
		}
	}
	claimFrom(t, w.q) // the last lease ended
	st := w.stuck(a)
	if len(st) != 1 || st[0].State != "failed" {
		t.Fatalf("stuck: %+v", st)
	}
	if st[0].Reason == "" {
		t.Error("a job failed by its leases says nothing of why")
	}
	if s := w.stats(a); s.Failed != 1 || s.Scheduled != 1 {
		t.Errorf("the failure is visible and the next run is made: %+v", s)
	}
	if w.obs.count(Failed) != 1 {
		t.Errorf("the observer saw %d failures, want 1", w.obs.count(Failed))
	}
	w.clock.Advance(scheduleStep + spreadMargin)
	if n := w.drain(w.q); n != 1 || runs.Load() != 1 {
		t.Errorf("the schedule did not run again: %d jobs, %d runs", n, runs.Load())
	}
}
