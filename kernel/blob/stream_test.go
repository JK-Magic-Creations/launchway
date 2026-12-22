package blob_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

const layerModule = "image"

// uploads is a module ("image", which owns the kind image-layer) in a world, as it uses a client's upload in parts.
type uploads struct {
	w     *testWorld
	units worktest.Units
	// ctx is the context of the request that makes the uploads: the caller and the call a handler's context carries. The forms after a
	// unit are given the same one, as a handler gives them r.Context().
	ctx context.Context
}

func newUploads(t *testing.T, w *testWorld, module string) uploads {
	t.Helper()
	return uploads{w: w, ctx: w.Ctx(), units: worktest.Units{Module: module, Recorder: w.Ledger.rec, Checker: wall.Checker(t, w.Cell)}}
}

func (u uploads) decide(scope tenancy.Scope, fn func(ctx context.Context, wu *work.Unit) error) error {
	return u.units.Do(u.ctx, scope, false, fn)
}

// start decides and makes an upload in the module's name.
func (u uploads) start(scope tenancy.Scope) (blob.Upload, blob.Lease) {
	u.w.T.Helper()
	var st blob.UploadStart
	err := u.decide(scope, func(ctx context.Context, wu *work.Unit) (err error) {
		st, err = u.w.Svc.UploadUnits().StartUploadIn(ctx, wu, blob.KindImageLayer, blob.Holder{Name: wu.Module(), ID: uuid.New()})
		return err
	})
	if err != nil {
		u.w.T.Fatal(err)
	}
	up, lease, err := st.Create(u.ctx)
	if err != nil {
		u.w.T.Fatal(err)
	}
	return up, lease
}

// again decides, in a new unit as another server would, to go on with the upload.
func (u uploads) again(scope tenancy.Scope, id uuid.UUID) (blob.Upload, error) {
	var up blob.Upload
	err := u.decide(scope, func(ctx context.Context, wu *work.Unit) (err error) {
		up, err = u.w.Svc.UploadUnits().UploadIn(ctx, wu, id)
		return err
	})
	return up, err
}

func sum(b []byte) []byte { s := sha256.Sum256(b); return s[:] }

func TestAnUploadSentInPartsOverTwoRequestsIsCommittedUnderItsDigestAndReadsBackInRanges(t *testing.T) {
	w := newWorld(t)
	w.PlaceAll(w.A, FSStore)
	u := newUploads(t, w, layerModule)
	want := content(2000)
	up, lease := u.start(w.A)
	first, err := up.Stream(u.ctx, blob.StreamParams{Token: lease.Token, Body: bytes.NewReader(want[:700]), Max: 1 << 20, Segment: 300})
	if err != nil || first.Received != 700 {
		t.Fatalf("the first request: %+v, %v", first, err)
	}
	// Another server decides again from the module's row and goes on from the offset it holds.
	second, err := u.again(w.A, up.ID())
	if err != nil || second.State.Size != 700 {
		t.Fatalf("the upload decided again: %+v, %v", second.State, err)
	}
	last, err := second.Stream(u.ctx, blob.StreamParams{Token: lease.Token, Offset: first.Received, Body: bytes.NewReader(want[700:]), Max: 1 << 20, Segment: 300})
	if err != nil || last.Received != 2000 {
		t.Fatalf("the second request: %+v, %v", last, err)
	}
	g, err := second.Commit(u.ctx, lease.Token, last.Received, sum(want))
	if err != nil || !g.Final {
		t.Fatalf("the commit: %+v, %v", g, err)
	}
	var read blob.Read
	if err = u.decide(w.A, func(ctx context.Context, wu *work.Unit) (err error) {
		read, err = w.Svc.Units().ReadIn(ctx, wu, up.ID())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string]struct{ off, length, from, to int64 }{
		"inside":                 {100, 50, 100, 150},
		"past the end is cut":    {1990, 100, 1990, 2000},
		"at the end is empty":    {2000, 10, 2000, 2000},
		"to the end by a length": {1500, -1, 1500, 2000},
	} {
		rc, _, oerr := read.Open(w.Ctx(), r.off, r.length)
		if oerr != nil {
			t.Fatalf("%s: %v", name, oerr)
		}
		got, rerr := io.ReadAll(rc)
		if cerr := errors.Join(rerr, rc.Close()); cerr != nil {
			t.Fatalf("%s: %v", name, cerr)
		}
		if !bytes.Equal(got, want[r.from:r.to]) {
			t.Errorf("%s: read %d bytes, want the %d of [%d,%d)", name, len(got), r.to-r.from, r.from, r.to)
		}
	}
}

func TestAnUploadWhoseBytesAreNotTheDigestDeclaredIsRefusedAndNothingOfItIsKept(t *testing.T) {
	w := newWorld(t)
	w.PlaceAll(w.A, FSStore)
	limit := int64(1 << 30)
	setLimit(t, w, w.A, limit)
	u := newUploads(t, w, layerModule)
	up, lease := u.start(w.A)
	sent := content(900)
	got, err := up.Stream(u.ctx, blob.StreamParams{Token: lease.Token, Body: bytes.NewReader(sent), Max: 1 << 20, Segment: 400})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = up.Commit(u.ctx, lease.Token, got.Received, sum([]byte("not what was sent"))); !errors.Is(err, blob.ErrIntegrity) {
		t.Fatalf("a commit under another digest: %v, want ErrIntegrity", err)
	}
	if _, err = u.again(w.A, up.ID()); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("the refused upload is still there: %v", err)
	}
	w.Settle(w.A)
	if us := conserved(t, w, w.A, limit, blob.DefaultMaxObjects); us.HeldBytes != 0 || us.UsedBytes != 0 || us.HeldObjects != 0 {
		t.Errorf("after the refusal the quota holds %d bytes and %d objects and uses %d", us.HeldBytes, us.HeldObjects, us.UsedBytes)
	}
}

