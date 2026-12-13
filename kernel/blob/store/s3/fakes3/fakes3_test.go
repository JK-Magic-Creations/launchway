package fakes3

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/sigv4"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

var testCreds = sigv4.Credentials{AccessKeyID: "AKIDFAKE", SecretAccessKey: "fake-secret"}

type rig struct {
	t   *testing.T
	s   *Server
	srv *httptest.Server
	clk *clock.Fake
}

func newRig(t *testing.T) *rig {
	t.Helper()
	clk := clock.NewFake(time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC))
	s := New(Config{Clock: clk, Bucket: "b", Credentials: testCreds})
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	return &rig{t: t, s: s, srv: srv, clk: clk}
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// signed makes a request signed in a header, as a client would, and lets the test spoil it before it is sent.
func (r *rig) signed(method, path, query string, body []byte, spoil func(*http.Request)) (int, string) {
	r.t.Helper()
	req, err := http.NewRequestWithContext(r.t.Context(), method, r.srv.URL+path+query, bytes.NewReader(body))
	if err != nil {
		r.t.Fatal(err)
	}
	req.Header.Set("X-Amz-Content-Sha256", sum(body))
	sigv4.Signer{Creds: testCreds, Region: "us-east-1", Service: "s3"}.Sign(req, sum(body), r.clk.Now())
	if spoil != nil {
		spoil(req)
	}
	return r.do(req)
}

func (r *rig) do(req *http.Request) (int, string) {
	r.t.Helper()
	resp, err := r.srv.Client().Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	b, err := io.ReadAll(resp.Body)
	if cerr := resp.Body.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		r.t.Fatal(err)
	}
	return resp.StatusCode, string(b)
}

func TestARightlySignedRequestIsServed(t *testing.T) {
	r := newRig(t)
	if code, body := r.signed(http.MethodPut, "/b/k", "", []byte("hello"), nil); code != http.StatusOK {
		t.Fatalf("PUT: %d %s", code, body)
	}
	if code, body := r.signed(http.MethodGet, "/b/k", "", nil, nil); code != http.StatusOK || body != "hello" {
		t.Fatalf("GET: %d %q", code, body)
	}
	if got, ok := r.s.Object("k"); !ok || string(got) != "hello" || r.s.Objects()["k"] != 5 {
		t.Errorf("the fake holds %q, %v", got, ok)
	}
	if code, _ := r.signed(http.MethodHead, "/b/missing", "", nil, nil); code != http.StatusNotFound {
		t.Errorf("HEAD of a missing key: %d", code)
	}
	if code, _ := r.signed(http.MethodGet, "/other/k", "", nil, nil); code != http.StatusNotFound {
		t.Errorf("another bucket: %d", code)
	}
	if code, _ := r.signed(http.MethodDelete, "/b/k", "", nil, nil); code != http.StatusNoContent {
		t.Errorf("DELETE: %d", code)
	}
	if r.s.Requests() != 5 {
		t.Errorf("%d requests counted", r.s.Requests())
	}
}

