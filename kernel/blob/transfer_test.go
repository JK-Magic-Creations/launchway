package blob_test

import (
	"bytes"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
)

const fiveMiB = 5 << 20

// clientKey is the root key a client keeps for itself.
func clientKey(*testing.T) []byte { return bytes.Repeat([]byte{9}, crypt.RootKeyLen) }

// s3World is a world whose kinds go to the S3 store, with small parts for the filesystem and the real minimum for S3.
func s3World(t *testing.T) *testWorld {
	t.Helper()
	w := buildWorld(t, worldOptions{Config: func(c *blob.Config) { c.MinPartSize, c.PartSize = fiveMiB, fiveMiB }})
	w.PlaceAll(w.A, S3Store)
	w.PlaceAll(w.B, S3Store)
	return w
}

// placeClient makes the kind one the uploader seals, in the store.
func placeClient(t *testing.T, w *testWorld, kind, storeID string) {
	t.Helper()
	cur, err := w.Svc.Placement(w.Ctx(), w.A, kind)
	if err != nil && !errors.Is(err, blob.ErrNoPlacement) {
		t.Fatal(err)
	}
	cur.Kind, cur.Store, cur.SealMode, cur.AllowedStores = kind, storeID, blob.SealClient, nil
	if _, err = w.Svc.SetPlacement(w.Ctx(), w.A, cur); err != nil {
		t.Fatal(err)
	}
}

// clientSession starts an upload that the client seals, and gives the sealer for it.
func clientSession(t *testing.T, w *testWorld, kind string, plain int64, partSize int64) (blob.Session, *blob.ClientSealer, blob.Binding) {
	t.Helper()
	placeClient(t, w, kind, S3Store)
	sess, err := w.Svc.CreateSession(w.Ctx(), w.A, blob.SessionParams{Kind: kind, PlainSize: plain, PartSize: partSize, Holder: newHolder(), Client: true})
	if err != nil {
		t.Fatal(err)
	}
	b := blob.Binding{Org: w.A.Organization().ID(), Object: sess.ID, Kind: kind}
	cs, err := blob.NewClientSealer(clientKey(t), b, plain, partSize)
	if err != nil {
		t.Fatal(err)
	}
	return sess, cs, b
}

// sendPart seals part n, asks for its URL, sends it and confirms it; it gives the sealed bytes.
func sendPart(t *testing.T, w *testWorld, sess blob.Session, cs *blob.ClientSealer, n int, plain []byte) []byte {
	t.Helper()
	sealed, err := cs.SealPart(n, plain)
	if err != nil || int64(len(sealed)) != cs.PartStoredSize(n) {
		t.Fatalf("part %d sealed to %d bytes, %v", n, len(sealed), err)
	}
	g, err := w.Svc.IssueUpload(w.Ctx(), w.A, sess.ID, n, store.SHA256Hex(sealed), 0)
	if err != nil || g.Mode != blob.ModeDirect || g.Method != "PUT" || !strings.Contains(g.URL, "X-Amz-Signature") {
		t.Fatalf("grant %+v, %v", g, err)
	}
	if status, body := w.Send(g, sealed); status != 200 {
		t.Fatalf("the upload of part %d by URL: %d %s", n, status, body)
	}
	if _, err = w.Svc.ConfirmPart(w.Ctx(), w.A, sess.ID, n); err != nil {
		t.Fatal(err)
	}
	return sealed
}

