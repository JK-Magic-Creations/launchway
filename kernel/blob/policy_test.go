package blob_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

const day = 24 * time.Hour

func policyWorld(t *testing.T) *testWorld {
	t.Helper()
	return buildWorld(t, worldOptions{RealPolicy: true, Faulty: true, Config: func(c *blob.Config) { c.PlatformDoor = testDoor{} }})
}

// testDoor says yes to a context that carries the platform's mark: the real one is the program's, and says yes to a call that came
// through the admin door.
type testDoor struct{}

type platformMark struct{}

func (testDoor) AllowPlatform(ctx context.Context) error {
	if ctx.Value(platformMark{}) == nil {
		return errors.New("not through the admin door")
	}
	return nil
}

func platformCtx(w *testWorld) context.Context {
	return context.WithValue(w.Ctx(), platformMark{}, true)
}

// scopeOf is the id of a content scope (a repository) named in a test.
func scopeOf(name string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceURL, []byte(name)) }

// scopePtr is the content scope of an upload: none for the empty name.
func scopePtr(name string) *uuid.UUID {
	if name == "" {
		return nil
	}
	id := scopeOf(name)
	return &id
}

func digestOf(b []byte) []byte { s := sha256.Sum256(b); return s[:] }

// uploadAsserting uploads content whose digest the uploader declares (right or wrong), in a content scope.
func uploadAsserting(t *testing.T, w *testWorld, scope tenancy.Scope, kind string, data, digest []byte, contentScope string) blob.Object {
	t.Helper()
	ctx := w.Ctx()
	sess, err := w.Svc.CreateSession(ctx, scope, blob.SessionParams{Kind: kind, PlainSize: int64(len(data)), Holder: newHolder(), ContentDigest: digest, ContentScope: scopePtr(contentScope)})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SendParts(ctx, scope, sess, data); err != nil {
		t.Fatal(err)
	}
	o, err := w.Svc.Commit(ctx, scope, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func rowOf(t *testing.T, scope tenancy.Scope, id uuid.UUID) blobdb.KernelBlobObject {
	t.Helper()
	var row blobdb.KernelBlobObject
	err := tenancy.InOrg(t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		row, err = blobdb.New(tx).GetObject(ctx, blobdb.GetObjectParams{OrgID: scope.Organization().ID(), ID: id})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return row
}

// ---- the content digest ----

func TestAnAssertedDigestIsVerifiedByTheJobAndAWrongOneQuarantinesTheObject(t *testing.T) {
	w := policyWorld(t)
	ctx := w.Ctx()
	w.PlaceAll(w.A, FSStore)
	good, bad := content(300_000), content(310_000) // two parts each: a digest of one part is checked as it arrives
	right := uploadAsserting(t, w, w.A, blob.KindSource, good, digestOf(good), "proj")
	wrong := uploadAsserting(t, w, w.A, blob.KindSource, bad, digestOf(good), "proj") // the digest of other content
	if right.ContentCheck != "asserted" || wrong.ContentCheck != "asserted" {
		t.Fatalf("the states at the commit: %q, %q", right.ContentCheck, wrong.ContentCheck)
	}
	w.Run(w.A, blob.JobVerify, uuid.Nil)
	if got := rowOf(t, w.A, right.ID); got.ContentCheck != "verified" {
		t.Errorf("the object whose digest is right is %q", got.ContentCheck)
	}
	row := rowOf(t, w.A, wrong.ID)
	if row.ContentCheck != "mismatch" || row.QuarantinedAt == nil {
		t.Fatalf("the object whose digest is wrong: %q, quarantined %v", row.ContentCheck, row.QuarantinedAt)
	}
	if w.Ledger.Count(t, blob.KindObjectQuarantined, w.A) != 1 {
		t.Error("the quarantine is not an entry of the ledger")
	}
	// Set apart: not readable, not deleted by anyone or any job, and not removed with the passing of time.
	if _, err := w.Svc.Get(ctx, w.A, wrong.ID); !errors.Is(err, blob.ErrQuarantined) {
		t.Errorf("reading a quarantined object: %v", err)
	}
	if err := w.Svc.Delete(ctx, w.A, wrong.ID); err == nil {
		t.Error("a quarantined object was deleted")
	}
	w.Clock.Advance(400 * day)
	w.Run(w.A, blob.JobSweep, uuid.Nil)
	w.Run(w.A, blob.JobCollect, uuid.Nil)
	if got := rowOf(t, w.A, wrong.ID); got.State != "live" || got.QuarantinedAt == nil {
		t.Errorf("the quarantined object after a year of sweeps: %q", got.State)
	}
	if n := countFiles(t, w.FSDir); n < 2 {
		t.Errorf("%d files: a quarantined object's bytes were removed", n)
	}
}

func TestContentIsFoundOnlyInItsOwnScopeAndOrganizationAndOnlyOnceVerified(t *testing.T) {
	w := policyWorld(t)
	ctx := w.Ctx()
	w.PlaceAll(w.A, FSStore)
	w.PlaceAll(w.B, FSStore)
	data := content(300_000)
	d := digestOf(data)
	one := uploadAsserting(t, w, w.A, blob.KindSource, data, d, "project-one")
	if _, ok, err := w.Svc.FindByContent(ctx, w.A, scopeOf("project-one"), d); err != nil || ok {
		t.Fatalf("a digest that was only asserted was found: %v, %v", ok, err)
	}
	w.Run(w.A, blob.JobVerify, uuid.Nil)
	uploadAsserting(t, w, w.B, blob.KindSource, data, d, "project-one")
	w.Run(w.B, blob.JobVerify, uuid.Nil)
	if got, ok, err := w.Svc.FindByContent(ctx, w.A, scopeOf("project-one"), d); err != nil || !ok || got.ID != one.ID {
		t.Fatalf("the content in its own scope: %v, %v, %v", got.ID, ok, err)
	}
	if _, ok, err := w.Svc.FindByContent(ctx, w.A, scopeOf("project-two"), d); err != nil || ok {
		t.Errorf("the content was found in another scope: %v, %v", ok, err)
	}
	// Two Organizations hold the same bytes: each finds only its own object.
	other, ok, err := w.Svc.FindByContent(ctx, w.B, scopeOf("project-one"), d)
	if err != nil || !ok || other.ID == one.ID {
		t.Errorf("the other Organization found %v (%v, %v)", other.ID, ok, err)
	}
	if _, _, err = w.Svc.FindByContent(ctx, w.A, uuid.Nil, d); !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("a lookup with no scope: %v", err)
	}
}

// The part asks who may see a content scope itself: a scope the actor may not read answers exactly as one where nothing is found,
// one it may not write takes no upload, and a part made with no authority over content scopes refuses them all.
func TestAContentScopeTheActorMayNotReadAnswersAsNothingFound(t *testing.T) {
	w := policyWorld(t)
	ctx := w.Ctx()
	w.PlaceAll(w.A, FSStore)
	data := content(300_000)
	d := digestOf(data)
	uploadAsserting(t, w, w.A, blob.KindSource, data, d, "seen")
	w.Run(w.A, blob.JobVerify, uuid.Nil)
	if _, ok, err := w.Svc.FindByContent(ctx, w.A, scopeOf("seen"), d); err != nil || !ok {
		t.Fatalf("the content in a scope the actor may read: %v, %v", ok, err)
	}
	asked := w.Scopes.Asked()
	w.Scopes.Close(scopeOf("seen"))
	found, ok, err := w.Svc.FindByContent(ctx, w.A, scopeOf("seen"), d)
	missing, missingOK, missingErr := w.Svc.FindByContent(ctx, w.A, scopeOf("never-used"), d)
	if ok || err != nil || !reflect.DeepEqual(found, blob.Object{}) || missingOK || missingErr != nil || !reflect.DeepEqual(found, missing) {
		t.Errorf("a closed scope answers %+v, %v, %v; a scope with nothing in it %+v, %v, %v", found, ok, err, missing, missingOK, missingErr)
	}
	if w.Scopes.Asked() == asked {
		t.Error("the lookup did not ask who may read the scope")
	}
	closed := scopeOf("seen")
	_, err = w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 10, ContentScope: &closed, Holder: newHolder()})
	if !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("an upload into a scope the actor may not write: %v", err)
	}

	bare := buildWorld(t, worldOptions{NoContentScopes: true})
	bare.PlaceAll(bare.A, FSStore)
	open := scopeOf("seen")
	if _, _, err := bare.Svc.FindByContent(bare.Ctx(), bare.A, open, d); !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("a lookup with no authority over content scopes: %v", err)
	}
	_, err = bare.Svc.CreateSession(bare.Ctx(), bare.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 10, ContentScope: &open, Holder: newHolder()})
	if !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("an upload into a scope with no authority over content scopes: %v", err)
	}
}

