package s3

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store/storetest"
)

// send makes the request a holder of a signed URL would: the method, the URL and the headers it was told to send, with a body.
func (w *world) send(t *testing.T, p store.Presigned, body []byte, extra map[string]string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), p.Method, p.URL, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(body) == 0 {
		req.Body = http.NoBody
	}
	for k, v := range p.Headers {
		if !strings.EqualFold(k, "Content-Length") {
			req.Header.Set(k, v)
		}
	}
	if p.Method == http.MethodPut {
		req.ContentLength = int64(len(body))
	}
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	resp, err := w.http.Do(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(resp.Body)
	if err = errors.Join(err, resp.Body.Close()); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(b)
}

func (w *world) presign(t *testing.T, req store.PresignRequest) store.Presigned {
	t.Helper()
	req.At = w.clk.Now()
	if req.Expires == 0 {
		req.Expires = 5 * time.Minute
	}
	p, err := w.store.Presign(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPresignedPutAndGet(t *testing.T) {
	w := newWorld(t, "pre", false)
	data := storetest.Random(t, 9000)
	put := w.presign(t, store.PresignRequest{Op: store.PutObject, Key: "o/k/ab/obj", Size: 9000, SHA256: storetest.Digest(data)})
	if code, body := w.send(t, put, data, nil); code != http.StatusOK {
		t.Fatalf("the presigned PUT: %d %s", code, body)
	}
	if got := storetest.ReadAll(t.Context(), t, w.store, "o/k/ab/obj", 0, -1); !bytes.Equal(got, data) {
		t.Fatal("the object is not what was put through the URL")
	}
	get := w.presign(t, store.PresignRequest{Op: store.GetObject, Key: "o/k/ab/obj"})
	if code, body := w.send(t, get, nil, nil); code != http.StatusOK || body != string(data) {
		t.Fatalf("the presigned GET: %d, %d bytes", code, len(body))
	}
	if code, body := w.send(t, get, nil, map[string]string{"Range": "bytes=10-19"}); code != http.StatusPartialContent || body != string(data[10:20]) {
		t.Fatalf("the presigned GET with a range: %d, %q", code, body)
	}
}

// A signed URL is for those bytes and no others: not another body, not another length, not another key, not another method,
// not another part, and not after it expired.
func TestPresignedURLIsScopedToOneThing(t *testing.T) {
	w := newWorld(t, "", false)
	data := storetest.Random(t, 500)
	put := w.presign(t, store.PresignRequest{Op: store.PutObject, Key: "o/k/ab/obj", Size: 500, SHA256: storetest.Digest(data)})

	other := storetest.Random(t, 500)
	if code, _ := w.send(t, put, other, nil); code != http.StatusBadRequest {
		t.Errorf("other bytes of the same length: %d, want a refusal for the digest", code)
	}
	if code, _ := w.send(t, put, data[:499], nil); code == http.StatusOK {
		t.Error("a shorter body was accepted")
	}
	if code, _ := w.send(t, put, data, map[string]string{"X-Amz-Content-Sha256": storetest.Digest(other)}); code < http.StatusBadRequest {
		t.Errorf("another signed digest: %d", code)
	}
	tampered := put
	tampered.URL = strings.Replace(put.URL, "/o/k/ab/obj", "/o/k/ab/other", 1)
	if code, _ := w.send(t, tampered, data, nil); code != http.StatusForbidden {
		t.Errorf("another key: %d", code)
	}
	wrongMethod := put
	wrongMethod.Method = http.MethodDelete
	if code, _ := w.send(t, wrongMethod, nil, nil); code < http.StatusBadRequest {
		t.Errorf("another method: %d", code)
	}
	w.clk.Advance(6 * time.Minute)
	if code, _ := w.send(t, put, data, nil); code != http.StatusForbidden {
		t.Errorf("an expired URL: %d", code)
	}
	if _, err := w.store.Stat(t.Context(), "o/k/ab/obj"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a refused write left an object: %v", err)
	}
}

func TestPresignedPartsOfAMultipartUpload(t *testing.T) {
	w := newWorld(t, "", false)
	ctx := t.Context()
	key := "o/k/ab/big"
	id, err := w.store.CreateUpload(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	a, b := storetest.Random(t, store.MinPartSize), storetest.Random(t, 777)
	var parts []store.Part
	for i, data := range [][]byte{a, b} {
		p := w.presign(t, store.PresignRequest{Op: store.PutPart, Key: key, UploadID: id, Part: i + 1, Size: int64(len(data)), SHA256: storetest.Digest(data)})
		if code, body := w.send(t, p, data, nil); code != http.StatusOK {
			t.Fatalf("part %d: %d %s", i+1, code, body)
		}
	}
	listed, err := w.store.ListParts(ctx, key, id)
	if err != nil || len(listed) != 2 {
		t.Fatalf("ListParts: %v, %v", listed, err)
	}
	for _, p := range listed {
		parts = append(parts, store.Part{Number: p.Number, ETag: p.ETag})
	}
	// A URL for part 2 cannot write part 1.
	p2 := w.presign(t, store.PresignRequest{Op: store.PutPart, Key: key, UploadID: id, Part: 2, Size: 777, SHA256: storetest.Digest(b)})
	swapped := p2
	swapped.URL = strings.Replace(p2.URL, "partNumber=2", "partNumber=1", 1)
	if code, _ := w.send(t, swapped, b, nil); code != http.StatusForbidden {
		t.Errorf("another part number: %d", code)
	}
	if err := w.store.CompleteUpload(ctx, key, id, parts); err != nil {
		t.Fatal(err)
	}
	if size, err := w.store.Stat(ctx, key); err != nil || size != int64(len(a)+len(b)) {
		t.Errorf("the object: %d, %v", size, err)
	}
}

func TestPresignRefusesWhatIsNotOneObject(t *testing.T) {
	w := newWorld(t, "", false)
	at, d := w.clk.Now(), time.Minute
	sum := storetest.Digest([]byte("x"))
	for name, req := range map[string]store.PresignRequest{
		"a listing":       {Op: "list", Key: "a/b", Expires: d, At: at},
		"no operation":    {Key: "a/b", Expires: d, At: at},
		"a prefix":        {Op: store.GetObject, Key: "a/", Expires: d, At: at},
		"a traversal":     {Op: store.GetObject, Key: "a/../b", Expires: d, At: at},
		"no key":          {Op: store.GetObject, Expires: d, At: at},
		"no expiry":       {Op: store.GetObject, Key: "a/b", At: at},
		"eight days":      {Op: store.GetObject, Key: "a/b", Expires: 8 * 24 * time.Hour, At: at},
		"no digest":       {Op: store.PutObject, Key: "a/b", Size: 1, Expires: d, At: at},
		"a negative size": {Op: store.PutObject, Key: "a/b", Size: -1, SHA256: sum, Expires: d, At: at},
		"part zero":       {Op: store.PutPart, Key: "a/b", UploadID: "u", Part: 0, Size: 1, SHA256: sum, Expires: d, At: at},
		"no upload":       {Op: store.PutPart, Key: "a/b", Part: 1, Size: 1, SHA256: sum, Expires: d, At: at},
	} {
		if _, err := w.store.Presign(t.Context(), req); err == nil {
			t.Errorf("%s: a URL was made", name)
		}
	}
}

func TestPresignedHeadersSayWhatToSend(t *testing.T) {
	w := newWorld(t, "", false)
	p := w.presign(t, store.PresignRequest{Op: store.PutObject, Key: "a/b", Size: 12, SHA256: storetest.Digest([]byte("x"))})
	if p.Method != http.MethodPut || p.Headers["Content-Length"] != strconv.Itoa(12) || p.Headers["X-Amz-Content-Sha256"] != storetest.Digest([]byte("x")) {
		t.Errorf("headers: %v", p.Headers)
	}
	if !p.ExpiresAt.Equal(w.clk.Now().Add(5 * time.Minute)) {
		t.Errorf("expires at %v", p.ExpiresAt)
	}
}

// A signed URL never lives longer than the keys that signed it.
func TestASignedURLEndsWithItsKeys(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	client, err := httpclient.New(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	st, err := New(Config{Endpoint: "https://s3.example.test", Bucket: "bucket", Client: client, Clock: clock.NewFake(at),
		Source: func(context.Context) (Credentials, error) {
			return Credentials{AccessKeyID: "id", SecretAccessKey: "secret", SessionToken: "token", Expires: at.Add(10 * time.Minute)}, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	signed, err := st.Presign(t.Context(), store.PresignRequest{Op: store.GetObject, Key: "o/k", Expires: time.Hour, At: at})
	if err != nil || !signed.ExpiresAt.Equal(at.Add(10*time.Minute)) || !strings.Contains(signed.URL, "X-Amz-Expires=600&") {
		t.Errorf("signed %s until %s, %v", signed.URL, signed.ExpiresAt, err)
	}
}
