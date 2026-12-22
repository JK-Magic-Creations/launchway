package blob_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"

	"github.com/google/uuid"
)

// olderServer is a store as it is used while servers of two releases run: the upload of a making is begun by one that knows only
// the plain key of the object, and recorded in the session of one whose key is that of the making.
type olderServer struct {
	store.Store
	mu           sync.Mutex
	plain, token string
}

// begun is the last upload begun.
func (o *olderServer) begun() (plain, token string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.plain, o.token
}

func (o *olderServer) CreateUpload(ctx context.Context, key string) (string, error) {
	at := strings.LastIndex(key, "-")
	if at < strings.LastIndex(key, "/") {
		return o.Store.CreateUpload(ctx, key)
	}
	plain := key[:at]
	token, err := o.Store.CreateUpload(ctx, plain)
	if err != nil {
		return "", err
	}
	o.mu.Lock()
	o.plain, o.token = plain, token
	o.mu.Unlock()
	// A part arrived under the plain key.
	part := []byte("a part")
	_, err = o.UploadPart(ctx, plain, token, 1, bytes.NewReader(part), int64(len(part)), store.SHA256Hex(part))
	return token, err
}

// A session that holds the token of an upload begun under another key of its object ends by every way a session ends, and
// nothing of the upload stays.
func TestASessionWithAnOlderServersUploadEnds(t *testing.T) {
	for name, end := range map[string]func(w *testWorld, id uuid.UUID) error{
		"expiry": func(w *testWorld, id uuid.UUID) error { return w.RunErr(w.A, blob.JobExpire, id) },
		"sweep":  func(w *testWorld, _ uuid.UUID) error { return w.RunErr(w.A, blob.JobSweep, uuid.Nil) },
		"abort":  func(w *testWorld, id uuid.UUID) error { return w.Svc.Abort(w.Ctx(), w.A, id) },
	} {
		t.Run(name, func(t *testing.T) {
			older := &olderServer{}
			w := buildWorld(t, worldOptions{WrapFS: func(s store.Store) store.Store { older.Store = s; return older }})
			w.PlaceAll(w.A, FSStore)
			gr := grown(w)
			if err := w.RunErr(w.A, blob.JobCompose, gr.g.ID); !errors.Is(err, store.ErrOtherKey) {
				t.Fatalf("the making with the other server's upload: %v", err)
			}
			// The making may be tried again by itself: the upload asked about is the one of the session that ends here.
			plain, token := older.begun()
			w.Clock.Advance(25 * time.Hour)
			if err := end(w, gr.g.ID); err != nil {
				t.Fatalf("ending the session: %v", err)
			}
			if _, err := older.ListParts(w.Ctx(), plain, token); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("the upload after its session ended: %v, want gone", err)
			}
			sameContent(t, gr, "after the session ended")
		})
	}
}

// An Organization with such a session is erased.
func TestAnOrganizationWithAnOlderServersUploadIsErased(t *testing.T) {
	older := &olderServer{}
	w := buildWorld(t, worldOptions{WrapFS: func(s store.Store) store.Store { older.Store = s; return older }})
	w.PlaceAll(w.A, FSStore)
	gr := grown(w)
	if err := w.RunErr(w.A, blob.JobCompose, gr.g.ID); err == nil {
		t.Fatal("the making with the other server's upload did not fail")
	}
	id := w.A.Organization().ID()
	if _, err := w.Cell.BeginDeletion(w.Op(), id); err != nil {
		t.Fatal(err)
	}
	w.Clock.Advance(w.Svc.ErasureFence())
	for range 20 {
		if sweepStep(t, w, id).Done {
			if left := storedFiles(t, w.FSDir); len(left) != 0 {
				t.Errorf("the Organization is erased and its store keeps %v", left)
			}
			return
		}
	}
	t.Fatal("the erasure did not end")
}

// stubbornStore does not abort the uploads of one key.
type stubbornStore struct {
	store.Store
	mu     sync.Mutex
	key    string
	healed bool
	// down makes every abort fail, as a store that is out does.
	down  bool
	asked int
}

// watch names the key whose aborts are counted and fail until heal.
func (s *stubbornStore) watch(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.key = key
}

// out makes every abort fail until heal, as a store that is out does.
func (s *stubbornStore) out() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.down = true
}

// heal lets the aborts through again.
func (s *stubbornStore) heal() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.healed = true
}

// attempts is how many times the key was asked to be aborted.
func (s *stubbornStore) attempts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.asked
}

func (s *stubbornStore) AbortUpload(ctx context.Context, key, id string) error {
	s.mu.Lock()
	refuse := (s.down || key == s.key) && !s.healed
	if key == s.key {
		s.asked++
	}
	s.mu.Unlock()
	if refuse {
		return store.ErrTemporary
	}
	return s.Store.AbortUpload(ctx, key, id)
}

