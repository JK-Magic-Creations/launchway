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
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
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
	client, err := waiting()
	if err != nil {
		return 0, "", err
	}
	res, err := client.Do(ctx, req)
	if err != nil {
		return 0, "", err
	}
	raw, rerr := io.ReadAll(res.Body)
	return res.StatusCode, string(raw), errors.Join(rerr, res.Body.Close())
}

// waiting is a client that holds a body back until the server asks for it: without a time to wait the transport sends it at once,
// and a test that has sent a byte would not know that the server has taken the upload.
func waiting() (*httpclient.Client, error) {
	return httpclient.New(30*time.Second, httpclient.WithAllowedRange(httpclient.Range{Name: "loopback", Prefix: netip.MustParsePrefix("127.0.0.0/8")}),
		httpclient.WithExpectContinue(time.Minute))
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
	done := make(chan struct{}, 2)
	for i := range 2 { // 16 MiB each, declared and not sent: all the room of the Organization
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
		i := 0
		eventually(t, fmt.Sprintf("an upload answered %d", want), func() bool {
			i++
			status, _ := uploadBytes(t, w, fmt.Sprintf("?branch=main&path=probe%d-%d", want, i), []byte("p"))
			return status == want
		})
	}
	probe(http.StatusServiceUnavailable)
	cancel()
	for _, pw := range writers {
		if err := pw.CloseWithError(errors.New("cut off")); err != nil {
			t.Error(err)
		}
	}
	for range 2 {
		<-done
	}
	probe(http.StatusCreated)
}

// An upload of an exact number of the pieces it is read in is answered however long Git then takes: the time each piece had to
// arrive ends with the body, and does not end the request while the commit is made.
func TestAnUploadOfAnExactNumberOfPiecesWaitsForASlowGit(t *testing.T) {
	dir := t.TempDir()
	slow := filepath.Join(dir, "git")
	script := "#!/bin/sh\ncase \"$*\" in *receive-pack*) /bin/sleep 12 ;; esac\nexec " + testlib.NeedTool(t, "git") + " \"$@\"\n"
	writeProgram(t, dir, "git", script)
	w := newGitTokenWorldWith(t, publicGitURL, "-git-binary", slow)
	w.repository(t, "payments", gitmodule.Private)
	if status, answer := uploadBytes(t, w, "?branch=main&path=a", make([]byte, 1<<20)); status != http.StatusCreated {
		t.Fatalf("one MiB with a slow Git: %d %s", status, answer)
	}
}

// The room of uploads is held to its bound with many callers at once, who are told to try again, and comes back after an upload
// that was refused, one that stopped being sent and the many.
func TestTheRoomOfUploadsComesBack(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "payments", gitmodule.Private)
	large := make([]byte, 16<<20)
	wrong := hex.EncodeToString(make([]byte, 32))
	for range 3 { // one more than the Organization's room takes at once
		status, answer, err := upload(t.Context(), w, "?branch=main&path=wrong", wrong, bytes.NewReader(large), int64(len(large)))
		if err != nil || status != http.StatusBadRequest {
			t.Fatalf("bytes that are not those of the digest: %d %s %v", status, answer, err)
		}
	}
	r, pw := io.Pipe()
	go func() {
		if _, err := pw.Write([]byte{0}); err != nil {
			t.Log("the stalled upload was not read:", err)
		}
	}()
	status, answer, err := upload(t.Context(), w, "?branch=main&path=stalled", wrong, r, int64(len(large)))
	if err == nil && status != http.StatusRequestTimeout {
		t.Errorf("a sender who stops: %d %s", status, answer)
	}
	if cerr := pw.Close(); cerr != nil {
		t.Error(cerr)
	}
	manyAtOnce(t, w, large)
	for i := range 3 {
		if status, answer := uploadBytes(t, w, fmt.Sprintf("?branch=main&path=after%d&replace=true", i), large[:len(large)-i-1]); status != http.StatusCreated {
			t.Errorf("an upload afterwards: %d %s", status, answer)
		}
	}
}

// manyAtOnce sends more uploads at once than there is room for: each is taken or told to try again.
func manyAtOnce(t *testing.T, w *gitTokenWorld, large []byte) {
	t.Helper()
	const callers = 16
	answers := make(chan int, callers)
	sum := sha256.Sum256(large)
	for i := range callers {
		go func() {
			status, _, err := upload(t.Context(), w, fmt.Sprintf("?branch=main&path=many%d", i), hex.EncodeToString(sum[:]), bytes.NewReader(large), int64(len(large)))
			if err != nil {
				status = 0 // refused before the body was asked for, and the connection closed
			}
			answers <- status
		}()
	}
	made := 0
	for range callers {
		switch status := <-answers; status {
		case http.StatusCreated:
			made++
		case 0, http.StatusConflict, http.StatusServiceUnavailable, http.StatusTooManyRequests:
		default:
			t.Errorf("a caller was answered %d", status)
		}
	}
	if made == 0 {
		t.Error("none of the callers was taken")
	}
}

// writeProgram writes a program of the test's own into a folder.
func writeProgram(t *testing.T, dir, name, script string) {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = errors.Join(root.WriteFile(name, []byte(script), 0o700), root.Close()); err != nil {
		t.Fatal(err)
	}
}
