package blob_test

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// issue asks for the URL of part n of a client-sealed upload.
func issue(t *testing.T, w *testWorld, sess blob.Session, n int, sealed []byte) (blob.Grant, error) {
	t.Helper()
	return w.Svc.IssueUpload(w.Ctx(), w.A, sess.ID, n, store.SHA256Hex(sealed), 0)
}

func TestAPartsDigestIsRecordedOnceAndAReissueWithAnotherDigestIsRefused(t *testing.T) {
	w := s3World(t)
	sess, cs, _ := clientSession(t, w, blob.KindArtifact, 1000, 0)
	sealed, err := cs.SealPart(1, content(1000))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = issue(t, w, sess, 1, sealed); err != nil {
		t.Fatal(err)
	}
	if _, err = issue(t, w, sess, 1, sealed); err != nil {
		t.Errorf("the same digest asked for again: %v", err)
	}
	other := bytes.Clone(sealed)
	other[len(other)-1] ^= 1
	if _, err = issue(t, w, sess, 1, other); !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("a URL for another digest of the same part: %v", err)
	}
}

func TestAProxiedPartCannotBeSentAgainWithOtherContent(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 500, Holder: newHolder()})
	if err != nil {
		t.Fatal(err)
	}
	a, b := content(500), content(501)[1:]
	if _, err = w.Svc.UploadPart(ctx, w.A, sess.ID, 1, bytes.NewReader(a), 500, store.SHA256Hex(a)); err != nil {
		t.Fatal(err)
	}
	if _, err = w.Svc.UploadPart(ctx, w.A, sess.ID, 1, bytes.NewReader(b), 500, store.SHA256Hex(b)); !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("another plaintext in the same place: %v", err)
	}
	if _, err = w.Svc.UploadPart(ctx, w.A, sess.ID, 1, bytes.NewReader(a), 500, store.SHA256Hex(a)); err != nil {
		t.Errorf("the same plaintext sent again: %v", err)
	}
	o, err := w.Svc.Commit(ctx, w.A, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got, rerr := w.Read(w.A, o.ID, 0, -1); rerr != nil || !bytes.Equal(got, a) {
		t.Errorf("the object reads back %d bytes, %v", len(got), rerr)
	}
}

func TestTwoRequestsWithDifferentPlaintextForOnePartNeverBothWrite(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	const racers = 6
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 2000, Holder: newHolder()})
	if err != nil {
		t.Fatal(err)
	}
	var tasks []*spawn.Task
	plain := make([][]byte, racers)
	won := make([]bool, racers)
	for i := range racers {
		plain[i] = content(2000 + i)[i:]
		tasks = append(tasks, spawn.Go(ctx, "racer", func(ctx context.Context) error {
			_, uerr := w.Svc.UploadPart(ctx, w.A, sess.ID, 1, bytes.NewReader(plain[i]), 2000, store.SHA256Hex(plain[i]))
			if uerr == nil {
				won[i] = true
			} else if !errors.Is(uerr, blob.ErrInvalid) {
				return uerr
			}
			return nil
		}))
	}
	for _, task := range tasks {
		if err = task.Wait(ctx); err != nil {
			t.Fatal(err)
		}
	}
	winners := -1
	for i, ok := range won {
		if ok {
			if winners >= 0 {
				t.Fatalf("racers %d and %d both stored a part sealed under the same nonces", winners, i)
			}
			winners = i
		}
	}
	if winners < 0 {
		t.Fatal("no racer won")
	}
	o, err := w.Svc.Commit(ctx, w.A, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got, rerr := w.Read(w.A, o.ID, 0, -1); rerr != nil || !bytes.Equal(got, plain[winners]) {
		t.Errorf("the object is not the winner's content: %d bytes, %v", len(got), rerr)
	}
}