func TestAPartAtAWrongOffsetIsRefusedWithWhereTheUploadStandsAndNoModuleCanMakeAWrongDigestVerify(t *testing.T) {
	w := newWorld(t)
	w.PlaceAll(w.A, FSStore)
	u := newUploads(t, w, layerModule)
	data := content(1000)
	up, lease := u.start(w.A)
	if _, err := up.Stream(u.ctx, blob.StreamParams{Token: lease.Token, Body: bytes.NewReader(data[:600]), Max: 1 << 20, Segment: 300}); err != nil {
		t.Fatal(err)
	}
	// A client that believes 300 bytes are durable, and one that believes 700 are, are both told where the upload stands.
	for name, offset := range map[string]int64{"behind": 300, "ahead": 700, "at zero": 0} {
		got, err := up.Stream(u.ctx, blob.StreamParams{Token: lease.Token, Offset: offset, Body: bytes.NewReader(data[offset:]), Max: 1 << 20})
		var at *blob.OffsetError
		if !errors.As(err, &at) || at.Received != 600 || got.Received != 600 {
			t.Errorf("a part from the offset %s (%d) of an upload that holds 600: %+v, %v, want an OffsetError at 600", name, offset, got, err)
		}
	}
	if w.state(w.A, up.ID()).Size != 600 {
		t.Errorf("the refused parts left %d bytes, want 600", w.state(w.A, up.ID()).Size)
	}
	// The digest is the one of the bytes the kernel received, whatever a module or a client says of them.
	for name, try := range map[string]struct {
		size int64
		want []byte
		err  error
	}{
		"the digest of other bytes":        {600, sum(data[:300]), blob.ErrIntegrity},
		"the digest of the bytes not sent": {600, sum(data), blob.ErrIntegrity},
		"a size that is not what is held":  {700, sum(data[:600]), blob.ErrNotAtEnd},
		"a digest of the wrong length":     {600, []byte("short"), blob.ErrInvalid},
	} {
		if _, err := up.Commit(u.ctx, lease.Token, try.size, try.want); !errors.Is(err, try.err) {
			t.Errorf("%s: %v, want %v", name, err, try.err)
		}
		if !errors.Is(try.err, blob.ErrIntegrity) {
			continue
		}
		// A digest that is not the bytes' abandons the upload: a new one is needed.
		up, lease = u.start(w.A)
		if _, err := up.Stream(u.ctx, blob.StreamParams{Token: lease.Token, Body: bytes.NewReader(data[:600]), Max: 1 << 20, Segment: 300}); err != nil {
			t.Fatal(err)
		}
	}
	if g, err := up.Commit(u.ctx, lease.Token, 600, sum(data[:600])); err != nil || !g.Final {
		t.Errorf("a commit under the digest of the bytes sent: %+v, %v", g, err)
	}
	if _, err := up.Stream(u.ctx, blob.StreamParams{Token: lease.Token, Body: nil, Max: 1}); !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("a stream with no body: %v, want ErrInvalid", err)
	}
}

