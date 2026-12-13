// Package storetest is the suite every store.Store must pass: the same checks run against the filesystem store, against the S3
// store on the in-process fake, and against any backend added later. Only tests import it.
package storetest

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

// Options say what a backend does that others may not.
type Options struct {
	// EnforcesMinPart: completing an upload whose first part is below store.MinPartSize fails with store.ErrPartTooSmall.
	EnforcesMinPart bool
	// RefusesOverwrite: putting a key again with another size fails with store.ErrExists. (A store that cannot refuse is only
	// ever given fresh keys by the blob part.)
	RefusesOverwrite bool
}

// Digest is the hex SHA-256 of b.
func Digest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Random returns n random bytes.
func Random(t testing.TB, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	_, err := rand.Read(b)
	must(t, err)
	return b
}

// Put stores data under key with Put.
func Put(ctx context.Context, s store.Store, key string, data []byte) error {
	return s.Put(ctx, key, bytes.NewReader(data), int64(len(data)), Digest(data))
}

// Upload stores data as key in parts of store.MinPartSize with a multipart upload.
func Upload(ctx context.Context, s store.Store, key string, data []byte) error {
	id, err := s.CreateUpload(ctx, key)
	if err != nil {
		return fmt.Errorf("create upload: %w", err)
	}
	var parts []store.Part
	for n := 1; ; n++ {
		chunk := data[:min(len(data), store.MinPartSize)]
		data = data[len(chunk):]
		etag, perr := s.UploadPart(ctx, key, id, n, bytes.NewReader(chunk), int64(len(chunk)), Digest(chunk))
		if perr != nil {
			return errors.Join(fmt.Errorf("upload part %d: %w", n, perr), s.AbortUpload(ctx, key, id))
		}
		parts = append(parts, store.Part{Number: n, ETag: etag})
		if len(data) == 0 {
			break
		}
	}
	if err := s.CompleteUpload(ctx, key, id, parts); err != nil {
		return errors.Join(fmt.Errorf("complete upload: %w", err), s.AbortUpload(ctx, key, id))
	}
	return nil
}

// ReadAll reads length bytes of key from offset.
func ReadAll(ctx context.Context, t testing.TB, s store.Store, key string, off, length int64) []byte {
	t.Helper()
	r, err := s.Open(ctx, key, off, length)
	must(t, err)
	b, err := io.ReadAll(r)
	must(t, errors.Join(err, r.Close()))
	return b
}

// must fails the test now when err is not nil.
func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// expect fails the test later, with the message, when ok is false.
func expect(t testing.TB, ok bool, format string, args ...any) {
	t.Helper()
	if !ok {
		t.Errorf(format, args...)
	}
}

// Run is the suite. Keys are fixed: the caller gives each run an empty store.
func Run(ctx context.Context, t *testing.T, s store.Store, o Options) {
	t.Helper()
	t.Run("three parts", func(t *testing.T) { threeParts(ctx, t, s) })
	t.Run("put", func(t *testing.T) { putAndDigest(ctx, t, s, o) })
	t.Run("interrupted upload", func(t *testing.T) { interrupted(ctx, t, s) })
	t.Run("part uploaded again", func(t *testing.T) { partAgain(ctx, t, s) })
	t.Run("part digest", func(t *testing.T) { partDigest(ctx, t, s) })
	t.Run("small parts", func(t *testing.T) { smallParts(ctx, t, s, o) })
	t.Run("delete", func(t *testing.T) { deleted(ctx, t, s) })
	t.Run("concurrent uploads", func(t *testing.T) { concurrent(ctx, t, s) })
	t.Run("check", func(t *testing.T) { must(t, s.Check(ctx)) })
	t.Run("invalid keys", func(t *testing.T) { invalidKeys(ctx, t, s) })
}

func threeParts(ctx context.Context, t *testing.T, s store.Store) {
	key := "conformance/three-parts.bin"
	parts := [][]byte{Random(t, store.MinPartSize), Random(t, store.MinPartSize), Random(t, 1024)}
	whole := bytes.Join(parts, nil)
	id, err := s.CreateUpload(ctx, key)
	must(t, err)
	list := make([]store.Part, len(parts))
	for _, i := range []int{2, 0, 1} { // parts may arrive in any order, at different servers
		etag, perr := s.UploadPart(ctx, key, id, i+1, bytes.NewReader(parts[i]), int64(len(parts[i])), Digest(parts[i]))
		must(t, perr)
		list[i] = store.Part{Number: i + 1, ETag: etag}
	}
	listed, err := s.ListParts(ctx, key, id)
	must(t, err)
	ok := len(listed) == 3 && listed[0].Size == store.MinPartSize && listed[2].Size == 1024 && listed[1].Number == 2 && listed[1].ETag == list[1].ETag
	expect(t, ok, "ListParts: %+v", listed)
	must(t, s.CompleteUpload(ctx, key, id, list))
	size, err := s.Stat(ctx, key)
	must(t, err)
	expect(t, size == int64(len(whole)), "size %d, want %d", size, len(whole))
	got := ReadAll(ctx, t, s, key, 0, -1)
	expect(t, Digest(got) == Digest(whole), "the object read back differs from what was uploaded (%d bytes, want %d)", len(got), len(whole))
	must(t, s.CompleteUpload(ctx, key, id, list)) // a retry of the completion, after it succeeded
	ranges(ctx, t, s, key, whole)
}

