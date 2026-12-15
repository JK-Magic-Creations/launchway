package role

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// pauseBeforeOpen stops after the lease's last verification and before the real runner starts Git.
type pauseBeforeOpen struct {
	inner   Runner
	started chan struct{}
	release chan struct{}
}

func (r *pauseBeforeOpen) Run(ctx context.Context, p Process) error {
	if strings.Contains(strings.Join(p.Args, " "), "--advertise-refs") {
		r.started <- struct{}{}
		<-r.release // Deliberately ignore cancellation: this is the window between verification and process start.
	}
	return r.inner.Run(ctx, p)
}

func TestADeleteTimeoutDoesNotLetANewGenerationOpenBehindAPausedRunner(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true})
	paused := &pauseBeforeOpen{inner: h.storage.git.runner, started: make(chan struct{}, 1), release: make(chan struct{})}
	h.storage.git.runner = paused
	requestDone := make(chan struct{})
	go func() {
		defer close(requestDone)
		h.raw(t, "GET", h.url(org, repo)+"/info/refs?service=git-upload-pack", nil, nil)
	}()
	<-paused.started
	// The request has passed its final check, but its runner has not opened the repository. Delete gives up waiting for it.
	deleteCtx, cancelDelete := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancelDelete()
	if err := h.storage.Delete(deleteCtx, org, repo); err != nil {
		t.Fatal(err)
	}
	createErr := h.storage.Create(t.Context(), org, repo, "second")
	close(paused.release)
	select {
	case <-requestDone:
	case <-t.Context().Done():
		t.Fatal("the paused request did not end")
	}
	if !errors.Is(createErr, ErrExists) {
		t.Fatalf("Create while the retired runner was still starting gave %v, want ErrExists until it drains", createErr)
	}
	if err := h.storage.Create(t.Context(), org, repo, "second"); err != nil {
		t.Fatalf("the ids stayed reserved after the retired runner drained: %v", err)
	}
}

func TestAGitFallbackCandidateBesideTheRepositoryIsRefused(t *testing.T) {
	s := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(mustPath(t, s, org, repo)+".git", 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Exists(org, repo); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("a receive-pack suffix candidate beside the repository gave %v, want ErrUnsafe", err)
	}
}
