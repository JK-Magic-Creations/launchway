package git_test

import (
	"context"
	"encoding/json"
	"reflect"
	"sync"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// queuedJob is a job the module added to its queue.
type queuedJob struct {
	Kind    string
	Payload any
	// Dedup is the key the job was queued with, which the real queue folds a second job of the kind with the same key into.
	Dedup string
}

// fakeQueue stands where the kernel's job queue stands for the module: it keeps what was added, so a test can say what a unit of
// work left to be done. The jobs themselves are run, with the kernel's queue, by the tests of the server.
type fakeQueue struct {
	mu   sync.Mutex
	jobs []queuedJob
	// sealing, when set, is what the real queue does to the payload of every job it takes: it seals it in the unit that queues it, which needs
	// the keys of the Organization (and so a call to the key provider when they are not cached).
	sealing func(ctx context.Context, u *work.Unit) error
}

func (q *fakeQueue) EnqueueFor(ctx context.Context, u *work.Unit, kind string, payload any, opts ...jobs.Option) (jobs.JobID, error) {
	if q.sealing != nil {
		if err := q.sealing(ctx, u); err != nil {
			return jobs.JobID{}, err
		}
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.jobs = append(q.jobs, queuedJob{Kind: kind, Payload: payload, Dedup: dedupKeyOf(opts)})
	return jobs.JobID{}, nil
}

// dedupKeyOf reads the deduplication key out of the options of a job, as the queue reads it: the option is a function of the queue's own
// settings, so the test applies it to a settings value of its own and reads the field the key is kept in.
func dedupKeyOf(opts []jobs.Option) string {
	for _, opt := range opts {
		fn := reflect.ValueOf(opt)
		settings := reflect.New(fn.Type().In(0).Elem())
		fn.Call([]reflect.Value{settings})
		if key := settings.Elem().FieldByName("dedup"); !key.IsNil() {
			return key.Elem().String()
		}
	}
	return ""
}

// dedups lists the deduplication keys of the jobs of a kind that were queued, in order.
func (q *fakeQueue) dedups(kind string) []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	var out []string
	for _, j := range q.jobs {
		if j.Kind == kind {
			out = append(out, j.Dedup)
		}
	}
	return out
}

func (q *fakeQueue) kinds() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]string, 0, len(q.jobs))
	for _, j := range q.jobs {
		out = append(out, j.Kind)
	}
	return out
}

// rawPayloads are the payloads of the jobs of a kind that were queued, in order, as JSON.
func (q *fakeQueue) rawPayloads(kind string) [][]byte {
	q.mu.Lock()
	defer q.mu.Unlock()
	var out [][]byte
	for _, j := range q.jobs {
		if j.Kind != kind {
			continue
		}
		raw, err := json.Marshal(j.Payload)
		if err != nil {
			return nil
		}
		out = append(out, raw)
	}
	return out
}

// payloads is rawPayloads for a test that stops when a payload cannot be written.
func (q *fakeQueue) payloads(t *testing.T, kind string) [][]byte {
	t.Helper()
	out := q.rawPayloads(kind)
	if want := countKind(q.kinds(), kind); len(out) != want {
		t.Fatalf("%d of %d payloads of %s could be written", len(out), want, kind)
	}
	return out
}

// onDisk makes a Hosting that keeps a disk that does nothing and a queue that keeps what it is given.
func onDisk(t *testing.T, cfg git.Config) (*git.Hosting, *fakeQueue) {
	t.Helper()
	q := &fakeQueue{}
	h, err := git.NewOnDisk(cfg, &nothingDisk{}, q)
	if err != nil {
		t.Fatal(err)
	}
	return h, q
}

// has says whether a job of the kind was queued.
func (q *fakeQueue) has(kind string) bool {
	for _, k := range q.kinds() {
		if k == kind {
			return true
		}
	}
	return false
}

// count says how many jobs of the kind were queued.
func (q *fakeQueue) count(kind string) int {
	n := 0
	for _, k := range q.kinds() {
		if k == kind {
			n++
		}
	}
	return n
}