func ranges(ctx context.Context, t *testing.T, s store.Store, key string, whole []byte) {
	n := int64(len(whole))
	for _, r := range []struct{ off, length, from, to int64 }{
		{0, 10, 0, 10}, {5, 0, 5, 5}, {store.MinPartSize - 3, 6, store.MinPartSize - 3, store.MinPartSize + 3},
		{n - 5, -1, n - 5, n}, {n - 2, 100, n - 2, n}, {n, -1, n, n}, {n + 10, 5, n, n}, {0, -1, 0, n},
	} {
		got := ReadAll(ctx, t, s, key, r.off, r.length)
		expect(t, bytes.Equal(got, whole[r.from:r.to]), "Open(%d, %d): got %d bytes, want bytes %d..%d", r.off, r.length, len(got), r.from, r.to)
	}
	_, err := s.Open(ctx, key, -1, 5)
	expect(t, err != nil, "Open with a negative offset succeeded")
}

func putAndDigest(ctx context.Context, t *testing.T, s store.Store, o Options) {
	data := Random(t, 70000)
	must(t, Put(ctx, s, "conformance/put.bin", data))
	expect(t, bytes.Equal(ReadAll(ctx, t, s, "conformance/put.bin", 0, -1), data), "the object read back differs")
	must(t, Put(ctx, s, "conformance/put.bin", data)) // the same object again
	if o.RefusesOverwrite {
		err := Put(ctx, s, "conformance/put.bin", data[:100])
		expect(t, errors.Is(err, store.ErrExists), "putting another object under the same key: %v, want ErrExists", err)
	}
	badWrites(ctx, t, s, data)
	must(t, Put(ctx, s, "conformance/empty.bin", nil))
	size, err := s.Stat(ctx, "conformance/empty.bin")
	must(t, err)
	expect(t, size == 0, "the empty object has size %d", size)
}

// badWrites: a write whose bytes are not the declared ones leaves nothing.
func badWrites(ctx context.Context, t *testing.T, s store.Store, data []byte) {
	err := s.Put(ctx, "conformance/wrong-digest.bin", bytes.NewReader(data), int64(len(data)), Digest(data[1:]))
	expect(t, err != nil, "a Put with the wrong digest succeeded")
	err = s.Put(ctx, "conformance/short.bin", bytes.NewReader(data[:100]), 200, Digest(data[:200]))
	expect(t, err != nil, "a Put with fewer bytes than declared succeeded")
	err = s.Put(ctx, "conformance/long.bin", bytes.NewReader(data), 100, Digest(data[:100]))
	expect(t, err != nil, "a Put with more bytes than declared succeeded")
	for _, k := range []string{"wrong-digest", "short"} {
		_, serr := s.Stat(ctx, "conformance/"+k+".bin")
		expect(t, errors.Is(serr, store.ErrNotFound), "%s left an object behind: %v", k, serr)
	}
	// A body longer than declared may leave the declared prefix (an object store has the request cut at the declared length), and
	// then only the bytes that were declared, with their digest: never anything else.
	size, serr := s.Stat(ctx, "conformance/long.bin")
	if serr == nil {
		got := ReadAll(ctx, t, s, "conformance/long.bin", 0, -1)
		expect(t, size == 100 && bytes.Equal(got, data[:100]), "the long body left an object of %d bytes that is not the declared prefix", size)
		return
	}
	expect(t, errors.Is(serr, store.ErrNotFound), "the long body: %v", serr)
}

func interrupted(ctx context.Context, t *testing.T, s store.Store) {
	key := "conformance/interrupted.bin"
	id, err := s.CreateUpload(ctx, key)
	must(t, err)
	part := Random(t, 1000)
	_, err = s.UploadPart(ctx, key, id, 1, bytes.NewReader(part), 1000, Digest(part))
	must(t, err)
	must(t, s.AbortUpload(ctx, key, id))
	late := []byte("late")
	_, err = s.UploadPart(ctx, key, id, 2, bytes.NewReader(late), 4, Digest(late))
	expect(t, errors.Is(err, store.ErrNotFound), "uploading to an aborted upload: got %v, want ErrNotFound", err)
	err = s.CompleteUpload(ctx, key, id, []store.Part{{Number: 1, ETag: "x"}})
	expect(t, errors.Is(err, store.ErrNotFound), "completing an aborted upload: got %v, want ErrNotFound", err)
	must(t, s.AbortUpload(ctx, key, id)) // unknown by now: not an error
	_, err = s.Stat(ctx, key)
	expect(t, errors.Is(err, store.ErrNotFound), "Stat after abort: got %v, want ErrNotFound", err)
}