// ---- lifetimes, uses and undo ----

func TestTheDefaultPolicyOfEveryKindIsTheOwnersAndAPlacementOverridesIt(t *testing.T) {
	w := policyWorld(t)
	ctx := w.Ctx()
	want := map[string]blob.Policy{
		blob.KindSource:     {LifetimeDays: 0, Undo: 7 * day},
		blob.KindPackage:    {LifetimeDays: 0, Undo: 7 * day},
		blob.KindImageLayer: {LifetimeDays: 0, Undo: 7 * day},
		blob.KindArtifact:   {LifetimeDays: 90, Undo: 7 * day},
		blob.KindLog:        {LifetimeDays: 90, Undo: time.Hour},
		blob.KindCache:      {LifetimeDays: 7, FromLastUse: true, Undo: time.Hour},
	}
	for kind, p := range want {
		if got, err := w.Svc.Policy(ctx, w.A, kind); err != nil || got != p {
			t.Errorf("%s: %+v, %v, want %+v", kind, got, err, p)
		}
	}
	thirty, hours := 30, 3*time.Hour
	if _, err := w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: blob.KindArtifact, Store: FSStore, LifetimeDays: &thirty, Undo: &hours}); err != nil {
		t.Fatal(err)
	}
	if got, err := w.Svc.Policy(ctx, w.A, blob.KindArtifact); err != nil || got.LifetimeDays != 30 || got.Undo != hours {
		t.Errorf("the placement's numbers: %+v, %v", got, err)
	}
	if got, err := w.Svc.Policy(ctx, w.B, blob.KindArtifact); err != nil || got.LifetimeDays != 90 {
		t.Errorf("another Organization has the default: %+v, %v", got, err)
	}
	tooLong, tooShort := 40000, time.Second
	if _, err := w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: blob.KindArtifact, Store: FSStore, LifetimeDays: &tooLong}); !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("a lifetime of 40000 days: %v", err)
	}
	if _, err := w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: blob.KindArtifact, Store: FSStore, Undo: &tooShort}); !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("an undo window of a second: %v", err)
	}
}

