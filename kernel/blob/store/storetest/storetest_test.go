package storetest

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store/filesystem"
)

// The suite passes against a store that is right, which is how it is known to ask for the right things; the stores' own tests
// show it fails for the wrong ones.
func TestSuitePassesForTheFilesystemStore(t *testing.T) {
	s, err := filesystem.New(filepath.Join(t.TempDir(), "s"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	Run(t.Context(), t, s, Options{RefusesOverwrite: true})
}

func TestHelpers(t *testing.T) {
	if Digest(nil) != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
		t.Error("the digest of nothing")
	}
	if len(Random(t, 33)) != 33 {
		t.Error("Random")
	}
	s, err := filesystem.New(filepath.Join(t.TempDir(), "s"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	data := Random(t, 2*store.MinPartSize+5)
	if err := Upload(t.Context(), s, "a/b", data); err != nil {
		t.Fatal(err)
	}
	if got := ReadAll(t.Context(), t, s, "a/b", 0, -1); Digest(got) != Digest(data) {
		t.Error("what was uploaded is not what is there")
	}
	if err := Upload(t.Context(), s, "../bad", data); err == nil || errors.Is(err, store.ErrNotFound) {
		t.Errorf("an upload to a bad key: %v", err)
	}
}

// strict is a store that refuses a small part before the last, as an object store does, to show the suite asks for that.
type strict struct{ *filesystem.Store }

func (s strict) CompleteUpload(ctx context.Context, key, uploadID string, parts []store.Part) error {
	listed, err := s.ListParts(ctx, key, uploadID)
	if errors.Is(err, store.ErrNotFound) {
		return s.Store.CompleteUpload(ctx, key, uploadID, parts) // completed before: the upload is gone
	}
	if err != nil {
		return err
	}
	for i, p := range listed {
		if i < len(listed)-1 && p.Size < store.MinPartSize {
			return store.ErrPartTooSmall
		}
	}
	return s.Store.CompleteUpload(ctx, key, uploadID, parts)
}

func TestSuiteChecksTheMinimumPartSizeWhenTheStoreEnforcesIt(t *testing.T) {
	s, err := filesystem.New(filepath.Join(t.TempDir(), "s"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	Run(t.Context(), t, strict{s}, Options{EnforcesMinPart: true, RefusesOverwrite: true})
}
