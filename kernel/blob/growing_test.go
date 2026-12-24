package blob_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// grower is one writer of a growing object in a test: the object, the lease, and what it has sent.
type grower struct {
	w     *testWorld
	scope tenancy.Scope
	g     blob.Growing
	lease blob.Lease
	sent  []byte
}

func (w *testWorld) startGrowing(scope tenancy.Scope) *grower {
	w.T.Helper()
	g, lease, err := w.Svc.CreateGrowing(w.Ctx(), scope, blob.GrowParams{Kind: blob.KindLog, Holder: newHolder()})
	if err != nil {
		w.T.Fatal(err)
	}
	return &grower{w: w, scope: scope, g: g, lease: lease}
}

// appendAt sends a part at a place, with a token.
func (gr *grower) appendAt(token, offset int64, part []byte) (blob.Appended, error) {
	return gr.appendIn(gr.w.Ctx(), token, offset, part)
}

// appendIn is appendAt in a context of the caller's.
func (gr *grower) appendIn(ctx context.Context, token, offset int64, part []byte) (blob.Appended, error) {
	return gr.w.Svc.Append(ctx, gr.scope, gr.g.ID, token, offset, bytes.NewReader(part), int64(len(part)), store.SHA256Hex(part))
}

// state is the state of a growing object.
func (w *testWorld) state(scope tenancy.Scope, id uuid.UUID) blob.Growing {
	w.T.Helper()
	g, err := w.Svc.GrowingState(w.Ctx(), scope, id)
	if err != nil {
		w.T.Fatal(err)
	}
	return g
}

// add sends the next part and keeps it.
func (gr *grower) add(part []byte) {
	gr.w.T.Helper()
	got, err := gr.appendAt(gr.lease.Token, int64(len(gr.sent)), part)
	if err != nil {
		gr.w.T.Fatal(err)
	}
	gr.sent = append(gr.sent, part...)
	if got.Received != int64(len(gr.sent)) {
		gr.w.T.Fatalf("after an append the object holds %d bytes, not %d", got.Received, len(gr.sent))
	}
}

// read reads a range of a growing object.
func (gr *grower) read(off, length int64) ([]byte, blob.Growing, error) {
	r, g, err := gr.w.Svc.OpenGrowing(gr.w.Ctx(), gr.scope, gr.g.ID, off, length)
	if err != nil {
		return nil, g, err
	}
	var b bytes.Buffer
	_, err = b.ReadFrom(r)
	return b.Bytes(), g, errors.Join(err, r.Close())
}

func (gr *grower) commit() {
	gr.w.T.Helper()
	sum := sha256.Sum256(gr.sent)
	if _, err := gr.w.Svc.CommitGrowing(gr.w.Ctx(), gr.scope, gr.g.ID, gr.lease.Token, int64(len(gr.sent)), sum[:]); err != nil {
		gr.w.T.Fatal(err)
	}
}

// parts cuts content into parts of the sizes given, round and round.
func parts(data []byte, sizes ...int) [][]byte {
	var out [][]byte
	for i := 0; len(data) > 0; i++ {
		n := min(sizes[i%len(sizes)], len(data))
		out, data = append(out, data[:n]), data[n:]
	}
	return out
}

func TestAGrowingObjectIsReadableFromItsStartWhileItGrows(t *testing.T) {
	w := newWorld(t)
	gr := w.startGrowing(w.A)
	data := content(3*blob.ChunkSize + 1234)
	for i, part := range parts(data, blob.ChunkSize+7, 100, 2*blob.ChunkSize) {
		gr.add(part)
		got, g, err := gr.read(0, -1)
		if err != nil {
			t.Fatalf("after part %d: %v", i+1, err)
		}
		if !bytes.Equal(got, gr.sent) || g.Size != int64(len(gr.sent)) || g.Final || g.Segments != i+1 {
			t.Fatalf("after part %d the reader saw %d bytes (%+v), want the %d sent so far", i+1, len(got), g, len(gr.sent))
		}
	}
	// Ranges that start inside a part, cross from one part to the next, and end inside one.
	for _, r := range [][2]int64{{5, 10}, {blob.ChunkSize, 200}, {blob.ChunkSize + 3, blob.ChunkSize + 500}, {int64(len(data)) - 3, 10}, {int64(len(data)), 5}} {
		got, _, err := gr.read(r[0], r[1])
		if err != nil {
			t.Fatalf("reading %v: %v", r, err)
		}
		want := data[min(r[0], int64(len(data))):min(r[0]+r[1], int64(len(data)))]
		if !bytes.Equal(got, want) {
			t.Errorf("reading %v gave %d bytes that are not the content", r, len(got))
		}
	}
}

