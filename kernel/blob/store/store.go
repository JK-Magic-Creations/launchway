// Package store is what a backend of the blob part has to be: bytes kept under keys that the blob part makes, with
// streamed writes whose length and SHA-256 are declared first and checked as the bytes arrive, multipart uploads whose
// state lives in the store itself, ranged reads, and (for a store that can) short-lived signed URLs for one object or
// one part. The backends are in the packages below: a filesystem (store/filesystem) and any S3-compatible object store
// (store/s3). A store knows nothing of Organizations or kinds: the blob part names every key, and no caller reaches a
// store except through it.
package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// The errors every backend uses. Test for them with errors.Is.
var (
	// ErrNotFound means a missing object, or an upload that does not exist.
	ErrNotFound = errors.New("store: not found")
	// ErrTemporary means a failure that trying again later may cure: a network error, a store that is busy or slow.
	ErrTemporary = errors.New("store: temporary failure")
	// ErrDigestMismatch means the bytes that arrived do not have the SHA-256 that was declared.
	ErrDigestMismatch = errors.New("store: the bytes do not have the declared digest")
	// ErrSizeMismatch means the bytes that arrived are not as many as were declared.
	ErrSizeMismatch = errors.New("store: the bytes are not as many as declared")
	// ErrExists means an object is already there with other content: objects are never overwritten.
	ErrExists = errors.New("store: the object already exists with other content")
	// ErrOtherKey means an upload of the id given is under way for another key than the one given.
	ErrOtherKey = errors.New("store: the upload is for another object")
	// ErrDirectOnly means a store whose bytes never pass through this process: it can only be given signed URLs.
	ErrDirectOnly = errors.New("store: the bytes of this store are moved only by signed URL")
	// ErrCannotSign means a store that cannot make a signed URL; the bytes go through this process instead.
	ErrCannotSign = errors.New("store: this store cannot sign URLs")
	// ErrPartTooSmall means a part, other than the last, below MinPartSize.
	ErrPartTooSmall = errors.New("store: a part other than the last is below the minimum size")
	// ErrKeepsDeleted means the store keeps what is deleted (a bucket that keeps versions, or locks objects): deleting would leave
	// the bytes, so the store cannot be used.
	ErrKeepsDeleted = errors.New("store: the store keeps what is deleted")
)

const (
	// MinPartSize is the smallest size of every part of an upload but the last (the minimum of S3).
	MinPartSize = 5 << 20
	// MaxPartNumber is the highest part number.
	MaxPartNumber = 10000
	// MaxPartBytes is the largest part or object an object store takes in one request (S3: five gibibytes).
	MaxPartBytes = 5 << 30
	// MaxKeyLen is the longest key, in bytes.
	MaxKeyLen = 512
	// ProbePrefix is where Check writes its probe objects.
	ProbePrefix = "probe/"
)

// Part is one uploaded part of a multipart upload.
type Part struct {
	Number int
	ETag   string
	// Size is what the store holds for the part; it is filled when parts are listed.
	Size int64
	// SHA256 is the SHA-256 of the part in lower-case hex as the store holds it, or empty when the store cannot say. The part is
	// confirmed against it, so bytes that were not the ones declared are never accepted. A completion carries it too: a store that
	// keeps checksums per part (S3) requires each part's to be named when the upload is completed.
	SHA256 string
}

