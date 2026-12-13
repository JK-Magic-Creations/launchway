package blob_test

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
)

// content is n bytes that are not all the same and do not repeat soon.
func content(n int) []byte {
	b := make([]byte, n)
	x := uint32(2463534242)
	for i := range b {
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		b[i] = byte(x & 0xff)
	}
	return b
}

// newWorld is a world with every kind of both Organizations placed on the filesystem store.
func newWorld(t *testing.T) *testWorld {
	t.Helper()
	w := buildWorld(t, worldOptions{})
	w.PlaceAll(w.A, FSStore)
	w.PlaceAll(w.B, FSStore)
	return w
}

func TestAnObjectIsUploadedSealedCommittedAndReadBack(t *testing.T) {
	for _, where := range []string{FSStore, S3Store} {
		for _, size := range []int{0, 1, blob.ChunkSize, blob.ChunkSize + 1, 3*blob.ChunkSize - 5, 250_000} {
			w := buildWorld(t, worldOptions{Config: func(c *blob.Config) {
				if where == S3Store {
					c.MinPartSize, c.PartSize = 5<<20, 5<<20
				}
			}})
			w.PlaceAll(w.A, where)
			data := content(size)
			o := w.Upload(w.A, blob.KindArtifact, data, 0)
			wantStored := int64(size) + blob.HeaderSize + blob.TagSize*max(1, int64((size+blob.ChunkSize-1)/blob.ChunkSize))
			if o.PlainSize != int64(size) || o.Size != wantStored || o.SealMode != blob.SealHosted || o.DigestAlg != blob.AlgSHA256 || o.Parts != 1 || o.Store != where {
				t.Fatalf("%s/%d: object %+v, want stored size %d", where, size, o, wantStored)
			}
			got, err := w.Read(w.A, o.ID, 0, -1)
			if err != nil || !bytes.Equal(got, data) {
				t.Fatalf("%s/%d: read back %d bytes, %v", where, size, len(got), err)
			}
		}
	}
}

func TestWhatTheStoreHoldsIsNotTheContent(t *testing.T) {
	w := newWorld(t)
	data := bytes.Repeat([]byte("a secret that repeats "), 3000)
	o := w.Upload(w.A, blob.KindSource, data, 0)
	stored := readStored(t, w.FSDir, theStoredObject(t, w.FSDir))
	if int64(len(stored)) != o.Size {
		t.Fatalf("the store holds %d bytes of an object of %d", len(stored), o.Size)
	}
	if bytes.Contains(stored, []byte("a secret that repeats")) || string(stored[:4]) != "LWB1" {
		t.Error("the stored bytes are not sealed")
	}
	sum := sha256.Sum256(stored)
	if !bytes.Equal(sum[:], o.Digest) {
		t.Error("the digest of the object is not the digest of the stored bytes")
	}
}

func TestRangesOfASealedObjectAreReadByChunk(t *testing.T) {
	w := newWorld(t)
	data := content(5*blob.ChunkSize + 1234)
	o := w.Upload(w.A, blob.KindArtifact, data, 0)
	for _, r := range []struct{ off, length int64 }{{0, 10}, {5, 0}, {blob.ChunkSize - 3, 8}, {blob.ChunkSize, blob.ChunkSize}, {2*blob.ChunkSize + 7, -1}, {int64(len(data)) - 4, 100}, {0, int64(len(data))}} {
		got, err := w.Read(w.A, o.ID, r.off, r.length)
		end := int64(len(data))
		if r.length >= 0 {
			end = min(end, r.off+r.length)
		}
		if err != nil || !bytes.Equal(got, data[r.off:max(end, r.off)]) {
			t.Errorf("range %+v: %d bytes, %v", r, len(got), err)
		}
	}
	if got, err := w.Read(w.A, o.ID, int64(len(data))+5, 10); err != nil || len(got) != 0 {
		t.Errorf("a range after the end: %d bytes, %v", len(got), err)
	}
	if _, err := w.Svc.Open(t.Context(), w.A, o.ID, -1, 1); !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("a negative offset: %v", err)
	}
}

