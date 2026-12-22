package blob_test

import (
	"context"
	"io"
	"sync"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
)

// faultyStore is a store that fails the calls it is told to, for tests of what a crash or an outage leaves behind. A fault is a method
// name and a count: the next that many calls of the method fail with Err (store.ErrTemporary by default) before reaching the
// store, and the calls after that go through.
type faultyStore struct {
	store.Store
	mu    sync.Mutex
	fails map[string]int
	// after counts, for a fault set by FailAt, the calls of a method that pass before it fails once.
	after map[string]int
	// Err is the error a failed call returns.
	Err error
	// Calls counts the calls that reached the method, failed or not.
	calls map[string]int
	// cut is how many of the next reads are cut off part way, as a connection that drops.
	cut int
}

// Cut makes the next n reads of Open end with the connection gone after the first bytes.
func (f *faultyStore) Cut(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cut = n
}

func (f *faultyStore) takeCut() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cut--
	return f.cut >= 0
}

type cutReader struct {
	io.ReadCloser
	left int
}

func (r *cutReader) Read(p []byte) (int, error) {
	if r.left <= 0 {
		return 0, io.ErrUnexpectedEOF
	}
	n, err := r.ReadCloser.Read(p[:min(len(p), r.left)])
	r.left -= n
	return n, err
}

// newFaultyStore wraps a store.
func newFaultyStore(s store.Store) *faultyStore {
	return &faultyStore{Store: s, Err: store.ErrTemporary, fails: map[string]int{}, after: map[string]int{}, calls: map[string]int{}}
}

// Fail makes the next n calls of the method fail ("Put", "UploadPart", "CompleteUpload", "Delete", "Open", "CreateUpload", "Stat").
func (f *faultyStore) Fail(method string, n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fails[method] = n
}

// FailAt makes the k-th next call of the method fail (k from 1), and only that one: a crash at that point of a longer piece of work.
func (f *faultyStore) FailAt(method string, k int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.after[method] = k
}

// Calls is how many times the method was called.
func (f *faultyStore) Calls(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[method]
}

func (f *faultyStore) hit(method string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[method]++
	if f.after[method] > 0 {
		f.after[method]--
		if f.after[method] == 0 {
			return f.Err
		}
	}
	if f.fails[method] > 0 {
		f.fails[method]--
		return f.Err
	}
	return nil
}

// Put fails or writes.
func (f *faultyStore) Put(ctx context.Context, key string, body io.Reader, size int64, sum string) error {
	if err := f.hit("Put"); err != nil {
		return err
	}
	return f.Store.Put(ctx, key, body, size, sum)
}

// CreateUpload fails or starts the upload.
func (f *faultyStore) CreateUpload(ctx context.Context, key string) (string, error) {
	if err := f.hit("CreateUpload"); err != nil {
		return "", err
	}
	return f.Store.CreateUpload(ctx, key)
}

// UploadPart fails or writes the part.
func (f *faultyStore) UploadPart(ctx context.Context, key, id string, n int, body io.Reader, size int64, sum string) (string, error) {
	if err := f.hit("UploadPart"); err != nil {
		return "", err
	}
	return f.Store.UploadPart(ctx, key, id, n, body, size, sum)
}

// CompleteUpload fails or completes.
func (f *faultyStore) CompleteUpload(ctx context.Context, key, id string, parts []store.Part) error {
	if err := f.hit("CompleteUpload"); err != nil {
		return err
	}
	return f.Store.CompleteUpload(ctx, key, id, parts)
}

// Delete fails or deletes.
func (f *faultyStore) Delete(ctx context.Context, key string) error {
	if err := f.hit("Delete"); err != nil {
		return err
	}
	return f.Store.Delete(ctx, key)
}

// Open fails or opens.
func (f *faultyStore) Open(ctx context.Context, key string, offset, length int64) (io.ReadCloser, error) {
	if err := f.hit("Open"); err != nil {
		return nil, err
	}
	r, err := f.Store.Open(ctx, key, offset, length)
	if err == nil && f.takeCut() {
		return &cutReader{ReadCloser: r, left: 10}, nil
	}
	return r, err
}

// Stat fails or stats.
func (f *faultyStore) Stat(ctx context.Context, key string) (int64, error) {
	if err := f.hit("Stat"); err != nil {
		return 0, err
	}
	return f.Store.Stat(ctx, key)
}
