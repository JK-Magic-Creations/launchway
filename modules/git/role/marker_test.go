package role

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// The marker is written once, whole and flushed (the file, then the directory), is read back as it was written, and is replaced
// only by the call that says so.
func TestTheMarkerIsWrittenOnceFlushedAndReplacedOnlyByName(t *testing.T) {
	s := newStorageWith(t)
	if b, ok, err := s.ReadMarker(); ok || err != nil || b != nil {
		t.Fatalf("a root with no marker: %q %v %v", b, ok, err)
	}
	var flushed []string
	s.syncer = func(rel string) error {
		flushed = append(flushed, rel)
		return nil
	}
	if err := s.WriteMarker([]byte("one")); err != nil {
		t.Fatal(err)
	}
	if len(flushed) != 2 || flushed[0] != markerFile+".tmp" || flushed[1] != "." {
		t.Errorf("flushed %v, want the file and then the root directory", flushed)
	}
	if b, ok, err := s.ReadMarker(); !ok || err != nil || string(b) != "one" {
		t.Errorf("read back: %q %v %v", b, ok, err)
	}
	if err := s.WriteMarker([]byte("two")); !errors.Is(err, ErrMarkerExists) {
		t.Errorf("a marker written over a marker: %v", err)
	}
	if err := s.ReplaceMarker([]byte("three")); err != nil {
		t.Fatal(err)
	}
	if b, _, err := s.ReadMarker(); err != nil || string(b) != "three" {
		t.Errorf("after the replacement: %q %v", b, err)
	}
}

// A marker that is empty or over its bound is refused, written either way.
func TestAMarkerThatIsEmptyOrOverItsBoundIsNotWritten(t *testing.T) {
	s := newStorageWith(t)
	if err := s.WriteMarker(nil); err == nil {
		t.Error("an empty marker was written")
	}
	if err := s.ReplaceMarker(make([]byte, markerMax+1)); err == nil {
		t.Error("a marker over the bound was written")
	}
}

// A marker that could not be flushed is not the marker: the root has none, so the claim is made again.
func TestAMarkerThatCouldNotBeFlushedIsNoMarker(t *testing.T) {
	s := newStorageWith(t)
	s.syncer = func(string) error { return errors.New("the disk refused the flush") }
	if err := s.WriteMarker([]byte("one")); err == nil {
		t.Fatal("a marker that was not flushed was reported written")
	}
	if _, ok, err := s.ReadMarker(); ok || err != nil {
		t.Errorf("the marker after a failed flush: %v %v", ok, err)
	}
}

// A marker longer than its bound is refused when it is read.
func TestAMarkerLongerThanItsBoundIsRefused(t *testing.T) {
	s := newStorageWith(t)
	if err := os.WriteFile(filepath.Join(s.root, markerFile), make([]byte, markerMax+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.ReadMarker(); err == nil {
		t.Error("an oversized marker was read")
	}
}

// A root is occupied when a repository is in it, however many empty directories stand beside it, and not when only the directories
// of its own layout, or the directory of an Organization with nothing in it, are.
func TestARootIsOccupiedWhenARepositoryIsInIt(t *testing.T) {
	s := newStorageWith(t)
	if got, err := s.Occupied(); err != nil || got {
		t.Fatalf("a new root: %v %v", got, err)
	}
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Occupied(); err != nil || !got {
		t.Fatalf("a root with a repository: %v %v", got, err)
	}
	if err := s.Remove(t.Context(), org, repo); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Occupied(); err != nil || got {
		t.Errorf("a root whose repository was moved aside: %v %v", got, err)
	}
	if err := os.MkdirAll(filepath.Join(s.root, "repositories", newID(t).String(), "ab"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Occupied(); err != nil || got {
		t.Errorf("a root with an empty directory of an Organization: %v %v", got, err)
	}
}

// The scan is bounded: a root with more empty directories than the bound before any repository is taken to be occupied, so the check
// never costs a walk of a million.
func TestTheScanOfAnOccupiedRootIsBounded(t *testing.T) {
	s := newStorageWith(t)
	for range occupiedScan + 1 {
		if err := os.Mkdir(filepath.Join(s.root, "repositories", newID(t).String()), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.Occupied(); err != nil || !got {
		t.Errorf("a root with more empty directories than the scan bound: %v %v", got, err)
	}
}
