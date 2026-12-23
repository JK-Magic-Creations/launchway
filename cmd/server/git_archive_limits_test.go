package main

import (
	"context"
	"crypto/rand"
	"io"
	"net/http"
	"testing"

	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// getArchive asks for the archive of a ref and returns the answer with its body still to be read.
func getArchive(ctx context.Context, t *testing.T, w *gitTokenWorld, method string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, method, w.base+"/v1/organizations/acme/git/repositories/payments/archive?format=tar.gz", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+w.owner.Text)
	res, err := w.client.Do(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func finish(t *testing.T, res *http.Response) {
	t.Helper()
	if _, err := io.Copy(io.Discard, res.Body); err != nil {
		t.Log(err)
	}
	if err := res.Body.Close(); err != nil {
		t.Log(err)
	}
}

// Files past the limit make no archive and a refusal that says so, not a failure of the server.
func TestAnArchivePastItsLimitIsRefused(t *testing.T) {
	w := gitTokenWorldWired(t, publicGitURL, wiring{}, "-git-max-archive-mib", "1")
	w.repository(t, "payments", gitmodule.Private)
	dir, _ := w.local(t)
	p := &pushing{t: t, w: w, dir: dir, url: w.url("acme", "payments")}
	noise := make([]byte, 2<<20)
	if _, err := rand.Read(noise); err != nil {
		t.Fatal(err)
	}
	p.add("noise.bin", string(noise))
	p.push("main")
	res := getArchive(t.Context(), t, w, http.MethodGet)
	defer finish(t, res)
	if res.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("an archive past the limit: %d", res.StatusCode)
	}
}

// A download that is slow, or given up, holds the one place its Organization has for archives and no other: reads are answered
// beside it, a second archive is told to try again, and the place is free once the download is closed. A HEAD is not taken.
func TestASlowArchiveKeepsNoReadWaiting(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "payments", gitmodule.Private)
	dir, _ := w.local(t)
	p := &pushing{t: t, w: w, dir: dir, url: w.url("acme", "payments")}
	noise := make([]byte, 24<<20)
	if _, err := rand.Read(noise); err != nil {
		t.Fatal(err)
	}
	p.add("noise.bin", string(noise))
	p.push("main")
	ctx, cancel := context.WithCancel(t.Context())
	slow := getArchive(ctx, t, w, http.MethodGet) // its body is not read
	if slow.StatusCode != http.StatusOK || slow.Header.Get("Accept-Ranges") != "" {
		t.Fatalf("the archive: %d %v", slow.StatusCode, slow.Header)
	}
	head := getArchive(t.Context(), t, w, http.MethodHead)
	finish(t, head)
	if head.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("a HEAD, which would make an archive nobody takes: %d", head.StatusCode)
	}
	second := getArchive(t.Context(), t, w, http.MethodGet)
	finish(t, second)
	if second.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("a second archive: %d", second.StatusCode)
	}
	for range 8 {
		if status, body := w.api(t, http.MethodGet, "/repositories/payments/commits", ""); status != http.StatusOK {
			t.Fatalf("a read beside a slow download: %d %v", status, body)
		}
	}
	cancel()
	finish(t, slow)
	free := func() bool {
		res := getArchive(t.Context(), t, w, http.MethodGet)
		defer finish(t, res)
		return res.StatusCode == http.StatusOK
	}
	eventually(t, "the place of the download that was given up is free", free)
}
