package role

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"
)

// deadlineRunner notes how long each Git command was given, by its name.
type deadlineRunner struct {
	inner Runner
	mu    sync.Mutex
	given map[string]time.Duration
}

func (r *deadlineRunner) Run(ctx context.Context, p Process) error {
	name := ""
	if i := slices.Index(p.Args, "bundle"); i >= 0 && i+1 < len(p.Args) {
		name = "bundle " + p.Args[i+1]
	} else if slices.Contains(p.Args, "for-each-ref") {
		name = "for-each-ref"
	}
	if deadline, ok := ctx.Deadline(); ok && name != "" {
		r.mu.Lock()
		r.given[name] = machineClock{}.Until(deadline)
		r.mu.Unlock()
	}
	return r.inner.Run(ctx, p)
}

// A large repository takes longer than a listing of refs may: making its bundle, checking it and putting it back are given the whole
// time of a bundle, and only the reads keep the short one.
func TestTheBundleCommandsAreGivenTheTimeOfABundle(t *testing.T) {
	s := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "trunk"); err != nil {
		t.Fatal(err)
	}
	push(t, s, org, repo, "trunk", "a.txt")
	runner := &deadlineRunner{inner: s.git.runner, given: map[string]time.Duration{}}
	s.git.runner = runner
	dir, _ := openBundleDir(t)
	e, err := s.Bundle(t.Context(), org, repo, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Delete(t.Context(), org, repo); err != nil {
		t.Fatal(err)
	}
	if err = s.RestoreBundle(t.Context(), e, dir.Name()+"/"+e.File); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"bundle create", "bundle verify", "bundle unbundle"} {
		if got := runner.given[name]; got <= bundleTimeout-time.Minute || got > bundleTimeout {
			t.Errorf("%s was given %s, want the %s of a bundle", name, got, bundleTimeout)
		}
	}
	if got := runner.given["for-each-ref"]; got <= 0 || got > readTimeout {
		t.Errorf("for-each-ref was given %s, want at most %s", got, readTimeout)
	}
}
