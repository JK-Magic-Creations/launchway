package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// upload sends a file as the owner, with the digest given, or that of the bytes when digest is empty.
func upload(ctx context.Context, w *gitTokenWorld, query, digest string, body io.Reader, length int64) (int, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, w.base+"/v1/organizations/acme/git/repositories/payments/files"+query, body)
	if err != nil {
		return 0, "", err
	}
	req.ContentLength = length
	req.Header.Set("Authorization", "Bearer "+w.owner.Text)
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-Content-SHA256", digest)
	// The body is sent only when the server asks for it, so a byte the client has sent says the server has taken the upload.
	req.Header.Set("Expect", "100-continue")
	res, err := (&http.Client{Transport: &http.Transport{ExpectContinueTimeout: time.Minute, DisableKeepAlives: true}}).Do(req)
	if err != nil {
		return 0, "", err
	}
	raw, rerr := io.ReadAll(res.Body)
	return res.StatusCode, string(raw), errors.Join(rerr, res.Body.Close())
}

func uploadBytes(t *testing.T, w *gitTokenWorld, query string, content []byte) (int, string) {
	t.Helper()
	sum := sha256.Sum256(content)
	status, answer, err := upload(t.Context(), w, query, hex.EncodeToString(sum[:]), bytes.NewReader(content), int64(len(content)))
	if err != nil {
		t.Fatal(err)
	}
	return status, answer
}

// A file uploaded as its bytes is committed as it is; one that is there is replaced only when the caller says so, one whose bytes
// are not those of its digest is refused, and so is one larger than a call takes.
func TestAFileIsUploadedAsItsBytes(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "payments", gitmodule.Private)
	first, second := []byte{0, 0xff, 'a'}, []byte{0, 0xff, 'b'}
	if status, answer := uploadBytes(t, w, "?branch=main&path=docs/a.bin", first); status != http.StatusCreated {
		t.Fatalf("the upload: %d %s", status, answer)
	}
	if status, answer := uploadBytes(t, w, "?branch=main&path=docs/a.bin", second); status != http.StatusUnprocessableEntity {
		t.Errorf("a file that is there: %d %s", status, answer)
	}
	if status, answer := uploadBytes(t, w, "?branch=main&path=docs/a.bin&replace=true", second); status != http.StatusCreated {
		t.Errorf("replacing it: %d %s", status, answer)
	}
	other := sha256.Sum256(first)
	status, answer, err := upload(t.Context(), w, "?branch=main&path=b.bin", hex.EncodeToString(other[:]), bytes.NewReader(second), 3)
	if err != nil || status < 400 || status >= 500 {
		t.Errorf("bytes that are not those of the digest: %d %s %v", status, answer, err)
	}
	if status, answer := uploadBytes(t, w, "?branch=main&path=big.bin", make([]byte, 16<<20+1)); status != http.StatusRequestEntityTooLarge {
		t.Errorf("more than a call takes: %d %.200s", status, answer)
	}
	dir := t.TempDir()
	w.must(t, dir, w.owner.Text, "clone", "-q", w.url("acme", "payments"), "copy")
	root, err := os.OpenRoot(filepath.Join(dir, "copy"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cerr := root.Close(); cerr != nil {
			t.Error(cerr)
		}
	})
	got, err := root.ReadFile("docs/a.bin")
	if err != nil || !bytes.Equal(got, second) {
		t.Errorf("the bytes in a clone: %v %v", got, err)
	}
}

// The memory of uploads that run at once is bounded for each Organization: one that would pass it is told to try again, and it is
// taken once the others have ended.
func TestUploadsOfAnOrganizationAreHeldToTheirRoom(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "payments", gitmodule.Private)
	if status, answer := uploadBytes(t, w, "?branch=main&path=a", []byte("a")); status != http.StatusCreated {
		t.Fatalf("the upload: %d %s", status, answer)
	}
	ctx, cancel := context.WithCancel(t.Context())
	var writers []*io.PipeWriter
	done := make(chan struct{}, 3)
	for i := range 3 { // 16 MiB each, declared and not sent: all the room of the Organization
		r, pw := io.Pipe()
		writers = append(writers, pw)
		go func() {
			defer func() { done <- struct{}{} }()
			if status, answer, err := upload(ctx, w, fmt.Sprintf("?branch=main&path=held%d", i), hex.EncodeToString(make([]byte, 32)), r, 16<<20); err == nil {
				t.Errorf("a held upload ended by itself: %d %s", status, answer)
			}
		}()
		if _, err := pw.Write([]byte{0}); err != nil {
			t.Fatal(err)
		}
	}
	probe := func(want int) {
		t.Helper()
		var status int
		var answer string
		for i := range 100 {
			status, answer = uploadBytes(t, w, fmt.Sprintf("?branch=main&path=probe%d-%d", want, i), []byte("p"))
			if status == want {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("an upload: %d %s, want %d", status, answer, want)
	}
	probe(http.StatusServiceUnavailable)
	cancel()
	for _, pw := range writers {
		if err := pw.CloseWithError(errors.New("cut off")); err != nil {
			t.Error(err)
		}
	}
	for range 3 {
		<-done
	}
	probe(http.StatusCreated)
}
