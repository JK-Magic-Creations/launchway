package role

import (
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestARepositoryThatRedirectsGitToAnotherOneIsNotServedAndTheOtherIsNotChanged(t *testing.T) {
	h := newHarness(t)
	org, repo, victim := newID(t), newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	h.repository(org, victim, "main", policy{writers: people("alice")})
	// receive-pack looks for <repository>/.git before the repository itself, and follows a file there to the directory it names,
	// even when it is told where the repository is.
	writeFile(t, mustPath(t, h.storage, org, repo)+"/.git", "gitdir: "+mustPath(t, h.storage, org, victim)+"\n")
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "a", "a", "one")
	out, err := alice.run(work, "push", "origin", "main")
	if err == nil || !strings.Contains(out, "cannot be served") {
		t.Fatalf("a push to a repository that redirects Git was served: %v\n%s", err, out)
	}
	refs, err := h.client("").run(t.TempDir(), "--git-dir="+mustPath(t, h.storage, org, victim), "for-each-ref")
	if err != nil || refs != "" {
		t.Fatalf("the other repository was changed by a push to this one: %q (%v)", refs, err)
	}
}

func TestARequestThatWaitedForItsTurnIsNotServedFromARepositoryMadeAfterItWasDeleted(t *testing.T) {
	block := &blockingRunner{started: make(chan struct{}, 4), release: make(chan struct{})}
	h := newHarness(t, func(c *Config) { c.Limits.MaxConcurrent, c.Limits.MaxPerCaller, c.Limits.QueueWait = 1, 1, time.Minute })
	org, repo, other := newID(t), newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true, writers: people("alice")})
	h.repository(org, other, "main", policy{public: true})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "secret", "the first generation\n", "one")
	alice.must(work, "push", "--quiet", "origin", "main")
	block.inner = h.storage.git.runner
	h.storage.git.runner = block

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { // holds the only slot, on another repository
		defer wg.Done()
		h.raw(t, "GET", h.url(org, other)+"/info/refs?service=git-upload-pack", map[string]string{"Authorization": "Basic " + basic("u1")}, nil)
	}()
	<-block.started
	var status int
	var body string
	go func() { // waits for the slot, for the first generation of the repository
		defer wg.Done()
		status, _, body = h.raw(t, "GET", h.url(org, repo)+"/info/refs?service=git-upload-pack", map[string]string{"Authorization": "Basic " + basic("u2")}, nil)
	}()
	if err := h.srv.slots.waitUntilWaiting(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	// The repository is deleted and made again under the same ids, with other content. The key of a deleted repository stays reserved
	// until the requests that held it have given their leases back (Create answers ErrExists until then, by design), so the test waits for
	// that, on the group the waiting request holds, and does not guess how long it takes.
	h.storage.mu.Lock()
	group := h.storage.leases[repoKey{org, repo}]
	h.storage.mu.Unlock()
	if group == nil {
		t.Fatal("the waiting request holds no lease on the repository")
	}
	if err := h.storage.Delete(t.Context(), org, repo); err != nil {
		t.Fatal(err)
	}
	select {
	case <-group.drained:
	case <-t.Context().Done():
		t.Fatal("the waiting request never gave its lease back")
	}
	h.repository(org, repo, "second", policy{public: true})
	close(block.release)
	wg.Wait()
	if status != http.StatusNotFound || strings.Contains(body, "refs/heads") {
		t.Fatalf("a request that began before the delete was answered %d %q from the repository made after it", status, body)
	}
	for _, o := range h.rec.observed() {
		if o.Caller == "u2" && o.Outcome != OutcomeNotFound {
			t.Errorf("the request that waited was observed as %q, want not_found", o.Outcome)
		}
	}
	// A request made now is served, from the new repository.
	if status, _, body = h.raw(t, "GET", h.url(org, repo)+"/info/refs?service=git-upload-pack", nil, nil); status != http.StatusOK || !strings.Contains(body, "capabilities^{}") || strings.Contains(body, "refs/heads/main") {
		t.Fatalf("a request after the delete was answered %d %q", status, body)
	}
}

func TestAnotherDirectoryInThePlaceOfTheRepositoryWhileARequestWaitsIsNotServed(t *testing.T) {
	block := &blockingRunner{started: make(chan struct{}, 4), release: make(chan struct{})}
	h := newHarness(t, func(c *Config) { c.Limits.MaxConcurrent, c.Limits.MaxPerCaller, c.Limits.QueueWait = 1, 1, time.Minute })
	org, repo, other := newID(t), newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true})
	h.repository(org, other, "main", policy{public: true})
	block.inner = h.storage.git.runner
	h.storage.git.runner = block
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		h.raw(t, "GET", h.url(org, other)+"/info/refs?service=git-upload-pack", map[string]string{"Authorization": "Basic " + basic("u1")}, nil)
	}()
	<-block.started
	var status int
	go func() {
		defer wg.Done()
		status, _, _ = h.raw(t, "GET", h.url(org, repo)+"/info/refs?service=git-upload-pack", map[string]string{"Authorization": "Basic " + basic("u2")}, nil)
	}()
	if err := h.srv.slots.waitUntilWaiting(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	// Not by the server's Delete: by a move on the disk, which the server's own records of leases know nothing of.
	p := mustPath(t, h.storage, org, repo)
	if err := os.Rename(p, p+".old"); err != nil {
		t.Fatal(err)
	}
	makeRepository(t, h.storage, org, repo, "sha1")
	close(block.release)
	wg.Wait()
	if status != http.StatusInternalServerError {
		t.Fatalf("a request whose repository was replaced while it waited was answered %d, want 500", status)
	}
}