func TestAClientSealedObjectGoesStraightToTheStoreAndBack(t *testing.T) {
	w := s3World(t)
	ctx := w.Ctx()
	data := content(2000)
	sess, cs, b := clientSession(t, w, blob.KindArtifact, 2000, 0)
	if !sess.Direct || sess.SealMode != blob.SealClient || sess.StoredSize != cs.PartStoredSize(1) {
		t.Fatalf("session %+v", sess)
	}
	if _, err := w.Svc.Commit(ctx, w.A, sess.ID); !errors.Is(err, blob.ErrIncomplete) {
		t.Errorf("a commit before the part is sent: %v", err)
	}
	sealed := sendPart(t, w, sess, cs, 1, data)
	o, err := w.Svc.Commit(ctx, w.A, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	dg, err := w.Svc.IssueDownload(ctx, w.A, o.ID, 0)
	if err != nil || dg.Mode != blob.ModeDirect || dg.Method != "GET" {
		t.Fatalf("download grant %+v, %v", dg, err)
	}
	status, got := w.Send(dg, nil)
	if status != 200 || !bytes.Equal(got, sealed) {
		t.Fatalf("the download by URL: %d, %d bytes", status, len(got))
	}
	plain, err := blob.OpenSealed(clientKey(t), b, 2000, bytes.NewReader(got))
	if err != nil {
		t.Fatal(err)
	}
	if back, rerr := io.ReadAll(plain); rerr != nil || !bytes.Equal(back, data) {
		t.Errorf("the client reads back %d bytes, %v", len(back), rerr)
	}
	theControlPlaneSawNoKey(t, w, o, sealed)
}

// theControlPlaneSawNoKey checks that a read through the control plane gives only the sealed stream, and that the object names no key
// of the Organization: the platform keeps nothing about the client's key.
func theControlPlaneSawNoKey(t *testing.T, w *testWorld, o blob.Object, sealed []byte) {
	t.Helper()
	if raw, rerr := w.Read(w.A, o.ID, 0, -1); rerr != nil || !bytes.Equal(raw, sealed) {
		t.Errorf("a read through the control plane: %d bytes, %v", len(raw), rerr)
	}
	if row := rowOf(t, w.A, o.ID); row.KeyVersion != nil || row.SealMode != blob.SealClient {
		t.Errorf("an object the client sealed is %s, and names a key version: %v", row.SealMode, row.KeyVersion != nil)
	}
}

// aURLIsForOnePart checks that the URL of part 1 takes nothing but the sealed bytes of part 1.
func aURLIsForOnePart(t *testing.T, w *testWorld, g blob.Grant, own, other []byte) {
	t.Helper()
	padded := make([]byte, len(own))
	copy(padded, other)
	if status, _ := w.Send(g, padded); status < 400 {
		t.Errorf("another part's bytes to this part's URL: %d", status)
	}
	wrong := bytes.Clone(own)
	wrong[0] ^= 1
	if status, _ := w.Send(g, wrong); status < 400 {
		t.Errorf("bytes with another digest: %d", status)
	}
}

func TestAMultipartClientSealedUploadByUrl(t *testing.T) {
	w := s3World(t)
	ctx := w.Ctx()
	n := fiveMiB + 1000
	data := content(n)
	sess, cs, _ := clientSession(t, w, blob.KindPackage, int64(n), fiveMiB)
	if sess.Parts != 2 || !sess.Multipart {
		t.Fatalf("session %+v", sess)
	}
	sealedFirst, err := cs.SealPart(1, data[:fiveMiB])
	if err != nil {
		t.Fatal(err)
	}
	sealedSecond, err := cs.SealPart(2, data[fiveMiB:])
	if err != nil {
		t.Fatal(err)
	}
	first, err := w.Svc.IssueUpload(ctx, w.A, sess.ID, 1, store.SHA256Hex(sealedFirst), 0)
	if err != nil {
		t.Fatal(err)
	}
	// A URL is for one part: another part's bytes, and bytes with another digest, are refused.
	aURLIsForOnePart(t, w, first, sealedFirst, sealedSecond)
	for i, part := range [][]byte{data[:fiveMiB], data[fiveMiB:]} {
		sendPart(t, w, sess, cs, i+1, part)
	}
	o, err := w.Svc.Commit(ctx, w.A, sess.ID)
	if err != nil || o.ChecksumAlg != blob.AlgSHA256Parts || o.Parts != 2 {
		t.Fatalf("commit %+v, %v", o, err)
	}
	var digests [][]byte
	for _, sp := range [][]byte{sealedFirst, sealedSecond} {
		d, derr := hex.DecodeString(store.SHA256Hex(sp))
		if derr != nil {
			t.Fatal(derr)
		}
		digests = append(digests, d)
	}
	if !bytes.Equal(o.Checksum, blob.PartsRoot(fiveMiB, digests)) {
		t.Error("the digest of the object is not the root of the digests the parts were signed with")
	}
	if raw, rerr := w.Read(w.A, o.ID, 0, -1); rerr != nil || int64(len(raw)) != o.Size {
		t.Errorf("a whole read of the object, with its digest checked part by part: %d bytes, %v", len(raw), rerr)
	}
}

// badUploadRequests checks that a URL is not made for a lifetime, a digest or a part that is not allowed.
func badUploadRequests(t *testing.T, w *testWorld, sess blob.Session, digest string) {
	t.Helper()
	ctx := w.Ctx()
	for _, ttl := range []time.Duration{-time.Second, blob.MaxGrantTTL + time.Second} {
		if _, err := w.Svc.IssueUpload(ctx, w.A, sess.ID, 1, digest, ttl); !errors.Is(err, blob.ErrInvalid) {
			t.Errorf("a URL that lives %v: %v", ttl, err)
		}
	}
	if _, err := w.Svc.IssueUpload(ctx, w.A, sess.ID, 1, "short", 0); !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("a bad digest: %v", err)
	}
	if _, err := w.Svc.IssueUpload(ctx, w.A, sess.ID, 2, digest, 0); !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("a part that does not exist: %v", err)
	}
}

