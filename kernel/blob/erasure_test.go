package blob_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// fillOrg gives an Organization an object with a reference, an object with a released hold, and an upload in progress.
func fillOrg(t *testing.T, w *testWorld, scope tenancy.Scope) blob.Object {
	t.Helper()
	ctx := w.Ctx()
	w.PlaceAll(scope, FSStore)
	first := w.Upload(scope, blob.KindArtifact, content(3000), 0)
	second := w.Upload(scope, blob.KindArtifact, content(5000), 0)
	if err := runIn(w, scope, func(ctx context.Context, tx tenancy.Tx) error {
		return w.Svc.PlaceHold(ctx, tx, scope, second.ID, hold("case"))
	}); err != nil {
		t.Fatal(err)
	}
	if err := runIn(w, scope, func(ctx context.Context, tx tenancy.Tx) error {
		return w.Svc.ReleaseHold(ctx, tx, scope, second.ID, hold("case"))
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Svc.CreateSession(ctx, scope, blob.SessionParams{Kind: blob.KindArtifact, PlainSize: 100, Holder: newHolder()}); err != nil {
		t.Fatal(err)
	}
	return first
}

// sweepStep is one call of the sweep of an Organization that is being deleted. When the sweep is not done, the erasure fence
// passes before the next call: the blob part says it is done only after it.
func sweepStep(t *testing.T, w *testWorld, id uuid.UUID) admin.SweepResult {
	t.Helper()
	res, err := w.Cell.Sweep(t.Context(), id, admin.SweepOptions{})
	if err != nil {
		t.Fatalf("the sweep of the Organization: %+v, %v", res, err)
	}
	if !res.Done {
		w.Clock.Advance(w.Svc.ErasureFence())
	}
	return res
}

func sweepAll(t *testing.T, w *testWorld, scope tenancy.Scope) {
	t.Helper()
	id := scope.Organization().ID()
	if _, err := w.Cell.BeginDeletion(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	var res admin.SweepResult
	for range 20 {
		if res = sweepStep(t, w, id); res.Done {
			break
		}
	}
	if !res.Done {
		t.Fatalf("the sweep of the Organization did not end: %+v", res)
	}
	if n := countFiles(t, w.FSDir); n != 0 {
		t.Fatalf("the Organization is deleted and %d files of its bytes are left in the store", n)
	}
}

func TestAnOrganizationWithObjectsReferencesHoldsAndASessionIsSweptTableByTable(t *testing.T) {
	w := buildWorld(t, worldOptions{})
	scope := w.NewOrg("sweepme")
	fillOrg(t, w, scope)
	if countFiles(t, w.FSDir) == 0 {
		t.Fatal("the stored files are not there to be erased")
	}
	sweepAll(t, w, scope) // the bytes are gone when the Organization is
	if !w.KeysGone.Destroyed(scope.Organization().ID()) {
		t.Error("the keys of the deleted Organization were not destroyed")
	}
}

func TestAnOrganizationBeingDeletedIsNotServedAndItsBytesGoBeforeAnyRow(t *testing.T) {
	w := buildWorld(t, worldOptions{})
	ctx := w.Ctx()
	scope := w.NewOrg("eraseme")
	fillOrg(t, w, scope)
	if countFiles(t, w.FSDir) == 0 {
		t.Fatal("the stored files are not there to be erased")
	}
	id := scope.Organization().ID()
	if _, err := w.Cell.BeginDeletion(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Svc.CreateSession(ctx, scope, blob.SessionParams{Kind: blob.KindArtifact, PlainSize: 10, Holder: newHolder()}); !errors.Is(err, tenancy.ErrGone) {
		t.Fatalf("an upload to an Organization that is being deleted: %v", err)
	}
	for range 20 {
		res := sweepStep(t, w, id)
		if res.Waiting != "" && res.Removed != 0 {
			t.Fatalf("%d rows were deleted while %s still had bytes", res.Removed, res.Waiting)
		}
		if res.Done {
			break
		}
	}
	if n := countFiles(t, w.FSDir); n != 0 {
		t.Fatalf("%d files are left in the store", n)
	}
	if got, err := w.Cell.GetByID(ctx, id); err != nil || got.State() != tenancy.Deleted {
		t.Fatalf("the Organization after the sweeps: %v, %v", got.State(), err)
	}
}

func TestTheKeysAreDestroyedBeforeAnyByteIsRemovedAndTheSweepWaitsForThem(t *testing.T) {
	w := buildWorld(t, worldOptions{})
	scope := w.NewOrg("keysfirst")
	fillOrg(t, w, scope)
	ctx := w.Ctx()
	id := scope.Organization().ID()
	if _, err := w.Cell.BeginDeletion(ctx, id); err != nil {
		t.Fatal(err)
	}
	// The key service fails: nothing is removed, and the sweep says why.
	w.KeysGone.Fail(errors.New("key service down"))
	if _, err := w.Cell.Sweep(ctx, id, admin.SweepOptions{}); err == nil {
		t.Fatal("the deletion went on with the keys still there")
	}
	if n := countFiles(t, w.FSDir); n == 0 {
		t.Fatal("bytes were removed before the keys were destroyed")
	}
	// The key service is back: at the moment the keys are destroyed, the bytes are all still there.
	w.KeysGone.Fail(nil)
	filesThen := -1 // the first destruction counts: a later call of the sweep finds the keys gone already
	w.KeysGone.OnDestroy(func(uuid.UUID) {
		if filesThen < 0 {
			filesThen = countFiles(t, w.FSDir)
		}
	})
	for range 20 {
		if sweepStep(t, w, id).Done {
			break
		}
	}
	if filesThen <= 0 {
		t.Errorf("when the keys were destroyed %d files were left to protect", filesThen)
	}
	if !w.KeysGone.Destroyed(id) {
		t.Error("the keys of the Organization were not destroyed by its deletion")
	}
	if n := countFiles(t, w.FSDir); n != 0 {
		t.Errorf("%d files are left", n)
	}
}

func TestAStoreThatFailsStopsTheSweepBeforeAnyRowGoesAndItIsRetried(t *testing.T) {
	w := buildWorld(t, worldOptions{Faulty: true})
	ctx := w.Ctx()
	scope := w.NewOrg("storedown")
	fillOrg(t, w, scope)
	id := scope.Organization().ID()
	if _, err := w.Cell.BeginDeletion(ctx, id); err != nil {
		t.Fatal(err)
	}
	w.Faulty.Fail("Delete", 1000)
	if _, err := w.Cell.Sweep(ctx, id, admin.SweepOptions{}); err == nil {
		t.Fatal("the sweep went on with the bytes still at the store")
	}
	w.Faulty.Fail("Delete", 0)
	for range 20 {
		if sweepStep(t, w, id).Done {
			break
		}
	}
	if n := countFiles(t, w.FSDir); n != 0 {
		t.Errorf("%d files are left after the store came back", n)
	}
}

func TestAnOrganizationWhoseKeysAreDestroyedCannotSealOrOpenAgain(t *testing.T) {
	w := buildWorld(t, worldOptions{})
	w.PlaceAll(w.A, FSStore)
	o := w.Upload(w.A, blob.KindArtifact, content(500), 0)
	if err := w.Keys.Shred(w.Ctx(), w.A); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Read(w.A, o.ID, 0, -1); !errors.Is(err, crypt.ErrDestroyed) {
		t.Errorf("reading an object whose keys are gone: %v", err)
	}
	if _, err := w.Svc.CreateSession(w.Ctx(), w.A, blob.SessionParams{Kind: blob.KindArtifact, PlainSize: 10, Holder: newHolder()}); !errors.Is(err, crypt.ErrDestroyed) {
		t.Errorf("a new upload after the keys are gone: %v", err)
	}
	if err := w.Keys.Shred(w.Ctx(), w.A); err != nil {
		t.Errorf("destroying again: %v", err)
	}
}

// What a store holds under the prefix of an Organization that no row names (bytes whose row never committed, an upload nothing
// names) is removed by the erasure too, and what is under another Organization's prefix is not touched.
func TestTheErasureRemovesWhatNoRowNamesUnderThePrefixOfTheOrganizationAndNothingElse(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	w.PlaceAll(w.A, S3Store)
	w.PlaceAll(w.B, S3Store)
	w.Upload(w.A, blob.KindSource, content(300), 0)
	mk := func(org uuid.UUID) string { return blob.StoreKey(org, blob.KindSource, uuid.New()) }
	strayObject, strayUpload := mk(w.A.Organization().ID()), mk(w.A.Organization().ID())
	otherObject, otherUpload := mk(w.B.Organization().ID()), mk(w.B.Organization().ID())
	for _, key := range []string{strayObject, otherObject} {
		data := []byte("stray")
		if err := w.S3.Put(ctx, key, bytesReader(data), int64(len(data)), sha256Of(data)); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{strayUpload, otherUpload} {
		if _, err := w.S3.CreateUpload(ctx, key); err != nil {
			t.Fatal(err)
		}
	}
	sweepAll(t, w, w.A)
	objects := w.Fake.Objects()
	if len(objects) != 1 {
		t.Errorf("%d objects are left at the store, want only the other Organization's stray one: %v", len(objects), objects)
	}
	if _, ok := objects[otherObject]; !ok {
		t.Error("another Organization's bytes were removed by this Organization's erasure")
	}
	if w.Fake.OpenUploads() != 1 {
		t.Errorf("%d uploads are open, want only the other Organization's", w.Fake.OpenUploads())
	}
}

// Erase may be called again and again, also when nothing is left, and says it is done each time.
func TestEraseIsRepeatable(t *testing.T) {
	w := buildWorld(t, worldOptions{})
	scope := w.NewOrg("again")
	fillOrg(t, w, scope)
	id := scope.Organization().ID()
	if _, err := w.Cell.BeginDeletion(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	var res admin.SweepResult
	for range 20 {
		if res = sweepStep(t, w, id); res.Done {
			break
		}
	}
	for range 3 {
		if again := sweepStep(t, w, id); !again.Done {
			t.Fatalf("a sweep after the Organization was deleted: %+v", again)
		}
	}
}

// listsOnly is a cell that lists only the participants named.
type listsOnly []string

func (l listsOnly) Participates(name string) bool { return slices.Contains(l, name) }

// The part does not start in a cell that does not list its participant of deletion, nor, when it seals, the key service's: a
// program that forgot one would delete Organizations and leave their bytes, or their keys.
func TestThePartDoesNotStartInACellThatDoesNotListItsParticipant(t *testing.T) {
	w := buildWorld(t, worldOptions{NoCheck: true})
	for name, c := range map[string]struct {
		cell tenancy.Participants
		keys bool
		ok   bool
	}{
		"both listed":          {cell: listsOnly{crypt.ParticipantName, blob.ParticipantName}, keys: true, ok: true},
		"no blob participant":  {cell: listsOnly{crypt.ParticipantName}, keys: true},
		"no key participant":   {cell: listsOnly{blob.ParticipantName}, keys: true},
		"no keys, none needed": {cell: listsOnly{blob.ParticipantName}, ok: true},
		"none listed":          {cell: listsOnly{}},
		"no cell":              {},
	} {
		cfg := w.validConfig()
		cfg.Cell = c.cell
		if !c.keys {
			cfg.Keys = nil
		}
		_, err := blob.New(&cfg)
		if c.ok != (err == nil) || err != nil && !errors.Is(err, blob.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