// A session that cannot be ended does not stop the sweep from ending the others.
func TestTheSweepEndsTheOtherSessionsWhenOneCannotBeEnded(t *testing.T) {
	stubborn := &stubbornStore{}
	w := buildWorld(t, worldOptions{WrapFS: func(s store.Store) store.Store { stubborn.Store = s; return stubborn }})
	w.PlaceAll(w.A, FSStore)
	var sessions []blob.Session
	for i := range 3 {
		sess, err := w.Svc.CreateSession(w.Ctx(), w.A, blob.SessionParams{Kind: blob.KindArtifact, PlainSize: 100, Holder: newHolder()})
		if err != nil {
			t.Fatal(err)
		}
		if err = w.SendParts(w.Ctx(), w.A, sess, content(100)); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			// The sweep takes the sessions that ran out first, first.
			stubborn.watch(blob.StoreKey(w.A.Organization().ID(), blob.KindArtifact, sess.ID))
		}
		sessions = append(sessions, sess)
		w.Clock.Advance(time.Second)
	}
	w.Clock.Advance(25 * time.Hour)
	if err := w.RunErr(w.A, blob.JobSweep, uuid.Nil); !errors.Is(err, store.ErrTemporary) {
		t.Errorf("the sweep: %v, want the error of the session that could not be ended", err)
	}
	for i, sess := range sessions[1:] {
		if row, found := sessionRow(t, w, sess.ID); found {
			t.Errorf("session %d after the sweep: %s", i+1, row.State)
		}
	}
}

// sessionRow is the row of a session, if there is one.
func sessionRow(t *testing.T, w *testWorld, id uuid.UUID) (row blobdb.KernelBlobSession, found bool) {
	t.Helper()
	err := tenancy.InOrg(w.Ctx(), w.A, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		r, gerr := blobdb.New(tx).GetSession(ctx, blobdb.GetSessionParams{OrgID: w.A.Organization().ID(), ID: id})
		if tenancy.IsNoRows(gerr) {
			return nil
		}
		row, found = r, gerr == nil
		return gerr
	})
	if err != nil {
		t.Fatal(err)
	}
	return row, found
}

// stalledPart holds the first part written, after the store has it, and names it with an ETag of its own.
type stalledPart struct {
	*heldCleanup
}

func (s stalledPart) UploadPart(ctx context.Context, key, id string, n int, body io.Reader, size int64, sum string) (string, error) {
	etag, err := s.heldCleanup.UploadPart(ctx, key, id, n, body, size, sum)
	s.mu.Lock()
	armed := s.hold == "UploadPart"
	if armed {
		s.hold = ""
	}
	s.mu.Unlock()
	if !armed {
		return etag, err
	}
	close(s.reached)
	<-s.let
	return "of-the-earlier-making", err
}

// A making that stood still with a part sent, past the life of its session, records nothing of that part in the session of a
// later making.
func TestAStalledMakingRecordsNoPartInTheSessionOfALaterOne(t *testing.T) {
	held := &heldCleanup{reached: make(chan struct{}), let: make(chan struct{})}
	w := buildWorld(t, worldOptions{WrapFS: func(s store.Store) store.Store { held.Store = s; return stalledPart{held} }})
	w.PlaceAll(w.A, FSStore)
	gr := grown(w)
	held.hold = "UploadPart"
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
	if err := <-stalled; !errors.Is(err, blob.ErrSessionClosed) {
		t.Errorf("the stalled making: %v, want the session closed", err)
	}
	if err := w.RunErr(w.A, blob.JobCompose, gr.g.ID); err != nil {
		t.Fatalf("the second making, resumed: %v", err)
	}
	sameContent(t, gr, "once made")
}

// A closer of a session that was given up, running late, neither finishes nor deletes the session a later making is closing;
// and each of the two sessions has its own second look queued.
func TestALateCloserLeavesTheSessionOfALaterMaking(t *testing.T) {
	held := &heldCleanup{reached: make(chan struct{}), let: make(chan struct{})}
	w := buildWorld(t, worldOptions{WrapFS: func(s store.Store) store.Store { held.Store = s; return held }})
	w.PlaceAll(w.A, FSStore)
	gr := grown(w)
	fail := func() {
		t.Helper()
		held.lose.Store(true)
		if err := w.RunErr(w.A, blob.JobCompose, gr.g.ID); err == nil {
			t.Fatal("the making did not fail")
		}
		w.Clock.Advance(25 * time.Hour)
	}
	// holding runs the expiry and stops it at its cleanup of the store.
	holding := func() (release func() error) {
		held.reached, held.let = make(chan struct{}), make(chan struct{})
		held.mu.Lock()
		held.hold = "AbortUpload"
		held.mu.Unlock()
		done, reached, let := make(chan error, 1), held.reached, held.let
		go func() { done <- w.RunErr(w.A, blob.JobExpire, gr.g.ID) }()
		<-reached
		return func() error { close(let); return <-done }
	}
	fail()
	early := holding()
	w.Run(w.A, blob.JobExpire, gr.g.ID)
	fail()
	later := holding()
	if err := early(); err != nil {
		t.Fatalf("the late closer: %v", err)
	}
	if row, found := sessionRow(t, w, gr.g.ID); !found || row.State != blob.SessionClosing {
		t.Errorf("the session of the later making after the late closer: %v %q, want closing", found, row.State)
	}
	if err := later(); err != nil {
		t.Fatalf("the closer of the later making: %v", err)
	}
	// Each of the two ended sessions is looked at again, once the last URL issued for its upload has expired.
	held.aborted.forget()
	w.Clock.Advance(blob.MaxGrantTTL + 2*time.Minute)
	run, err := w.Queue.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if serr := run.Stop(context.Background()); serr != nil {
			t.Error(serr)
		}
	})
	watching, seen := context.WithTimeout(t.Context(), 20*time.Second)
	defer seen()
	err = wait.Every(watching, 10*time.Millisecond, func(context.Context) {
		if held.aborted.keys() >= 2 {
			seen()
			return
		}
		// The queue waits on the test's clock between its looks.
		w.Clock.Advance(time.Second)
	})
	if held.aborted.keys() < 2 {
		t.Fatalf("%d of the two ended uploads were looked at again: %v", held.aborted.keys(), err)
	}
}
