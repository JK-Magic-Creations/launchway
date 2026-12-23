// Package remote adapts a store the control plane cannot reach with bytes of its own to the blob store contract. Two kinds of
// store are like that: one behind the customer's agent (the agent holds the bytes and the control plane only decides, signs and
// keeps the metadata) and an outside system the customer runs (an object store or a file service whose credentials are the
// customer's, and whose bytes the customer's clients move). For both the control plane may create and finish uploads, ask about
// sizes, delete, and make a short-lived instruction for the client; it never carries a byte: Put, UploadPart and Open answer
// store.ErrDirectOnly.
//
// The adapter is a seam: the real agent and the outside connectors are written behind store.Remote when they exist, and the
// tests of the blob part run against the fake of this package.
package remote

import (
	"context"
	"io"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
)

// Store is a store.Remote seen as a store.Store.
type Store struct {
	r store.Remote
}

var (
	_ store.Store     = (*Store)(nil)
	_ store.Presigner = (*Store)(nil)
)

// New wraps r.
func New(r store.Remote) *Store { return &Store{r: r} }

// Kind is the kind of the wrapped store.
func (s *Store) Kind() string { return s.r.Kind() }

// Check asks nothing: the store is reached by its client, and a probe through the control plane would need bytes it never
// carries. A failing agent shows in what Stat and Delete answer.
func (*Store) Check(context.Context) error { return nil }

// Put is refused: the client sends the bytes to the URL it was given.
func (*Store) Put(context.Context, string, io.Reader, int64, string) error {
	return store.ErrDirectOnly
}

// UploadPart is refused, as Put.
func (*Store) UploadPart(context.Context, string, string, int, io.Reader, int64, string) (string, error) {
	return "", store.ErrDirectOnly
}

// Open is refused: the client reads from the URL it was given.
func (*Store) Open(context.Context, string, int64, int64) (io.ReadCloser, error) {
	return nil, store.ErrDirectOnly
}

// CreateUpload starts an upload at the remote store.
func (s *Store) CreateUpload(ctx context.Context, key string) (string, error) {
	return s.r.CreateUpload(ctx, key)
}

// ListParts lists what the remote store holds of an upload.
func (s *Store) ListParts(ctx context.Context, key, uploadID string) ([]store.Part, error) {
	return s.r.ListParts(ctx, key, uploadID)
}

// CompleteUpload finishes an upload at the remote store.
func (s *Store) CompleteUpload(ctx context.Context, key, uploadID string, parts []store.Part) error {
	return s.r.CompleteUpload(ctx, key, uploadID, parts)
}

// AbortUpload abandons an upload at the remote store.
func (s *Store) AbortUpload(ctx context.Context, key, uploadID string) error {
	return s.r.AbortUpload(ctx, key, uploadID)
}

// Stat is the size of an object at the remote store.
func (s *Store) Stat(ctx context.Context, key string) (int64, error) { return s.r.Stat(ctx, key) }

// Delete removes an object at the remote store.
func (s *Store) Delete(ctx context.Context, key string) error { return s.r.Delete(ctx, key) }

// Presign makes the instruction the client follows.
func (s *Store) Presign(ctx context.Context, req store.PresignRequest) (store.Presigned, error) {
	return s.r.Presign(ctx, req)
}