func TestAnObjectEndsWithItsLifetimeAndNothingElseDoes(t *testing.T) {
	w := policyWorld(t)
	ctx := w.Ctx()
	w.PlaceAll(w.A, FSStore)
	artifact := w.Upload(w.A, blob.KindArtifact, content(500), 0)
	source := w.Upload(w.A, blob.KindSource, content(500), 0)
	held := w.Upload(w.A, blob.KindArtifact, content(600), 0)
	if err := runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error {
		return w.Svc.PlaceHold(ctx, tx, w.A, held.ID, hold("case"))
	}); err != nil {
		t.Fatal(err)
	}
	w.Clock.Advance(89 * day)
	w.Run(w.A, blob.JobSweep, uuid.Nil)
	if _, err := w.Svc.Get(ctx, w.A, artifact.ID); err != nil {
		t.Fatalf("an artifact before its 90 days: %v", err)
	}
	w.Clock.Advance(2 * day)
	w.Run(w.A, blob.JobSweep, uuid.Nil)
	if _, err := w.Svc.Get(ctx, w.A, artifact.ID); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("an artifact after its 90 days: %v", err)
	}
	if n := w.Ledger.Count(t, blob.KindObjectExpired, w.A); n != 1 {
		t.Errorf("%d expiries in the ledger, want 1 (the held one stays)", n)
	}
	for name, id := range map[string]uuid.UUID{"a source (until deleted)": source.ID, "an artifact on hold": held.ID} {
		if _, err := w.Svc.Get(ctx, w.A, id); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestACacheLivesSevenDaysFromItsLastUseAndAReadWritesNoRowUntilTheSweep(t *testing.T) {
	w := policyWorld(t)
	ctx := w.Ctx()
	w.PlaceAll(w.A, FSStore)
	data := content(400)
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindCache, PlainSize: int64(len(data)), Holder: newHolder(), Cache: &blob.CacheSource{}})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SendParts(ctx, w.A, sess, data); err != nil {
		t.Fatal(err)
	}
	o, err := w.Svc.Commit(ctx, w.A, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	created := rowOf(t, w.A, o.ID)
	w.Clock.Advance(6 * day)
	for range 25 {
		if _, err = w.Read(w.A, o.ID, 0, -1); err != nil {
			t.Fatal(err)
		}
	}
	if got := rowOf(t, w.A, o.ID); !sameTime(got.LastUsedAt, created.LastUsedAt) || !sameTime(got.ExpiresAt, created.ExpiresAt) {
		t.Fatalf("25 reads wrote the row: last used %v, expires %v", got.LastUsedAt, got.ExpiresAt)
	}
	w.Run(w.A, blob.JobSweep, uuid.Nil) // the uses are written by the sweep, in one statement
	renewed := rowOf(t, w.A, o.ID)
	if !renewed.ExpiresAt.After(*created.ExpiresAt) {
		t.Fatalf("the lifetime was not renewed by the reads: %v then %v", created.ExpiresAt, renewed.ExpiresAt)
	}
	w.Clock.Advance(3 * day) // day 9: past seven days from the creation, within seven from the use on day 6
	w.Run(w.A, blob.JobSweep, uuid.Nil)
	if _, err = w.Svc.Get(ctx, w.A, o.ID); err != nil {
		t.Fatalf("a cache used on day 6, on day 9: %v", err)
	}
	w.Clock.Advance(5 * day) // day 14: seven days since the last use
	w.Run(w.A, blob.JobSweep, uuid.Nil)
	if _, err = w.Svc.Get(ctx, w.A, o.ID); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("a cache seven days after its last use: %v", err)
	}
}

