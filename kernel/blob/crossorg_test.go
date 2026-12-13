package blob_test

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Two Organizations, real rows, real stores: nothing of one is reachable through the API of the other, by any door.
func TestOneOrganizationCannotReachAnythingOfAnother(t *testing.T) {
	for _, where := range []string{FSStore, S3Store} {
		w := buildWorld(t, worldOptions{Config: func(c *blob.Config) { c.MinPartSize, c.PartSize = 5<<20, 5<<20 }})
		w.PlaceAll(w.A, where)
		w.PlaceAll(w.B, where)
		ctx := w.Ctx()
		secret := bytes.Repeat([]byte("of organization A "), 50)
		a := w.Upload(w.A, blob.KindSource, secret, 0)
		if _, err := w.Svc.Get(ctx, w.B, a.ID); !errors.Is(err, blob.ErrNotFound) {
			t.Errorf("%s: Get: %v", where, err)
		}
		if _, err := w.Svc.Open(ctx, w.B, a.ID, 0, -1); !errors.Is(err, blob.ErrNotFound) {
			t.Errorf("%s: Open: %v", where, err)
		}
		if _, err := w.Svc.IssueDownload(ctx, w.B, a.ID, 0); !errors.Is(err, blob.ErrNotFound) {
			t.Errorf("%s: IssueDownload: %v", where, err)
		}
		if err := w.Svc.Delete(ctx, w.B, a.ID); !errors.Is(err, blob.ErrNotFound) {
			t.Errorf("%s: Delete: %v", where, err)
		}
		if err := runIn(w, w.B, func(ctx context.Context, tx tenancy.Tx) error { return w.Svc.Link(ctx, tx, w.B, a.ID, newHolder()) }); !errors.Is(err, blob.ErrNotFound) {
			t.Errorf("%s: Link: %v", where, err)
		}
		if err := runIn(w, w.B, func(ctx context.Context, tx tenancy.Tx) error { return w.Svc.PlaceHold(ctx, tx, w.B, a.ID, hold("k")) }); !errors.Is(err, blob.ErrNotFound) {
			t.Errorf("%s: PlaceHold: %v", where, err)
		}
		if list, _, err := w.Svc.List(ctx, w.B, blob.KindSource, uuid.Nil, 100); err != nil || len(list) != 0 {
			t.Errorf("%s: B lists %v, %v", where, list, err)
		}
		sessionDoorsAreShut(t, w, where)
		// A did none of it to itself by accident.
		if got, rerr := w.Read(w.A, a.ID, 0, -1); rerr != nil || !bytes.Equal(got, secret) {
			t.Errorf("%s: A reads its own: %v", where, rerr)
		}
	}
}

func blobHex(b []byte) string { return store.SHA256Hex(b) }

func TestTheSameBytesAreTwoObjectsAndTwoKeys(t *testing.T) {
	w := newWorld(t)
	data := content(2000)
	a := w.Upload(w.A, blob.KindSource, data, 0)
	b := w.Upload(w.B, blob.KindSource, data, 0)
	if a.ID == b.ID || bytes.Equal(a.Checksum, b.Checksum) {
		t.Fatal("two Organizations share an object or a ciphertext: deduplication across the wall")
	}
	if n := len(storedFiles(t, filepath.Join(w.FSDir, "objects"))); n != 2 {
		t.Fatalf("%d stored objects, want 2", n)
	}
	// A second upload of the same bytes in the same Organization is another object too: no deduplication at all.
	again := w.Upload(w.A, blob.KindSource, data, 0)
	if again.ID == a.ID || bytes.Equal(again.Checksum, a.Checksum) {
		t.Error("the same content in one Organization made no new object")
	}
}

// Each change is an entry in the ledger of the Organization that made it, and only there: the same work in two Organizations
// leaves the same trail in each.
func TestEveryEntryIsInTheLedgerOfTheOrganizationThatMadeTheChange(t *testing.T) {
	w := newWorld(t)
	w.Upload(w.A, blob.KindSource, content(10), 0)
	w.Upload(w.B, blob.KindSource, content(10), 0)
	a, b := w.Ledger.Entries(t, w.A), w.Ledger.Entries(t, w.B)
	if len(a) == 0 || len(a) != len(b) {
		t.Fatalf("A has %d entries, B has %d", len(a), len(b))
	}
	for i := range a {
		if a[i].Kind != b[i].Kind || a[i].OrgID != w.A.Organization().ID() || b[i].OrgID != w.B.Organization().ID() {
			t.Errorf("entry %d: A's is %s of %s, B's is %s of %s", i, a[i].Kind, a[i].OrgID, b[i].Kind, b[i].OrgID)
		}
	}
}

