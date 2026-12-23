package blob_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"

	"github.com/google/uuid"
)

// heldCleanup is a store that holds one call of a cleanup where it is, and remembers the first upload made: what a cleanup delayed
// by a pause, a retry or a slow store looks like.
type heldCleanup struct {
	store.Store
	mu           sync.Mutex
	hold         string
	reached, let chan struct{}
	key, token   string
	// aborted is the keys whose uploads were aborted.
	aborted keySet
	// lose makes the next completion of an upload fail.
	lose atomic.Bool
}

func (h *heldCleanup) CompleteUpload(ctx context.Context, key, id string, parts []store.Part) error {
	if h.lose.Swap(false) {
		return store.ErrTemporary
	}
	return h.Store.CompleteUpload(ctx, key, id, parts)
}

// arm holds the next call of the method.
func (h *heldCleanup) arm(method string) {
	h.mu.Lock()
	h.hold = method
	h.mu.Unlock()
}

// armAgain holds the next call of the method apart from any call held before it, which keeps the channels it began with.
func (h *heldCleanup) armAgain(method string) (reached, let chan struct{}) {
	reached, let = make(chan struct{}), make(chan struct{})
	h.mu.Lock()
	h.hold, h.reached, h.let = method, reached, let
	h.mu.Unlock()
	return reached, let
}

func (h *heldCleanup) wait(method string) {
	h.mu.Lock()
	armed, reached, let := h.hold == method, h.reached, h.let
	if armed {
		h.hold = ""
	}
	h.mu.Unlock()
	if armed {
		close(reached)
		<-let
	}
}

func (h *heldCleanup) CreateUpload(ctx context.Context, key string) (string, error) {
	token, err := h.Store.CreateUpload(ctx, key)
	h.mu.Lock()
	if h.key == "" && err == nil {
		h.key, h.token = key, token
	}
	h.mu.Unlock()
	return token, err
}

func (h *heldCleanup) AbortUpload(ctx context.Context, key, id string) error {
	h.wait("AbortUpload")
	h.aborted.add(key)
	return h.Store.AbortUpload(ctx, key, id)
}

func (h *heldCleanup) Stat(ctx context.Context, key string) (int64, error) {
	size, err := h.Store.Stat(ctx, key)
	h.wait("Stat")
	return size, err
}

func (h *heldCleanup) Delete(ctx context.Context, key string) error {
	h.wait("Delete")
	return h.Store.Delete(ctx, key)
}

// keySet is the distinct keys something was done to.
type keySet struct {
	mu   sync.Mutex
	seen map[string]bool
}

func (k *keySet) add(key string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.seen == nil {
		k.seen = map[string]bool{}
	}
	// Only the key of a making counts: a cleanup of one asks for the object's plain key too.
	if strings.LastIndex(key, "-") > strings.LastIndex(key, "/") {
		k.seen[key] = true
	}
}

func (k *keySet) forget() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.seen = nil
}

func (k *keySet) keys() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.seen)
}

// A cleanup of a making that was given up, delayed until the object has been made by a later one, leaves the object whole. The
// events: the first making fails at the completion of its upload; its session's time runs out; a cleanup begins and is held just
// before it touches the store; the object is made; the cleanup goes on.
func TestADelayedCleanupOfAnEarlierMakingDoesNotDeleteTheObject(t *testing.T) {
	for name, c := range map[string]struct {
		holdAt  string
		cleanup func(w *testWorld, h *heldCleanup, id uuid.UUID) error
	}{
		// Two closers of one session: the slower one holds the session's row from before the faster one finished.
		"the expiry of the session": {"Delete", func(w *testWorld, _ *heldCleanup, id uuid.UUID) error { return w.RunErr(w.A, blob.JobExpire, id) }},
		// The second look at an ended upload: it found no object under its id, and deletes afterwards.
		"the second look at the upload": {"AbortUpload", func(w *testWorld, h *heldCleanup, id uuid.UUID) error {
			if err := w.RunErr(w.A, blob.JobExpire, id); err != nil {
				return err
			}
			h.arm("AbortUpload")
			payload, err := json.Marshal(map[string]string{"store": FSStore, "key": h.key, "token": h.token})
			if err != nil {
				return err
			}
			return w.Svc.RunJob(actortest.Job(w.T.Context(), blob.JobRecheck, uuid.New()), w.A, blob.JobRecheck, payload)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			held := &heldCleanup{reached: make(chan struct{}), let: make(chan struct{})}
			w := buildWorld(t, worldOptions{WrapFS: func(s store.Store) store.Store { held.Store = s; return held }})
			w.PlaceAll(w.A, FSStore)
			// The check of the store at the start made an upload of its own.
			held.key = ""
			gr := grown(w)
			held.lose.Store(true)
			if err := w.RunErr(w.A, blob.JobCompose, gr.g.ID); err == nil {
				t.Fatal("the first making did not fail")
			}
			w.Clock.Advance(25 * time.Hour)
			if c.holdAt == "Delete" {
				held.arm("Delete")
			}
			done := make(chan error, 1)
			go func() { done <- c.cleanup(w, held, gr.g.ID) }()
			select {
			case <-held.reached:
			case err := <-done:
				t.Fatalf("the cleanup ended before it touched the store: %v", err)
			}
			if err := w.RunErr(w.A, blob.JobCompose, gr.g.ID); err != nil {
				t.Fatalf("the second making: %v", err)
			}
			sameContent(t, gr, "once made")
			close(held.let)
			if err := <-done; err != nil {
				t.Logf("the cleanup: %v", err)
			}
			sameContent(t, gr, "after the delayed cleanup")
		})
	}
}