func partAgain(ctx context.Context, t *testing.T, s store.Store) {
	key := "conformance/replaced.bin"
	first, second := []byte("the first copy of part one"), []byte("the second, retried copy of part one")
	id, err := s.CreateUpload(ctx, key)
	must(t, err)
	etag1, err := s.UploadPart(ctx, key, id, 1, bytes.NewReader(first), int64(len(first)), Digest(first))
	must(t, err)
	etag2, err := s.UploadPart(ctx, key, id, 1, bytes.NewReader(second), int64(len(second)), Digest(second))
	must(t, err)
	expect(t, etag1 != etag2, "two different parts got the same ETag")
	err = s.CompleteUpload(ctx, key, id, []store.Part{{Number: 1, ETag: etag1}})
	expect(t, err != nil && !errors.Is(err, store.ErrNotFound), "completing with the replaced part's ETag: got %v, want an error", err)
	must(t, s.CompleteUpload(ctx, key, id, []store.Part{{Number: 1, ETag: etag2}}))
	expect(t, bytes.Equal(ReadAll(ctx, t, s, key, 0, -1), second), "the object is not the latest part")
}

func partDigest(ctx context.Context, t *testing.T, s store.Store) {
	key := "conformance/part-digest.bin"
	id, err := s.CreateUpload(ctx, key)
	must(t, err)
	part := Random(t, 3000)
	_, err = s.UploadPart(ctx, key, id, 1, bytes.NewReader(part), 3000, Digest(part[1:]))
	expect(t, err != nil, "a part with the wrong digest was accepted")
	parts, err := s.ListParts(ctx, key, id)
	must(t, err)
	expect(t, len(parts) == 0, "the bad part is held: %v", parts)
	must(t, s.AbortUpload(ctx, key, id))
}

func smallParts(ctx context.Context, t *testing.T, s store.Store, o Options) {
	if !o.EnforcesMinPart {
		return
	}
	key := "conformance/small-parts.bin"
	id, err := s.CreateUpload(ctx, key)
	must(t, err)
	var parts []store.Part
	for n := 1; n <= 2; n++ {
		b := Random(t, 1024)
		etag, perr := s.UploadPart(ctx, key, id, n, bytes.NewReader(b), 1024, Digest(b))
		must(t, perr)
		parts = append(parts, store.Part{Number: n, ETag: etag})
	}
	err = s.CompleteUpload(ctx, key, id, parts)
	expect(t, errors.Is(err, store.ErrPartTooSmall), "completing with a small first part: got %v, want ErrPartTooSmall", err)
	must(t, s.AbortUpload(ctx, key, id))
}

func deleted(ctx context.Context, t *testing.T, s store.Store) {
	key := "conformance/deleted.bin"
	must(t, Put(ctx, s, key, []byte("short-lived")))
	must(t, s.Delete(ctx, key))
	_, err := s.Stat(ctx, key)
	expect(t, errors.Is(err, store.ErrNotFound), "Stat after Delete: got %v, want ErrNotFound", err)
	_, err = s.Open(ctx, key, 0, -1)
	expect(t, errors.Is(err, store.ErrNotFound), "Open after Delete: got %v, want ErrNotFound", err)
	must(t, s.Delete(ctx, key)) // missing: not an error
	_, err = s.Open(ctx, "conformance/never-made", 0, 0)
	expect(t, errors.Is(err, store.ErrNotFound), "Open of a missing object with length 0: got %v, want ErrNotFound", err)
}

func concurrent(ctx context.Context, t *testing.T, s store.Store) {
	var tasks []*spawn.Task
	for i := range 8 {
		key := fmt.Sprintf("conformance/concurrent/%d.bin", i)
		data := Random(t, 300<<10+i)
		tasks = append(tasks, spawn.Go(ctx, "storetest-"+key, func(ctx context.Context) error {
			if err := Put(ctx, s, key, data); err != nil {
				return err
			}
			r, err := s.Open(ctx, key, 0, -1)
			if err != nil {
				return err
			}
			got, err := io.ReadAll(r)
			if err = errors.Join(err, r.Close()); err != nil || !bytes.Equal(got, data) {
				return fmt.Errorf("%s read back wrong (%d bytes): %w", key, len(got), err)
			}
			return nil
		}))
	}
	for _, task := range tasks {
		must(t, task.Wait(ctx))
	}
}

func invalidKeys(ctx context.Context, t *testing.T, s store.Store) {
	for _, key := range []string{"../x", "/x", "A", strings.Repeat("a", store.MaxKeyLen+1)} {
		_, err := s.CreateUpload(ctx, key)
		expect(t, err != nil, "CreateUpload(%q) succeeded", key)
		_, err = s.Stat(ctx, key)
		expect(t, err != nil && !errors.Is(err, store.ErrNotFound), "Stat(%q): got %v, want a key error", key, err)
	}
}