func TestAUrlCannotChangeWhatIsCommittedOrAddWhatIsAborted(t *testing.T) {
	w := s3World(t)
	ctx := w.Ctx()
	sess, cs, _ := clientSession(t, w, blob.KindArtifact, 1000, 0)
	data := content(1000)
	sealed, err := cs.SealPart(1, data)
	if err != nil {
		t.Fatal(err)
	}
	g, err := issue(t, w, sess, 1, sealed)
	if err != nil {
		t.Fatal(err)
	}
	if status, body := w.Send(g, sealed); status != 200 {
		t.Fatalf("the part: %d %s", status, body)
	}
	if _, err = w.Svc.ConfirmPart(ctx, w.A, sess.ID, 1); err != nil {
		t.Fatal(err)
	}
	o, err := w.Svc.Commit(ctx, w.A, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := w.Fake.Object(storeKeyFor(w, blob.KindArtifact, o.ID))
	if status, _ := w.Send(g, sealed); status/100 == 2 {
		t.Errorf("the URL still works after the commit: %d", status)
	}
	if after, _ := w.Fake.Object(storeKeyFor(w, blob.KindArtifact, o.ID)); !bytes.Equal(before, after) || len(before) == 0 {
		t.Error("the committed object changed, or is not there")
	}
	if w.Fake.OpenUploads() != 0 {
		t.Errorf("%d uploads are open at the store", w.Fake.OpenUploads())
	}

	theURLOfAnAbortedUploadIsDead(t, w, data)
}

// theURLOfAnAbortedUploadIsDead starts an upload, aborts it, and checks that its URL adds nothing to the store.
func theURLOfAnAbortedUploadIsDead(t *testing.T, w *testWorld, data []byte) {
	t.Helper()
	ctx := w.Ctx()
	second, cs2, _ := clientSession(t, w, blob.KindArtifact, 1000, 0)
	sealed2, err := cs2.SealPart(1, data)
	if err != nil {
		t.Fatal(err)
	}
	g2, err := issue(t, w, second, 1, sealed2)
	if err != nil {
		t.Fatal(err)
	}
	if err = w.Svc.Abort(ctx, w.A, second.ID); err != nil {
		t.Fatal(err)
	}
	if status, _ := w.Send(g2, sealed2); status/100 == 2 {
		t.Errorf("the URL still works after the abort: %d", status)
	}
	if objs := w.Fake.Objects(); len(objs) != 1 || w.Fake.OpenUploads() != 0 {
		t.Errorf("after the abort the store holds %v and %d uploads", objs, w.Fake.OpenUploads())
	}
}

func storeKeyFor(w *testWorld, kind string, id uuid.UUID) string {
	return blob.StoreKey(w.A.Organization().ID(), kind, id)
}

func TestConfirmingAPartChecksTheDigestTheStoreReports(t *testing.T) {
	w := buildWorld(t, worldOptions{})
	ctx := w.Ctx()
	placeClient(t, w, blob.KindSource, AgentStore)
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 300, Holder: newHolder(), Client: true})
	if err != nil {
		t.Fatal(err)
	}
	data := content(int(sess.StoredSize))
	if _, err = w.Svc.IssueUpload(ctx, w.A, sess.ID, 1, store.SHA256Hex(data), 0); err != nil {
		t.Fatal(err)
	}
	up, ok := w.Agent.UploadFor(storeKeyOf(t, w, sess.ID))
	if !ok {
		t.Fatal("no upload at the agent")
	}
	for _, c := range []struct {
		sum  string
		want error
	}{{"", blob.ErrIncomplete}, {strings.Repeat("0", 64), blob.ErrIntegrity}, {store.SHA256Hex(data), nil}} {
		if err = w.Agent.Land(up, 1, sess.StoredSize, c.sum); err != nil {
			t.Fatal(err)
		}
		if _, err = w.Svc.ConfirmPart(ctx, w.A, sess.ID, 1); !errors.Is(err, c.want) || (c.want == nil && err != nil) {
			t.Errorf("a part the store reports with the digest %q: %v, want %v", c.sum, err, c.want)
		}
	}
}

