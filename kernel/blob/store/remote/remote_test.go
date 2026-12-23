package remote_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store/remote"
)

func TestTheAdapterNeverCarriesBytes(t *testing.T) {
	ctx := t.Context()
	s := remote.New(remote.NewFake("agent"))
	if _, err := s.Open(ctx, "a/b", 0, -1); !errors.Is(err, store.ErrDirectOnly) {
		t.Errorf("Open: %v", err)
	}
	if err := s.Put(ctx, "a/b", strings.NewReader("x"), 1, strings.Repeat("0", 64)); !errors.Is(err, store.ErrDirectOnly) {
		t.Errorf("Put: %v", err)
	}
	if _, err := s.UploadPart(ctx, "a/b", "u", 1, strings.NewReader("x"), 1, strings.Repeat("0", 64)); !errors.Is(err, store.ErrDirectOnly) {
		t.Errorf("UploadPart: %v", err)
	}
	if err := s.Check(ctx); err != nil || s.Kind() != "agent" {
		t.Errorf("Check %v, Kind %q", err, s.Kind())
	}
}

func TestAnUploadLandsAndCompletes(t *testing.T) {
	ctx := t.Context()
	f := remote.NewFake("external")
	s := remote.New(f)
	id, err := s.CreateUpload(ctx, "o/k")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Land(id, 1, 10, ""); err != nil {
		t.Fatal(err)
	}
	if err = f.Land(id, 2, 5, ""); err != nil {
		t.Fatal(err)
	}
	parts, err := s.ListParts(ctx, "o/k", id)
	if err != nil || len(parts) != 2 || parts[0].Number != 1 || parts[1].Size != 5 {
		t.Fatalf("parts %+v, %v", parts, err)
	}
	if err = s.CompleteUpload(ctx, "o/k", id, []store.Part{{Number: 1, ETag: "wrong"}}); err == nil {
		t.Error("completed with another ETag")
	}
	if err = s.CompleteUpload(ctx, "o/k", id, parts); err != nil {
		t.Fatal(err)
	}
	if err = s.CompleteUpload(ctx, "o/k", id, parts); err != nil {
		t.Errorf("a second completion: %v", err)
	}
	if size, serr := s.Stat(ctx, "o/k"); serr != nil || size != 15 {
		t.Errorf("Stat %d, %v", size, serr)
	}
	deleted(t, s, f)
}

// deleted checks that an object is gone after Delete, and that Stat says so.
func deleted(t *testing.T, s store.Remote, f *remote.Fake) {
	t.Helper()
	ctx := t.Context()
	if err := s.Delete(ctx, "o/k"); err != nil || f.Objects() != 0 {
		t.Errorf("Delete: %v, %d left", err, f.Objects())
	}
	if _, err := s.Stat(ctx, "o/k"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Stat after Delete: %v", err)
	}
}

func TestAnAbortedOrUnknownUploadAndTheSignedInstruction(t *testing.T) {
	ctx := t.Context()
	f := remote.NewFake("agent")
	s := remote.New(f)
	id, err := s.CreateUpload(ctx, "o/k")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.AbortUpload(ctx, "o/k", id); err != nil {
		t.Fatal(err)
	}
	if err = f.Land(id, 1, 1, ""); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("landing in an aborted upload: %v", err)
	}
	if _, err = s.ListParts(ctx, "o/k", id); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("listing an aborted upload: %v", err)
	}
	if err = s.CompleteUpload(ctx, "o/k", id, []store.Part{{Number: 1, ETag: "e"}}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("completing an aborted upload: %v", err)
	}
	if _, err = s.CreateUpload(ctx, "../x"); err == nil {
		t.Error("a bad key was accepted")
	}
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	p, err := s.Presign(t.Context(), store.PresignRequest{Op: store.GetObject, Key: "o/k", Expires: time.Minute, At: at})
	if err != nil || p.Method != "GET" || !p.ExpiresAt.Equal(remote.Expires(at, time.Minute)) {
		t.Errorf("Presign %+v, %v", p, err)
	}
	if _, err = s.Presign(t.Context(), store.PresignRequest{Op: store.PutObject, Key: "o/k"}); err == nil {
		t.Error("a URL without an expiry was made")
	}
	f.LandObject("o/x", 3)
	if size, serr := s.Stat(ctx, "o/x"); serr != nil || size != 3 {
		t.Errorf("a landed object: %d, %v", size, serr)
	}
}

func TestTheFakeListsWhatLandedInKeyOrderAndWhenItWasWritten(t *testing.T) {
	ctx := t.Context()
	f := remote.NewFake("agent")
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	f.Orphan("o/b", 7, at)
	f.Orphan("o/a", 5, at)
	f.Orphan("p/z", 1, at)
	page, err := f.List(ctx, "o/", "", 10)
	if err != nil || len(page) != 2 || page[0].Key != "o/a" || page[1].Key != "o/b" || page[1].Size != 7 || !page[0].ModTime.Equal(at) {
		t.Fatalf("the listing: %+v, %v", page, err)
	}
	if page, err = f.List(ctx, "o/", "o/a", 1); err != nil || len(page) != 1 || page[0].Key != "o/b" {
		t.Errorf("the page after a key: %+v, %v", page, err)
	}
}