// The fake holds a request to every rule of the signature: any change made after signing is refused.
func TestASpoiledRequestIsRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		spoil func(*http.Request)
		want  int
	}{
		"no authorization":        {func(r *http.Request) { r.Header.Del("Authorization") }, http.StatusForbidden},
		"a garbled authorization": {func(r *http.Request) { r.Header.Set("Authorization", "AWS4-HMAC-SHA256 nonsense") }, http.StatusForbidden},
		"another path":            {func(r *http.Request) { r.URL.Path = "/b/other" }, http.StatusForbidden},
		"another query":           {func(r *http.Request) { r.URL.RawQuery = "x=1" }, http.StatusForbidden},
		"another method":          {func(r *http.Request) { r.Method = http.MethodPost }, http.StatusForbidden},
		"another host":            {func(r *http.Request) { r.Host = "evil.example" }, http.StatusForbidden},
		"another date":            {func(r *http.Request) { r.Header.Set("X-Amz-Date", "20260304T050608Z") }, http.StatusForbidden},
		"a signed header changed": {func(r *http.Request) { r.Header.Set("X-Amz-Content-Sha256", sum([]byte("x"))) }, http.StatusBadRequest},
		"an old date":             {func(r *http.Request) { r.Header.Set("X-Amz-Date", "20260304T040607Z") }, http.StatusForbidden},
		"another access key": {func(r *http.Request) {
			r.Header.Set("Authorization", strings.Replace(r.Header.Get("Authorization"), "AKIDFAKE", "AKIDOTHER", 1))
		}, http.StatusForbidden},
		"a security token added": {func(r *http.Request) { r.Header.Set("X-Amz-Security-Token", "tok") }, http.StatusForbidden},
		"a short signed headers": {func(r *http.Request) {
			r.Header.Set("Authorization", strings.Replace(r.Header.Get("Authorization"), "x-amz-content-sha256;", "", 1))
		}, http.StatusForbidden},
		"a damaged signature": {func(r *http.Request) {
			r.Header.Set("Authorization", strings.TrimSuffix(r.Header.Get("Authorization"), "0")+"1")
		}, http.StatusForbidden},
		"a missing Credential": {func(r *http.Request) {
			r.Header.Set("Authorization", strings.Replace(r.Header.Get("Authorization"), "Credential", "Cred", 1))
		}, http.StatusForbidden},
		"a missing SignedHeaders": {func(r *http.Request) {
			r.Header.Set("Authorization", strings.Replace(r.Header.Get("Authorization"), "SignedHeaders", "Signed", 1))
		}, http.StatusForbidden},
		"a different service": {func(r *http.Request) {
			r.Header.Set("Authorization", strings.Replace(r.Header.Get("Authorization"), "/s3/", "/iam/", 1))
		}, http.StatusForbidden},
		"a signature of the wrong day": {func(r *http.Request) {
			r.Header.Set("Authorization", strings.Replace(r.Header.Get("Authorization"), "20260304", "20260303", 1))
		}, http.StatusForbidden},
	} {
		r := newRig(t)
		code, _ := r.signed(http.MethodPut, "/b/k", "", []byte("hello"), tc.spoil)
		if code != tc.want {
			t.Errorf("%s: %d, want %d", name, code, tc.want)
		}
		if _, ok := r.s.Object("k"); ok {
			t.Errorf("%s: an object was stored", name)
		}
	}
}

func TestTheWrongSecretIsRefused(t *testing.T) {
	r := newRig(t)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, r.srv.URL+"/b/k", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Amz-Content-Sha256", sigv4.EmptySHA256)
	sigv4.Signer{Creds: sigv4.Credentials{AccessKeyID: "AKIDFAKE", SecretAccessKey: "not-the-secret"}, Region: "us-east-1", Service: "s3"}.Sign(req, sigv4.EmptySHA256, r.clk.Now())
	if code, body := r.do(req); code != http.StatusForbidden || !strings.Contains(body, "SignatureDoesNotMatch") {
		t.Errorf("%d %s", code, body)
	}
}