func TestAMultipartObjectHasTheRootOfItsPartDigests(t *testing.T) {
	w := newWorld(t)
	part := int64(2 * blob.ChunkSize)
	data := content(int(3*part) - 100)
	o := w.Upload(w.A, blob.KindArtifact, data, part)
	if o.DigestAlg != blob.AlgSHA256Parts || o.Parts != 3 || o.PartSize != part {
		t.Fatalf("object %+v", o)
	}
	// The root is made from the digests of the parts as stored, in order, and commits to the part size.
	stored := readStored(t, w.FSDir, theStoredObject(t, w.FSDir))
	var digests [][]byte
	at := int64(0)
	for n := 1; n <= 3; n++ {
		size := part + 2*blob.TagSize
		if n == 1 {
			size += blob.HeaderSize
		}
		if n == 3 {
			size = int64(len(stored)) - at
		}
		sum := sha256.Sum256(stored[at : at+size])
		digests, at = append(digests, sum[:]), at+size
	}
	if !bytes.Equal(blob.PartsRoot(part, digests), o.Digest) {
		t.Error("the digest of the object is not the root of the digests of its parts")
	}
	if bytes.Equal(blob.PartsRoot(part*2, digests), o.Digest) {
		t.Error("the root does not depend on the part size")
	}
	if got, err := w.Read(w.A, o.ID, 0, -1); err != nil || !bytes.Equal(got, data) {
		t.Errorf("read back %d bytes, %v", len(got), err)
	}
}

func TestACommitRepeatedReturnsTheSameObject(t *testing.T) {
	w := newWorld(t)
	sess, err := w.Svc.CreateSession(t.Context(), w.A, blob.SessionParams{Kind: blob.KindLog, PlainSize: 10, Holder: newHolder()})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SendParts(t.Context(), w.A, sess, content(10)); err != nil {
		t.Fatal(err)
	}
	first, err := w.Svc.Commit(t.Context(), w.A, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	again, err := w.Svc.Commit(t.Context(), w.A, sess.ID)
	if err != nil || again.ID != first.ID || !bytes.Equal(again.Digest, first.Digest) {
		t.Errorf("a second commit: %+v, %v", again, err)
	}
	w.Settle(w.A)
	if u, uerr := w.Svc.Usage(t.Context(), w.A); uerr != nil || u.UsedObjects != 1 || u.HeldObjects != 0 || u.UsedBytes != first.Size {
		t.Errorf("usage after two commits: %+v, %v", u, uerr)
	}
	if n := w.Audit.Count(blob.ActionSessionCommitted); n != 1 {
		t.Errorf("%d commit records for one object", n)
	}
}

func TestBytesThatAreNotWhatWasDeclaredCommitNothing(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	data := content(2000)
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 2000, Holder: newHolder()})
	if err != nil {
		t.Fatal(err)
	}
	other := content(2001)[1:]
	for name, c := range map[string]struct {
		body   []byte
		size   int64
		digest string
	}{
		"another digest": {data, 2000, store.SHA256Hex(other)},
		"fewer bytes":    {data[:1999], 2000, store.SHA256Hex(data)},
		"more bytes":     {append(bytes.Clone(data), 1), 2000, store.SHA256Hex(data)},
		"another size":   {data[:1000], 1000, store.SHA256Hex(data[:1000])},
	} {
		if _, err = w.Svc.UploadPart(ctx, w.A, sess.ID, 1, bytes.NewReader(c.body), c.size, c.digest); err == nil {
			t.Errorf("%s: the part was accepted", name)
		}
	}
	if _, err = w.Svc.Commit(ctx, w.A, sess.ID); !errors.Is(err, blob.ErrIncomplete) {
		t.Errorf("a commit with no part: %v", err)
	}
	if objects, _, lerr := w.Svc.List(ctx, w.A, blob.KindSource, uuid.Nil, 10); lerr != nil || len(objects) != 0 {
		t.Errorf("the list holds %v, %v", objects, lerr)
	}
	if _, err = w.Svc.UploadPart(ctx, w.A, sess.ID, 2, bytes.NewReader(data), 2000, store.SHA256Hex(data)); !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("a part past the end: %v", err)
	}
	if _, err = w.Svc.UploadPart(ctx, w.A, sess.ID, 1, bytes.NewReader(data), 2000, "nothex"); !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("a bad digest: %v", err)
	}
	// The right bytes still go in, and commit.
	if err = w.SendParts(ctx, w.A, sess, data); err != nil {
		t.Fatal(err)
	}
	if _, err = w.Svc.Commit(ctx, w.A, sess.ID); err != nil {
		t.Errorf("the right bytes: %v", err)
	}
}