func TestADeletedObjectCanBeTakenBackInItsUndoWindowAndItsBytesAreGoneWithinTheWindowAndADay(t *testing.T) {
	for _, c := range []struct {
		kind string
		undo time.Duration
	}{{blob.KindSource, 7 * day}, {blob.KindLog, time.Hour}, {blob.KindCache, time.Hour}} {
		checkUndoWindow(t, c.kind, c.undo)
	}
}

func checkUndoWindow(t *testing.T, kind string, undo time.Duration) {
	t.Helper()
	w := policyWorld(t)
	ctx := w.Ctx()
	w.PlaceAll(w.A, FSStore)
	o, holder := uploadOfKind(t, w, kind)
	if err := runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error { return w.Svc.Unlink(ctx, tx, w.A, o.ID, holder) }); err != nil {
		t.Fatal(err)
	}
	w.Run(w.A, blob.JobCollect, uuid.Nil) // deleted: tombstoned, bytes still there
	if _, err := w.Svc.Get(ctx, w.A, o.ID); !errors.Is(err, blob.ErrNotFound) {
		t.Fatalf("%s: a deleted object is still readable: %v", kind, err)
	}
	restore := func() error {
		return tenancy.InOrg(ctx, w.A, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error { return w.Svc.Restore(ctx, tx, w.A, o.ID) })
	}
	if err := restore(); err != nil {
		t.Fatalf("%s: taking it back inside the window: %v", kind, err)
	}
	// Deleted again, and this time its removal job is lost: the sweep alone must have its bytes gone within window + a day.
	if err := w.Forget(w.A, o.ID); err != nil {
		t.Fatal(err)
	}
	w.Clock.Advance(undo - time.Minute)
	w.Run(w.A, blob.JobSweep, uuid.Nil)
	if countFiles(t, w.FSDir) == 0 {
		t.Fatalf("%s: the bytes were removed inside the undo window", kind)
	}
	if err := restore(); err != nil {
		t.Fatalf("%s: a minute before the window ends: %v", kind, err)
	}
	if err := w.Forget(w.A, o.ID); err != nil {
		t.Fatal(err)
	}
	deleted := w.Clock.Now()
	for w.Clock.Now().Sub(deleted) <= undo+day && countFiles(t, w.FSDir) != 0 {
		w.Clock.Advance(blob.DefaultSweepInterval)
		w.Run(w.A, blob.JobSweep, uuid.Nil)
	}
	if n := countFiles(t, w.FSDir); n != 0 {
		t.Errorf("%s: %d files after the undo window (%v) and a day", kind, n, undo)
	}
	if err := restore(); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("%s: taking back what is gone: %v", kind, err)
	}
}