func TestAnUploadPastItsLimitKeepsNothingPastTheLimit(t *testing.T) {
	w := newWorld(t)
	w.PlaceAll(w.A, FSStore)
	u := newUploads(t, w, layerModule)
	up, lease := u.start(w.A)
	got, err := up.Stream(u.ctx, blob.StreamParams{Token: lease.Token, Body: bytes.NewReader(content(900)), Max: 500, Segment: 300})
	if !errors.Is(err, blob.ErrTooLarge) {
		t.Fatalf("900 bytes under a limit of 500: %v, want ErrTooLarge", err)
	}
	if got.Received > 500 || w.state(w.A, up.ID()).Size != got.Received {
		t.Errorf("the upload holds %d bytes (it said %d), more than its limit of 500", w.state(w.A, up.ID()).Size, got.Received)
	}
	// Exactly the limit is no error.
	again, lease2 := u.start(w.A)
	if got, err = again.Stream(u.ctx, blob.StreamParams{Token: lease2.Token, Body: bytes.NewReader(content(500)), Max: 500, Segment: 300}); err != nil || got.Received != 500 {
		t.Errorf("500 bytes under a limit of 500: %+v, %v", got, err)
	}
}

type failingBody struct {
	data []byte
	err  error
}

func (f *failingBody) Read(p []byte) (int, error) {
	if len(f.data) == 0 {
		return 0, f.err
	}
	n := copy(p, f.data)
	f.data = f.data[n:]
	return n, nil
}

func TestABodyThatFailsMidPartKeepsTheWholePartsBeforeItAndNotTheBrokenOne(t *testing.T) {
	w := newWorld(t)
	w.PlaceAll(w.A, FSStore)
	u := newUploads(t, w, layerModule)
	up, lease := u.start(w.A)
	gone := errors.New("the client went away")
	got, err := up.Stream(u.ctx, blob.StreamParams{Token: lease.Token, Body: &failingBody{data: content(450), err: gone}, Max: 1 << 20, Segment: 300})
	var cut *blob.TruncatedError
	if !errors.Is(err, gone) || !errors.As(err, &cut) || cut.Received != 300 || got.Received != 300 || w.state(w.A, up.ID()).Size != 300 {
		t.Fatalf("a body that failed after 450 bytes: %+v, %v; durable %d; want 300 kept and an error that says so", got, err, w.state(w.A, up.ID()).Size)
	}
}

func TestABodyCutByADisconnectIsNotACleanShortLastPart(t *testing.T) {
	w := newWorld(t)
	w.PlaceAll(w.A, FSStore)
	u := newUploads(t, w, layerModule)
	data := content(450)
	// net/http ends a body that a disconnect cut with io.ErrUnexpectedEOF, which is also what io.ReadFull says of a short part.
	cutUp, lease := u.start(w.A)
	got, err := cutUp.Stream(u.ctx, blob.StreamParams{Token: lease.Token, Body: &failingBody{data: data, err: io.ErrUnexpectedEOF}, Max: 1 << 20, Segment: 300})
	var cut *blob.TruncatedError
	if !errors.Is(err, blob.ErrTruncated) || !errors.As(err, &cut) || cut.Received != 300 || got.Received != 300 {
		t.Fatalf("a body cut after 450 bytes: %+v, %v, want ErrTruncated naming 300", got, err)
	}
	if w.state(w.A, cutUp.ID()).Size != 300 {
		t.Errorf("the cut part was kept: the upload holds %d", w.state(w.A, cutUp.ID()).Size)
	}
	// A body that ends cleanly after a short last part is all of the upload.
	cleanUp, lease2 := u.start(w.A)
	if got, err = cleanUp.Stream(u.ctx, blob.StreamParams{Token: lease2.Token, Body: &failingBody{data: data, err: io.EOF}, Max: 1 << 20, Segment: 300}); err != nil || got.Received != 450 {
		t.Errorf("a body that ended cleanly after 450 bytes: %+v, %v", got, err)
	}
}

