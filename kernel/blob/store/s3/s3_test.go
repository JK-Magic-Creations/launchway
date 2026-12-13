package s3

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/sigv4"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store/s3/fakes3"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store/storetest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

// Distinctive credentials, so a test can tell if one leaks into an error.
func creds() Credentials {
	return Credentials{AccessKeyID: "AKIDLEAKCHECK0000001", SecretAccessKey: "secret/LEAKCHECK+do-not-print-0000000001"}
}

const bucket = "fake-bucket"

type world struct {
	fake  *fakes3.Server
	srv   *httptest.Server
	store *Store
	clk   *clock.Fake
	http  *httpclient.Client
}

func newWorld(t *testing.T, prefix string, ignoreRange bool) *world {
	t.Helper()
	clk := clock.NewFake(time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC))
	c := creds()
	fake := fakes3.New(fakes3.Config{Clock: clk, Bucket: bucket, Credentials: sigv4.Credentials{AccessKeyID: c.AccessKeyID, SecretAccessKey: c.SecretAccessKey}, IgnoreRange: ignoreRange})
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	hc, err := httpclient.New(30*time.Second, httpclient.WithAllowedRange(httpclient.Range{Name: "loopback", Prefix: netip.MustParsePrefix("127.0.0.0/8")}))
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Config{Endpoint: srv.URL, Bucket: bucket, Prefix: prefix, Credentials: c, Client: hc, Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	return &world{fake: fake, srv: srv, store: s, clk: clk, http: hc}
}

func TestConformanceOnTheFake(t *testing.T) {
	w := newWorld(t, "launchway/", false)
	storetest.Run(t.Context(), t, w.store, storetest.Options{EnforcesMinPart: true})
	for k := range w.fake.Objects() {
		if !strings.HasPrefix(k, "launchway/") {
			t.Errorf("object %q was written outside the prefix", k)
		}
	}
	if w.fake.OpenUploads() != 0 {
		t.Errorf("%d uploads were left open", w.fake.OpenUploads())
	}
}

func TestConformanceWhenTheStoreIgnoresRanges(t *testing.T) {
	w := newWorld(t, "", true)
	data := storetest.Random(t, 4000)
	if err := storetest.Put(t.Context(), w.store, "a/b", data); err != nil {
		t.Fatal(err)
	}
	for _, r := range []struct{ off, length int64 }{{0, 10}, {100, 50}, {3990, -1}, {4000, 5}} {
		got := storetest.ReadAll(t.Context(), t, w.store, "a/b", r.off, r.length)
		end := min(int64(4000), r.off+r.length)
		if r.length < 0 {
			end = 4000
		}
		if !bytes.Equal(got, data[min(r.off, 4000):end]) {
			t.Errorf("range %d+%d: %d bytes", r.off, r.length, len(got))
		}
	}
}

// A request is signed with the bytes' own digest: a store that checks it refuses other bytes, and what this client sends is
// what it declared.
func TestWritesCarryTheDeclaredDigest(t *testing.T) {
	w := newWorld(t, "", false)
	var seen string
	w.fake.SetHook(func(_ http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPut {
			seen = r.Header.Get("X-Amz-Content-Sha256")
		}
		return false
	})
	data := storetest.Random(t, 1234)
	if err := storetest.Put(t.Context(), w.store, "x/y", data); err != nil {
		t.Fatal(err)
	}
	if seen != storetest.Digest(data) {
		t.Errorf("the payload hash sent was %q, not the digest of the bytes", seen)
	}
}

// refuse answers every request with an S3 error document.
func (w *world) refuse(t *testing.T, status int, doc string) {
	t.Helper()
	w.fake.SetHook(func(rw http.ResponseWriter, _ *http.Request) bool {
		rw.Header().Set("Content-Type", "application/xml")
		rw.WriteHeader(status)
		if _, err := io.WriteString(rw, doc); err != nil {
			t.Errorf("answering: %v", err)
		}
		return true
	})
}

func TestTemporaryFailuresAreNotRetriedAndAreMarked(t *testing.T) {
	w := newWorld(t, "", false)
	if err := storetest.Put(t.Context(), w.store, "obj", []byte("data")); err != nil {
		t.Fatal(err)
	}
	w.refuse(t, http.StatusServiceUnavailable, `<Error><Code>SlowDown</Code><Message>Please reduce your request rate.</Message></Error>`)
	before := w.fake.Requests()
	_, err := w.store.Stat(t.Context(), "obj")
	if !errors.Is(err, store.ErrTemporary) {
		t.Fatalf("Stat after a 503: %v, want ErrTemporary", err)
	}
	if got := w.fake.Requests() - before; got != 1 {
		t.Errorf("the request was made %d times: a store call is made once and the caller decides", got)
	}
}

