// Package objectblob is a stand-in for the part of the blob service the objects Stations write use, for the tests of those objects and of
// the routes that carry them: growing objects that hold what they were given, uploads in parts, and a record of what was let go of. It is
// test code: no product imports it.
package objectblob

import (
	"bytes"
	"context"
	"io"
	"sync"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// PartSize is the size of each part of an upload the stand-in starts.
const PartSize = 8

// Blob is the stand-in. Its zero value is not ready: make one with New.
type Blob struct {
	mu      sync.Mutex
	growing map[uuid.UUID]*bytes.Buffer
	ended   map[uuid.UUID]bool
	uploads map[uuid.UUID]int64
	// Holders are the records each object was made for, by object.
	Holders map[uuid.UUID]blob.Holder
	// Unlinked are the objects a record let go of, in order.
	Unlinked []uuid.UUID
	// Abandoned are the growing objects that were given up.
	Abandoned []uuid.UUID
	// InTx runs fn in a transaction of the Organization, as the blob service makes an object in one: the note a caller asks to be made with
	// the object is written in it. A test that has callers with notes sets it (wall.InOrg does).
	InTx func(ctx context.Context, scope tenancy.Scope, fn func(ctx context.Context, tx tenancy.Tx) error) error
}

// New makes a stand-in that holds nothing.
func New() *Blob {
	return &Blob{growing: map[uuid.UUID]*bytes.Buffer{}, ended: map[uuid.UUID]bool{}, uploads: map[uuid.UUID]int64{}, Holders: map[uuid.UUID]blob.Holder{}}
}

// CreateGrowing makes a growing object under the lease token 1.
func (f *Blob) CreateGrowing(ctx context.Context, scope tenancy.Scope, p blob.GrowParams) (blob.Growing, blob.Lease, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := uuid.New()
	if p.Note != nil {
		if err := f.InTx(ctx, scope, func(ctx context.Context, tx tenancy.Tx) error { return p.Note(ctx, tx, id, 1) }); err != nil {
			return blob.Growing{}, blob.Lease{}, err
		}
	}
	f.growing[id] = &bytes.Buffer{}
	f.Holders[id] = p.Holder
	return blob.Growing{ID: id, Kind: p.Kind}, blob.Lease{Token: 1}, nil
}

// Append appends a part at the offset the object ends at.
func (f *Blob) Append(_ context.Context, _ tenancy.Scope, id uuid.UUID, _, offset int64, body io.Reader, size int64, _ string) (blob.Appended, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	buf, ok := f.growing[id]
	switch {
	case !ok:
		return blob.Appended{}, blob.ErrNotFound
	case f.ended[id]:
		return blob.Appended{}, blob.ErrNotGrowing
	}
	if offset != int64(buf.Len()) {
		return blob.Appended{}, &blob.OffsetError{Received: int64(buf.Len())}
	}
	if _, err := io.CopyN(buf, body, size); err != nil {
		return blob.Appended{}, err
	}
	return blob.Appended{Received: int64(buf.Len())}, nil
}

// CommitGrowing ends a growing object that holds size bytes.
func (f *Blob) CommitGrowing(_ context.Context, _ tenancy.Scope, id uuid.UUID, _, size int64, _ []byte) (blob.Growing, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if buf := f.growing[id]; buf == nil || int64(buf.Len()) != size {
		return blob.Growing{}, blob.ErrIncomplete
	}
	f.ended[id] = true
	return blob.Growing{ID: id, Size: size, Final: true}, nil
}

// AbandonGrowing gives a growing object up.
func (f *Blob) AbandonGrowing(_ context.Context, _ tenancy.Scope, id uuid.UUID, _ int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Abandoned = append(f.Abandoned, id)
	delete(f.growing, id)
	return nil
}

// CreateSession starts an upload of the size given, in parts of PartSize.
func (f *Blob) CreateSession(ctx context.Context, scope tenancy.Scope, p blob.SessionParams) (blob.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := uuid.New()
	if p.Note != nil {
		if err := f.InTx(ctx, scope, func(ctx context.Context, tx tenancy.Tx) error { return p.Note(ctx, tx, id) }); err != nil {
			return blob.Session{}, err
		}
	}
	f.uploads[id] = p.PlainSize
	f.Holders[id] = p.Holder
	return blob.Session{ID: id, PartSize: PartSize, Parts: int((p.PlainSize + PartSize - 1) / PartSize)}, nil
}

// UploadPart keeps a part of an upload.
func (f *Blob) UploadPart(_ context.Context, _ tenancy.Scope, id uuid.UUID, _ int, _ io.Reader, size int64, _ string) (blob.PartInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.uploads[id]; !ok {
		return blob.PartInfo{}, blob.ErrNotFound
	}
	return blob.PartInfo{Size: size}, nil
}

// Commit ends an upload.
func (f *Blob) Commit(_ context.Context, _ tenancy.Scope, id uuid.UUID) (blob.Object, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	size, ok := f.uploads[id]
	if !ok {
		return blob.Object{}, blob.ErrNotFound
	}
	return blob.Object{ID: id, PlainSize: size}, nil
}

// GetSession says how an upload is sent.
func (f *Blob) GetSession(_ context.Context, _ tenancy.Scope, id uuid.UUID) (blob.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	size, ok := f.uploads[id]
	if !ok {
		return blob.Session{}, blob.ErrNotFound
	}
	return blob.Session{ID: id, PartSize: PartSize, Parts: int((size + PartSize - 1) / PartSize)}, nil
}

// Abort gives an upload up.
func (f *Blob) Abort(_ context.Context, _ tenancy.Scope, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.uploads, id)
	return nil
}

// Unlink lets go of an object as the record it was made for; a record that does not hold it lets go of nothing, as in the blob service.
func (f *Blob) Unlink(_ context.Context, _ tenancy.Tx, _ tenancy.Scope, id uuid.UUID, h blob.Holder) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Holders[id] == h {
		f.Unlinked = append(f.Unlinked, id)
	}
	return nil
}