func TestADirectUrlSignsTheContentHeadersAndADownloadIsAnAttachment(t *testing.T) {
	w := s3World(t)
	sess, cs, _ := clientSession(t, w, blob.KindArtifact, 1000, 0)
	sealed := sendPart(t, w, sess, cs, 1, content(1000))
	o, err := w.Svc.Commit(w.Ctx(), w.A, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	g, err := w.Svc.IssueUpload(w.Ctx(), w.A, anotherSession(t, w).ID, 1, store.SHA256Hex(sealed), 0)
	if err != nil {
		t.Fatal(err)
	}
	if g.Header["Content-Type"] != "application/octet-stream" || g.Header["X-Amz-Checksum-Sha256"] == "" {
		t.Errorf("the headers of the upload grant: %v", g.Header)
	}
	if !strings.Contains(strings.ToLower(g.URL), "x-amz-signedheaders=") || !strings.Contains(strings.ToLower(g.URL), "content-type") {
		t.Errorf("the content type is not among the signed headers: %s", g.URL)
	}
	dl, err := w.Svc.IssueDownload(w.Ctx(), w.A, o.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(dl.URL)
	if err != nil || u.Query().Get("response-content-disposition") != "attachment" || u.Query().Get("response-content-type") != "application/octet-stream" {
		t.Errorf("the download URL does not force an attachment: %s, %v", dl.URL, err)
	}
}

// anotherSession starts another client-sealed upload.
func anotherSession(t *testing.T, w *testWorld) blob.Session {
	t.Helper()
	s, _, _ := clientSession(t, w, blob.KindArtifact, 1000, 0)
	return s
}

func TestTheLimitsOnPartsObjectsAndHostedPartsAreEnforcedWhenTheSessionIsMade(t *testing.T) {
	w := buildWorld(t, worldOptions{Config: func(c *blob.Config) {
		c.MinPartSize, c.PartSize = blob.ChunkSize, 2*blob.ChunkSize
		c.MaxHostedPartSize, c.MaxPartSize, c.MaxObjectSize = 4*blob.ChunkSize, 8*blob.ChunkSize, 20*blob.ChunkSize
	}})
	w.PlaceAll(w.A, FSStore)
	ctx := w.Ctx()
	for _, c := range []struct {
		name string
		p    blob.SessionParams
	}{
		{"an object above the limit", blob.SessionParams{Kind: blob.KindSource, PlainSize: 21 * blob.ChunkSize, PartSize: 4 * blob.ChunkSize}},
		{"a part above the limit", blob.SessionParams{Kind: blob.KindSource, PlainSize: 16 * blob.ChunkSize, PartSize: 16 * blob.ChunkSize}},
		{"a hosted part above the hosted limit", blob.SessionParams{Kind: blob.KindSource, PlainSize: 16 * blob.ChunkSize, PartSize: 6 * blob.ChunkSize}},
	} {
		c.p.Holder = newHolder()
		if _, err := w.Svc.CreateSession(ctx, w.A, c.p); !errors.Is(err, blob.ErrInvalid) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	ok := blob.SessionParams{Kind: blob.KindSource, PlainSize: 20 * blob.ChunkSize, PartSize: 4 * blob.ChunkSize, Holder: newHolder()}
	if _, err := w.Svc.CreateSession(ctx, w.A, ok); err != nil {
		t.Errorf("an object at the limits: %v", err)
	}
	if err := store.CheckDeclared(store.MaxPartBytes+1, strings.Repeat("0", 64)); err == nil {
		t.Error("a store accepts a part above what one request may carry")
	}
}

func TestAnUploadThatWasOpenWhenThePolicyChangedIsNotCommittedIntoAForbiddenStore(t *testing.T) {
	w := buildWorld(t, worldOptions{})
	ctx := w.Ctx()
	w.PlaceAll(w.A, FSStore)
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 100, Holder: newHolder()})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SendParts(ctx, w.A, sess, content(100)); err != nil {
		t.Fatal(err)
	}
	pl, err := w.Svc.Placement(ctx, w.A, blob.KindSource)
	if err != nil {
		t.Fatal(err)
	}
	pl.Store, pl.AllowedStores = SecondFS, []string{SecondFS}
	if _, err = w.Svc.SetPlacement(ctx, w.A, pl); !errors.Is(err, blob.ErrPlacementInUse) {
		t.Errorf("a placement that drops a store with an upload in progress: %v", err)
	}
	// A change of the rows made by a path that does not look is still not obeyed by the commit.
	err = runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error {
		_, uerr := blobdb.New(tx).UpdatePlacement(ctx, blobdb.UpdatePlacementParams{OrgID: w.A.Organization().ID(), KindName: blob.KindSource, Generation: pl.Generation,
			Store: SecondFS, AllowedStores: []string{SecondFS}, AllowedRegions: []string{}, SealMode: blob.SealHosted, Now: w.Clock.Now()})
		return uerr
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Svc.Commit(ctx, w.A, sess.ID); !errors.Is(err, blob.ErrForbiddenStore) {
		t.Errorf("a commit into a store the policy no longer allows: %v", err)
	}
}

func TestTheSweepEndsAnExpiredSessionAndRemovesAnOverdueTombstoneWhenTheirJobsWereLost(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	h := newHolder()
	o, err := w.TryUpload(ctx, w.A, blob.KindArtifact, content(500), 0, h)
	if err != nil {
		t.Fatal(err)
	}
	if err = runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error { return w.Svc.Unlink(ctx, tx, w.A, o.ID, h) }); err != nil {
		t.Fatal(err)
	}
	if _, err = w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 100, Holder: newHolder()}); err != nil {
		t.Fatal(err)
	}
	w.Clock.Advance(48 * time.Hour)
	w.Run(w.A, blob.JobSweep, uuid.Nil)
	w.Clock.Advance(time.Hour)
	w.Run(w.A, blob.JobSweep, uuid.Nil)
	w.Settle(w.A)
	if n := countFiles(t, w.FSDir); n != 0 {
		t.Errorf("%d files are left after the sweep", n)
	}
	u, err := w.Svc.Usage(ctx, w.A)
	if err != nil || u.UsedBytes != 0 || u.HeldBytes != 0 {
		t.Errorf("usage after the sweep: %+v, %v", u, err)
	}
}