func TestAMultipartUploadWithAMissingPartDoesNotCommit(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	part := int64(2 * blob.ChunkSize)
	data := content(int(3 * part))
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindPackage, PlainSize: int64(len(data)), PartSize: part, Holder: newHolder()})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{3, 1} {
		lo := int64(n-1) * part
		if _, err = w.Svc.UploadPart(ctx, w.A, sess.ID, n, bytes.NewReader(data[lo:lo+part]), part, store.SHA256Hex(data[lo:lo+part])); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = w.Svc.Commit(ctx, w.A, sess.ID); !errors.Is(err, blob.ErrIncomplete) {
		t.Fatalf("commit with part 2 missing: %v", err)
	}
	if _, err = w.Svc.UploadPart(ctx, w.A, sess.ID, 2, bytes.NewReader(data[part:2*part]), part, store.SHA256Hex(data[part:2*part])); err != nil {
		t.Fatal(err)
	}
	if o, cerr := w.Svc.Commit(ctx, w.A, sess.ID); cerr != nil || o.Parts != 3 {
		t.Errorf("commit with every part: %+v, %v", o, cerr)
	}
}

func TestAHostedPartCannotBeReplacedByDifferentContent(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 100, Holder: newHolder()})
	if err != nil {
		t.Fatal(err)
	}
	a, b := content(100), content(101)[1:]
	if _, err = w.Svc.UploadPart(ctx, w.A, sess.ID, 1, bytes.NewReader(a), 100, store.SHA256Hex(a)); err != nil {
		t.Fatal(err)
	}
	if _, err = w.Svc.UploadPart(ctx, w.A, sess.ID, 1, bytes.NewReader(a), 100, store.SHA256Hex(a)); err != nil {
		t.Errorf("the same part again: %v", err)
	}
	if _, err = w.Svc.UploadPart(ctx, w.A, sess.ID, 1, bytes.NewReader(b), 100, store.SHA256Hex(b)); !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("other content in the same place: %v", err)
	}
}

func TestASessionNobodyCommitsIsCleanedWhenItsTimeIsUp(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	data := content(3 * blob.ChunkSize)
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: int64(len(data)), PartSize: 2 * blob.ChunkSize, Holder: newHolder(), TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SendParts(ctx, w.A, sess, data); err != nil {
		t.Fatal(err)
	}
	w.Settle(w.A)
	if u, uerr := w.Svc.Usage(ctx, w.A); uerr != nil || u.HeldObjects != 1 || u.HeldBytes != sess.StoredSize {
		t.Fatalf("held while the upload is open: %+v, %v", u, uerr)
	}
	if err = w.RunErr(w.A, blob.JobExpire, sess.ID); err == nil {
		t.Error("the expiry job ran before the time was up and did not say so")
	}
	w.Clock.Advance(2 * time.Hour)
	if _, err = w.Svc.Commit(ctx, w.A, sess.ID); !errors.Is(err, blob.ErrSessionClosed) {
		t.Errorf("a commit after the time: %v", err)
	}
	if _, err = w.Svc.UploadPart(ctx, w.A, sess.ID, 1, bytes.NewReader(data[:1]), 1, store.SHA256Hex(data[:1])); !errors.Is(err, blob.ErrSessionClosed) {
		t.Errorf("a part after the time: %v", err)
	}
	w.Run(w.A, blob.JobExpire, sess.ID)
	w.Run(w.A, blob.JobExpire, sess.ID) // twice is as once
	w.Settle(w.A)
	if u, uerr := w.Svc.Usage(ctx, w.A); uerr != nil || u != (blob.Usage{FreeBytes: u.FreeBytes, FreeObjects: u.FreeObjects}) || u.FreeBytes == 0 {
		t.Errorf("usage after the cleaning: %+v, %v", u, uerr)
	}
	if n := countFiles(t, w.FSDir); n != 0 {
		t.Errorf("%d files left in the store", n)
	}
	if _, err = w.Svc.GetSession(ctx, w.A, sess.ID); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("the session row after the cleaning: %v", err)
	}
	if got := w.Audit.Actions(w.A.Organization().ID()); got[len(got)-1] != blob.ActionSessionClosed {
		t.Errorf("the last audit record is %q", got[len(got)-1])
	}
}

func TestAnAbortedSessionGivesBackItsQuotaAndItsBytes(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	before, err := w.Svc.Usage(ctx, w.A)
	if err != nil {
		t.Fatal(err)
	}
	data := content(70_000)
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: int64(len(data)), Holder: newHolder()})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SendParts(ctx, w.A, sess, data); err != nil {
		t.Fatal(err)
	}
	if err = w.Svc.Abort(ctx, w.A, sess.ID); err != nil {
		t.Fatal(err)
	}
	if err = w.Svc.Abort(ctx, w.A, sess.ID); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("a second abort: %v", err)
	}
	if _, err = w.Svc.Commit(ctx, w.A, sess.ID); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("a commit after the abort: %v", err)
	}
	w.Settle(w.A)
	after, err := w.Svc.Usage(ctx, w.A)
	if err != nil || after.UsedBytes != 0 || after.HeldBytes != 0 || after.FreeBytes != before.FreeBytes+0 && after.FreeBytes < before.FreeBytes {
		t.Errorf("usage before %+v after %+v, %v", before, after, err)
	}
	if n := countFiles(t, w.FSDir); n != 0 {
		t.Errorf("%d files left", n)
	}
}