func TestTheMemoryForPartsIsOneBudgetAndACallThatFindsNoneIsToldToTryAgain(t *testing.T) {
	w := buildWorld(t, worldOptions{Config: func(c *blob.Config) {
		c.Grow.MaxSegmentSize, c.MaxUploadBufferBytes, c.UploadBufferWait = 1<<20, 1<<20, 50*time.Millisecond
	}})
	w.PlaceAll(w.A, FSStore)
	u := newUploads(t, w, layerModule)
	holder, holderLease := u.start(w.A)
	other, otherLease := u.start(w.A)
	reading := make(chan struct{}, 1)
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		_, err := holder.Stream(u.ctx, blob.StreamParams{Token: holderLease.Token, Body: signalling{Reader: pr, reading: reading}, Max: 1 << 20})
		done <- err
	}()
	<-reading
	if _, err := other.Stream(u.ctx, blob.StreamParams{Token: otherLease.Token, Body: bytes.NewReader(content(10)), Max: 1 << 20}); !errors.Is(err, blob.ErrBusy) {
		t.Errorf("a call that finds the buffers all taken: %v, want ErrBusy", err)
	}
	if _, err := pw.Write(content(100)); err != nil {
		t.Fatal(err)
	}
	if err := pw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("the call that held the buffers: %v", err)
	}
	if got, err := other.Stream(u.ctx, blob.StreamParams{Token: otherLease.Token, Body: bytes.NewReader(content(10)), Max: 1 << 20}); err != nil || got.Received != 10 {
		t.Errorf("a call after the buffers were given back: %+v, %v", got, err)
	}
}

// signalling is a body that says when it is first read.
type signalling struct {
	io.Reader
	reading chan struct{}
}

func (s signalling) Read(p []byte) (int, error) {
	select {
	case s.reading <- struct{}{}:
	default:
	}
	return s.Reader.Read(p)
}