// A making that completed its upload and then stood still, past the life of its session, cannot commit the session a later making
// has begun: the object would name the bytes of the earlier one, which the cleanup of that session deleted.
func TestAStalledMakingCannotCommitTheSessionOfALaterOne(t *testing.T) {
	held := &heldCleanup{reached: make(chan struct{}), let: make(chan struct{})}
	w := buildWorld(t, worldOptions{WrapFS: func(s store.Store) store.Store { held.Store = s; return held }})
	w.PlaceAll(w.A, FSStore)
	gr := grown(w)
	held.arm("Stat")
	stalled := make(chan error, 1)
	go func() { stalled <- w.RunErr(w.A, blob.JobCompose, gr.g.ID) }()
	<-held.reached
	w.Clock.Advance(25 * time.Hour)
	if err := w.RunErr(w.A, blob.JobExpire, gr.g.ID); err != nil {
		t.Fatalf("the expiry of the stalled making: %v", err)
	}
	held.lose.Store(true)
	if err := w.RunErr(w.A, blob.JobCompose, gr.g.ID); err == nil {
		t.Fatal("the second making did not fail")
	}
	close(held.let)
	if err := <-stalled; err == nil {
		t.Error("the stalled making committed the session of a later one")
	}
	sameContent(t, gr, "after the stalled making")
	w.Clock.Advance(25 * time.Hour)
	if err := w.RunErr(w.A, blob.JobCompose, gr.g.ID); err != nil {
		t.Fatalf("the making after them: %v", err)
	}
	sameContent(t, gr, "once made")
}

// listedCleanup is heldCleanup over a store that lists, which the comparison with the rows needs.
type listedCleanup struct {
	*heldCleanup
	store.Lister
}

// The comparison of a store with the rows keeps the bytes of an object made from a growing one, and removes what an earlier making
// left under its own key.
func TestTheReconciliationKeepsTheMadeObjectAndRemovesWhatAGivenUpMakingLeft(t *testing.T) {
	held := &heldCleanup{reached: make(chan struct{}), let: make(chan struct{})}
	w := buildWorld(t, worldOptions{WrapFS: func(s store.Store) store.Store {
		held.Store = s
		lister, ok := s.(store.Lister)
		if !ok {
			t.Fatal("the filesystem store does not list")
		}
		return listedCleanup{held, lister}
	}})
	w.PlaceAll(w.A, FSStore)
	gr := grown(w)
	held.key = ""
	held.lose.Store(true)
	if err := w.RunErr(w.A, blob.JobCompose, gr.g.ID); err == nil {
		t.Fatal("the first making did not fail")
	}
	w.Clock.Advance(25 * time.Hour)
	if err := w.RunErr(w.A, blob.JobCompose, gr.g.ID); err != nil {
		t.Fatalf("the second making: %v", err)
	}
	// Bytes that arrived under the first making's key after its cleanup.
	stray := []byte("stray")
	sum := sha256.Sum256(stray)
	if err := held.Put(w.Ctx(), held.key, bytes.NewReader(stray), int64(len(stray)), hex.EncodeToString(sum[:])); err != nil {
		t.Fatal(err)
	}
	// The stores date what they hold by their own clock, the real one.
	w.Clock.Advance(100 * 365 * 24 * time.Hour)
	if err := w.Svc.RunJob(actortest.Job(t.Context(), blob.JobReconcile, uuid.New()), w.A, blob.JobReconcile, []byte(`{"store":"`+FSStore+`"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := held.Stat(w.Ctx(), held.key); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the bytes of the given up making after the reconciliation: %v, want gone", err)
	}
	sameContent(t, gr, "after the reconciliation")
}
