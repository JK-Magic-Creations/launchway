package pipelines_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// queuedStarts hands the starts of pushes to a queue that runs them, and every other job to the recorder.
type queuedStarts struct {
	w     *flightWorld
	queue *jobs.Queue
}

func (q queuedStarts) EnqueueFor(ctx context.Context, u *work.Unit, kind string, payload any, opts ...jobs.Option) (jobs.JobID, error) {
	if kind != pipelines.JobPushStart {
		return q.w.queued.EnqueueFor(ctx, u, kind, payload, opts...)
	}
	return q.queue.Enqueue(ctx, u.Tx(), q.w.a, kind, payload, opts...)
}

// decisions records as the recorder it holds does, and keeps what the queue's units said of a push: the recorder in memory drops what it is
// given by a unit whose end it is not told of.
type decisions struct {
	entry.Recorder
	mu   sync.Mutex
	said []string
}

func (d *decisions) Record(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e entry.Entry) error {
	if reason, ok := e.Facts["reason"].(string); ok && e.Kind == pipelines.KindTriggerDecided {
		d.mu.Lock()
		d.said = append(d.said, reason)
		d.mu.Unlock()
	}
	return d.Recorder.Record(ctx, tx, scope, e)
}

func (d *decisions) all() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.said)
}

// A push held at a limit is retried for as long as push_retry_hours says and then recorded as given up, through the queue: no number of
// tries of a job ends it sooner and without a word.
func TestAPushHeldAtALimitIsGivenUpByTheSettingAndNotByTheQueue(t *testing.T) {
	w := newFlightWorld(t)
	repo := uuid.New()
	w.linked(t, "p", repo)
	for name, value := range map[string]string{pipelines.SettingMaxOpenFlights: "1", pipelines.SettingPushRetryHours: "6"} {
		if err := w.cell.SetModuleSetting(t.Context(), w.a.Organization(), pipelines.Name, name, value); err != nil {
			t.Fatal(err)
		}
	}
	w.mustStart(t, w.a, "p", "")

	ran := make(chan error, 1)
	reg := moduletest.NewRegistry()
	if err := jobs.RegistryOf(reg).Register(pipelines.Name, pipelines.JobPushStart, func(ctx context.Context, u *work.Unit, raw []byte) error {
		err := w.flights.StartPush(ctx, u, raw)
		ran <- err
		return err
	}, jobs.KindOptions{}); err != nil {
		t.Fatal(err)
	}
	said := &decisions{Recorder: w.rec}
	queue, start := moduletest.Queue(t, moduletest.QueueParts{Cell: w.cell, Registry: reg, Clock: w.clk, Crypt: w.keys, Recorder: said, Units: wall.Checker(t, w.cell)})
	w.flights.WithJobs(queuedStarts{w, queue})
	begun := w.clk.Now()
	if err := w.onPush(t, push(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, false)); err != nil {
		t.Fatal(err)
	}
	start()

	// The clock moves on only when the queue has run nothing for a while, past the longest wait between two tries, until no try is left.
	for moves := 0; moves < 3 && len(said.all()) == 0; {
		idle, done := context.WithTimeout(t.Context(), 300*time.Millisecond)
		select {
		case <-ran:
			moves = 0
		case <-idle.Done():
			w.clk.Advance(11 * time.Minute)
			moves++
		}
		done()
	}
	rows := said.all()
	if len(rows) != 1 || !strings.HasPrefix(rows[0], "gave_up") {
		t.Fatalf("after %v at the limit, the decisions: %v", w.clk.Now().Sub(begun), rows)
	}
	if waited := w.clk.Now().Sub(begun); waited < 6*time.Hour {
		t.Errorf("given up after %v, before the 6 hours of the setting", waited)
	}
}
