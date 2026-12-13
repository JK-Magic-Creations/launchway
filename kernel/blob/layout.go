package blob

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
)

// The sizes of the sealed format; docs/internals/blob/index.md has the byte layout.
const (
	// ChunkSize is the plaintext of one chunk of a sealed object.
	ChunkSize = 64 << 10
	// TagSize is the authentication tag each chunk carries.
	TagSize = 16
	// HeaderSize is the header at the start of a sealed object.
	HeaderSize = 48
	// DefaultPartSize is the part size when the caller does not choose one.
	DefaultPartSize = 8 << 20
)

// The digest algorithms of an object.
const (
	// AlgSHA256 is the SHA-256 of the stored bytes: the object was written in one piece.
	AlgSHA256 = "sha256"
	// AlgSHA256Parts is the root of the digests of the parts, see PartsRoot: the object was written in several.
	AlgSHA256Parts = "sha256-parts"
)

// layout is how the bytes of one object are cut into parts and, if sealed, into chunks. It is a function of three numbers, so the
// control plane and a client that seals agree on every size without exchanging a table.
type layout struct {
	plain, partSize int64
	sealed          bool
}

// newLayout fixes the cut of an object. minPart is the smallest part a store takes for any part but the last: a multipart object
// whose parts are smaller is refused (a stored object already made is read with 1, since the part size it was made with was
// accepted then).
func newLayout(plain, partSize, minPart int64, sealed bool) (layout, error) {
	switch {
	case plain < 0:
		return layout{}, fmt.Errorf("%w: the size %d is negative", ErrInvalid, plain)
	case partSize <= 0:
		return layout{}, fmt.Errorf("%w: the part size %d is not positive", ErrInvalid, partSize)
	case sealed && partSize%ChunkSize != 0:
		return layout{}, fmt.Errorf("%w: the part size %d is not a multiple of the chunk size %d", ErrInvalid, partSize, ChunkSize)
	}
	l := layout{plain: plain, partSize: partSize, sealed: sealed}
	if l.parts() > store.MaxPartNumber {
		return layout{}, fmt.Errorf("%w: %d bytes in parts of %d need more than %d parts", ErrInvalid, plain, partSize, store.MaxPartNumber)
	}
	if l.parts() > 1 && partSize < minPart {
		return layout{}, fmt.Errorf("%w: parts of %d bytes are below the %d the stores need", ErrInvalid, partSize, minPart)
	}
	return l, nil
}

// parts is how many parts there are: one for an empty object.
func (l layout) parts() int {
	if l.plain == 0 {
		return 1
	}
	return int((l.plain + l.partSize - 1) / l.partSize)
}

// partPlain is the plaintext of part n (1-based).
func (l layout) partPlain(n int) int64 {
	if n < l.parts() {
		return l.partSize
	}
	return l.plain - int64(l.parts()-1)*l.partSize
}

func chunksOf(plain int64) int64 {
	if plain == 0 {
		return 1
	}
	return (plain + ChunkSize - 1) / ChunkSize
}

// chunks is the number of chunks of the whole sealed object.
func (l layout) chunks() int64 { return chunksOf(l.plain) }

// firstChunk is the index of the first chunk of part n.
func (l layout) firstChunk(n int) int64 { return int64(n-1) * (l.partSize / ChunkSize) }

// stored is the size of the bytes in the store: the plaintext, or the sealed stream.
func (l layout) stored() int64 {
	if !l.sealed {
		return l.plain
	}
	return HeaderSize + l.plain + l.chunks()*TagSize
}

// partStored is the size of part n in the store.
func (l layout) partStored(n int) int64 {
	p := l.partPlain(n)
	if !l.sealed {
		return p
	}
	size := p + chunksOf(p)*TagSize
	if n == 1 {
		size += HeaderSize
	}
	return size
}

// sealedSize is the size of the sealed stream of a plaintext of plain bytes.
func sealedSize(plain int64) int64 { return HeaderSize + plain + chunksOf(plain)*TagSize }

// partsLabel is the domain separator of the root of a multipart object's digest.
const partsLabel = "lw-blob-parts-v1\x00"

// PartsRoot is the digest of an object written in parts: SHA-256 of the label, the part size and the number of parts (8 bytes
// each, big-endian), and the SHA-256 digests of the parts in order. It is computed from the digests the parts were verified
// with when they arrived, so committing an object of any size reads none of its bytes again; and it commits to the cut of the
// object, so the same bytes cut differently have another root.
func PartsRoot(partSize int64, digests [][]byte) []byte {
	h := sha256.New()
	h.Write([]byte(partsLabel))
	var n [8]byte
	binary.BigEndian.PutUint64(n[:], clampU64(partSize))
	h.Write(n[:])
	binary.BigEndian.PutUint64(n[:], clampU64(int64(len(digests))))
	h.Write(n[:])
	for _, d := range digests {
		h.Write(d)
	}
	return h.Sum(nil)
}

// clamp32 is n held to what an int32 can carry.
func clamp32(n int) int32 {
	if n > math.MaxInt32 {
		return math.MaxInt32
	}
	if n < math.MinInt32 {
		return math.MinInt32
	}
	return int32(n)
}

// clampU16 is n held to what a uint16 can carry.
func clampU16(n int) uint16 {
	if n > math.MaxUint16 {
		return math.MaxUint16
	}
	if n < 0 {
		return 0
	}
	return uint16(n)
}

// clampU32 is n held to what a uint32 can carry.
func clampU32(n int64) uint32 {
	if n > math.MaxUint32 {
		return math.MaxUint32
	}
	if n < 0 {
		return 0
	}
	return uint32(n)
}

// clampU64 is n held to what a uint64 can carry: never below zero.
func clampU64(n int64) uint64 {
	if n < 0 {
		return 0
	}
	return uint64(n)
}