// Store keeps objects by key. Keys are made by the blob part (see ValidateKey).
type Store interface {
	// Kind is "filesystem", "s3", "agent" or "external".
	Kind() string
	// Check writes, reads back and deletes a small probe object.
	Check(ctx context.Context) error
	// Put writes a whole object in one request. size and sha256hex are declared by the caller; the bytes are checked
	// against both as they stream, and an object that does not match is never left behind. Putting the same key again with
	// the same size succeeds (a retry), whatever the bytes of the first write were: a store does not compare them. Another size is
	// ErrExists. The blob part relies on neither: it writes a key once, and a retry carries the same bytes.
	Put(ctx context.Context, key string, body io.Reader, size int64, sha256hex string) error
	// CreateUpload starts a multipart upload of key and returns its ID.
	CreateUpload(ctx context.Context, key string) (uploadID string, err error)
	// UploadPart stores part n; the same part again replaces it, whatever its first bytes
	// were (a retry). The blob part sends the same bytes again, never other ones: the digest of a part is recorded once. The bytes are checked as for Put. The ETag is
	// what CompleteUpload needs.
	UploadPart(ctx context.Context, key, uploadID string, n int, body io.Reader, size int64, sha256hex string) (etag string, err error)
	// ListParts lists the parts the store holds for an upload, in order, with their sizes and ETags.
	ListParts(ctx context.Context, key, uploadID string) ([]Part, error)
	// CompleteUpload makes the object from the parts, in order; afterwards it is there whole or not at all. Completing
	// again, after it succeeded, succeeds.
	CompleteUpload(ctx context.Context, key, uploadID string, parts []Part) error
	// AbortUpload throws an upload and its parts away. An unknown upload is not an error.
	AbortUpload(ctx context.Context, key, uploadID string) error
	// Open reads length bytes from offset (length < 0: to the end). Reading past the end returns what there is.
	Open(ctx context.Context, key string, offset, length int64) (io.ReadCloser, error)
	// Stat returns the size of an object.
	Stat(ctx context.Context, key string) (int64, error)
	// Delete removes an object. A missing object is not an error.
	Delete(ctx context.Context, key string) error
}

// Entry is one object a store lists: its key, size and when it was last written.
type Entry struct {
	Key     string
	Size    int64
	ModTime time.Time
}

// Lister is a store that can list the objects under a prefix, in the order of their keys, a bounded page at a time, after a key
// (empty for the first page). The reconciliation of the stores with the rows uses it; a store that cannot list (one behind an agent)
// is not reconciled. Temporary and partial objects are not listed.
type Lister interface {
	List(ctx context.Context, prefix, after string, limit int) ([]Entry, error)
}

// TemporaryRemover is a store that keeps temporary files beside its objects while it writes them (the filesystem): a write that
// stopped half way (a crash) leaves one, which a listing does not show and which may hold a whole object. RemoveTemporaries removes
// at most limit of those under the prefix (which names a directory: it ends in "/") and returns how many it removed; a write still under way whose temporary file it removed
// fails. The erasure of an Organization calls it, so nothing under the Organization's prefix survives.
type TemporaryRemover interface {
	RemoveTemporaries(ctx context.Context, prefix string, limit int) (int, error)
}

// Upload is a multipart upload that is not completed or aborted: the key it is for, its ID and when it began.
type Upload struct {
	Key       string
	ID        string
	Initiated time.Time
}

// UploadLister is a store that can list the multipart uploads in progress under a prefix, in the order of their keys and then their
// IDs, a bounded page at a time, after a key and an ID (empty for the first page). Parts of an upload that is never completed or
// aborted are bytes no object lists and the store keeps charging for; this is how they are found.
type UploadLister interface {
	ListUploads(ctx context.Context, prefix, afterKey, afterID string, limit int) ([]Upload, error)
}

// Clocked is a store that can say what time it is by its own clock. A signed URL is judged by the store's clock, so a store
// whose clock is far from ours would accept a URL long after it should have expired, or refuse one at once.
type Clocked interface {
	ServerTime(ctx context.Context) (time.Time, error)
}

// Op is what a signed URL allows. There is no operation that lists: no URL is ever made for a prefix.
type Op string

// The operations a signed URL can allow.
const (
	// PutObject writes the whole object.
	PutObject Op = "put-object"
	// PutPart writes one part of a multipart upload.
	PutPart Op = "put-part"
	// GetObject reads the object (the whole of it, or the range the holder asks for).
	GetObject Op = "get-object"
)

// PresignRequest says what one signed URL allows: one key, one operation, and for a write the exact size and digest.
type PresignRequest struct {
	Op       Op
	Key      string
	UploadID string // PutPart only
	Part     int    // PutPart only
	// Size and SHA256 bind the bytes of a write: the URL works for those bytes only, where the store checks them.
	Size    int64
	SHA256  string
	Expires time.Duration
	At      time.Time
}

// Presigned is a signed URL and what the holder must send with it.
type Presigned struct {
	Method string
	URL    string
	// Headers are sent as they are; the signature covers them.
	Headers   map[string]string
	ExpiresAt time.Time
}

// Presigner is a store that can make signed URLs. The result is computed here; no request is made to the store, though the
// credentials to sign with may have to be asked for, under ctx.
type Presigner interface {
	Presign(ctx context.Context, req PresignRequest) (Presigned, error)
}