func TestARequestThatFindsAnObjectLockedByAnotherIsToldBusyAndDoesNotWait(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	h := newHolder()
	o, err := w.TryUpload(ctx, w.A, blob.KindArtifact, content(100), 0, h)
	if err != nil {
		t.Fatal(err)
	}
	held, release := make(chan struct{}), make(chan struct{})
	holder := spawn.Go(ctx, "holder", func(ctx context.Context) error {
		return tenancy.InOrg(ctx, w.A, tenancy.Options{}, func(txCtx context.Context, tx tenancy.Tx) error {
			if _, lerr := blobdb.New(tx).LockObject(txCtx, blobdb.LockObjectParams{OrgID: w.A.Organization().ID(), ID: o.ID}); lerr != nil {
				return lerr
			}
			close(held)
			<-release
			return errBackOut
		})
	})
	<-held
	linkErr := runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error { return w.Svc.Link(ctx, tx, w.A, o.ID, newHolder()) })
	deleteErr := w.Svc.Delete(ctx, w.A, o.ID)
	close(release)
	if err = holder.Wait(ctx); !errors.Is(err, errBackOut) {
		t.Fatal(err)
	}
	if !errors.Is(linkErr, blob.ErrBusy) || !errors.Is(deleteErr, blob.ErrBusy) {
		t.Errorf("link: %v, delete: %v", linkErr, deleteErr)
	}
}

func TestDeletingAnObjectThatIsReferencedIsRefusedAndNothingIsDropped(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	h := newHolder()
	o, err := w.TryUpload(ctx, w.A, blob.KindArtifact, content(100), 0, h)
	if err != nil {
		t.Fatal(err)
	}
	if err = w.Svc.Delete(ctx, w.A, o.ID); !errors.Is(err, blob.ErrReferenced) {
		t.Fatalf("deleting a referenced object: %v", err)
	}
	if _, err = w.Svc.Get(ctx, w.A, o.ID); err != nil {
		t.Errorf("the object is gone: %v", err)
	}
	if err = runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error { return w.Svc.Unlink(ctx, tx, w.A, o.ID, h) }); err != nil {
		t.Fatal(err)
	}
	if err = w.Svc.Delete(ctx, w.A, o.ID); err != nil {
		t.Errorf("deleting it once nothing refers to it: %v", err)
	}
}

func TestACacheObjectIsNeverTheOnlyCopyItsSourceCannotGoFirst(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	src := newHolder()
	source, err := w.TryUpload(ctx, w.A, blob.KindArtifact, content(100), 0, src)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindCache, PlainSize: 50, Holder: newHolder(), Cache: &blob.CacheSource{ObjectID: source.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SendParts(ctx, w.A, sess, content(50)); err != nil {
		t.Fatal(err)
	}
	cache, err := w.Svc.Commit(ctx, w.A, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error { return w.Svc.Unlink(ctx, tx, w.A, source.ID, src) }); err != nil {
		t.Fatal(err)
	}
	if err = w.Svc.Delete(ctx, w.A, source.ID); !errors.Is(err, blob.ErrIsSource) {
		t.Errorf("deleting the source of a live cache object: %v", err)
	}
	w.Run(w.A, blob.JobCollect, uuid.Nil)
	if _, err = w.Svc.Get(ctx, w.A, cache.ID); err != nil {
		t.Errorf("the cache object is gone: %v", err)
	}
}

func TestAClientSealedUploadThatIsNotInTheSealedFormatIsRefusedAtTheCommit(t *testing.T) {
	w := buildWorld(t, worldOptions{})
	ctx := w.Ctx()
	placeClient(t, w, blob.KindSource, FSStore)
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 100, Holder: newHolder(), Client: true})
	if err != nil {
		t.Fatal(err)
	}
	plaintext := content(int(sess.StoredSize))
	if _, err = w.Svc.UploadPart(ctx, w.A, sess.ID, 1, bytes.NewReader(plaintext), sess.StoredSize, store.SHA256Hex(plaintext)); err != nil {
		t.Fatal(err)
	}
	if _, err = w.Svc.Commit(ctx, w.A, sess.ID); !errors.Is(err, blob.ErrIntegrity) {
		t.Errorf("committing bytes that are not sealed: %v", err)
	}
}

