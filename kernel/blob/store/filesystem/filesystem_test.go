package filesystem

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store/storetest"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := New(filepath.Join(t.TempDir(), "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func TestConformance(t *testing.T) {
	storetest.Run(t.Context(), t, newStore(t), storetest.Options{RefusesOverwrite: true})
}

func TestNewNeedsADirectory(t *testing.T) {
	if _, err := New(""); err == nil {
		t.Error("a store with no directory was made")
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := New(filepath.Join(file, "below")); err == nil {
		t.Error("a store below a file was made")
	}
}

// What is on disk is only whole objects, uploads and nothing else: a write that fails leaves no temporary file, and the
// permissions are the ones that keep other users out.
func TestLayoutAndNothingLeftBehind(t *testing.T) {
	s := newStore(t)
	data := storetest.Random(t, 5000)
	if err := storetest.Put(t.Context(), s, "org/kind/ab/obj", data); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(t.Context(), "org/kind/ab/bad", bytes.NewReader(data), 5000, storetest.Digest(data[1:])); !errors.Is(err, store.ErrDigestMismatch) {
		t.Fatalf("a wrong digest: %v", err)
	}
	if err := storetest.Upload(t.Context(), s, "org/kind/cd/multi", data); err != nil {
		t.Fatal(err)
	}
	var files []string
	err := filepath.WalkDir(s.Dir(), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(s.Dir(), path)
		if rerr != nil {
			return rerr
		}
		if !d.IsDir() {
			files = append(files, rel)
			if info, ierr := d.Info(); ierr != nil || info.Mode().Perm() != filePerm {
				t.Errorf("%s has mode %v, %v", rel, info.Mode().Perm(), ierr)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"objects/org/kind/ab/obj", "objects/org/kind/cd/multi"}
	if len(files) != 2 || files[0] != want[0] || files[1] != want[1] {
		t.Errorf("files on disk: %v, want %v", files, want)
	}
}

func TestCompleteErrors(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	key := "o/k/aa/multi"
	id, err := s.CreateUpload(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	a, b := storetest.Random(t, 100), storetest.Random(t, 100)
	etagA, err := s.UploadPart(ctx, key, id, 1, bytes.NewReader(a), 100, storetest.Digest(a))
	if err != nil {
		t.Fatal(err)
	}
	for name, parts := range map[string][]store.Part{
		"a part never uploaded": {{Number: 1, ETag: etagA}, {Number: 2, ETag: "e"}},
		"a wrong ETag":          {{Number: 1, ETag: storetest.Digest(b)}},
		"parts out of order":    {{Number: 2, ETag: "e"}, {Number: 1, ETag: etagA}},
		"no parts":              nil,
	} {
		if err := s.CompleteUpload(ctx, key, id, parts); err == nil {
			t.Errorf("%s: completing succeeded", name)
		}
	}
	if _, err := s.Stat(ctx, key); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a failed completion left an object: %v", err)
	}
	// An upload of one key cannot be completed or fed as another.
	if err := s.CompleteUpload(ctx, "o/k/aa/other", id, []store.Part{{Number: 1, ETag: etagA}}); err == nil {
		t.Error("an upload was completed as another object")
	}
	if _, err := s.UploadPart(ctx, "o/k/aa/other", id, 2, bytes.NewReader(a), 100, storetest.Digest(a)); err == nil {
		t.Error("a part was added to an upload through another key")
	}
}

func TestBadNames(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	for _, key := range []string{"..", "a/../b", "/abs", "a//b", "A", strings.Repeat("a", 600)} {
		if err := storetest.Put(ctx, s, key, []byte("x")); err == nil {
			t.Errorf("Put(%q) succeeded", key)
		}
	}
	for _, id := range []string{"", "../uploads", strings.Repeat("g", 32), strings.Repeat("a", 31)} {
		if _, err := s.UploadPart(ctx, "a/b", id, 1, strings.NewReader("x"), 1, storetest.Digest([]byte("x"))); err == nil {
			t.Errorf("an upload ID %q was accepted", id)
		}
	}
}

// A symlink inside the store cannot lead out of it.
func TestSymlinkCannotEscape(t *testing.T) {
	s := newStore(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(s.Dir(), "objects", "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(t.Context(), "link/secret", 0, -1); err == nil {
		t.Error("a symlink led out of the store")
	}
	if err := storetest.Put(t.Context(), s, "link/new", []byte("x")); err == nil {
		t.Error("a write followed a symlink out of the store")
	}
	if _, err := os.Stat(filepath.Join(outside, "new")); err == nil {
		t.Error("a file was written outside the store")
	}
}

func TestCancelledContext(t *testing.T) {
	s := newStore(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := storetest.Put(ctx, s, "o/k/aa/x", []byte("x")); !errors.Is(err, context.Canceled) {
		t.Errorf("Put with a cancelled context: %v", err)
	}
	if _, err := s.Open(ctx, "o/k/aa/x", 0, -1); !errors.Is(err, context.Canceled) {
		t.Errorf("Open with a cancelled context: %v", err)
	}
}

// Two servers completing the same upload at once end with one whole object.
func TestConcurrentComplete(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	key := "o/k/aa/race"
	data := storetest.Random(t, 1<<20)
	id, err := s.CreateUpload(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	etag, err := s.UploadPart(ctx, key, id, 1, bytes.NewReader(data), int64(len(data)), storetest.Digest(data))
	if err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 6)
	for range 6 {
		go func() { errs <- s.CompleteUpload(ctx, key, id, []store.Part{{Number: 1, ETag: etag}}) }()
	}
	for range 6 {
		if err := <-errs; err != nil {
			t.Errorf("a concurrent completion failed: %v", err)
		}
	}
	if got := storetest.ReadAll(ctx, t, s, key, 0, -1); !bytes.Equal(got, data) {
		t.Error("the object is not what was uploaded")
	}
}

func TestCannotSign(t *testing.T) {
	var s any = newStore(t)
	if _, ok := s.(store.Presigner); ok {
		t.Error("the filesystem store claims to sign URLs")
	}
}

func TestListPartsAndDamage(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	key := "o/k/aa/listed"
	id, err := s.CreateUpload(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{3, 1, 2} {
		b := storetest.Random(t, 10*n)
		if _, uerr := s.UploadPart(ctx, key, id, n, bytes.NewReader(b), int64(len(b)), storetest.Digest(b)); uerr != nil {
			t.Fatal(uerr)
		}
	}
	parts, err := s.ListParts(ctx, key, id)
	if err != nil || len(parts) != 3 || parts[0].Number != 1 || parts[2].Size != 30 {
		t.Fatalf("ListParts: %v, %v", parts, err)
	}
	if _, lerr := s.ListParts(ctx, key, strings.Repeat("0", 32)); !errors.Is(lerr, store.ErrNotFound) {
		t.Errorf("listing an unknown upload: %v", lerr)
	}
	// A part damaged on disk is listed with the ETag of what is there, so completing with the ETag given at upload fails.
	if werr := os.WriteFile(filepath.Join(s.Dir(), "uploads", id, "1.part"), []byte("damaged!!!"), 0o600); werr != nil {
		t.Fatal(werr)
	}
	damaged, err := s.ListParts(ctx, key, id)
	if err != nil || damaged[0].ETag == parts[0].ETag {
		t.Errorf("a damaged part is listed as it was: %v, %v", damaged, err)
	}
}

func TestOpenOfADirectoryIsNotFound(t *testing.T) {
	s := newStore(t)
	if err := storetest.Put(t.Context(), s, "o/k/aa/obj", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(t.Context(), "o/k/aa", 0, -1); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Open of a directory: %v", err)
	}
	if _, err := s.Stat(t.Context(), "o/k/aa"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Stat of a directory: %v", err)
	}
	if err := s.Delete(t.Context(), "o/k/aa"); err != nil {
		t.Errorf("Delete of a directory is not an object delete: %v", err)
	}
	if _, err := s.Stat(t.Context(), "o/k/aa/obj"); err != nil {
		t.Errorf("deleting the directory deleted an object: %v", err)
	}
}

func TestListPagesTheObjectsOfAPrefixInKeyOrder(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	org := "01a26b4c-3e94-7d86-a139-d9f9ea43833d"
	keys := []string{org + "/source/aa/00000000000000000000000000000aaa", org + "/source/bb/00000000000000000000000000000bbb", org + "/log/cc/00000000000000000000000000000ccc"}
	for _, k := range keys {
		if err := s.Put(ctx, k, strings.NewReader("data"), 4, strings.Repeat("0", 64)); err == nil {
			t.Fatal("a put with the wrong digest was accepted")
		}
		sum := store.SHA256Hex([]byte("data"))
		if err := s.Put(ctx, k, strings.NewReader("data"), 4, sum); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	after := ""
	for {
		page, err := s.List(ctx, org+"/", after, 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range page {
			got = append(got, e.Key)
			if e.Size != 4 || e.ModTime.IsZero() {
				t.Errorf("the entry %+v", e)
			}
		}
		if len(page) < 2 {
			break
		}
		after = page[len(page)-1].Key
	}
	want := []string{keys[2], keys[0], keys[1]}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("listed %v, want %v", got, want)
	}
	if page, err := s.List(ctx, "01a26b4c-0000-7d86-a139-d9f9ea43833d/", "", 5); err != nil || len(page) != 0 {
		t.Errorf("another Organization's prefix: %v, %v", page, err)
	}
	if _, err := s.List(ctx, org+"/", "", 0); err == nil {
		t.Error("a page of no objects was accepted")
	}
}

// endsAt is a context that ends at its n-th question: a call given up while it runs.
type endsAt struct {
	context.Context
	n, asked int
}

func (e *endsAt) Err() error {
	e.asked++
	if e.asked >= e.n {
		return context.Canceled
	}
	return nil
}

// A completion asks its context when it starts, before each part and once more before it moves the object into place: one given up
// at any of those leaves no object and no temporary file.
func TestACompletionGivenUpBeforeTheMoveLeavesNothing(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	key := "o/k/aa/late"
	data := storetest.Random(t, 4096)
	parts := 2
	for n := 1; n <= parts+2; n++ {
		id, err := s.CreateUpload(ctx, key)
		if err != nil {
			t.Fatal(err)
		}
		var list []store.Part
		for p := 1; p <= parts; p++ {
			etag, err := s.UploadPart(ctx, key, id, p, bytes.NewReader(data), int64(len(data)), storetest.Digest(data))
			if err != nil {
				t.Fatal(err)
			}
			list = append(list, store.Part{Number: p, ETag: etag})
		}
		if err := s.CompleteUpload(&endsAt{Context: ctx, n: n}, key, id, list); !errors.Is(err, context.Canceled) {
			t.Errorf("a completion given up at question %d: %v", n, err)
		}
		if _, err := s.Stat(ctx, key); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("a completion given up at question %d left the object: %v", n, err)
		}
		if left := temporaries(t, s); len(left) != 0 {
			t.Errorf("a completion given up at question %d left %v", n, left)
		}
		if err := s.AbortUpload(ctx, key, id); err != nil {
			t.Fatal(err)
		}
	}
}

// temporaries lists the temporary files under the store's objects.
func temporaries(t *testing.T, s *Store) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(filepath.Join(s.Dir(), objectsDir), func(path string, d os.DirEntry, err error) error {
		if err == nil && strings.HasPrefix(d.Name(), tmpPrefix) {
			out = append(out, path)
		}
		return err
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return out
}

// leaveTemporaries writes files as a write that stopped half way leaves them, at these names under the objects.
func leaveTemporaries(t *testing.T, s *Store, data []byte, names ...string) {
	t.Helper()
	for _, name := range names {
		full := filepath.Join(s.Dir(), objectsDir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// RemoveTemporaries removes what writes that stopped half way left under a prefix, a page at a time, and nothing else: not the
// objects, and not the temporary files of another prefix.
func TestRemoveTemporariesRemovesOnlyTheTemporaryFilesOfThePrefix(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	data := storetest.Random(t, 100)
	for _, key := range []string{"gone/k/aa/one", "kept/k/aa/one"} {
		if err := storetest.Put(ctx, s, key, data); err != nil {
			t.Fatal(err)
		}
	}
	leaveTemporaries(t, s, data, "gone/k/aa/"+tmpPrefix+"1", "gone/k/bb/"+tmpPrefix+"2", "gone/"+tmpPrefix+"3", "kept/k/aa/"+tmpPrefix+"4")
	removed := 0
	for range 5 {
		n, err := s.RemoveTemporaries(ctx, "gone/", 2)
		if err != nil {
			t.Fatal(err)
		}
		if n > 2 {
			t.Fatalf("a page of 2 removed %d", n)
		}
		removed += n
		if n == 0 {
			break
		}
	}
	if removed != 3 {
		t.Errorf("%d temporary files removed, want 3", removed)
	}
	if left := temporaries(t, s); len(left) != 1 || !strings.Contains(left[0], "kept") {
		t.Errorf("temporary files left: %v", left)
	}
	for _, key := range []string{"gone/k/aa/one", "kept/k/aa/one"} {
		if _, err := s.Stat(ctx, key); err != nil {
			t.Errorf("the object %s: %v", key, err)
		}
	}
	if _, err := s.RemoveTemporaries(ctx, "", 2); err == nil {
		t.Error("the temporary files of the whole store were removed")
	}
}
