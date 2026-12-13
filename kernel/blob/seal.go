package blob

import (
	"bytes"
	"context"
	"crypto/cipher"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/google/uuid"
)

// Binding is what a sealed object is bound to: the Organization, the object and the kind. It is the associated data of every
// chunk, so a chunk cannot be moved to another object, kind or Organization and still open.
type Binding struct {
	Org    uuid.UUID
	Object uuid.UUID
	Kind   string
}

// AAD is the associated data: the three, in a fixed layout.
func (b Binding) AAD() []byte {
	out := make([]byte, 0, 32+len(b.Kind)+2)
	out = append(out, b.Org[:]...)
	out = append(out, b.Object[:]...)
	out = binary.BigEndian.AppendUint16(out, clampU16(len(b.Kind)))
	return append(out, b.Kind...)
}

// MaxEnvelope is the longest wrapped key a Sealer may hand back.
const MaxEnvelope = 4096

// ErrKeysDestroyed means the keys of the Organization were destroyed: what was sealed under them cannot be opened again by anyone,
// and nothing new can be sealed.
var ErrKeysDestroyed = errors.New("blob: the keys of the Organization were destroyed")

// KeySize is the size of the key of an Organization, and of the key a client seals with.
const KeySize = 32

// Sealer is the one thing of key management this package asks of the kernel's key service: the key of an Organization, and its
// destruction. The key of each object is derived from the key of the Organization and the identity of the object here (HKDF-SHA-256),
// so no two objects share a key, and the format of the bytes is owned by this package alone.
type Sealer interface {
	// OrganizationKey returns the Organization's key of the id given (empty: the current key, made the first time it is asked for)
	// and its id. The key is KeySize bytes; the caller does not keep it. A destroyed key is ErrKeysDestroyed.
	OrganizationKey(ctx context.Context, org uuid.UUID, keyID string) (key []byte, id string, err error)
	// DestroyOrganizationKeys destroys every key of the Organization, for good. It is safe to call again, and again after a crash:
	// when it returns nil the keys are gone.
	DestroyOrganizationKeys(ctx context.Context, org uuid.UUID) error
}

const commitSize = 32

const (
	sealMagic   = "LWB1"
	sealVersion = 2
	chunkLog2   = 16
	prefixSize  = 7
	nonceSize   = 12
)

// header is the first HeaderSize bytes of a sealed object: the magic, the version, the log2 of the chunk size, the prefix of the
// nonces, three reserved bytes that are zero, and the key commitment: 32 bytes derived with the key of the object, which say which
// key sealed it. A chunk cipher such as AES-GCM can be made to open under two keys; the commitment, which is checked before any
// chunk is opened, closes that.
type header [HeaderSize]byte

func newHeader(prefix [prefixSize]byte, commit [commitSize]byte) header {
	var h header
	copy(h[:4], sealMagic)
	h[4] = sealVersion
	h[5] = chunkLog2
	copy(h[6:6+prefixSize], prefix[:])
	copy(h[16:], commit[:])
	return h
}

func parseHeader(b []byte) (prefix [prefixSize]byte, commit [commitSize]byte, err error) {
	if len(b) != HeaderSize || string(b[:4]) != sealMagic || b[4] != sealVersion || b[5] != chunkLog2 || !bytes.Equal(b[13:16], []byte{0, 0, 0}) {
		return prefix, commit, fmt.Errorf("%w: the header of the sealed object is not one this version reads", ErrIntegrity)
	}
	copy(prefix[:], b[6:6+prefixSize])
	copy(commit[:], b[16:])
	return prefix, commit, nil
}

// checkHeader reads a header of a sealed object and says whether it belongs to this object and to the key of the sealer.
func (s *sealer) checkHeader(b []byte) error {
	prefix, commit, err := parseHeader(b)
	switch {
	case err != nil:
		return err
	case prefix != s.prefix:
		return fmt.Errorf("%w: the header does not belong to this object", ErrIntegrity)
	case subtle.ConstantTimeCompare(commit[:], s.commit[:]) != 1:
		return fmt.Errorf("%w: the object was not sealed with this key", ErrIntegrity)
	}
	return nil
}

func (s *sealer) header() header { return newHeader(s.prefix, s.commit) }

// nonce is the prefix, the index of the chunk (4 bytes, big-endian) and a byte that is 1 for the last chunk of the object only,
// so an object cut short at a chunk boundary does not open: its last chunk was not sealed as the last.
func nonce(prefix [prefixSize]byte, index int64, final bool) []byte {
	n := make([]byte, nonceSize)
	copy(n, prefix[:])
	binary.BigEndian.PutUint32(n[prefixSize:], clampU32(index))
	if final {
		n[nonceSize-1] = 1
	}
	return n
}

// sealer is a key, a binding and the nonce prefix of one object, with what sealing and opening a chunk take.
type sealer struct {
	aead   cipher.AEAD
	aad    []byte
	prefix [prefixSize]byte
	commit [commitSize]byte
	total  int64 // chunks of the whole object
}

func (s *sealer) chunk(plain []byte, index int64) []byte {
	return s.aead.Seal(nil, nonce(s.prefix, index, index == s.total-1), plain, s.aad)
}

func (s *sealer) open(sealed []byte, index int64) ([]byte, error) {
	plain, err := s.aead.Open(nil, nonce(s.prefix, index, index == s.total-1), sealed, s.aad)
	if err != nil {
		return nil, fmt.Errorf("%w: chunk %d does not authenticate", ErrIntegrity, index)
	}
	return plain, nil
}