func TestARepeatedPartIsAnsweredWithWhatWasReceivedAndKeptOnce(t *testing.T) {
	w := buildWorld(t, worldOptions{Faulty: true})
	w.PlaceAll(w.A, FSStore)
	gr := w.startGrowing(w.A)
	first, second := content(1000), content(1500)[500:]
	gr.add(first)
	gr.add(second)
	deletes := w.Faulty.Calls("Delete")
	again, err := gr.appendAt(gr.lease.Token, 0, first)
	if err != nil || again.Received != 2000 {
		t.Fatalf("the first part sent again: %+v, %v; want the 2000 bytes the object holds", again, err)
	}
	if w.Faulty.Calls("Delete") == deletes {
		t.Errorf("the bytes the repeat wrote were left at the store")
	}
	other := bytes.Clone(first)
	other[10] ^= 1
	var at *blob.OffsetError
	if _, err = gr.appendAt(gr.lease.Token, 0, other); !errors.As(err, &at) || at.Received != 2000 {
		t.Errorf("other content at a place the object holds: %v, want an OffsetError at 2000", err)
	}
	got, g, err := gr.read(0, -1)
	if err != nil || !bytes.Equal(got, gr.sent) || g.Segments != 2 {
		t.Errorf("after the repeats the object is %d bytes in %d parts (%v), want the 2000 sent in 2", len(got), g.Segments, err)
	}
}

func TestAPartThatDoesNotStartWhereTheObjectEndsIsRefusedWithWhatItHolds(t *testing.T) {
	w := newWorld(t)
	gr := w.startGrowing(w.A)
	gr.add(content(100))
	var at *blob.OffsetError
	if _, err := gr.appendAt(gr.lease.Token, 150, content(10)); !errors.As(err, &at) || at.Received != 100 || !errors.Is(err, blob.ErrNotAtEnd) {
		t.Fatalf("a part past the end: %v, want an OffsetError at 100", err)
	}
	if _, err := gr.appendAt(gr.lease.Token, 50, content(80)); !errors.As(err, &at) || at.Received != 100 {
		t.Errorf("a part that overlaps the end: %v, want an OffsetError at 100", err)
	}
}

func TestALateAppendOfTheOldWriterIsRefusedAfterATakeover(t *testing.T) {
	paused := &pausedStore{}
	w := buildWorld(t, worldOptions{WrapFS: func(s store.Store) store.Store { paused.Store = s; return paused }})
	w.PlaceAll(w.A, FSStore)
	gr := w.startGrowing(w.A)
	gr.add(content(100))
	if _, _, err := w.Svc.TakeLease(w.Ctx(), w.A, gr.g.ID); !errors.Is(err, blob.ErrFenced) {
		t.Fatalf("taking a lease that runs: %v, want ErrFenced", err)
	}
	// The old writer's next append is held at the store, past the end of its lease, while a new writer takes the lease through another
	// server; then it arrives, with the object still warm on the old writer's server.
	entered, release := paused.pauseNextPut()
	ctx := w.Ctx()
	late := spawn.Go(ctx, "old writer", func(ctx context.Context) error {
		_, err := gr.appendIn(ctx, gr.lease.Token, 100, content(10))
		return err
	})
	<-entered
	w.Clock.Advance(blob.DefaultLeaseTTL + time.Second)
	lease, at, err := w.otherServer().TakeLease(ctx, w.A, gr.g.ID)
	if err != nil || lease.Token != gr.lease.Token+1 || at.Received != 100 {
		t.Fatalf("taking the lease after it ran out: %+v %+v %v, want token %d at 100", lease, at, err, gr.lease.Token+1)
	}
	close(release)
	if err = late.Wait(ctx); !errors.Is(err, blob.ErrFenced) {
		t.Fatalf("the old writer's late append: %v, want ErrFenced", err)
	}
	if _, err = w.Svc.CommitGrowing(ctx, w.A, gr.g.ID, gr.lease.Token, 100, nil); !errors.Is(err, blob.ErrFenced) {
		t.Errorf("the old writer's commit: %v, want ErrFenced", err)
	}
	gr.lease = lease
	gr.add(content(30))
	if got, g, err := gr.read(0, -1); err != nil || len(got) != 130 || g.Segments != 2 {
		t.Errorf("after the new writer's append: %d bytes in %d parts, %v; want 130 in 2", len(got), g.Segments, err)
	}
}

