package role

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

// repositoriesOf counts the repository directories under one Organization's directory, looking at the disk and nothing else.
func repositoriesOf(t *testing.T, s *Storage, org uuid.UUID) int {
	t.Helper()
	shards, err := os.ReadDir(filepath.Join(s.root, "repositories", org.String()))
	if errors.Is(err, os.ErrNotExist) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, shard := range shards {
		entries, err := os.ReadDir(filepath.Join(s.root, "repositories", org.String(), shard.Name()))
		if err != nil {
			t.Fatal(err)
		}
		n += len(entries)
	}
	return n
}

func TestEnsureMakesARepositoryOnceAndAnExistingOneIsTheAnswer(t *testing.T) {
	s := newStorage(t)
	org, repo := newID(t), newID(t)
	for i := range 3 {
		if err := s.Ensure(t.Context(), org, repo, "trunk"); err != nil {
			t.Fatalf("ensure %d: %v", i, err)
		}
	}
	if ok, err := s.Exists(org, repo); err != nil || !ok {
		t.Fatalf("after ensure: %v, %v", ok, err)
	}
	if n := repositoriesOf(t, s, org); n != 1 {
		t.Errorf("%d repositories on disk, want 1", n)
	}
	// A repository that is not as the server made it is never taken for the answer.
	bad := newID(t)
	makeRepository(t, s, org, bad, "sha1")
	p := mustPath(t, s, org, bad)
	if err := os.WriteFile(filepath.Join(p, "config"), []byte("[core]\n\thooksPath = /tmp\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Ensure(t.Context(), org, bad, "main"); !errors.Is(err, ErrUnsafe) {
		t.Errorf("an unsafe repository: %v", err)
	}
}

func TestRemoveDeletesARepositoryAndRepeatingIsQuiet(t *testing.T) {
	s := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := s.Remove(t.Context(), org, repo); err != nil {
		t.Errorf("remove of what was never there: %v", err)
	}
	if err := s.Ensure(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if err := s.Remove(t.Context(), org, repo); err != nil {
			t.Fatalf("remove %d: %v", i, err)
		}
	}
	if n := repositoriesOf(t, s, org); n != 0 {
		t.Errorf("%d repositories left on disk", n)
	}
	if entries := removedEntries(t, s); len(entries) != 1 {
		t.Errorf(".removed holds %v, want the one repository, kept once however often it is removed", entries)
	}
}

// One Organization's repositories go in bounded steps, and another
// Organization's directory is not touched.
func TestRemoveOrganizationRemovesOnlyThatOrganizationInBoundedSteps(t *testing.T) {
	s := newStorage(t)
	org, other := newID(t), newID(t)
	for range 7 {
		// All of one shard, so the limit is held inside a directory and not only between them.
		repo := newID(t)
		repo[15] = 0xaa
		if err := s.Ensure(t.Context(), org, repo, "main"); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := s.Ensure(t.Context(), other, newID(t), "main"); err != nil {
			t.Fatal(err)
		}
	}
	steps := 0
	for done := false; !done; steps++ {
		if steps > 20 {
			t.Fatal("the erasure does not end")
		}
		var err error
		if done, err = s.RemoveOrganization(t.Context(), org, 3); err != nil {
			t.Fatal(err)
		}
		if removed := 7 - repositoriesOf(t, s, org); !done && removed != 3*(steps+1) {
			t.Fatalf("step %d removed %d repositories in all, want %d with a limit of 3 a step", steps, removed, 3*(steps+1))
		}
	}
	if steps < 3 {
		t.Errorf("one call removed 8 entries with a limit of 3: %d steps", steps)
	}
	if _, err := os.Stat(filepath.Join(s.root, "repositories", org.String())); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the Organization's directory is still there: %v", err)
	}
	if n := repositoriesOf(t, s, other); n != 2 {
		t.Errorf("the other Organization has %d repositories, want 2", n)
	}
	if done, err := s.RemoveOrganization(t.Context(), org, 3); err != nil || !done {
		t.Errorf("a second erasure: %v, %v", done, err)
	}
}

func TestRemoveOrganizationRefusesWhatCouldReachOutside(t *testing.T) {
	s := newStorage(t)
	if _, err := s.RemoveOrganization(t.Context(), uuid.Nil, 3); !errors.Is(err, ErrNotFound) {
		t.Errorf("the zero id: %v", err)
	}
	if _, err := s.RemoveOrganization(t.Context(), newID(t), 0); err == nil {
		t.Error("a limit of zero")
	}
}

// What the server did not make under an Organization's directory goes with it, and a link in it is removed, not followed.
func TestRemoveOrganizationRemovesWhatTheServerDidNotMakeAndFollowsNoLink(t *testing.T) {
	s := newStorage(t)
	org := newID(t)
	outside := t.TempDir()
	keep := filepath.Join(outside, "keep")
	if err := os.WriteFile(keep, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	shard := filepath.Join(s.root, "repositories", org.String(), "zz")
	if err := os.MkdirAll(filepath.Join(shard, "junk", "deep"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(shard, "link")); err != nil {
		t.Fatal(err)
	}
	if done, err := s.RemoveOrganization(t.Context(), org, 10); err != nil || !done {
		t.Fatalf("the erasure: %v, %v", done, err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("a file outside the storage was reached through a link: %v", err)
	}
}

// SetHead makes HEAD name another branch, one that is not there yet included, and Head says which it names. A name that is no branch's, and a
// repository that is not there, are refused and change nothing.
func TestTheHeadOfARepositoryIsSetToAnotherBranch(t *testing.T) {
	s, org, repo := newStorage(t), newID(t), newID(t)
	if err := s.Ensure(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHead(t.Context(), org, repo, "release/1"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "a..b", "-x y", "a\nb"} {
		if err := s.SetHead(t.Context(), org, repo, bad); err == nil {
			t.Errorf("HEAD was set to %q", bad)
		}
	}
	if head, err := s.Head(org, repo); err != nil || head != "release/1" {
		t.Errorf("HEAD names %q: %v", head, err)
	}
	if err := s.SetHead(t.Context(), org, newID(t), "main"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a repository that is not there: %v", err)
	}
	if ok, err := s.Exists(org, repo); err != nil || !ok {
		t.Errorf("the repository serves after it: %v %v", ok, err)
	}
}
