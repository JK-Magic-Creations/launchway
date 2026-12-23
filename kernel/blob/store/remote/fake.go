package remote

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
)

// Fake is a store.Remote kept in memory, for the tests of what is built on the seam. A test plays the client with Land, which
// stands for the client following a URL the fake made: the bytes arrive, as sizes only, in the fake's own record.
type Fake struct {
	mu      sync.Mutex
	kind    string
	objects map[string]int64
	uploads map[string]map[int]store.Part
	byKey   map[string]string // the upload started for a key
	written map[string]time.Time
	next    int
}

var _ store.Remote = (*Fake)(nil)

// NewFake makes a fake whose Kind is kind.
func NewFake(kind string) *Fake {
	return &Fake{kind: kind, objects: map[string]int64{}, uploads: map[string]map[int]store.Part{}, byKey: map[string]string{}, written: map[string]time.Time{}}
}

// Kind is the name the fake was given.
func (f *Fake) Kind() string { return f.kind }

// Presign makes a URL that says what it is for; it is no more than a description.
func (f *Fake) Presign(_ context.Context, req store.PresignRequest) (store.Presigned, error) {
	if req.Expires <= 0 {
		return store.Presigned{}, fmt.Errorf("remote fake: expiry %v is not positive", req.Expires)
	}
	method := "PUT"
	if req.Op == store.GetObject {
		method = "GET"
	}
	url := fmt.Sprintf("remote://%s/%s?op=%s&part=%d&size=%d&sha256=%s", f.kind, req.Key, req.Op, req.Part, req.Size, req.SHA256)
	return store.Presigned{Method: method, URL: url, Headers: map[string]string{}, ExpiresAt: req.At.Add(req.Expires)}, nil
}

// CreateUpload starts an upload.
func (f *Fake) CreateUpload(_ context.Context, key string) (string, error) {
	if err := store.ValidateKey(key); err != nil {
		return "", err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	id := fmt.Sprintf("up-%d", f.next)
	f.uploads[id] = map[int]store.Part{}
	f.byKey[key] = id
	return id, nil
}

// UploadFor is the id of the upload started for a key, which the test uses to play the client of a URL.
func (f *Fake) UploadFor(key string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, ok := f.byKey[key]
	return id, ok
}

// Land is the client's side: part n of the upload has arrived with size bytes and the SHA-256 given.
func (f *Fake) Land(uploadID string, n int, size int64, sha256hex string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	up, ok := f.uploads[uploadID]
	if !ok {
		return store.ErrNotFound
	}
	up[n] = store.Part{Number: n, ETag: fmt.Sprintf("etag-%d-%d", n, size), Size: size, SHA256: sha256hex}
	return nil
}

// LandObject is the client's side of a single-piece upload.
func (f *Fake) LandObject(key string, size int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.objects[key] = size
}

// ListParts lists the parts that have landed.
func (f *Fake) ListParts(_ context.Context, _, uploadID string) ([]store.Part, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	up, ok := f.uploads[uploadID]
	if !ok {
		return nil, store.ErrNotFound
	}
	out := make([]store.Part, 0, len(up))
	for _, p := range up {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out, nil
}

// CompleteUpload makes the object of the parts; a part named that has not landed, or has other bytes, is an error.
func (f *Fake) CompleteUpload(_ context.Context, key, uploadID string, parts []store.Part) error {
	if err := store.CheckParts(parts); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	up, ok := f.uploads[uploadID]
	if !ok {
		if _, done := f.objects[key]; done {
			return nil // completed before
		}
		return store.ErrNotFound
	}
	var total int64
	for _, p := range parts {
		have, landed := up[p.Number]
		if !landed || have.ETag != p.ETag {
			return fmt.Errorf("remote fake: part %d is not as named", p.Number)
		}
		total += have.Size
	}
	f.objects[key] = total
	delete(f.uploads, uploadID)
	return nil
}

// AbortUpload drops an upload.
func (f *Fake) AbortUpload(_ context.Context, _, uploadID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.uploads, uploadID)
	return nil
}

// Stat is the size of an object.
func (f *Fake) Stat(_ context.Context, key string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	size, ok := f.objects[key]
	if !ok {
		return 0, store.ErrNotFound
	}
	return size, nil
}

// Delete removes an object; a missing one is not an error.
func (f *Fake) Delete(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.objects, key)
	return nil
}

// Orphan puts an object in the fake as an earlier life of the system might have left it, written at the time given.
func (f *Fake) Orphan(key string, size int64, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.objects[key] = size
	f.written[key] = at
}

var _ store.Lister = (*Fake)(nil)

// List lists the objects under a prefix in the order of the keys, after a key, at most limit of them. An object that arrived
// by LandObject has no time of its own and is listed as written at the zero time.
func (f *Fake) List(_ context.Context, prefix, after string, limit int) ([]store.Entry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var keys []string
	for k := range f.objects {
		if strings.HasPrefix(k, prefix) && k > after {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	if len(keys) > limit {
		keys = keys[:limit]
	}
	out := make([]store.Entry, 0, len(keys))
	for _, k := range keys {
		out = append(out, store.Entry{Key: k, Size: f.objects[k], ModTime: f.written[k]})
	}
	return out, nil
}

// Objects is how many objects the fake holds.
func (f *Fake) Objects() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.objects)
}

// Expires is a convenience for tests: the time a presigned URL made at at with the lifetime d ends.
func Expires(at time.Time, d time.Duration) time.Time { return at.Add(d) }