// uploadOfKind makes an object of the kind with one holder.
func uploadOfKind(t *testing.T, w *testWorld, kind string) (blob.Object, blob.Holder) {
	t.Helper()
	ctx := w.Ctx()
	params := blob.SessionParams{Kind: kind, PlainSize: 300, Holder: newHolder()}
	if kind == blob.KindCache {
		params.Cache = &blob.CacheSource{}
	}
	sess, err := w.Svc.CreateSession(ctx, w.A, params)
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SendParts(ctx, w.A, sess, content(300)); err != nil {
		t.Fatal(err)
	}
	o, err := w.Svc.Commit(ctx, w.A, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	return o, params.Holder
}

func TestTheSweepIntervalCannotBeSoLongThatTheDayAfterTheUndoWindowIsMissed(t *testing.T) {
	w := buildWorld(t, worldOptions{})
	cfg := w.validConfig()
	cfg.SweepInterval = 13 * time.Hour
	_, err := blob.New(&cfg)
	if !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("a sweep every 13 hours: %v", err)
	}
}

// ---- a deleted Organization ----

// The Organization's ledger goes with it, so an erasure past its deadline is told to the operators, as a warning of the program's
// log at each call of the erasure.
func TestTheErasureOfAnOrganizationHasADeadlineAndAnOverdueOneIsAWarning(t *testing.T) {
	warnings := &countingHandler{}
	w := buildWorld(t, worldOptions{RealPolicy: true, Faulty: true, Config: func(c *blob.Config) {
		c.PlatformDoor = testDoor{}
		c.Logger = slog.New(warnings)
	}})
	ctx := w.Ctx()
	scope := w.NewOrg("overdue")
	fillOrg(t, w, scope)
	id := scope.Organization().ID()
	if _, err := w.Cell.BeginDeletion(ctx, id); err != nil {
		t.Fatal(err)
	}
	w.Faulty.Fail("Delete", 1_000_000) // the store is down: the bytes cannot go
	sweepFails := func() {
		t.Helper()
		if _, err := w.Cell.Sweep(ctx, id, admin.SweepOptions{}); err == nil {
			t.Fatal("the sweep went on with the bytes still there")
		}
	}
	sweepFails()
	if warnings.Count() != 0 {
		t.Fatal("an erasure that has just begun is overdue")
	}
	w.Clock.Advance(29 * day)
	sweepFails()
	if warnings.Count() != 0 {
		t.Fatal("an erasure on day 29 is overdue")
	}
	w.Clock.Advance(2 * day)
	sweepFails()
	sweepFails()
	if n := warnings.Count(); n != 2 {
		t.Errorf("%d overdue events, want one for each call past the deadline", n)
	}
	w.Faulty.Fail("Delete", 0)
	for range 20 {
		if sweepStep(t, w, id).Done {
			break
		}
	}
	if n := countFiles(t, w.FSDir); n != 0 {
		t.Errorf("%d files are left once the store is back", n)
	}
}

// ---- holds ----