// A change whose entry cannot be written does not happen: the entry is in the transaction of the change.
func TestAFailedEntryRefusesTheChange(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	w.Ledger.Fail(errors.New("the ledger is down"))
	if _, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 10, Holder: newHolder()}); !errors.Is(err, blob.ErrNoAudit) {
		t.Fatalf("CreateSession: %v", err)
	}
	w.Ledger.Fail(nil)
	if u, err := w.Svc.Usage(ctx, w.A); err != nil || u.HeldObjects != 0 || u.HeldBytes != 0 {
		t.Errorf("a refused change reserved quota: %+v, %v", u, err)
	}
	// Midway: the session is made, and the commit's audit fails; nothing commits, the commit can be tried again.
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 10, Holder: newHolder()})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SendParts(ctx, w.A, sess, content(10)); err != nil {
		t.Fatal(err)
	}
	w.Ledger.Fail(errors.New("the ledger is down"))
	if _, err = w.Svc.Commit(ctx, w.A, sess.ID); !errors.Is(err, blob.ErrNoAudit) {
		t.Fatalf("Commit: %v", err)
	}
	if list, _, lerr := w.Svc.List(ctx, w.A, blob.KindSource, uuid.Nil, 10); lerr != nil || len(list) != 0 {
		t.Errorf("an object was committed without its entry: %v, %v", list, lerr)
	}
	w.Ledger.Fail(nil)
	if _, err = w.Svc.Commit(ctx, w.A, sess.ID); err != nil {
		t.Errorf("the commit tried again: %v", err)
	}
}

// Every change of state is an entry in the Organization's ledger, made by whoever made the change: the person of the request, or
// the system by way of a job.
func TestEveryChangeOfStateIsRecorded(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	if _, err := w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: blob.KindLog, Store: FSStore, SealMode: blob.SealHosted}); err != nil {
		t.Fatal(err)
	}
	h := newHolder()
	o, err := w.TryUpload(ctx, w.A, blob.KindLog, content(10), 0, h)
	if err != nil {
		t.Fatal(err)
	}
	if err = runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error { return w.Svc.PlaceHold(ctx, tx, w.A, o.ID, hold("k")) }); err != nil {
		t.Fatal(err)
	}
	if err = runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error {
		return w.Svc.ReleaseHold(ctx, tx, w.A, o.ID, hold("k"))
	}); err != nil {
		t.Fatal(err)
	}
	if err = runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error { return w.Svc.Link(ctx, tx, w.A, o.ID, newHolder()) }); err != nil {
		t.Fatal(err)
	}
	if err = w.Forget(w.A, o.ID); err != nil {
		t.Fatal(err)
	}
	w.Clock.Advance(time.Hour)
	w.Run(w.A, blob.JobRemove, o.ID)
	for _, kind := range []entry.Kind{blob.KindPlacementSet, blob.KindSessionCreated, blob.KindPartRecorded, blob.KindObjectCommitted, blob.KindHoldPlaced,
		blob.KindHoldReleased, blob.KindObjectLinked, blob.KindObjectTombstoned, blob.KindObjectRemoved} {
		if w.Ledger.Count(t, kind, w.A) == 0 {
			t.Errorf("no entry of %s", kind)
		}
	}
	entriesAreBy(t, w)
}

// entriesAreBy checks who each entry of A names (the person, or the job for the removal) and that B has only its placements.
func entriesAreBy(t *testing.T, w *testWorld) {
	t.Helper()
	for _, e := range w.Ledger.Entries(t, w.A) {
		byJob := e.Actor == (entry.Actor{Kind: entry.ActorSystem, Via: entry.ViaJob})
		byPerson := e.Actor.Kind == entry.ActorPerson && e.Actor.Ref == w.Person
		if byJob != (e.Kind == blob.KindObjectRemoved) || !byJob && !byPerson {
			t.Errorf("%s was recorded as made by %+v", e.Kind, e.Actor)
		}
	}
	for _, e := range w.Ledger.Entries(t, w.B) {
		if e.Kind != blob.KindPlacementSet {
			t.Errorf("B did nothing but place its kinds, and has the entry %s", e.Kind)
		}
	}
}

// sessionDoorsAreShut checks that B can do nothing to a session of A, by any door.
func sessionDoorsAreShut(t *testing.T, w *testWorld, where string) {
	t.Helper()
	ctx := w.Ctx()
	// Another Organization's session, parts and commit.
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 10, Holder: newHolder()})
	if err != nil {
		t.Fatal(err)
	}
	part := content(10)
	if _, err = w.Svc.UploadPart(ctx, w.B, sess.ID, 1, bytes.NewReader(part), 10, blobHex(part)); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("%s: UploadPart: %v", where, err)
	}
	if _, err = w.Svc.IssueUpload(ctx, w.B, sess.ID, 1, blobHex(part), 0); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("%s: IssueUpload: %v", where, err)
	}
	if _, err = w.Svc.Commit(ctx, w.B, sess.ID); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("%s: Commit: %v", where, err)
	}
	if _, err = w.Svc.GetSession(ctx, w.B, sess.ID); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("%s: GetSession: %v", where, err)
	}
	if err = w.Svc.Abort(ctx, w.B, sess.ID); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("%s: Abort: %v", where, err)
	}
	// A did none of it to itself by accident.
	if err = w.Svc.Abort(ctx, w.A, sess.ID); err != nil {
		t.Errorf("%s: A aborts its own: %v", where, err)
	}
}