// aURLIsForOneKey checks that the signature of one key does not open another key or the bucket.
func aURLIsForOneKey(t *testing.T, w *testWorld, g blob.Grant, body []byte) {
	t.Helper()
	other := g
	other.URL = strings.Replace(g.URL, "/"+Bucket+"/", "/"+Bucket+"/x/", 1)
	if status, _ := w.Send(other, body); status < 400 {
		t.Errorf("the signature of one key on another: %d", status)
	}
	bucket := g.URL[:strings.Index(g.URL, "/"+Bucket+"/")+len(Bucket)+1]
	listing := blob.Grant{Method: "GET", URL: bucket + g.URL[strings.Index(g.URL, "?"):], Header: g.Header}
	if status, _ := w.Send(listing, nil); status < 400 {
		t.Errorf("a listing of the bucket with the signature of an object: %d", status)
	}
}

func TestASignedUrlIsShortLivedAndGrantsOnlyItsOneRequest(t *testing.T) {
	w := s3World(t)
	ctx := w.Ctx()
	sess, cs, _ := clientSession(t, w, blob.KindArtifact, 10, 0)
	sealed, err := cs.SealPart(1, content(10))
	if err != nil {
		t.Fatal(err)
	}
	digest := store.SHA256Hex(sealed)
	badUploadRequests(t, w, sess, digest)
	g, err := w.Svc.IssueUpload(ctx, w.A, sess.ID, 1, digest, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	aURLIsForOneKey(t, w, g, sealed)
	// Time ends it.
	w.Clock.Advance(2 * time.Minute)
	if status, _ := w.Send(g, sealed); status < 400 {
		t.Errorf("an expired URL: %d", status)
	}
	// The URL does not appear in the ledger.
	for _, e := range w.Ledger.Entries(t, w.A) {
		if strings.Contains(string(e.Facts), "Signature") || strings.Contains(string(e.Facts), "http") {
			t.Errorf("the entry %s carries a URL: %s", e.Kind, e.Facts)
		}
	}
	if n := w.Ledger.Count(t, blob.KindURLIssued, w.A); n != 1 {
		t.Errorf("%d entries of URLs issued, want 1: refused requests issue nothing", n)
	}
}

func TestAUrlNeverOutlivesItsSession(t *testing.T) {
	w := s3World(t)
	ctx := w.Ctx()
	placeClient(t, w, blob.KindArtifact, S3Store)
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindArtifact, PlainSize: 10, Holder: newHolder(), Client: true, TTL: 2 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	g, err := w.Svc.IssueUpload(ctx, w.A, sess.ID, 1, strings.Repeat("a", 64), 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if !g.ExpiresAt.Equal(sess.ExpiresAt) {
		t.Errorf("a URL for a session that ends at %v expires at %v", sess.ExpiresAt, g.ExpiresAt)
	}
	w.Clock.Advance(119*time.Second + 500*time.Millisecond)
	if _, err = w.Svc.IssueUpload(ctx, w.A, sess.ID, 1, strings.Repeat("a", 64), 0); !errors.Is(err, blob.ErrSessionClosed) {
		t.Errorf("a URL issued in the last second of a session: %v", err)
	}
}

func TestBytesSealedByTheControlPlaneAreNeverGivenAsADirectUrl(t *testing.T) {
	w := s3World(t)
	ctx := w.Ctx()
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 100, Holder: newHolder()})
	if err != nil {
		t.Fatal(err)
	}
	if sess.Direct {
		t.Error("a hosted-sealed upload says it can go direct")
	}
	g, err := w.Svc.IssueUpload(ctx, w.A, sess.ID, 1, strings.Repeat("a", 64), 0)
	if err != nil || g.Mode != blob.ModeProxy || g.URL != "" {
		t.Errorf("upload grant %+v, %v", g, err)
	}
	if err = w.SendParts(ctx, w.A, sess, content(100)); err != nil {
		t.Fatal(err)
	}
	o, err := w.Svc.Commit(ctx, w.A, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	dg, err := w.Svc.IssueDownload(ctx, w.A, o.ID, 0)
	if err != nil || dg.Mode != blob.ModeProxy || dg.URL != "" {
		t.Errorf("download grant %+v, %v", dg, err)
	}
	if w.Ledger.Count(t, blob.KindURLIssued, w.A) != 0 {
		t.Error("a URL was recorded as issued where none was")
	}
}

func TestAStoreThatCannotSignGetsProxyGrants(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	if _, err := w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: blob.KindSource, Store: FSStore, SealMode: blob.SealClient}); err != nil {
		t.Fatal(err)
	}
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 10, Holder: newHolder(), Client: true})
	if err != nil || sess.Direct {
		t.Fatalf("session %+v, %v", sess, err)
	}
	g, err := w.Svc.IssueUpload(ctx, w.A, sess.ID, 1, strings.Repeat("a", 64), 0)
	if err != nil || g.Mode != blob.ModeProxy {
		t.Errorf("grant %+v, %v", g, err)
	}
}