// Remote is a store whose bytes never pass through this process: the customer's agent, or an outside system the customer
// runs. It makes the signed URLs itself and does the small operations that move no bulk bytes. See package remote.
type Remote interface {
	Kind() string
	Presigner
	CreateUpload(ctx context.Context, key string) (uploadID string, err error)
	ListParts(ctx context.Context, key, uploadID string) ([]Part, error)
	CompleteUpload(ctx context.Context, key, uploadID string, parts []Part) error
	AbortUpload(ctx context.Context, key, uploadID string) error
	Stat(ctx context.Context, key string) (int64, error)
	Delete(ctx context.Context, key string) error
}

// ValidateKey returns an error unless key is a key the backends accept: 1 to MaxKeyLen bytes of lower-case letters, digits,
// '/', '-', '_' and '.', with no "..", no leading or trailing '/' and no empty or "." path segment. A backend checks every key
// it is given, whatever made it.
func ValidateKey(key string) error {
	switch {
	case key == "":
		return errors.New("the object key is empty")
	case len(key) > MaxKeyLen:
		return fmt.Errorf("the object key is %d bytes long, more than the %d allowed", len(key), MaxKeyLen)
	case strings.ContainsFunc(key, func(r rune) bool { return !isKeyByte(r) }):
		return errors.New("the object key has a character other than lower-case letters, digits, '/', '-', '_' and '.'")
	case strings.Contains(key, ".."):
		return errors.New("the object key contains \"..\"")
	}
	for _, seg := range strings.Split(key, "/") {
		if seg == "" || seg == "." {
			return errors.New("the object key has an empty or \".\" path segment (a leading, trailing or doubled '/')")
		}
	}
	return nil
}

func isKeyByte(c rune) bool {
	return 'a' <= c && c <= 'z' || '0' <= c && c <= '9' || strings.ContainsRune("/-_.", c)
}

// IsLowerHex reports whether s is made only of the digits 0-9 and the letters a-f (and is not empty).
func IsLowerHex(s string) bool {
	return s != "" && !strings.ContainsFunc(s, isNotHex)
}

func isNotHex(r rune) bool {
	hexDigit := '0' <= r && r <= '9' || 'a' <= r && r <= 'f'
	return !hexDigit
}

// CheckParts returns an error unless parts is a non-empty list of part numbers in strictly increasing order, each within
// 1..MaxPartNumber, and each with an ETag.
func CheckParts(parts []Part) error {
	if len(parts) == 0 {
		return errors.New("an upload needs at least one part to complete")
	}
	prev := 0
	for _, p := range parts {
		if err := CheckPartNumber(p.Number); err != nil {
			return err
		}
		if p.Number <= prev {
			return fmt.Errorf("the parts must be listed in increasing order of number without repeats; part %d follows part %d", p.Number, prev)
		}
		if p.ETag == "" {
			return fmt.Errorf("part %d has no ETag", p.Number)
		}
		prev = p.Number
	}
	return nil
}

// CheckPartNumber returns an error for a part number outside 1..MaxPartNumber.
func CheckPartNumber(n int) error {
	if n < 1 || n > MaxPartNumber {
		return fmt.Errorf("part number %d is outside 1..%d", n, MaxPartNumber)
	}
	return nil
}

// CheckDeclared returns an error for a size or a digest that cannot be right: a negative size, or a digest that is not 64
// lower-case hex digits.
func CheckDeclared(size int64, sha256hex string) error {
	if size < 0 {
		return fmt.Errorf("the declared size %d is negative", size)
	}
	if size > MaxPartBytes {
		return fmt.Errorf("the declared size %d is above the %d one request may carry", size, int64(MaxPartBytes))
	}
	if len(sha256hex) != 64 || !IsLowerHex(sha256hex) {
		return errors.New("the declared digest is not 64 lower-case hex digits")
	}
	return nil
}

// RandomHex returns n random bytes as lower-case hex.
func RandomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("reading random bytes: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// EmptyReader is what reading past the end of an object returns.
type EmptyReader struct{}

// Read returns end of file.
func (EmptyReader) Read([]byte) (int, error) { return 0, io.EOF }

// Close does nothing.
func (EmptyReader) Close() error { return nil }