// pausedStore holds the next Put it is told to until the test lets it go: a write that is slow at the store.
type pausedStore struct {
	store.Store
	mu      sync.Mutex
	entered chan struct{}
	release chan struct{}
}

func (p *pausedStore) pauseNextPut() (entered, release chan struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.entered, p.release = make(chan struct{}), make(chan struct{})
	return p.entered, p.release
}

func (p *pausedStore) Put(ctx context.Context, key string, body io.Reader, size int64, sum string) error {
	p.mu.Lock()
	entered, release := p.entered, p.release
	p.entered, p.release = nil, nil
	p.mu.Unlock()
	if entered != nil {
		close(entered)
		<-release
	}
	return p.Store.Put(ctx, key, body, size, sum)
}

func TestOfTwoWritersTakingTheLeaseAtOnceOneGetsIt(t *testing.T) {
	w := newWorld(t)
	gr := w.startGrowing(w.A)
	w.Clock.Advance(blob.DefaultLeaseTTL + time.Second)
	ctx := w.Ctx()
	results := make(chan error, 2)
	tokens := make(chan int64, 2)
	start := make(chan struct{})
	var tasks []*spawn.Task
	for _, server := range []*blob.Service{w.Svc, w.otherServer()} {
		tasks = append(tasks, spawn.Go(ctx, "taker", func(ctx context.Context) error {
			<-start
			lease, _, err := server.TakeLease(ctx, w.A, gr.g.ID)
			results <- err
			tokens <- lease.Token
			return nil
		}))
	}
	close(start)
	for _, task := range tasks {
		if err := task.Wait(ctx); err != nil {
			t.Fatal(err)
		}
	}
	won, fenced := 0, 0
	for range 2 {
		switch err := <-results; {
		case err == nil:
			won++
		case errors.Is(err, blob.ErrFenced):
			fenced++
		default:
			t.Errorf("a taker: %v", err)
		}
	}
	got := []int64{<-tokens, <-tokens}
	if won != 1 || fenced != 1 || max(got[0], got[1]) != 2 {
		t.Errorf("two takers at once: %d took it, %d were fenced, tokens %v; want one each and token 2", won, fenced, got)
	}
}