// sealPart seals part n of an object: the plaintext of the part (the layout says how long it must be), with the header first
// when it is the first part.
func (s *sealer) sealPart(l layout, n int, plain []byte, h header) ([]byte, error) {
	if int64(len(plain)) != l.partPlain(n) {
		return nil, fmt.Errorf("%w: part %d has %d bytes, not %d", ErrInvalid, n, len(plain), l.partPlain(n))
	}
	out := make([]byte, 0, l.partStored(n))
	if n == 1 {
		out = append(out, h[:]...)
	}
	first := l.firstChunk(n)
	for i := int64(0); i < chunksOf(int64(len(plain))); i++ {
		lo := i * ChunkSize
		hi := min(lo+ChunkSize, int64(len(plain)))
		out = append(out, s.chunk(plain[lo:hi], first+i)...)
	}
	return out, nil
}

// sealStream seals part n of an object from a reader of its plaintext, a chunk at a time: only one chunk of plaintext is held,
// and the output is the sealed part. The reader must give exactly the plaintext of the part; a reader that fails (a digest or a
// size that is not as declared) fails the seal with ErrIntegrity, including a failure it reports along with the last bytes.
func (s *sealer) sealStream(l layout, n int, src io.Reader, h header) ([]byte, error) {
	want := l.partPlain(n)
	out := make([]byte, 0, l.partStored(n))
	if n == 1 {
		out = append(out, h[:]...)
	}
	first := l.firstChunk(n)
	buf := make([]byte, ChunkSize)
	for i := int64(0); i < chunksOf(want); i++ {
		take := min(int64(ChunkSize), want-i*ChunkSize)
		if err := fillBuffer(src, buf[:take]); err != nil {
			return nil, fmt.Errorf("%w: reading part %d: %w", ErrIntegrity, n, err)
		}
		out = append(out, s.chunk(buf[:take], first+i)...)
	}
	var one [1]byte
	if m, err := src.Read(one[:]); m != 0 || !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: reading the end of part %d: %w", ErrIntegrity, n, errors.Join(err, errMoreBytes(m), errNoEnd))
	}
	return out, nil
}

var errNoEnd = errors.New("the reader did not end where the part ends")

func errMoreBytes(m int) error {
	if m > 0 {
		return errors.New("there are more bytes than declared")
	}
	return nil
}

// fillBuffer reads exactly len(p) bytes, and returns an error the reader gave even when it gave it with the last of them.
func fillBuffer(src io.Reader, p []byte) error {
	n := 0
	for n < len(p) {
		m, err := src.Read(p[n:])
		n += m
		if err != nil && (!errors.Is(err, io.EOF) || n < len(p)) {
			if errors.Is(err, io.EOF) {
				return io.ErrUnexpectedEOF
			}
			return err
		}
		if m == 0 && err == nil {
			return io.ErrNoProgress
		}
	}
	return nil
}

// openReader decrypts a sealed stream that starts at chunk first and gives the plaintext from skip bytes into it, for length
// bytes (negative: to the end).
type openReader struct {
	src    io.ReadCloser
	s      *sealer
	next   int64 // index of the next chunk to read
	skip   int64
	remain int64 // -1 for no limit
	plain  []byte
	buf    []byte
	err    error
	ended  bool
	// whole says the reader reads the whole object, whose plaintext is wantPlain bytes: it must give exactly those.
	whole     bool
	wantPlain int64
	produced  int64
}

// atEnd is the end of the last chunk: the stream must end there, or bytes were added after the object.
func (r *openReader) atEnd() error {
	if r.ended {
		return io.EOF
	}
	r.ended = true
	if r.whole && r.produced != r.wantPlain {
		r.err = fmt.Errorf("%w: the object holds %d bytes, not the %d it should", ErrIntegrity, r.produced, r.wantPlain)
		return r.err
	}
	var one [1]byte
	switch n, err := io.ReadFull(r.src, one[:]); {
	case n > 0:
		r.err = fmt.Errorf("%w: there are bytes after the last chunk", ErrIntegrity)
		return r.err
	case err != nil && !errors.Is(err, io.EOF):
		r.err = err
		return r.err
	}
	return io.EOF
}

func (r *openReader) Read(p []byte) (int, error) {
	for len(r.plain) == 0 {
		if r.err != nil {
			return 0, r.err
		}
		if r.remain == 0 {
			return 0, io.EOF
		}
		if r.next >= r.s.total {
			return 0, r.atEnd()
		}
		r.fill()
	}
	n := copy(p, r.plain)
	if r.remain >= 0 {
		n = int(min(int64(n), r.remain))
		r.remain -= int64(n)
	}
	r.plain = r.plain[n:]
	if r.remain == 0 {
		r.plain = nil
	}
	return n, nil
}

// fill reads and opens the next chunk.
func (r *openReader) fill() {
	want := ChunkSize + TagSize
	if cap(r.buf) < want {
		r.buf = make([]byte, want)
	}
	n, err := io.ReadFull(r.src, r.buf[:want])
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		r.err = fmt.Errorf("reading the stored object: %w", err)
		return
	}
	if n == 0 {
		r.err = fmt.Errorf("%w: the stored object ends before chunk %d", ErrIntegrity, r.next)
		return
	}
	plain, oerr := r.s.open(r.buf[:n], r.next)
	if oerr != nil {
		r.err = oerr
		return
	}
	r.next++
	r.produced += int64(len(plain))
	if r.skip > 0 {
		cut := min(r.skip, int64(len(plain)))
		plain, r.skip = plain[cut:], r.skip-cut
	}
	r.plain = plain
}

func (r *openReader) Close() error { return r.src.Close() }
