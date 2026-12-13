package s3

import (
	"bytes"
	"errors"
	"net/http"
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store/storetest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

// target is the store a test of the rules of a real service runs against: the service testlib.EnvS3 names, under a prefix of its
// own, or the fake when none is named. A run that must prove a real service sets testlib.EnvS3Required, and then fails without one.
func target(t *testing.T) (*world, bool) {
	t.Helper()
	svc, named := testlib.RealS3(t)
	prefix := "launchway-test/" + uuid.NewString() + "/"
	if !named {
		return newWorld(t, prefix, false), false
	}
	hc, err := httpclient.New(60*time.Second, allowLoopback())
	if err != nil {
		t.Fatal(err)
	}
	// The signatures carry the service's own time, read from the Date of an answer: the test has no other clock.
	clk := clock.NewFake(serviceTime(t, hc, svc.Endpoint))
	s, err := New(Config{Endpoint: svc.Endpoint, Region: svc.Region, Bucket: svc.Bucket, Prefix: prefix, VirtualHosted: svc.VirtualHosted,
		Credentials: Credentials{AccessKeyID: svc.AccessKeyID, SecretAccessKey: svc.SecretAccessKey}, Client: hc, Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	return &world{store: s, clk: clk, http: hc}, true
}

// allowLoopback lets the client reach a service on the loopback, where a service started for the run listens.
func allowLoopback() httpclient.Option {
	return httpclient.WithAllowedRange(httpclient.Range{Name: "loopback", Prefix: netip.MustParsePrefix("127.0.0.0/8")})
}

// serviceTime is the time in the Date header of an unsigned request to the service.
func serviceTime(t *testing.T, hc *httpclient.Client, endpoint string) time.Time {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodHead, endpoint, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := hc.Do(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if err = resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
	at, err := http.ParseTime(resp.Header.Get("Date"))
	if err != nil {
		t.Fatalf("the service's answer has no usable Date: %v", err)
	}
	return at
}

// secondWriteIsRefused completes another upload to a key that holds an object: the create-only completion must be refused, and the
// object stays.
func secondWriteIsRefused(t *testing.T, s *Store, key string) {
	t.Helper()
	ctx := t.Context()
	id, err := s.CreateUpload(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("another write")
	etag, err := s.UploadPart(ctx, key, id, 1, bytes.NewReader(data), int64(len(data)), storetest.Digest(data))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.CompleteUpload(ctx, key, id, []store.Part{{Number: 1, ETag: etag, SHA256: storetest.Digest(data)}}); !errors.Is(err, store.ErrExists) {
		t.Errorf("a second write of a key that holds an object: %v", err)
	}
	if err = s.AbortUpload(ctx, key, id); err != nil && !errors.Is(err, store.ErrNotFound) {
		t.Error(err)
	}
}

// The store passes the suite of every store and the checksum rules of the service, against a real S3-compatible service when one is
// named, and against the fake otherwise: a multipart upload created with the SHA-256 algorithm, parts sent straight to the service
// by signed URLs with their checksums, a completion that names every part's checksum, a part whose bytes are not the checksum
// signed for refused, and a create-only write that does not overwrite.
func TestTheStoreKeepsTheRulesOfARealService(t *testing.T) {
	w, named := target(t)
	t.Logf("against a real service: %v", named)
	ctx := t.Context()
	storetest.Run(ctx, t, w.store, storetest.Options{EnforcesMinPart: true})
	key := "o/k/ab/direct"
	id, err := w.store.CreateUpload(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	a, b := storetest.Random(t, store.MinPartSize), storetest.Random(t, 4321)
	for i, data := range [][]byte{a, b} {
		p := w.presign(t, store.PresignRequest{Op: store.PutPart, Key: key, UploadID: id, Part: i + 1, Size: int64(len(data)), SHA256: storetest.Digest(data)})
		if code, body := w.send(t, p, data, nil); code != http.StatusOK {
			t.Fatalf("part %d sent by its URL: %d %s", i+1, code, body)
		}
	}
	wrong := w.presign(t, store.PresignRequest{Op: store.PutPart, Key: key, UploadID: id, Part: 2, Size: int64(len(b)), SHA256: storetest.Digest(b)})
	if code, _ := w.send(t, wrong, bytes.Repeat([]byte{1}, len(b)), nil); code < 400 {
		t.Errorf("a part whose bytes are not the checksum signed for: %d", code)
	}
	listed, err := w.store.ListParts(ctx, key, id)
	if err != nil || len(listed) != 2 || listed[0].SHA256 != storetest.Digest(a) || listed[1].SHA256 != storetest.Digest(b) {
		t.Fatalf("the parts as the service lists them: %+v, %v", listed, err)
	}
	if err = w.store.CompleteUpload(ctx, key, id, listed); err != nil {
		t.Fatalf("the completion with the checksum of every part: %v", err)
	}
	if got := storetest.ReadAll(ctx, t, w.store, key, 0, -1); !bytes.Equal(got, append(a, b...)) {
		t.Error("the object read back is not what was sent")
	}
	secondWriteIsRefused(t, w.store, key)
	if err = w.store.Delete(ctx, key); err != nil {
		t.Error(err)
	}
}