func TestClientErrorsAreNotTemporary(t *testing.T) {
	w := newWorld(t, "", false)
	w.refuse(t, http.StatusForbidden, `<Error><Code>AccessDenied</Code><Message>no</Message></Error>`)
	err := storetest.Put(t.Context(), w.store, "obj", []byte("data"))
	var se *Error
	if !errors.As(err, &se) || se.Code != "AccessDenied" || errors.Is(err, store.ErrTemporary) || errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a 403: %v", err)
	}
}

func TestCompleteErrorIn200(t *testing.T) {
	w := newWorld(t, "", false)
	ctx := t.Context()
	key := "multi"
	id, err := w.store.CreateUpload(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	p := storetest.Random(t, 100)
	etag, err := w.store.UploadPart(ctx, key, id, 1, bytes.NewReader(p), 100, storetest.Digest(p))
	if err != nil {
		t.Fatal(err)
	}
	w.fake.SetHook(func(rw http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPost {
			return false
		}
		if _, werr := io.WriteString(rw, `<Error><Code>InternalError</Code><Message>We encountered an internal error.</Message></Error>`); werr != nil {
			t.Errorf("answering: %v", werr)
		}
		return true
	})
	err = w.store.CompleteUpload(ctx, key, id, []store.Part{{Number: 1, ETag: etag}})
	if !errors.Is(err, store.ErrTemporary) {
		t.Fatalf("an error document in a 200 answer: %v, want a temporary failure", err)
	}
}

// Whatever the store echoes back, no credential reaches an error.
func TestNoCredentialsInErrors(t *testing.T) {
	w := newWorld(t, "", false)
	c := creds()
	w.refuse(t, http.StatusForbidden, `<Error><Code>AccessDenied</Code><Message>key `+c.AccessKeyID+` secret `+c.SecretAccessKey+`</Message></Error>`)
	err := storetest.Put(t.Context(), w.store, "obj", []byte("data"))
	if err == nil {
		t.Fatal("no error")
	}
	var logged bytes.Buffer // the text of an error goes where a person reads it: the log
	slog.New(slog.NewTextHandler(&logged, nil)).Error("the store refused", "err", err)
	for _, secret := range []string{c.AccessKeyID, c.SecretAccessKey} {
		if strings.Contains(logged.String(), secret) {
			t.Errorf("the logged error contains a credential: %s", logged.String())
		}
	}
	w.srv.Close()
	_, err = w.store.Stat(t.Context(), "obj")
	if !errors.Is(err, store.ErrTemporary) {
		t.Errorf("a store that cannot be reached: %v, want a temporary failure", err)
	}
}

func TestAWrongSecretIsRefusedBySigning(t *testing.T) {
	w := newWorld(t, "", false)
	bad := creds()
	bad.SecretAccessKey = "another-secret"
	s, err := New(Config{Endpoint: w.srv.URL, Bucket: bucket, Credentials: bad, Client: w.http, Clock: w.clk})
	if err != nil {
		t.Fatal(err)
	}
	err = storetest.Put(t.Context(), s, "obj", []byte("data"))
	var se *Error
	if !errors.As(err, &se) || se.Code != "SignatureDoesNotMatch" {
		t.Fatalf("a wrong secret: %v", err)
	}
}

func TestRequestAddresses(t *testing.T) {
	w := newWorld(t, "pre/fix", false)
	var paths []string
	w.fake.SetHook(func(_ http.ResponseWriter, r *http.Request) bool {
		paths = append(paths, r.Method+" "+r.URL.EscapedPath()+"?"+r.URL.RawQuery)
		return false
	})
	if err := storetest.Put(t.Context(), w.store, "a-b/c_d.e/f", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.store.CreateUpload(t.Context(), "k"); err != nil {
		t.Fatal(err)
	}
	want := []string{"PUT /fake-bucket/pre/fix/a-b/c_d.e/f?", "POST /fake-bucket/pre/fix/k?uploads="}
	if len(paths) != 2 || paths[0] != want[0] || paths[1] != want[1] {
		t.Errorf("requests: %q, want %q", paths, want)
	}
	vh, err := New(Config{Endpoint: "http://s3.example.test:9000", Bucket: bucket, Credentials: creds(), Client: w.http, Clock: w.clk, VirtualHosted: true})
	if err != nil {
		t.Fatal(err)
	}
	u, err := vh.objectURL("k/o", "")
	if err != nil || u.Host != "fake-bucket.s3.example.test:9000" || u.EscapedPath() != "/k/o" {
		t.Errorf("a virtual-hosted address: %v, %v", u, err)
	}
}

func TestNewValidation(t *testing.T) {
	w := newWorld(t, "", false)
	ok := Config{Endpoint: "https://s3.example.test", Bucket: "my-bucket", Credentials: creds(), Client: w.http, Clock: w.clk}
	if _, err := New(ok); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*Config){
		"no endpoint":       func(c *Config) { c.Endpoint = "" },
		"no scheme":         func(c *Config) { c.Endpoint = "s3.example.test" },
		"a path":            func(c *Config) { c.Endpoint = "https://s3.example.test/x" },
		"credentials":       func(c *Config) { c.Endpoint = "https://u:p@s3.example.test" },
		"a query":           func(c *Config) { c.Endpoint = "https://s3.example.test/?a=b" },
		"no host":           func(c *Config) { c.Endpoint = "https://" },
		"no bucket":         func(c *Config) { c.Bucket = "" },
		"a bad bucket":      func(c *Config) { c.Bucket = "Bad_Bucket" },
		"a short bucket":    func(c *Config) { c.Bucket = "ab" },
		"a doubled dot":     func(c *Config) { c.Bucket = "a..b" },
		"a bad region":      func(c *Config) { c.Region = "US East" },
		"a bad prefix":      func(c *Config) { c.Prefix = "../x" },
		"no access key":     func(c *Config) { c.Credentials.AccessKeyID = "" },
		"no secret":         func(c *Config) { c.Credentials.SecretAccessKey = "" },
		"no client":         func(c *Config) { c.Client = nil },
		"no clock":          func(c *Config) { c.Clock = nil },
		"an endpoint query": func(c *Config) { c.Endpoint = "https://s3.example.test?x" },
	} {
		c := ok
		edit(&c)
		if _, err := New(c); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestListPartsPages(t *testing.T) {
	w := newWorld(t, "", false)
	ctx := t.Context()
	id, err := w.store.CreateUpload(ctx, "many")
	if err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= 2300; n++ {
		b := []byte{byte(n), byte(n >> 8)}
		if _, uerr := w.store.UploadPart(ctx, "many", id, n, bytes.NewReader(b), 2, storetest.Digest(b)); uerr != nil {
			t.Fatal(uerr)
		}
	}
	parts, err := w.store.ListParts(ctx, "many", id)
	if err != nil || len(parts) != 2300 || parts[0].Number != 1 || parts[2299].Number != 2300 || parts[1500].Size != 2 {
		t.Fatalf("ListParts: %d parts, %v", len(parts), err)
	}
}

func TestTheStoreTellsItsTimeAndListsUnderAPrefix(t *testing.T) {
	w := newWorld(t, "pre/", false)
	ctx := t.Context()
	at, err := w.store.ServerTime(ctx)
	if err != nil || !at.Equal(w.clk.Now()) {
		t.Errorf("the time of the store: %v, %v; ours %v", at, err, w.clk.Now())
	}
	for _, k := range []string{"a/2", "a/1", "b/1"} {
		if err = w.store.Put(ctx, k, bytes.NewReader([]byte("xy")), 2, storetest.Digest([]byte("xy"))); err != nil {
			t.Fatal(err)
		}
	}
	page, err := w.store.List(ctx, "a/", "", 10)
	if err != nil || len(page) != 2 || page[0].Key != "a/1" || page[1].Key != "a/2" || page[0].Size != 2 {
		t.Fatalf("the listing: %+v, %v", page, err)
	}
	if page, err = w.store.List(ctx, "a/", "a/1", 10); err != nil || len(page) != 1 || page[0].Key != "a/2" {
		t.Errorf("after a key: %+v, %v", page, err)
	}
	if _, err = w.store.List(ctx, "a/", "", 0); err == nil {
		t.Error("a page of nothing was accepted")
	}
}

func TestACompletionRefusedBecauseAnotherUploadMadeTheObjectIsRefusedNotTakenForDone(t *testing.T) {
	w := newWorld(t, "", false)
	ctx := t.Context()
	var ids [2]string
	var parts [2][]store.Part
	for i := range ids {
		id, err := w.store.CreateUpload(ctx, "one")
		if err != nil {
			t.Fatal(err)
		}
		b := []byte{byte(i + 1), 7, 7}
		etag, err := w.store.UploadPart(ctx, "one", id, 1, bytes.NewReader(b), 3, storetest.Digest(b))
		if err != nil {
			t.Fatal(err)
		}
		ids[i], parts[i] = id, []store.Part{{Number: 1, ETag: etag}}
	}
	if err := w.store.CompleteUpload(ctx, "one", ids[0], parts[0]); err != nil {
		t.Fatal(err)
	}
	if err := w.store.CompleteUpload(ctx, "one", ids[0], parts[0]); err != nil {
		t.Errorf("the same upload completed again: %v", err)
	}
	if err := w.store.CompleteUpload(ctx, "one", ids[1], parts[1]); !errors.Is(err, store.ErrExists) {
		t.Errorf("another upload for a key that holds an object: %v", err)
	}
}

// The service keeps the checksum of a part only for an upload that was created with an algorithm, and completes such an upload only
// with each part's checksum; the fake is as strict as the service, so a store that works here works there.
func TestTheFakeRefusesWhatTheServiceRefusesAboutChecksums(t *testing.T) {
	w := newWorld(t, "", false)
	ctx := t.Context()
	data := bytes.Repeat([]byte("c"), 1000)
	sum := store.SHA256Hex(data)

	// An upload created without a checksum algorithm: a part that carries a checksum is refused.
	a, err := w.store.do(ctx, request{op: "create upload", method: http.MethodPost, key: "k/plain", query: sigv4.EncodeQuery("uploads", "")})
	if err != nil {
		t.Fatal(err)
	}
	var res struct {
		UploadID string `xml:"UploadId"`
	}
	if err = decodeXML(a.body, &res); err != nil {
		t.Fatal(err)
	}
	if _, err = w.store.UploadPart(ctx, "k/plain", res.UploadID, 1, bytes.NewReader(data), int64(len(data)), sum); err == nil {
		t.Error("a part with a checksum was accepted for an upload created without a checksum algorithm")
	}

	// An upload created by the store: parts are listed with their checksums, and a completion without them is refused.
	id, err := w.store.CreateUpload(ctx, "k/summed")
	if err != nil {
		t.Fatal(err)
	}
	etag, err := w.store.UploadPart(ctx, "k/summed", id, 1, bytes.NewReader(data), int64(len(data)), sum)
	if err != nil {
		t.Fatal(err)
	}
	listed, err := w.store.ListParts(ctx, "k/summed", id)
	if err != nil || len(listed) != 1 || listed[0].SHA256 != sum {
		t.Fatalf("the parts as listed: %+v, %v", listed, err)
	}
	bare := []byte(`<CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>"` + etag + `"</ETag></Part></CompleteMultipartUpload>`)
	h := http.Header{}
	h.Set("Content-Type", "application/xml")
	if _, err = w.store.do(ctx, request{op: "complete upload", method: http.MethodPost, key: "k/summed", query: sigv4.EncodeQuery("uploadId", id), bytes: bare, header: h, errorIn200: true}); err == nil {
		t.Error("an upload created with a checksum algorithm was completed without the checksum of its parts")
	}
	if err = w.store.CompleteUpload(ctx, "k/summed", id, []store.Part{{Number: 1, ETag: etag, SHA256: sum}}); err != nil {
		t.Errorf("the completion with the checksums: %v", err)
	}
}

// Incomplete multipart uploads are listed under a prefix, paged, and one Organization's prefix does not reach another's: the
// delimiter after the id is part of the prefix.
func TestIncompleteUploadsAreListedPagedAndOnlyUnderTheirPrefix(t *testing.T) {
	w := newWorld(t, "lw/", false)
	ctx := t.Context()
	const a, aa = "11111111-1111-1111-1111-111111111111", "11111111-1111-1111-1111-1111111111112"
	for _, key := range []string{a + "/k/1", a + "/k/2", a + "/k/3", aa + "/k/1"} {
		if _, err := w.store.CreateUpload(ctx, key); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	var afterKey, afterID string
	for range 5 {
		page, err := w.store.ListUploads(ctx, a+"/", afterKey, afterID, 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, u := range page {
			got = append(got, u.Key)
		}
		if len(page) < 2 {
			break
		}
		afterKey, afterID = page[len(page)-1].Key, page[len(page)-1].ID
	}
	if want := []string{a + "/k/1", a + "/k/2", a + "/k/3"}; !slices.Equal(got, want) {
		t.Errorf("the uploads under the prefix: %v, want %v (another prefix that starts the same must not be listed)", got, want)
	}
}

// A bucket that keeps versions keeps the bytes of what is deleted (a delete adds a marker), so its own check refuses it: whether the
// versioning is on or was turned on and suspended. Object lock needs versioning, so a locked bucket is refused as well.
func TestTheCheckRefusesABucketThatKeepsVersions(t *testing.T) {
	w := newWorld(t, "", false)
	if err := w.store.Check(t.Context()); err != nil {
		t.Fatalf("an unversioned bucket: %v", err)
	}
	for _, status := range []string{"Enabled", "Suspended"} {
		w.fake.SetVersioning(status)
		if err := w.store.Check(t.Context()); !errors.Is(err, store.ErrKeepsDeleted) {
			t.Errorf("a bucket whose versioning is %s: %v", status, err)
		}
	}
}