func TestAPlatformHoldSuspendsTheOrganizationAndOnlyThePlatformCanLiftIt(t *testing.T) {
	w := policyWorld(t)
	ctx := w.Ctx()
	w.PlaceAll(w.A, FSStore)
	o := w.Upload(w.A, blob.KindSource, content(300), 0)
	if err := runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error {
		return w.Svc.PlacePlatformHold(ctx, tx, w.A, hold("audit-1"))
	}); !errors.Is(err, blob.ErrNotPlatform) {
		t.Fatalf("a platform hold placed outside the admin door: %v", err)
	}
	pctx := platformCtx(w)
	if err := tenancy.InOrg(pctx, w.A, tenancy.Options{}, func(c context.Context, tx tenancy.Tx) error {
		return w.Svc.PlacePlatformHold(context.WithValue(c, platformMark{}, true), tx, w.A, hold("audit-1"))
	}); err != nil {
		t.Fatal(err)
	}
	if on, err := w.Svc.Suspended(ctx, w.A); err != nil || !on {
		t.Fatalf("suspended: %v, %v", on, err)
	}
	// Read-only: reads work, every write is refused.
	if _, err := w.Read(w.A, o.ID, 0, -1); err != nil {
		t.Errorf("a read of a suspended Organization: %v", err)
	}
	refused := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, blob.ErrSuspended) {
			t.Errorf("%s on a suspended Organization: %v", what, err)
		}
	}
	_, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 5, Holder: newHolder()})
	refused("an upload", err)
	refused("a delete", w.Svc.Delete(ctx, w.A, o.ID))
	refused("a link", runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error { return w.Svc.Link(ctx, tx, w.A, o.ID, newHolder()) }))
	refused("a hold", runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error { return w.Svc.PlaceHold(ctx, tx, w.A, o.ID, hold("k")) }))
	_, err = w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: blob.KindSource, Store: FSStore})
	refused("a placement", err)
	// The Organization cannot lift it, and cannot delete while it is on.
	if err := runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error {
		return w.Svc.ReleaseHold(ctx, tx, w.A, uuid.Nil, hold("audit-1"))
	}); err == nil {
		t.Error("the Organization lifted a platform hold")
	}
	if _, err := w.Cell.BeginDeletion(ctx, w.A.Organization().ID()); !errors.Is(err, blob.ErrOrganizationHeld) {
		t.Errorf("a deletion with a platform hold: %v", err)
	}
	if err := tenancy.InOrg(ctx, w.A, tenancy.Options{}, func(c context.Context, tx tenancy.Tx) error {
		return w.Svc.ReleasePlatformHold(context.WithValue(c, platformMark{}, true), tx, w.A, hold("audit-1"))
	}); err != nil {
		t.Fatal(err)
	}
	if err := w.Svc.Delete(ctx, w.A, o.ID); !errors.Is(err, blob.ErrReferenced) {
		t.Errorf("a write after the platform lifted its hold: %v", err)
	}
}

func TestACustomerHoldIsPlacedAndLiftedByTheOrganizationAndAnyHoldRefusesDeletion(t *testing.T) {
	w := policyWorld(t)
	ctx := w.Ctx()
	scope := w.NewOrg("custhold")
	o := fillOrg(t, w, scope)
	if err := runIn(w, scope, func(ctx context.Context, tx tenancy.Tx) error {
		return w.Svc.PlaceHold(ctx, tx, scope, o.ID, hold("legal"))
	}); err != nil {
		t.Fatal(err)
	}
	if on, err := w.Svc.Suspended(ctx, scope); err != nil || on {
		t.Errorf("a customer hold suspended the Organization: %v, %v", on, err)
	}
	if _, err := w.Cell.BeginDeletion(ctx, scope.Organization().ID()); !errors.Is(err, blob.ErrOrganizationHeld) {
		t.Errorf("deleting an Organization with a customer hold: %v", err)
	}
	if err := runIn(w, scope, func(ctx context.Context, tx tenancy.Tx) error {
		return w.Svc.ReleaseHold(ctx, tx, scope, o.ID, hold("legal"))
	}); err != nil {
		t.Fatal(err)
	}
	sweepAll(t, w, scope)
}

// ---- layout ----