func TestTheQuotaIsCountedAsTheObjectGrowsAndRefusedAtTheLimit(t *testing.T) {
	const step = 8 << 10
	w := buildWorld(t, worldOptions{Config: func(c *blob.Config) { c.Grow.ReserveStep = step }})
	w.PlaceAll(w.A, FSStore)
	limit := int64(5 * step)
	setLimit(t, w, w.A, limit)
	gr := w.startGrowing(w.A)
	u := conserved(t, w, w.A, limit, blob.DefaultMaxObjects)
	if u.HeldBytes != step || u.HeldObjects != 1 {
		t.Fatalf("a growing object that starts holds %d bytes and %d objects, want one step and one", u.HeldBytes, u.HeldObjects)
	}
	var err error
	for err == nil {
		part := content(3000)
		_, err = gr.appendAt(gr.lease.Token, int64(len(gr.sent)), part)
		if err == nil {
			gr.sent = append(gr.sent, part...)
		}
	}
	if !errors.Is(err, blob.ErrQuotaExceeded) {
		t.Fatalf("growing past the limit: %v, want ErrQuotaExceeded", err)
	}
	u = conserved(t, w, w.A, limit, blob.DefaultMaxObjects)
	if u.HeldBytes != limit || len(gr.sent) < 4*step-4*3000 {
		t.Errorf("at the limit the object holds %d bytes of content and the quota %d held, want the whole limit held", len(gr.sent), u.HeldBytes)
	}
	if got, _, rerr := gr.read(0, -1); rerr != nil || !bytes.Equal(got, gr.sent) {
		t.Errorf("what was taken before the refusal is not all readable: %d bytes, %v", len(got), rerr)
	}
}

// An object that has as many parts as it may have takes no more, and says so apart from any other argument that is not allowed.
func TestAGrowingObjectTakesNoMorePartsThanItMay(t *testing.T) {
	w := buildWorld(t, worldOptions{Config: func(c *blob.Config) { c.Grow.MaxSegments = 2 }})
	w.PlaceAll(w.A, FSStore)
	gr := w.startGrowing(w.A)
	for n := range 3 {
		part := content(100)
		_, err := gr.appendAt(gr.lease.Token, int64(len(gr.sent)), part)
		if n < 2 && err != nil || n == 2 && (!errors.Is(err, blob.ErrTooManyParts) || !errors.Is(err, blob.ErrInvalid)) {
			t.Fatalf("part %d: %v", n+1, err)
		}
		gr.sent = append(gr.sent, part...)
	}
}

func TestCommitMakesAnOrdinaryObjectOfTheContentAndGivesBackWhatItDoesNotUse(t *testing.T) {
	w := newWorld(t)
	limit := int64(1 << 30)
	setLimit(t, w, w.A, limit)
	gr := w.startGrowing(w.A)
	for _, part := range parts(content(5*MinPart+777), 70_000, 1, 9_000) {
		gr.add(part)
	}
	gr.commit()
	if _, err := gr.appendAt(gr.lease.Token, int64(len(gr.sent)), content(5)); !errors.Is(err, blob.ErrNotGrowing) {
		t.Errorf("an append after the commit: %v, want ErrNotGrowing", err)
	}
	if got, g, err := gr.read(0, -1); err != nil || !bytes.Equal(got, gr.sent) || !g.Final || g.State != blob.GrowingCommitted {
		t.Fatalf("between the commit and the making of the object: %d bytes, %+v, %v", len(got), g, err)
	}
	gr.commit() // again: the same commit succeeds
	w.Run(w.A, blob.JobCompose, gr.g.ID)
	o := w.composed(gr.g.ID, gr.sent)
	got, g, err := gr.read(7, 70_000)
	if err != nil || !bytes.Equal(got, gr.sent[7:70_007]) || g.State != blob.GrowingComposed {
		t.Errorf("a range of the object read as a growing one: %d bytes, %+v, %v", len(got), g, err)
	}
	w.Settle(w.A)
	u := conserved(t, w, w.A, limit, blob.DefaultMaxObjects)
	if u.HeldBytes != 0 || u.HeldObjects != 0 || u.UsedBytes != o.Size || u.UsedObjects != 1 {
		t.Errorf("after the object was made: held %d/%d, used %d/%d; want nothing held and the object's %d bytes used", u.HeldBytes, u.HeldObjects, u.UsedBytes, u.UsedObjects, o.Size)
	}
}

// composed checks the object made of a growing object is verified and holds the content.
func (w *testWorld) composed(id uuid.UUID, want []byte) blob.Object {
	w.T.Helper()
	o, err := w.Svc.Get(w.Ctx(), w.A, id)
	if err != nil || o.PlainSize != int64(len(want)) || o.ContentCheck != "verified" {
		w.T.Fatalf("the object made of the parts: %+v, %v", o, err)
	}
	got, err := w.Read(w.A, id, 0, -1)
	if err != nil || !bytes.Equal(got, want) {
		w.T.Fatalf("the object holds %d bytes (%v), not the %d written", len(got), err, len(want))
	}
	return o
}