func TestAnOrganizationWithAsManyUploadsOpenAsItMayHaveStartsNoMore(t *testing.T) {
	w := buildWorld(t, worldOptions{Config: func(c *blob.Config) { c.Grow.MaxOpenUploads = 2 }})
	w.PlaceAll(w.A, FSStore)
	w.PlaceAll(w.B, FSStore)
	u := newUploads(t, w, layerModule)
	first, lease := u.start(w.A)
	u.start(w.A)
	var st blob.UploadStart
	if err := u.decide(w.A, func(ctx context.Context, wu *work.Unit) (err error) {
		st, err = w.Svc.UploadUnits().StartUploadIn(ctx, wu, blob.KindImageLayer, blob.Holder{Name: wu.Module(), ID: uuid.New()})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.Create(u.ctx); !errors.Is(err, blob.ErrTooManyUploads) {
		t.Fatalf("a third upload of an Organization that may have two: %v, want ErrTooManyUploads", err)
	}
	u.start(w.B) // another Organization has its own count
	if err := first.Abandon(u.ctx, lease.Token); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.Create(u.ctx); err != nil {
		t.Errorf("an upload after one was given up: %v", err)
	}
}

func TestEveryFormOfAnUploadAfterItsUnitRecordsInTheNameOfTheCallerOfTheUnit(t *testing.T) {
	w := newWorld(t)
	w.PlaceAll(w.A, FSStore)
	u := newUploads(t, w, layerModule)
	up, lease := u.start(w.A)
	if _, err := up.Stream(u.ctx, blob.StreamParams{Token: lease.Token, Body: bytes.NewReader(content(300)), Max: 1 << 20}); err != nil {
		t.Fatal(err)
	}
	if _, err := up.Commit(u.ctx, lease.Token, 300, sum(content(300))); err != nil {
		t.Fatal(err)
	}
	named := 0
	for _, e := range w.Ledger.Entries(t, w.A) {
		if e.Kind == blob.KindGrowingStarted || e.Kind == blob.KindGrowingCommitted {
			named++
			if e.Actor.Ref != w.Person {
				t.Errorf("the entry %s names %v, want the caller of the unit %v", e.Kind, e.Actor.Ref, w.Person)
			}
		}
	}
	if named != 2 {
		t.Errorf("%d entries of the upload were found, want its start and its commit", named)
	}
	// A form given the context of another caller, of the same caller in another request, or of none, refuses and records nothing.
	again, release := u.start(w.A)
	for name, ctx := range map[string]context.Context{
		"another person":                 actortest.User(w.T.Context(), uuid.New(), uuid.New()),
		"the same person, other request": actortest.User(w.T.Context(), w.Person, uuid.New()),
		"no one":                         w.T.Context(),
	} {
		for form, err := range map[string]error{
			"stream":     streamErr(again.Stream(ctx, blob.StreamParams{Token: release.Token, Body: bytes.NewReader(content(10)), Max: 1 << 20})),
			"commit":     commitErr(again.Commit(ctx, release.Token, 10, sum(content(10)))),
			"abandon":    again.Abandon(ctx, release.Token),
			"take lease": leaseErr(again.TakeLease(ctx)),
		} {
			if !errors.Is(err, blob.ErrCaller) || !errors.Is(err, blob.ErrInvalid) {
				t.Errorf("%s given the context of %s: %v, want ErrCaller", form, name, err)
			}
		}
	}
	// A unit that may not change things starts nothing.
	if err := u.units.Do(w.Ctx(), w.A, true, func(ctx context.Context, wu *work.Unit) error {
		_, serr := w.Svc.UploadUnits().StartUploadIn(ctx, wu, blob.KindImageLayer, blob.Holder{Name: wu.Module(), ID: uuid.New()})
		return serr
	}); !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("an upload started in a read-only unit: %v, want ErrInvalid", err)
	}
}

func TestAnUploadOfOneOrganizationOrModuleIsNotReachableFromAnother(t *testing.T) {
	w := newWorld(t)
	w.PlaceAll(w.A, FSStore)
	w.PlaceAll(w.B, FSStore)
	u := newUploads(t, w, layerModule)
	up, _ := u.start(w.A)
	if _, err := u.again(w.B, up.ID()); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("an upload of another Organization: %v, want ErrNotFound", err)
	}
	if _, err := newUploads(t, w, "notes").again(w.A, up.ID()); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("an upload of another module: %v, want ErrNotFound", err)
	}
	other := newUploads(t, w, "notes")
	for name, try := range map[string]struct {
		kind   string
		holder string
		want   error
	}{
		"a kind of the kernel":     {blob.KindLog, "notes", blob.ErrUnknownKind},
		"a kind of another module": {"billing-layer", "notes", blob.ErrUnknownKind},
		"another module's holder":  {"notes-layer", "image", blob.ErrInvalid},
	} {
		err := other.decide(w.A, func(ctx context.Context, wu *work.Unit) error {
			_, serr := w.Svc.UploadUnits().StartUploadIn(ctx, wu, try.kind, blob.Holder{Name: try.holder, ID: uuid.New()})
			return serr
		})
		if !errors.Is(err, try.want) {
			t.Errorf("%s: %v, want %v", name, err, try.want)
		}
	}
	err := other.decide(w.A, func(ctx context.Context, wu *work.Unit) error {
		_, serr := w.Svc.UploadUnits().StartUploadIn(ctx, wu, "notes-layer", blob.Holder{Name: "notes"})
		return serr
	})
	if !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("a holder with no id: %v, want ErrInvalid", err)
	}
}

func TestAnAbandonedUploadExpiresAndItsBytesAndRoomAreReleased(t *testing.T) {
	w := newWorld(t)
	w.PlaceAll(w.A, FSStore)
	limit := int64(1 << 30)
	setLimit(t, w, w.A, limit)
	u := newUploads(t, w, layerModule)
	up, lease := u.start(w.A)
	if _, err := up.Stream(u.ctx, blob.StreamParams{Token: lease.Token, Body: bytes.NewReader(content(500)), Max: 1 << 20}); err != nil {
		t.Fatal(err)
	}
	w.Clock.Advance(blob.DefaultIdleAfter + time.Minute)
	w.Run(w.A, blob.JobSweep, uuid.Nil)
	if _, err := u.again(w.A, up.ID()); !errors.Is(err, blob.ErrNotFound) {
		t.Fatalf("an upload idle past its time: %v, want ErrNotFound", err)
	}
	w.Settle(w.A)
	if us := conserved(t, w, w.A, limit, blob.DefaultMaxObjects); us.HeldBytes != 0 || us.HeldObjects != 0 || us.UsedBytes != 0 {
		t.Errorf("after the expiry the quota holds %d bytes and %d objects and uses %d", us.HeldBytes, us.HeldObjects, us.UsedBytes)
	}
}