func TestTheDigestOfPlaintextIsVerifiedForOnePartAndAssertedOtherwise(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	data := content(700)
	sum := store.SHA256Hex(data)
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = byte(i)
	}
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 700, Holder: newHolder(), ContentDigest: raw})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SendParts(ctx, w.A, sess, data); !errors.Is(err, blob.ErrIntegrity) {
		t.Fatalf("content that is not the one declared: %v", err)
	}
	if err = w.Svc.Abort(ctx, w.A, sess.ID); err != nil {
		t.Fatal(err)
	}
	o := w.Upload(w.A, blob.KindSource, data, 0)
	if o.ContentCheck != "verified" {
		t.Errorf("the digest of the content is %s", o.ContentCheck)
	}
	if got := sealedDigest(t, w, w.A, o.ID); hexOf(got) != sum {
		t.Errorf("the digest kept for the content is %x", got)
	}
	multi := w.Upload(w.A, blob.KindSource, content(3*blob.ChunkSize), 2*blob.ChunkSize)
	if multi.ContentCheck != "none" {
		t.Errorf("an object of several parts with no assertion: %q", multi.ContentCheck)
	}
}

func hexOf(b []byte) string { return hex.EncodeToString(b) }

func TestTheReconcilerRemovesBytesNoRowNamesAndOnlyWhenTheyAreOldEnough(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	kept := w.Upload(w.A, blob.KindSource, content(300), 0)
	// The object a row names is old by the service's clock too (its file was written by the real clock, which is not the fake's).
	if err := os.Chtimes(filepath.Join(w.FSDir, theStoredObject(t, w.FSDir)), w.Clock.Now(), w.Clock.Now()); err != nil {
		t.Fatal(err)
	}
	orphan := uuid.New()
	other := uuid.New()
	for _, c := range []struct {
		org uuid.UUID
		id  uuid.UUID
	}{{w.A.Organization().ID(), orphan}, {w.B.Organization().ID(), other}} {
		key := blob.StoreKey(c.org, blob.KindSource, c.id)
		root, err := os.OpenRoot(w.FSDir)
		if err != nil {
			t.Fatal(err)
		}
		if err = root.MkdirAll("objects/"+path.Dir(key), 0o700); err != nil {
			t.Fatal(err)
		}
		if err = root.WriteFile("objects/"+key, []byte("stray"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err = root.Chtimes("objects/"+key, w.Clock.Now(), w.Clock.Now()); err != nil {
			t.Fatal(err)
		}
		if err = root.Close(); err != nil {
			t.Fatal(err)
		}
	}
	w.Run(w.A, blob.JobReconcile, uuid.Nil)
	if n := countFiles(t, w.FSDir); n != 3 {
		t.Fatalf("a stray object that is not old enough was touched: %d files", n)
	}
	w.Clock.Advance(3 * time.Hour)
	w.Run(w.A, blob.JobReconcile, uuid.Nil)
	if n := countFiles(t, w.FSDir); n != 2 {
		t.Errorf("%d files after the reconciliation, want the object and the stray one of the other Organization", n)
	}
	if _, err := w.Svc.Get(ctx, w.A, kept.ID); err != nil {
		t.Errorf("the object a row names was touched: %v", err)
	}
}

// sealedDigest opens the digest of the plaintext an object keeps sealed: the database holds it only sealed.
func sealedDigest(t *testing.T, w *testWorld, scope tenancy.Scope, id uuid.UUID) []byte {
	t.Helper()
	col, err := crypt.SealedColumn("kernel.blob_objects", "content_digest_sealed")
	if err != nil {
		t.Fatal(err)
	}
	var out []byte
	err = tenancy.InOrg(w.Ctx(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		row, gerr := blobdb.New(tx).GetObject(ctx, blobdb.GetObjectParams{OrgID: scope.Organization().ID(), ID: id})
		if gerr != nil {
			return gerr
		}
		out, gerr = w.Keys.Open(ctx, tx, scope, col, id, row.ContentDigestSealed)
		return gerr
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
