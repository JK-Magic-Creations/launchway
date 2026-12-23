package pipelines_test

import (
	"context"
	"errors"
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
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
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
	parts := w.queueOf
	parts.Registry, parts.Recorder, parts.Units = reg, said, wall.Checker(t, w.cell)
	queue, start := moduletest.Queue(t, parts)
	w.flights.WithJobs(queuedStarts{w, queue})
	begun := w.clk.Now()
	if err := w.onPush(t, push(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, false)); err != nil {
		t.Fatal(err)
	}
	start()

	// Each time the start was run, and queued itself again, the clock moves on past the longest wait between two tries. The deadline of real
	// time only ends a test that would hang.
	stuck, done := context.WithTimeout(t.Context(), time.Minute)
	defer done()
	for len(said.all()) == 0 {
		select {
		case err := <-ran:
			if err != nil {
				t.Fatalf("a start that was run: %v", err)
			}
			if len(said.all()) == 0 {
				w.clk.Advance(2 * pipelines.PushHeldBackoffMax)
			}
		case <-stuck.Done():
			t.Fatalf("the queue runs the start no more, %v after the push, and nothing is decided", w.clk.Now().Sub(begun))
		}
	}
	rows := said.all()
	if len(rows) != 1 || !strings.HasPrefix(rows[0], "gave_up") {
		t.Fatalf("after %v at the limit, the decisions: %v", w.clk.Now().Sub(begun), rows)
	}
	if waited := w.clk.Now().Sub(begun); waited < 6*time.Hour {
		t.Errorf("given up after %v, before the 6 hours of the setting", waited)
	}
}

// Two starts for one ref can each hold Flights that wait, and both lock them: they are locked in the order of their ids, so that neither holds
// one the other has and asks for one it holds.
func TestTheWaitingPushesAreLockedInTheOrderOfTheirIDs(t *testing.T) {
	w := newFlightWorld(t)
	p := w.linked(t, "p", uuid.New())
	ids := []uuid.UUID{uuid.MustParse("00000000-0000-7000-8000-000000000003"), uuid.MustParse("00000000-0000-7000-8000-000000000001"),
		uuid.MustParse("00000000-0000-7000-8000-000000000002")}
	var locked []uuid.UUID
	undo := errors.New("only looked")
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		db := pipelinesdb.New(u.Tx())
		reason := string(flight.WaitDefinitionPending)
		for i, id := range ids { // stored in this order, which is not that of the ids
			event := uuid.New()
			if _, err := db.InsertTriggeredFlight(ctx, pipelinesdb.InsertTriggeredFlightParams{OrgID: u.Organization(), ID: id, PipelineID: p.ID, Number: int64(i + 1),
				WaitReason: &reason, Ref: "main", TriggerRefKind: pipelines.RefBranch, StartedByKind: "person", StartedBy: pusherID, DeadlineAt: u.Now().Add(time.Hour),
				TriggerEvent: &event}); err != nil {
				return err
			}
		}
		rows, err := db.LockWaitingPushes(ctx, pipelinesdb.LockWaitingPushesParams{OrgID: u.Organization(), PipelineID: p.ID, Ref: "main", Lane: pipelines.RefBranch})
		for _, row := range rows {
			locked = append(locked, row.ID)
		}
		if err != nil {
			return err
		}
		return undo // nothing of it is kept
	}); !errors.Is(err, undo) {
		t.Fatal(err)
	}
	if want := []uuid.UUID{ids[1], ids[2], ids[0]}; !slices.Equal(locked, want) {
		t.Errorf("locked %v, want %v", locked, want)
	}
}