func TestTheObjectOfAWriterWhoDeclaredAnotherDigestIsQuarantined(t *testing.T) {
	w := newWorld(t)
	gr := w.startGrowing(w.A)
	gr.add(content(MinPart + 5))
	gr.add(content(MinPart * 2))
	wrong := sha256.Sum256([]byte("not the content"))
	if _, err := w.Svc.CommitGrowing(w.Ctx(), w.A, gr.g.ID, gr.lease.Token, int64(len(gr.sent)), wrong[:]); err != nil {
		t.Fatal(err)
	}
	w.Run(w.A, blob.JobCompose, gr.g.ID)
	w.Run(w.A, blob.JobVerify, uuid.Nil)
	if _, err := w.Svc.Get(w.Ctx(), w.A, gr.g.ID); !errors.Is(err, blob.ErrQuarantined) {
		t.Errorf("the object whose content is not what its writer declared: %v, want ErrQuarantined", err)
	}
}

func TestAnAbandonedObjectIsRemovedAfterItsIdleSettingAndItsRoomGivenBack(t *testing.T) {
	w := buildWorld(t, worldOptions{Faulty: true})
	w.PlaceAll(w.A, FSStore)
	limit := int64(1 << 30)
	setLimit(t, w, w.A, limit)
	gr := w.startGrowing(w.A)
	gr.add(content(500))
	gr.add(content(700))
	w.Clock.Advance(blob.DefaultIdleAfter - time.Minute)
	w.Run(w.A, blob.JobSweep, uuid.Nil)
	if _, _, err := gr.read(0, -1); err != nil {
		t.Fatalf("an object idle for less than its setting was removed: %v", err)
	}
	deletes := w.Faulty.Calls("Delete")
	w.Clock.Advance(2 * time.Minute)
	w.Run(w.A, blob.JobSweep, uuid.Nil)
	if _, _, err := gr.read(0, -1); !errors.Is(err, blob.ErrNotFound) {
		t.Fatalf("an object idle for longer than its setting: %v, want ErrNotFound", err)
	}
	if got := w.Faulty.Calls("Delete") - deletes; got != 2 {
		t.Errorf("the abandoned object's 2 parts took %d deletes at the store", got)
	}
	if _, err := gr.appendAt(gr.lease.Token, 1200, content(1)); !errors.Is(err, blob.ErrNotFound) && !errors.Is(err, blob.ErrNotGrowing) {
		t.Errorf("an append to a removed object: %v", err)
	}
	w.Settle(w.A)
	if u := conserved(t, w, w.A, limit, blob.DefaultMaxObjects); u.HeldBytes != 0 || u.HeldObjects != 0 || u.UsedBytes != 0 {
		t.Errorf("after the removal the quota holds %d bytes and %d objects and uses %d", u.HeldBytes, u.HeldObjects, u.UsedBytes)
	}
}

func TestAFollowerWaitsForTheNextPartWithoutReadingInALoop(t *testing.T) {
	pacer := wait.NewFakePacer()
	w := buildWorld(t, worldOptions{Config: func(c *blob.Config) { c.Grow.Pacer = pacer }})
	w.PlaceAll(w.A, FSStore)
	gr := w.startGrowing(w.A)
	gr.add(content(10))
	ctx := w.Ctx()
	before := w.Svc.Transactions()
	got := make(chan blob.Growing, 1)
	follower := spawn.Go(ctx, "follower", func(ctx context.Context) error {
		g, err := w.Svc.Wait(ctx, w.A, gr.g.ID, 10)
		got <- g
		return err
	})
	for pacer.Beats() == 0 {
		if err := ctx.Err(); err != nil {
			t.Fatal(err)
		}
	}
	if n := w.Svc.Transactions() - before; n != 1 {
		t.Errorf("a follower read the database %d times before anything happened, want once", n)
	}
	gr.add(content(5))
	if err := follower.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if g := <-got; g.Size != 15 {
		t.Errorf("the follower woke at %d bytes, want 15", g.Size)
	}
}