func TestAWriterWhoAbandonsOrWhoseLeaseWasTakenReleasesOrIsRefused(t *testing.T) {
	w := newWorld(t)
	w.PlaceAll(w.A, FSStore)
	u := newUploads(t, w, layerModule)
	up, lease := u.start(w.A)
	if _, err := up.Stream(u.ctx, blob.StreamParams{Token: lease.Token + 1, Body: bytes.NewReader(content(10)), Max: 100}); !errors.Is(err, blob.ErrFenced) {
		t.Errorf("a part under a token that is not the lease: %v, want ErrFenced", err)
	}
	if _, _, err := up.TakeLease(u.ctx); !errors.Is(err, blob.ErrFenced) {
		t.Errorf("the lease taken while the writer's runs: %v, want ErrFenced", err)
	}
	if err := up.Abandon(u.ctx, lease.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := u.again(w.A, up.ID()); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("an abandoned upload: %v, want ErrNotFound", err)
	}
}

func TestNoValueAModuleKeepsAfterItsUnitHoldsTheUnitOrItsTransaction(t *testing.T) {
	unit := reflect.TypeFor[*work.Unit]()
	for _, typ := range []reflect.Type{reflect.TypeFor[blob.Upload](), reflect.TypeFor[blob.UploadStart]()} {
		var holds func(reflect.Type, map[reflect.Type]bool) bool
		holds = func(r reflect.Type, seen map[reflect.Type]bool) bool {
			if r == unit || seen[r] {
				return r == unit
			}
			seen[r] = true
			switch r.Kind() {
			case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Chan:
				return holds(r.Elem(), seen)
			case reflect.Map:
				return holds(r.Key(), seen) || holds(r.Elem(), seen)
			case reflect.Struct:
				for i := range r.NumField() {
					if holds(r.Field(i).Type, seen) {
						return true
					}
				}
			}
			return false
		}
		if holds(typ, map[reflect.Type]bool{}) {
			t.Errorf("%s holds a unit of work: kept after the unit, it would outlive its transaction", typ)
		}
	}
}

func streamErr(_ blob.Streamed, err error) error { return err }

func commitErr(_ blob.Growing, err error) error { return err }

func leaseErr(_ blob.Lease, _ blob.Appended, err error) error { return err }