func (r *rig) presigned(method, path string, headers map[string]string, payload string, expires time.Duration) *http.Request {
	r.t.Helper()
	req, err := http.NewRequestWithContext(r.t.Context(), method, r.srv.URL+path, http.NoBody)
	if err != nil {
		r.t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	sigv4.Signer{Creds: testCreds, Region: "us-east-1", Service: "s3"}.Presign(req, payload, r.clk.Now(), expires)
	return req
}

func TestPresignedRequests(t *testing.T) {
	r := newRig(t)
	body := []byte("0123456789")
	put := r.presigned(http.MethodPut, "/b/k", map[string]string{"Content-Length": "10", "X-Amz-Content-Sha256": sum(body)}, sum(body), time.Minute)
	put.Body, put.ContentLength = io.NopCloser(bytes.NewReader(body)), 10
	if code, b := r.do(put); code != http.StatusOK {
		t.Fatalf("presigned PUT: %d %s", code, b)
	}
	get := r.presigned(http.MethodGet, "/b/k", nil, "UNSIGNED-PAYLOAD", time.Minute)
	if code, b := r.do(get); code != http.StatusOK || b != "0123456789" {
		t.Fatalf("presigned GET: %d %s", code, b)
	}
	tampered := r.presigned(http.MethodGet, "/b/k", nil, "UNSIGNED-PAYLOAD", time.Minute)
	tampered.URL.Path = "/b/other"
	if code, _ := r.do(tampered); code != http.StatusForbidden {
		t.Errorf("a presigned URL for another key: %d", code)
	}
	badExpiry := r.presigned(http.MethodGet, "/b/k", nil, "UNSIGNED-PAYLOAD", time.Minute)
	badExpiry.URL.RawQuery = strings.Replace(badExpiry.URL.RawQuery, "X-Amz-Expires=60", "X-Amz-Expires=6000", 1)
	if code, _ := r.do(badExpiry); code != http.StatusForbidden {
		t.Errorf("a longer life written into the URL: %d", code)
	}
	noSig := r.presigned(http.MethodGet, "/b/k", nil, "UNSIGNED-PAYLOAD", time.Minute)
	noSig.URL.RawQuery = strings.Replace(noSig.URL.RawQuery, "X-Amz-Credential=AKIDFAKE", "X-Amz-Credential=AKIDOTHER", 1)
	if code, _ := r.do(noSig); code != http.StatusForbidden {
		t.Errorf("another access key in the URL: %d", code)
	}
	for name, mod := range map[string]func(*http.Request){
		"a bad expiry": func(q *http.Request) {
			q.URL.RawQuery = strings.Replace(q.URL.RawQuery, "X-Amz-Expires=60", "X-Amz-Expires=x", 1)
		},
		"a bad date": func(q *http.Request) {
			q.URL.RawQuery = strings.Replace(q.URL.RawQuery, "X-Amz-Date=2026", "X-Amz-Date=20x6", 1)
		},
	} {
		q := r.presigned(http.MethodGet, "/b/k", nil, "UNSIGNED-PAYLOAD", time.Minute)
		mod(q)
		if code, _ := r.do(q); code != http.StatusForbidden {
			t.Errorf("%s: %d", name, code)
		}
	}
	r.clk.Advance(2 * time.Minute)
	if code, b := r.do(r.presigned(http.MethodGet, "/b/k", nil, "UNSIGNED-PAYLOAD", time.Minute)); code != http.StatusOK {
		t.Errorf("a URL signed at the new time: %d %s", code, b)
	}
	stale := r.presigned(http.MethodGet, "/b/k", nil, "UNSIGNED-PAYLOAD", time.Minute)
	r.clk.Advance(2 * time.Minute)
	if code, _ := r.do(stale); code != http.StatusForbidden {
		t.Errorf("an expired URL: %d", code)
	}
}

func TestMultipartUploads(t *testing.T) {
	r := newRig(t)
	code, b := r.signed(http.MethodPost, "/b/m", "?uploads=", nil, nil)
	if code != http.StatusOK || !strings.Contains(b, "<UploadId>up/1+x=y</UploadId>") || r.s.OpenUploads() != 1 {
		t.Fatalf("create: %d %s", code, b)
	}
	q := "?partNumber=1&uploadId=up%2F1%2Bx%3Dy"
	if code, _ := r.signed(http.MethodPut, "/b/m", q, []byte("abc"), nil); code != http.StatusOK {
		t.Fatalf("part: %d", code)
	}
	if code, _ := r.signed(http.MethodPut, "/b/m", "?partNumber=0&uploadId=up%2F1%2Bx%3Dy", []byte("abc"), nil); code != http.StatusBadRequest {
		t.Errorf("part 0: %d", code)
	}
	if code, _ := r.signed(http.MethodPut, "/b/m", "?partNumber=1&uploadId=nope", []byte("abc"), nil); code != http.StatusNotFound {
		t.Errorf("an unknown upload: %d", code)
	}
	if code, b := r.signed(http.MethodGet, "/b/m", "?max-parts=1&part-number-marker=0&uploadId=up%2F1%2Bx%3Dy", nil, nil); code != http.StatusOK || !strings.Contains(b, "<Size>3</Size>") {
		t.Errorf("list: %d %s", code, b)
	}
	if code, _ := r.signed(http.MethodPost, "/b/m", "?uploadId=up%2F1%2Bx%3Dy", []byte("not xml"), nil); code != http.StatusBadRequest {
		t.Errorf("a bad completion document: %d", code)
	}
	if code, _ := r.signed(http.MethodDelete, "/b/m", "?uploadId=up%2F1%2Bx%3Dy", nil, nil); code != http.StatusNoContent {
		t.Errorf("abort: %d", code)
	}
	if code, _ := r.signed(http.MethodDelete, "/b/m", "?uploadId=up%2F1%2Bx%3Dy", nil, nil); code != http.StatusNotFound {
		t.Errorf("abort again: %d", code)
	}
}

func TestRangesAndDamage(t *testing.T) {
	r := newRig(t)
	r.checkRanges()
	if !r.s.Corrupt("r") || r.s.Corrupt("missing") {
		t.Error("Corrupt")
	}
	if got, _ := r.s.Object("r"); string(got) == "0123456789" {
		t.Error("the object was not damaged")
	}
	if len(r.s.WriteErrors()) != 0 {
		t.Errorf("write errors: %v", r.s.WriteErrors())
	}
}

func (r *rig) checkRanges() {
	r.signed(http.MethodPut, "/b/r", "", []byte("0123456789"), nil)
	for _, tc := range []struct {
		rng  string
		code int
		body string
	}{{"bytes=2-4", 206, "234"}, {"bytes=8-", 206, "89"}, {"bytes=8-100", 206, "89"}, {"bytes=10-", 416, ""}, {"bytes=5-2", 416, ""}, {"junk", 416, ""}, {"bytes=a-b", 416, ""}} {
		code, b := r.signed(http.MethodGet, "/b/r", "", nil, func(q *http.Request) {
			q.Header.Set("Range", tc.rng)
			sigv4.Signer{Creds: testCreds, Region: "us-east-1", Service: "s3"}.Sign(q, sigv4.EmptySHA256, r.clk.Now())
		})
		if code != tc.code || (tc.body != "" && b != tc.body) {
			r.t.Errorf("%s: %d %q", tc.rng, code, b)
		}
	}
}

func TestHookAnswersFirst(t *testing.T) {
	r := newRig(t)
	r.s.SetHook(func(w http.ResponseWriter, _ *http.Request) bool {
		w.WriteHeader(http.StatusTeapot)
		return true
	})
	if code, _ := r.signed(http.MethodGet, "/b/k", "", nil, nil); code != http.StatusTeapot {
		t.Errorf("hook: %d", code)
	}
}

func TestCompletionChecksTheParts(t *testing.T) {
	r := newRig(t)
	r.signed(http.MethodPost, "/b/m", "?uploads=", nil, nil)
	small := []byte("small part")
	r.signed(http.MethodPut, "/b/m", "?partNumber=1&uploadId=up%2F1%2Bx%3Dy", small, nil)
	r.signed(http.MethodPut, "/b/m", "?partNumber=2&uploadId=up%2F1%2Bx%3Dy", small, nil)
	doc := func(etag1 string) []byte {
		return []byte(`<CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>"` + etag1 + `"</ETag></Part><Part><PartNumber>2</PartNumber><ETag>"` + etag(small) + `"</ETag></Part></CompleteMultipartUpload>`)
	}
	if code, b := r.signed(http.MethodPost, "/b/m", "?uploadId=up%2F1%2Bx%3Dy", doc("wrong"), nil); code != http.StatusBadRequest || !strings.Contains(b, "InvalidPart") {
		t.Errorf("a wrong ETag: %d %s", code, b)
	}
	if code, b := r.signed(http.MethodPost, "/b/m", "?uploadId=up%2F1%2Bx%3Dy", doc(etag(small)), nil); code != http.StatusBadRequest || !strings.Contains(b, "EntityTooSmall") {
		t.Errorf("a small first part: %d %s", code, b)
	}
}

func TestAnUnsupportedChecksumAlgorithmAndAnUnknownRequestAreRefused(t *testing.T) {
	r := newRig(t)
	code, b := r.signed(http.MethodPost, "/b/m", "?uploads=", nil, func(req *http.Request) { req.Header.Set("X-Amz-Checksum-Algorithm", "CRC32") })
	if code != http.StatusBadRequest || !strings.Contains(b, "InvalidRequest") || r.s.OpenUploads() != 0 {
		t.Errorf("an algorithm the fake does not know: %d %s", code, b)
	}
	code, b = r.signed(http.MethodPost, "/b/m", "?uploads=", nil, func(req *http.Request) { req.Header.Set("X-Amz-Checksum-Algorithm", "sha256") })
	if code != http.StatusOK || r.s.OpenUploads() != 1 {
		t.Errorf("the algorithm the service names, in lower case: %d %s", code, b)
	}
	if code, b = r.signed(http.MethodPatch, "/b/m", "", nil, nil); code != http.StatusBadRequest || !strings.Contains(b, "NotImplemented") {
		t.Errorf("a method the fake does not serve: %d %s", code, b)
	}
	if errs := r.s.WriteErrors(); len(errs) != 0 {
		t.Errorf("answers that could not be written: %v", errs)
	}
}

func TestChecksumsAreHeldAsTheServiceHoldsThemAndListingsShowObjectsAndUploads(t *testing.T) {
	r := newRig(t)
	withAlg := func(req *http.Request) { req.Header.Set("X-Amz-Checksum-Algorithm", "SHA256") }
	if code, b := r.signed(http.MethodPost, "/b/p/one", "?uploads=", nil, withAlg); code != http.StatusOK {
		t.Fatalf("create: %d %s", code, b)
	}
	q := "?partNumber=1&uploadId=up%2F1%2Bx%3Dy"
	part := []byte("abc")
	h := sha256.Sum256(part)
	right := base64.StdEncoding.EncodeToString(h[:])
	wrong := base64.StdEncoding.EncodeToString(make([]byte, sha256.Size))
	withSum := func(s string) func(*http.Request) {
		return func(req *http.Request) { req.Header.Set("X-Amz-Checksum-Sha256", s) }
	}
	if code, b := r.signed(http.MethodPut, "/b/p/one", q, part, withSum(wrong)); code != http.StatusBadRequest || !strings.Contains(b, "BadDigest") {
		t.Errorf("a part with a wrong checksum: %d %s", code, b)
	}
	if code, _ := r.signed(http.MethodPut, "/b/p/one", q, part, withSum(right)); code != http.StatusOK {
		t.Fatalf("a part with the right checksum: %d", code)
	}
	missing := `<CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>"` + etag(part) + `"</ETag></Part></CompleteMultipartUpload>`
	if code, b := r.signed(http.MethodPost, "/b/p/one", "?uploadId=up%2F1%2Bx%3Dy", []byte(missing), nil); code != http.StatusBadRequest || !strings.Contains(b, "must include the checksum") {
		t.Errorf("a completion with no checksum for the part: %d %s", code, b)
	}
	r.checkListings(t, part, right)
}

// checkListings starts a second upload and looks at the listings of uploads and of objects, completing the first upload on the way.
func (r *rig) checkListings(t *testing.T, part []byte, right string) {
	t.Helper()
	if code, b := r.signed(http.MethodPost, "/b/p/two", "?uploads=", nil, nil); code != http.StatusOK {
		t.Fatalf("create the second: %d %s", code, b)
	}
	if code, b := r.signed(http.MethodGet, "/b", "?uploads=&prefix=p%2F&max-uploads=1", nil, nil); code != http.StatusOK || !strings.Contains(b, "<IsTruncated>true</IsTruncated>") || !strings.Contains(b, "p/one") {
		t.Errorf("a page of uploads: %d %s", code, b)
	}
	if code, b := r.signed(http.MethodGet, "/b", "?uploads=&prefix=p%2F&key-marker=p%2Fone&upload-id-marker=up%2F1%2Bx%3Dy", nil, nil); code != http.StatusOK || !strings.Contains(b, "p/two") || strings.Contains(b, "p/one") {
		t.Errorf("the page after the markers: %d %s", code, b)
	}
	full := fmt.Sprintf(`<CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>"%s"</ETag><ChecksumSHA256>%s</ChecksumSHA256></Part></CompleteMultipartUpload>`, etag(part), right)
	if code, b := r.signed(http.MethodPost, "/b/p/one", "?uploadId=up%2F1%2Bx%3Dy", []byte(full), nil); code != http.StatusOK {
		t.Fatalf("a completion with the checksum: %d %s", code, b)
	}
	if code, b := r.signed(http.MethodGet, "/b", "?list-type=2&prefix=p%2F&max-keys=5", nil, nil); code != http.StatusOK || !strings.Contains(b, "<Key>p/one</Key>") || !strings.Contains(b, "<Size>3</Size>") {
		t.Errorf("a listing of objects: %d %s", code, b)
	}
}