func TestAFollowerTheSignalDoesNotReachLearnsOfAnAppendAtItsRecheck(t *testing.T) {
	pacer := wait.NewFakePacer()
	w := buildWorld(t, worldOptions{Config: func(c *blob.Config) { c.Grow.Pacer, c.Grow.Waker = pacer, deafWaker{} }})
	w.PlaceAll(w.A, FSStore)
	gr := w.startGrowing(w.A)
	ctx := w.Ctx()
	got := make(chan blob.Growing, 1)
	follower := spawn.Go(ctx, "follower", func(ctx context.Context) error {
		g, err := w.Svc.Wait(ctx, w.A, gr.g.ID, 0)
		got <- g
		return err
	})
	for pacer.Beats() == 0 {
		if err := ctx.Err(); err != nil {
			t.Fatal(err)
		}
	}
	gr.add(content(5))
	pacer.Advance(blob.DefaultFollowRecheck)
	if err := follower.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if g := <-got; g.Size != 5 {
		t.Errorf("the follower learned of %d bytes at its recheck, want 5", g.Size)
	}
}

// otherServer is a second server of the part over the same cell and stores, with nothing warm.
func (w *testWorld) otherServer() *blob.Service {
	w.T.Helper()
	svc, q := w.Svc, w.Queue
	w.makeService(w.stores, worldOptions{NoCheck: true})
	other := w.Svc
	w.Svc, w.Queue = svc, q
	return other
}

// deafWaker carries no signal: a follower on another server.
type deafWaker struct{}

func (deafWaker) Wake(uuid.UUID, uuid.UUID) {}

func (deafWaker) Subscribe(uuid.UUID, uuid.UUID) (<-chan struct{}, func()) { return nil, func() {} }

func TestAnAppendOnAServerThatHasItsObjectIsOneTransaction(t *testing.T) {
	w := newWorld(t)
	gr := w.startGrowing(w.A)
	gr.add(content(100))
	before := w.Svc.Transactions()
	for range 10 {
		gr.add(content(100))
	}
	if n := w.Svc.Transactions() - before; n != 10 {
		t.Errorf("10 appends took %d transactions, want 10", n)
	}
	// A server that does not have the object warm reads it once, then appends in one each.
	w.Clock.Advance(blob.DefaultGrowCacheTTL + time.Second)
	before = w.Svc.Transactions()
	for range 5 {
		gr.add(content(100))
	}
	if n := w.Svc.Transactions() - before; n != 6 {
		t.Errorf("5 appends on a cold server took %d transactions, want 6", n)
	}
}

