package blob

import (
	"fmt"
	"io"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
)

// ClientSealer is for a client that seals its own uploads (placement SealClient): it cuts and seals the content in exactly the
// layout the control plane expects, so the control plane can check every size without seeing a byte of plaintext. The root key is
// the client's own (crypt.RootKeyLen bytes) and the platform never sees it, nor keeps anything that names it: the key of each object
// is derived from it with the key service's derivation (crypt.DeriveObjectKey), and the commitment in the header of the sealed object
// tells which root key sealed it.
type ClientSealer struct {
	s   *sealer
	lay layout
}

// NewClientSealer prepares to seal plain bytes of a given size in parts of partSize (a multiple of ChunkSize; zero is
// DefaultPartSize), bound to the Organization, the object and the kind. The object is the id of the session, so the sealer is made
// after CreateSession; the AEAD must have a 12-byte nonce and a 16-byte tag (AES-GCM).
func NewClientSealer(root []byte, b Binding, plainSize, partSize int64) (*ClientSealer, error) {
	if partSize == 0 {
		partSize = DefaultPartSize
	}
	lay, err := newLayout(plainSize, partSize, 1, true)
	if err != nil {
		return nil, err
	}
	s, err := clientSealer(root, b, lay)
	if err != nil {
		return nil, err
	}
	return &ClientSealer{s: s, lay: lay}, nil
}

// Parts is how many parts the content has.
func (c *ClientSealer) Parts() int { return c.lay.parts() }

// PartStoredSize is the size of part n once sealed: the size the control plane expects it to be.
func (c *ClientSealer) PartStoredSize(n int) int64 { return c.lay.partStored(n) }

// SealPart seals part n (1-based); plain must be exactly the plaintext of that part. The first part starts with the header.
func (c *ClientSealer) SealPart(n int, plain []byte) ([]byte, error) {
	if n < 1 || n > c.lay.parts() {
		return nil, fmt.Errorf("%w: part %d is outside 1..%d", ErrInvalid, n, c.lay.parts())
	}
	return c.s.sealPart(c.lay, n, plain, c.s.header())
}

// OpenSealed reads a whole sealed object (as stored, for example from a signed URL) and gives the plaintext; every chunk is
// authenticated, so bytes that were changed, cut short, reordered or moved from another object are an error (ErrIntegrity).
func OpenSealed(root []byte, b Binding, plainSize int64, src io.Reader) (io.Reader, error) {
	lay, err := newLayout(plainSize, DefaultPartSize, 1, true)
	if err != nil {
		return nil, err
	}
	s, err := clientSealer(root, b, lay)
	if err != nil {
		return nil, err
	}
	var hdr [HeaderSize]byte
	if _, err = io.ReadFull(src, hdr[:]); err != nil {
		return nil, fmt.Errorf("%w: reading the header: %w", ErrIntegrity, err)
	}
	if err = s.checkHeader(hdr[:]); err != nil {
		return nil, err
	}
	return &openReader{src: io.NopCloser(src), s: s, remain: -1, whole: true, wantPlain: plainSize}, nil
}

// clientSealer derives the key of the object from the client's root key and makes its sealer.
func clientSealer(root []byte, b Binding, lay layout) (*sealer, error) {
	k, err := crypt.DeriveObjectKey(root, b.AAD())
	if err != nil {
		return nil, fmt.Errorf("%w: a root key of %d bytes is needed: %w", ErrInvalid, crypt.RootKeyLen, err)
	}
	return newSealer(k, b, lay.chunks())
}
