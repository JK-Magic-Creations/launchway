package blob_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"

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
}

func newUploads(t *testing.T, w *testWorld, module string) uploads {
	t.Helper()
	return uploads{w: w, units: worktest.Units{Module: module, Recorder: w.Ledger.rec, Checker: wall.Checker(t, w.Cell)}}
}

func (u uploads) decide(scope tenancy.Scope, fn func(ctx context.Context, wu *work.Unit) error) error {
	return u.units.Do(u.w.Ctx(), scope, false, fn)
}

// start decides and makes an upload in the module's name.
func (u uploads) start(scope tenancy.Scope) (blob.Upload, blob.Lease) {
	u.w.T.Helper()
	var st blob.UploadStart
	err := u.decide(scope, func(ctx context.Context, wu *work.Unit) (err error) {
		st, err = u.w.Svc.Units().StartUploadIn(ctx, wu, blob.KindImageLayer, blob.Holder{Name: wu.Module(), ID: uuid.New()})
		return err
	})
	if err != nil {
		u.w.T.Fatal(err)
	}
	up, lease, err := st.Create(u.w.Ctx())
	if err != nil {
		u.w.T.Fatal(err)
	}
	return up, lease
}

// again decides, in a new unit as another server would, to go on with the upload.
func (u uploads) again(scope tenancy.Scope, id uuid.UUID) (blob.Upload, error) {
	var up blob.Upload
	err := u.decide(scope, func(ctx context.Context, wu *work.Unit) (err error) {
		up, err = u.w.Svc.Units().UploadIn(ctx, wu, id)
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
	first, err := up.Stream(w.Ctx(), blob.StreamParams{Token: lease.Token, Body: bytes.NewReader(want[:700]), Max: 1 << 20, Segment: 300})
	if err != nil || first.Received != 700 {
		t.Fatalf("the first request: %+v, %v", first, err)
	}
	// Another server decides again from the module's row and goes on from the offset it holds.
	second, err := u.again(w.A, up.ID())
	if err != nil || second.State.Size != 700 {
		t.Fatalf("the upload decided again: %+v, %v", second.State, err)
	}
	last, err := second.Stream(w.Ctx(), blob.StreamParams{Token: lease.Token, Offset: first.Received, State: first.State, Body: bytes.NewReader(want[700:]), Max: 1 << 20, Segment: 300})
	if err != nil || last.Received != 2000 {
		t.Fatalf("the second request: %+v, %v", last, err)
	}
	g, err := second.Commit(w.Ctx(), lease.Token, last.Received, sum(want), last.State)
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
	got, err := up.Stream(w.Ctx(), blob.StreamParams{Token: lease.Token, Body: bytes.NewReader(sent), Max: 1 << 20, Segment: 400})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = up.Commit(w.Ctx(), lease.Token, got.Received, sum([]byte("not what was sent")), got.State); !errors.Is(err, blob.ErrIntegrity) {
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

func TestAPartAtAWrongOffsetOrWithAStateThatIsNotItsOwnIsRefusedWithWhereTheUploadStands(t *testing.T) {
	w := newWorld(t)
	w.PlaceAll(w.A, FSStore)
	u := newUploads(t, w, layerModule)
	data := content(1000)
	up, lease := u.start(w.A)
	first, err := up.Stream(w.Ctx(), blob.StreamParams{Token: lease.Token, Body: bytes.NewReader(data[:600]), Max: 1 << 20, Segment: 300})
	if err != nil {
		t.Fatal(err)
	}
	// A client that believes 300 bytes are durable holds the state of 300 bytes: a part that is not one the object holds there is refused,
	// with where the object ends.
	at300, err := up.DigestAt(w.Ctx(), 300)
	if err != nil {
		t.Fatal(err)
	}
	_, err = up.Stream(w.Ctx(), blob.StreamParams{Token: lease.Token, Offset: 300, State: at300, Body: bytes.NewReader(data[300:500]), Max: 1 << 20})
	var at *blob.OffsetError
	if !errors.As(err, &at) || at.Received != 600 {
		t.Fatalf("a part at 300 of an upload that holds 600: %v, want an OffsetError at 600", err)
	}
	// A state that stands for other bytes than the offset says is not taken, whatever it is.
	for name, p := range map[string]blob.StreamParams{
		"the state of another offset": {Offset: 600, State: at300},
		"no state past zero":          {Offset: 600},
		"garbage at zero":             {Offset: 0, State: []byte("garbage")},
	} {
		p.Token, p.Body, p.Max = lease.Token, bytes.NewReader(data[600:]), 1<<20
		if _, serr := up.Stream(w.Ctx(), p); !errors.Is(serr, blob.ErrDigestState) {
			t.Errorf("%s: %v, want ErrDigestState", name, serr)
		}
	}
	// The state made again from the bytes is the state the stream gave.
	again, err := up.DigestAt(w.Ctx(), first.Received)
	if err != nil || !bytes.Equal(again, first.State) {
		t.Errorf("the digest made again from the bytes: equal %v, %v", bytes.Equal(again, first.State), err)
	}
	if _, err = up.DigestAt(w.Ctx(), 700); !errors.As(err, &at) || at.Received != 600 {
		t.Errorf("a state asked past what is durable: %v, want an OffsetError at 600", err)
	}
	// A commit with a state that is not of the size is refused before anything is decided about the digest.
	if _, err = up.Commit(w.Ctx(), lease.Token, 600, sum(data[:600]), at300); !errors.Is(err, blob.ErrDigestState) {
		t.Errorf("a commit with the state of 300 bytes for 600: %v, want ErrDigestState", err)
	}
	if _, err = up.Commit(w.Ctx(), lease.Token, 600, []byte("short"), first.State); !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("a commit under a digest of the wrong length: %v, want ErrInvalid", err)
	}
	if _, err = up.Stream(w.Ctx(), blob.StreamParams{Token: lease.Token, Body: nil, Max: 1}); !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("a stream with no body: %v, want ErrInvalid", err)
	}
}

func TestAnUploadPastItsLimitKeepsNothingPastTheLimit(t *testing.T) {
	w := newWorld(t)
	w.PlaceAll(w.A, FSStore)
	u := newUploads(t, w, layerModule)
	up, lease := u.start(w.A)
	got, err := up.Stream(w.Ctx(), blob.StreamParams{Token: lease.Token, Body: bytes.NewReader(content(900)), Max: 500, Segment: 300})
	if !errors.Is(err, blob.ErrTooLarge) {
		t.Fatalf("900 bytes under a limit of 500: %v, want ErrTooLarge", err)
	}
	if got.Received > 500 || w.state(w.A, up.ID()).Size != got.Received {
		t.Errorf("the upload holds %d bytes (it said %d), more than its limit of 500", w.state(w.A, up.ID()).Size, got.Received)
	}
	// Exactly the limit is no error.
	again, lease2 := u.start(w.A)
	if got, err = again.Stream(w.Ctx(), blob.StreamParams{Token: lease2.Token, Body: bytes.NewReader(content(500)), Max: 500, Segment: 300}); err != nil || got.Received != 500 {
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
	got, err := up.Stream(w.Ctx(), blob.StreamParams{Token: lease.Token, Body: &failingBody{data: content(450), err: gone}, Max: 1 << 20, Segment: 300})
	if !errors.Is(err, gone) || got.Received != 300 || w.state(w.A, up.ID()).Size != 300 {
		t.Fatalf("a body that failed after 450 bytes: %+v, %v; durable %d; want 300 kept", got, err, w.state(w.A, up.ID()).Size)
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
			_, serr := w.Svc.Units().StartUploadIn(ctx, wu, try.kind, blob.Holder{Name: try.holder, ID: uuid.New()})
			return serr
		})
		if !errors.Is(err, try.want) {
			t.Errorf("%s: %v, want %v", name, err, try.want)
		}
	}
	err := other.decide(w.A, func(ctx context.Context, wu *work.Unit) error {
		_, serr := w.Svc.Units().StartUploadIn(ctx, wu, "notes-layer", blob.Holder{Name: "notes"})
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
	if _, err := up.Stream(w.Ctx(), blob.StreamParams{Token: lease.Token, Body: bytes.NewReader(content(500)), Max: 1 << 20}); err != nil {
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
	if _, err := up.Stream(w.Ctx(), blob.StreamParams{Token: lease.Token + 1, Body: bytes.NewReader(content(10)), Max: 100}); !errors.Is(err, blob.ErrFenced) {
		t.Errorf("a part under a token that is not the lease: %v, want ErrFenced", err)
	}
	if _, _, err := up.TakeLease(w.Ctx()); !errors.Is(err, blob.ErrFenced) {
		t.Errorf("the lease taken while the writer's runs: %v, want ErrFenced", err)
	}
	if err := up.Abandon(w.Ctx(), lease.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := u.again(w.A, up.ID()); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("an abandoned upload: %v, want ErrNotFound", err)
	}
}