func TestAPartOpensOnlyAtItsOwnPlace(t *testing.T) {
	w := newWorld(t)
	gr := w.startGrowing(w.A)
	gr.add(content(1000))
	gr.add(content(1000))
	keys := segmentKeys(t, w, gr)
	if len(keys) != 2 {
		t.Fatalf("the object has %d parts at the store, want 2", len(keys))
	}
	// The bytes of the first part copied over the second: same object, same key family, another place.
	first := readKey(t, w, keys[0])
	if err := w.FS.Delete(w.Ctx(), keys[1]); err != nil {
		t.Fatal(err)
	}
	if err := w.FS.Put(w.Ctx(), keys[1], bytes.NewReader(first), int64(len(first)), store.SHA256Hex(first)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := gr.read(1000, 10); !errors.Is(err, blob.ErrIntegrity) {
		t.Errorf("a part moved to another place: %v, want ErrIntegrity", err)
	}
}

// segmentIDs are the ids of the parts of a growing object, in order.
func segmentIDs(t *testing.T, w *testWorld, scope tenancy.Scope, id uuid.UUID) []uuid.UUID {
	t.Helper()
	var out []uuid.UUID
	err := tenancy.InOrg(w.Ctx(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		rows, err := blobdb.New(tx).SegmentsFrom(ctx, blobdb.SegmentsFromParams{OrgID: scope.Organization().ID(), ObjectID: id, FromOffset: 0, UntilOffset: 1 << 62, Batch: 1000})
		for _, r := range rows {
			out = append(out, r.ID)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// segmentKeys are the keys at the filesystem store of the parts of a growing object, in order.
func segmentKeys(t *testing.T, w *testWorld, gr *grower) []string {
	t.Helper()
	var keys []string
	for _, id := range segmentIDs(t, w, gr.scope, gr.g.ID) {
		keys = append(keys, blob.StoreKey(gr.scope.Organization().ID(), blob.KindLog, id))
	}
	return keys
}

func readKey(t *testing.T, w *testWorld, key string) []byte {
	t.Helper()
	r, err := w.FS.Open(w.Ctx(), key, 0, -1)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(r)
	if err = errors.Join(err, r.Close()); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAPlatformHoldStopsAppends(t *testing.T) {
	w := policyWorld(t)
	w.PlaceAll(w.A, FSStore)
	gr := w.startGrowing(w.A)
	gr.add(content(10))
	if err := tenancy.InOrg(platformCtx(w), w.A, tenancy.Options{}, func(c context.Context, tx tenancy.Tx) error {
		return w.Svc.PlacePlatformHold(context.WithValue(c, platformMark{}, true), tx, w.A, hold("audit-1"))
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := gr.appendAt(gr.lease.Token, 10, content(10)); !errors.Is(err, blob.ErrSuspended) {
		t.Errorf("an append while a platform hold stands: %v, want ErrSuspended", err)
	}
	if got, _, err := gr.read(0, -1); err != nil || len(got) != 10 {
		t.Errorf("reading while a platform hold stands: %d bytes, %v", len(got), err)
	}
}

func TestAStoreThePlacementNoLongerAllowsGetsNoDurablePart(t *testing.T) {
	w := newWorld(t)
	gr := w.startGrowing(w.A)
	gr.add(content(10))
	before := countFiles(t, w.FSDir)
	if _, err := w.Svc.SetPlacement(w.Ctx(), w.A, blob.Placement{Kind: blob.KindLog, Store: SecondFS, SealMode: blob.SealHosted}); err != nil {
		t.Fatal(err)
	}
	if _, err := gr.appendAt(gr.lease.Token, 10, content(10)); !errors.Is(err, blob.ErrForbiddenStore) {
		t.Errorf("an append after the placement left the object's store: %v, want ErrForbiddenStore", err)
	}
	if after := countFiles(t, w.FSDir); after != before {
		t.Errorf("the refused part's bytes stayed at the store the placement left: %d files, want %d", after, before)
	}
	if got, g, err := gr.read(0, -1); err != nil || len(got) != 10 || g.Segments != 1 {
		t.Errorf("after the refused append the object is %d bytes in %d parts, %v", len(got), g.Segments, err)
	}
}

func TestAWriterSendsOnItsIntervalOrWhenAPartIsFull(t *testing.T) {
	pacer := wait.NewFakePacer()
	w := newWorld(t)
	ctx := w.Ctx()
	g, wr := w.newWriter(blob.WriterConfig{PartSize: 1000, Pacer: pacer})
	var err error
	runCtx, stop := context.WithCancel(ctx)
	run := spawn.Go(runCtx, "writer", wr.Run)
	var all []byte
	for range 3 {
		line := content(30)
		all = append(all, line...)
		if err = wr.Write(ctx, line); err != nil {
			t.Fatal(err)
		}
	}
	if st := w.state(w.A, g.ID); st.Size != 0 {
		t.Fatalf("lines were sent before the interval: %d bytes", st.Size)
	}
	for pacer.Beats() == 0 {
		if err = ctx.Err(); err != nil {
			t.Fatal(err)
		}
	}
	pacer.Advance(blob.DefaultFlushInterval)
	if st, werr := w.Svc.Wait(ctx, w.A, g.ID, 0); werr != nil || st.Size != 90 || st.Segments != 1 {
		t.Fatalf("after the interval: %+v, %v; want the 90 bytes in one part", st, werr)
	}
	big := content(2500)
	all = append(all, big...)
	if err = wr.Write(ctx, big); err != nil {
		t.Fatal(err)
	}
	if st := w.state(w.A, g.ID); st.Size != 90+2000 || st.Segments != 3 {
		t.Errorf("after a write of two and a half parts: %+v; want two whole parts sent and the half kept", st)
	}
	stop()
	if err = run.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("the writer's run ended with %v", err)
	}
	if _, err = wr.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	w.Run(w.A, blob.JobCompose, g.ID)
	w.composed(g.ID, all)
}

// newWriter starts a growing object of A and its writer.
func (w *testWorld) newWriter(cfg blob.WriterConfig) (blob.Growing, *blob.GrowWriter) {
	w.T.Helper()
	g, lease, err := w.Svc.CreateGrowing(w.Ctx(), w.A, blob.GrowParams{Kind: blob.KindLog, Holder: newHolder()})
	if err != nil {
		w.T.Fatal(err)
	}
	wr, err := w.Svc.NewGrowWriter(w.A, g, lease, cfg)
	if err != nil {
		w.T.Fatal(err)
	}
	return g, wr
}

func TestAWriterWhoseAnswerWasLostCarriesOnFromWhatTheObjectHolds(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	g, lease, err := w.Svc.CreateGrowing(ctx, w.A, blob.GrowParams{Kind: blob.KindLog, Holder: newHolder()})
	if err != nil {
		t.Fatal(err)
	}
	wr, err := w.Svc.NewGrowWriter(w.A, g, lease, blob.WriterConfig{PartSize: 1000, Pacer: wait.NewFakePacer()})
	if err != nil {
		t.Fatal(err)
	}
	data := content(700)
	if err = wr.Write(ctx, data); err != nil {
		t.Fatal(err)
	}
	// An earlier send of the first 300 bytes reached the object, and its answer never came back.
	if _, err = w.Svc.Append(ctx, w.A, g.ID, lease.Token, 0, bytes.NewReader(data[:300]), 300, store.SHA256Hex(data[:300])); err != nil {
		t.Fatal(err)
	}
	if err = wr.Flush(ctx); err != nil {
		t.Fatalf("a flush after a lost answer: %v", err)
	}
	r, st, err := w.Svc.OpenGrowing(ctx, w.A, g.ID, 0, -1)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(r)
	if err = errors.Join(err, r.Close()); err != nil || !bytes.Equal(got, data) || st.Segments != 2 || wr.Received() != 700 {
		t.Errorf("after the flush the object is %d bytes in %d parts (%v), the writer counts %d; want the 700 once", len(got), st.Segments, err, wr.Received())
	}
}

func TestAWriterWithNothingToSendKeepsItsLease(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	g, lease, err := w.Svc.CreateGrowing(ctx, w.A, blob.GrowParams{Kind: blob.KindLog, Holder: newHolder()})
	if err != nil {
		t.Fatal(err)
	}
	wr, err := w.Svc.NewGrowWriter(w.A, g, lease, blob.WriterConfig{Pacer: wait.NewFakePacer()})
	if err != nil {
		t.Fatal(err)
	}
	before := w.Svc.Transactions()
	if err = wr.Flush(ctx); err != nil || w.Svc.Transactions() != before {
		t.Fatalf("a flush with nothing to send, early in the lease: %v, %d transactions", err, w.Svc.Transactions()-before)
	}
	w.Clock.Advance(blob.DefaultLeaseTTL / 2)
	if err = wr.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	w.Clock.Advance(blob.DefaultLeaseTTL*3/4 + time.Second)
	if _, _, err = w.otherServer().TakeLease(ctx, w.A, g.ID); !errors.Is(err, blob.ErrFenced) {
		t.Errorf("taking the lease of a writer that renewed it: %v, want ErrFenced", err)
	}
}