func TestAnUploadResumedInAReadOnlyUnitSaysHowFarItHasComeAndChangesNothing(t *testing.T) {
	w := newWorld(t)
	w.PlaceAll(w.A, FSStore)
	u := newUploads(t, w, layerModule)
	up, lease := u.start(w.A)
	if _, err := up.Stream(u.ctx, blob.StreamParams{Token: lease.Token, Body: bytes.NewReader(content(300)), Max: 1 << 20}); err != nil {
		t.Fatal(err)
	}
	var looked blob.Upload
	if err := u.units.Do(u.ctx, w.A, true, func(ctx context.Context, wu *work.Unit) (err error) {
		looked, err = w.Svc.UploadUnits().UploadIn(ctx, wu, up.ID())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if looked.State.Size != 300 || looked.ID() != up.ID() {
		t.Errorf("the status read of an upload: %+v", looked.State)
	}
	_, streamed := looked.Stream(u.ctx, blob.StreamParams{Token: lease.Token, Offset: 300, Body: bytes.NewReader(content(10)), Max: 1 << 20})
	_, committed := looked.Commit(u.ctx, lease.Token, 300, sum(content(300)))
	_, _, taken := looked.TakeLease(u.ctx)
	for name, err := range map[string]error{"Stream": streamed, "Commit": committed, "Abandon": looked.Abandon(u.ctx, lease.Token), "TakeLease": taken} {
		if !errors.Is(err, blob.ErrCaller) {
			t.Errorf("%s of an upload resumed in a read-only unit: %v, want ErrCaller", name, err)
		}
	}
	if got, err := up.Stream(u.ctx, blob.StreamParams{Token: lease.Token, Offset: 300, Body: bytes.NewReader(content(10)), Max: 1 << 20}); err != nil || got.Received != 310 {
		t.Errorf("the writer after the refusals: %+v, %v", got, err)
	}
}

func TestAnUploadWithNoLimitShortOfTheIntegersIsTakenAndTheBudgetIsWholeAfterIt(t *testing.T) {
	w := buildWorld(t, worldOptions{Config: func(c *blob.Config) {
		c.Grow.MaxSegmentSize, c.MaxUploadBufferBytes, c.UploadBufferWait = 1<<20, 1<<20, 50*time.Millisecond
	}})
	w.PlaceAll(w.A, FSStore)
	u := newUploads(t, w, layerModule)
	for _, limit := range []int64{math.MaxInt64, math.MaxInt64 - 1, math.MaxInt64, 1 << 20} {
		up, lease := u.start(w.A)
		got, err := up.Stream(u.ctx, blob.StreamParams{Token: lease.Token, Body: bytes.NewReader(content(100)), Max: limit})
		if err != nil || got.Received != 100 {
			t.Fatalf("an upload limited to %d: %+v, %v", limit, got, err)
		}
	}
}

func TestOneOrganizationCannotHoldEveryBufferOfUploadsFromTheOthers(t *testing.T) {
	w := buildWorld(t, worldOptions{Config: func(c *blob.Config) {
		c.Grow.MaxSegmentSize, c.MaxUploadBufferBytes, c.UploadBufferWait = 1<<20, 4<<20, 50*time.Millisecond
	}})
	w.PlaceAll(w.A, FSStore)
	w.PlaceAll(w.B, FSStore)
	u := newUploads(t, w, layerModule)
	holder, holderLease := u.start(w.A)
	second, secondLease := u.start(w.A)
	other, otherLease := u.start(w.B)
	reading := make(chan struct{}, 1)
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		_, err := holder.Stream(u.ctx, blob.StreamParams{Token: holderLease.Token, Body: signalling{Reader: pr, reading: reading}, Max: 8 << 20})
		done <- err
	}()
	<-reading
	// The share of an Organization is a quarter, one part here: its next call finds none, and another Organization's does.
	if _, err := second.Stream(u.ctx, blob.StreamParams{Token: secondLease.Token, Body: bytes.NewReader(content(10)), Max: 8 << 20}); !errors.Is(err, blob.ErrBusy) {
		t.Errorf("a second call of an Organization that holds its share: %v, want ErrBusy", err)
	}
	if got, err := other.Stream(u.ctx, blob.StreamParams{Token: otherLease.Token, Body: bytes.NewReader(content(10)), Max: 8 << 20}); err != nil || got.Received != 10 {
		t.Errorf("another Organization's call: %+v, %v", got, err)
	}
	if err := pw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("the call that held the share: %v", err)
	}
}

func TestUploadsStartedAllAtOnceDoNotPassTheCapOnOpenUploads(t *testing.T) {
	const most, asked = 3, 12
	w := buildWorld(t, worldOptions{Config: func(c *blob.Config) { c.Grow.MaxOpenUploads = most }})
	w.PlaceAll(w.A, FSStore)
	u := newUploads(t, w, layerModule)
	u.start(w.A) // the quota of the Organization is made
	starts := make([]blob.UploadStart, asked)
	for i := range starts {
		if err := u.decide(w.A, func(ctx context.Context, wu *work.Unit) (err error) {
			starts[i], err = w.Svc.UploadUnits().StartUploadIn(ctx, wu, blob.KindImageLayer, blob.Holder{Name: wu.Module(), ID: uuid.New()})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	results := make(chan error, asked)
	for _, st := range starts {
		go func() {
			_, _, err := st.Create(u.ctx)
			results <- err
		}()
	}
	made := 0
	for range starts {
		switch err := <-results; {
		case err == nil:
			made++
		case !errors.Is(err, blob.ErrTooManyUploads) && !errors.Is(err, blob.ErrBusy):
			t.Error(err)
		}
	}
	if made > most-1 || made == 0 {
		t.Errorf("%d more uploads were made beside the one open, want at most %d and at least one", made, most-1)
	}
}
