package blob

import (
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
)

// newSealer is the sealer of one object, from the key of the object that the key service derived (from the Organization's data
// key, or from a root key the customer holds): the key and its commitment are the key service's, the chunk format this part's.
func newSealer(k crypt.ObjectKey, b Binding, total int64) (*sealer, error) {
	return newSealerWith(k, b.AAD(), noncePrefix(b.Object), total)
}

func newSealerWith(k crypt.ObjectKey, aad []byte, prefix [prefixSize]byte, total int64) (*sealer, error) {
	if k.IsZero() {
		return nil, errors.New("blob: no key for the object")
	}
	aead := k.AEAD()
	if aead.NonceSize() != nonceSize || aead.Overhead() != TagSize {
		return nil, errors.New("blob: the cipher is not a 12-byte-nonce, 16-byte-tag AEAD")
	}
	return &sealer{aead: aead, commit: k.Commitment(), aad: aad, prefix: prefix, total: total}, nil
}

// segmentLabel tells the family of keys of the parts of a growing object from the key of the object it becomes.
const segmentLabel = "\x00lw-blob-segments-v1"

// segmentFamilyBinding is what the family of keys of the parts of a growing object is derived from: the binding of the object and
// the label.
func segmentFamilyBinding(b Binding) []byte { return append(b.AAD(), segmentLabel...) }

// segmentAAD is the binding of one part of a growing object: the binding of the object, the id of the part and where its content
// starts. It is the member its key is derived for and the associated data of each of its chunks, so a chunk opens only in the part
// it was sealed for, of the object it was sealed for, at the place it was sealed for.
func segmentAAD(b Binding, segment uuid.UUID, offset int64) []byte {
	out := append(b.AAD(), segmentLabel...)
	out = append(out, segment[:]...)
	return binary.BigEndian.AppendUint64(out, clampU64(offset))
}

// newSegmentSealer is the sealer of one part of a growing object. The part's id is new for every write, so every part, and every
// write of a part, has a key of its own from the family, with a commitment of its own in its header: no two of them share a key, and
// the nonces under a key are its chunks' indexes.
func newSegmentSealer(f crypt.ObjectKeyFamily, b Binding, segment uuid.UUID, offset, plain int64) (*sealer, error) {
	aad := segmentAAD(b, segment, offset)
	k, err := f.Key(aad)
	if err != nil {
		return nil, fmt.Errorf("deriving the key of a part: %w", err)
	}
	return newSealerWith(k, aad, noncePrefix(segment), chunksOf(plain))
}

// segmentLayout is the cut of one part of a growing object: one sealed stream, as long as its content.
func segmentLayout(plain int64, sealed bool) layout {
	part := max((plain+ChunkSize-1)/ChunkSize*ChunkSize, ChunkSize)
	return layout{plain: plain, partSize: part, sealed: sealed}
}