func TestAKindThatIsNotDeclaredCannotBeUsed(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	h := newHolder()
	if _, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: "mystery", PlainSize: 1, Holder: h}); !errors.Is(err, blob.ErrUnknownKind) {
		t.Errorf("CreateSession: %v", err)
	}
	if _, _, err := w.Svc.List(ctx, w.A, "mystery", uuid.Nil, 10); !errors.Is(err, blob.ErrUnknownKind) {
		t.Errorf("List: %v", err)
	}
	if _, err := w.Svc.Placement(ctx, w.A, "mystery"); !errors.Is(err, blob.ErrUnknownKind) {
		t.Errorf("Placement: %v", err)
	}
	if _, err := w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: "mystery", Store: FSStore}); !errors.Is(err, blob.ErrUnknownKind) {
		t.Errorf("SetPlacement: %v", err)
	}
	if _, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: "../source", PlainSize: 1, Holder: h}); !errors.Is(err, blob.ErrUnknownKind) {
		t.Errorf("a path in the kind: %v", err)
	}
	if countFiles(t, w.FSDir) != 0 {
		t.Error("something was written")
	}
}

func TestAKindMustBeDeclaredWithTheClassAndEncryption(t *testing.T) {
	for name, kinds := range map[string][]blob.KindDecl{
		"a path in the name": {{Kind: "../x", Class: blob.ClassPublic}},
		"an upper case name": {{Kind: "Source", Class: blob.ClassPublic}},
		"an unknown class":   {{Kind: "x", Class: "private"}},
		"declared twice":     {{Kind: "x", Class: blob.ClassPublic}, {Kind: "x", Class: blob.ClassPublic}},
		"a secret in clear":  {{Kind: "x", Class: blob.ClassSecret, Encrypted: false}},
	} {
		w := buildWorld(t, worldOptions{})
		_ = w
		_, err := blob.New(&blob.Config{Stores: &blob.Stores{}, Auditor: w.Audit, Queue: nil, Clock: w.Clock, Kinds: kinds})
		if !errors.Is(err, blob.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestNothingIsStoredForAKindThatMustBeEncryptedWhenThereIsNoSealer(t *testing.T) {
	w := buildWorld(t, worldOptions{NoSealer: true})
	w.PlaceAll(w.A, FSStore)
	_, err := w.Svc.CreateSession(t.Context(), w.A, blob.SessionParams{Kind: blob.KindArtifact, PlainSize: 10, Holder: newHolder()})
	if !errors.Is(err, blob.ErrNoSealer) {
		t.Fatalf("got %v", err)
	}
	if u, uerr := w.Svc.Usage(t.Context(), w.A); uerr != nil || u.HeldBytes != 0 || u.HeldObjects != 0 {
		t.Errorf("something was reserved: %+v, %v", u, uerr)
	}
	if countFiles(t, w.FSDir) != 0 {
		t.Error("something was written")
	}
}

func TestAKindDeclaredNotEncryptedIsStoredAsItIs(t *testing.T) {
	w := buildWorld(t, worldOptions{NoSealer: true, Config: func(c *blob.Config) {
		c.Kinds = []blob.KindDecl{{Kind: "notice", Class: blob.ClassPublic, Encrypted: false}}
	}})
	if _, err := w.Svc.SetPlacement(t.Context(), w.A, blob.Placement{Kind: "notice", Store: FSStore}); err != nil {
		t.Fatal(err)
	}
	data := []byte("open to everyone")
	o, err := w.TryUpload(t.Context(), w.A, "notice", data, 0, newHolder())
	if err != nil {
		t.Fatal(err)
	}
	if o.SealMode != "none" || o.Size != int64(len(data)) {
		t.Fatalf("object %+v", o)
	}
	got, err := w.Read(w.A, o.ID, 0, -1)
	if err != nil || !bytes.Equal(got, data) {
		t.Errorf("read back %q, %v", got, err)
	}
	if got, err = w.Read(w.A, o.ID, 5, 4); err != nil || string(got) != "to e" {
		t.Errorf("a range of an unencrypted object: %q, %v", got, err)
	}
	_, err = w.Svc.CreateSession(t.Context(), w.A, blob.SessionParams{Kind: "notice", PlainSize: 1, Holder: newHolder(), Client: true, Envelope: []byte("k")})
	if !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("a client seal for a kind that is not encrypted: %v", err)
	}
}

func TestACacheObjectNamesItsSourceOfTruth(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	src := w.Upload(w.A, blob.KindArtifact, content(50), 0)
	h := newHolder()
	for name, p := range map[string]blob.SessionParams{
		"no source":                 {Kind: blob.KindCache, PlainSize: 1, Holder: h},
		"a source on another kind":  {Kind: blob.KindSource, PlainSize: 1, Holder: h, Cache: &blob.CacheSource{Note: "x"}},
		"both":                      {Kind: blob.KindCache, PlainSize: 1, Holder: h, Cache: &blob.CacheSource{Note: "x", ObjectID: src.ID}},
		"an empty source":           {Kind: blob.KindCache, PlainSize: 1, Holder: h, Cache: &blob.CacheSource{}},
		"a source that is not here": {Kind: blob.KindCache, PlainSize: 1, Holder: h, Cache: &blob.CacheSource{ObjectID: uuid.New()}},
	} {
		if _, err := w.Svc.CreateSession(ctx, w.A, p); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindCache, PlainSize: 5, Holder: h, Cache: &blob.CacheSource{ObjectID: src.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SendParts(ctx, w.A, sess, content(5)); err != nil {
		t.Fatal(err)
	}
	o, err := w.Svc.Commit(ctx, w.A, sess.ID)
	if err != nil || !o.IsCache || o.SourceObjectID == nil || *o.SourceObjectID != src.ID {
		t.Fatalf("cache object %+v, %v", o, err)
	}
	// An object of another Organization is not a source.
	other := w.Upload(w.B, blob.KindArtifact, content(50), 0)
	if _, err = w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindCache, PlainSize: 5, Holder: h, Cache: &blob.CacheSource{ObjectID: other.ID}}); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("a source in another Organization: %v", err)
	}
	// And a note works for an outside source.
	if o = w.Upload(w.A, blob.KindCache, content(5), 0); !o.IsCache || o.SourceNote == "" {
		t.Errorf("a cache object with a note: %+v", o)
	}
}

func TestTheStoreKeyIsMadeOfTheOrganizationTheKindAndAnIdAndNothingTheCallerSays(t *testing.T) {
	w := newWorld(t)
	o := w.Upload(w.A, blob.KindSource, content(10), 0)
	rel := strings.TrimPrefix(theStoredObject(t, w.FSDir), "objects/")
	parts := strings.Split(rel, "/")
	idHex := strings.ReplaceAll(o.ID.String(), "-", "")
	if len(parts) != 4 || parts[0] != w.A.Organization().ID().String() || parts[1] != blob.KindSource || parts[2] != idHex[len(idHex)-2:] || parts[3] != idHex {
		t.Errorf("the key of the object is %v", parts)
	}
}

func TestListingIsPagedAndBounded(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	var ids []uuid.UUID
	for range 5 {
		ids = append(ids, w.Upload(w.A, blob.KindLog, content(3), 0).ID)
	}
	w.Upload(w.A, blob.KindSource, content(3), 0)
	var got []uuid.UUID
	after := uuid.Nil
	for pages := 0; pages < 10; pages++ {
		page, next, err := w.Svc.List(ctx, w.A, blob.KindLog, after, 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range page {
			got = append(got, o.ID)
		}
		if next == uuid.Nil {
			break
		}
		after = next
	}
	if len(got) != 5 {
		t.Fatalf("the pages hold %d objects, not 5", len(got))
	}
	for i := range ids {
		if got[i] != ids[i] {
			t.Errorf("object %d is out of order", i)
		}
	}
	for _, n := range []int{0, -1, blob.MaxPage + 1} {
		if _, _, err := w.Svc.List(ctx, w.A, blob.KindLog, uuid.Nil, n); !errors.Is(err, blob.ErrInvalid) {
			t.Errorf("a page of %d: %v", n, err)
		}
	}
}

// storeKeyOf is where the bytes of an object are, as the part makes it.
func storeKeyOf(t *testing.T, w *testWorld, id uuid.UUID) string {
	t.Helper()
	return blob.StoreKey(w.A.Organization().ID(), blob.KindSource, id)
}