func TestAStoreDedicatedToOneOrganizationIsUsableByNoOther(t *testing.T) {
	w := buildWorld(t, worldOptions{RealPolicy: true})
	ctx := w.Ctx()
	if _, err := w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: blob.KindSource, Store: DedicatedStore}); err != nil {
		t.Fatalf("the Organization the store is dedicated to: %v", err)
	}
	if _, err := w.Svc.SetPlacement(ctx, w.B, blob.Placement{Kind: blob.KindSource, Store: DedicatedStore}); !errors.Is(err, blob.ErrForbiddenStore) {
		t.Errorf("another Organization in the dedicated store: %v", err)
	}
	o := w.Upload(w.A, blob.KindSource, content(200), 0)
	if o.Store != DedicatedStore {
		t.Errorf("the object is in %q", o.Store)
	}
	// The default is a prefix per Organization in a shared store.
	w.PlaceAll(w.B, FSStore)
	b := w.Upload(w.B, blob.KindSource, content(200), 0)
	if key := blob.StoreKey(w.B.Organization().ID(), blob.KindSource, b.ID); !strings.HasPrefix(key, w.B.Organization().ID().String()+"/") {
		t.Errorf("the key %q is not under the Organization's prefix", key)
	}
}

// ---- customer content is never unsealed ----

func TestNoSettingTurnsSealingOffAndCustomerContentIsRefusedUnsealed(t *testing.T) {
	// No field of the configuration, the declaration of a kind, a placement or a store says "do not seal".
	for _, typ := range []reflect.Type{reflect.TypeFor[blob.Config](), reflect.TypeFor[blob.KindDecl](), reflect.TypeFor[blob.Placement](), reflect.TypeFor[blob.StoreSpec](), reflect.TypeFor[blob.SessionParams]()} {
		for i := range typ.NumField() {
			name := strings.ToLower(typ.Field(i).Name)
			for _, bad := range []string{"unseal", "noseal", "disableseal", "sealoff", "plaintext", "unencrypted", "skipseal", "insecure"} {
				if strings.Contains(name, bad) {
					t.Errorf("%s has the field %s", typ.Name(), typ.Field(i).Name)
				}
			}
		}
	}
	// A kind of customer content declared unencrypted does not load.
	for _, class := range []blob.Class{blob.ClassCustomerContent, blob.ClassSecret, blob.ClassPersonal} {
		w := buildWorld(t, worldOptions{NoCheck: true})
		cfg := w.validConfig()
		cfg.Kinds = []blob.KindDecl{{Kind: "x", Class: class, Encrypted: false}}
		_, err := blob.New(&cfg)
		if !errors.Is(err, blob.ErrInvalid) {
			t.Errorf("a %s kind declared unencrypted: %v", class, err)
		}
	}
	// A placement that says no seal is refused, and an upload of customer content with nothing to seal it is refused.
	w := buildWorld(t, worldOptions{NoKeys: true})
	ctx := w.Ctx()
	if _, err := w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: blob.KindSource, Store: FSStore, SealMode: "none"}); !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("a placement with seal mode none: %v", err)
	}
	w.PlaceAll(w.A, FSStore)
	if _, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 10, Holder: newHolder()}); !errors.Is(err, blob.ErrNoKeys) {
		t.Errorf("an unsealed write of customer content: %v", err)
	}
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// A content scope is the id of a repository, and a digest is a SHA-256.
func TestAContentScopeIsAnIDAndADigestIsASHA256(t *testing.T) {
	w := policyWorld(t)
	w.PlaceAll(w.A, FSStore)
	ctx := w.Ctx()
	for name, p := range map[string]blob.SessionParams{
		"the nil id":        {Kind: blob.KindSource, PlainSize: 5, Holder: newHolder(), ContentDigest: digestOf([]byte("x")), ContentScope: &uuid.Nil},
		"a short digest":    {Kind: blob.KindSource, PlainSize: 5, Holder: newHolder(), ContentDigest: make([]byte, 31), ContentScope: scopePtr("s")},
		"a holder of words": {Kind: blob.KindSource, PlainSize: 5, Holder: blob.Holder{Name: "Legal Case 7", ID: uuid.New()}},
	} {
		if _, err := w.Svc.CreateSession(ctx, w.A, p); !errors.Is(err, blob.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// countingHandler counts the warnings logged to it.
type countingHandler struct {
	mu sync.Mutex
	n  int
}

func (*countingHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *countingHandler) Handle(_ context.Context, r slog.Record) error {
	if r.Level == slog.LevelWarn {
		h.mu.Lock()
		h.n++
		h.mu.Unlock()
	}
	return nil
}

func (h *countingHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *countingHandler) WithGroup(string) slog.Handler      { return h }

// Count is how many warnings were logged.
func (h *countingHandler) Count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.n
}
