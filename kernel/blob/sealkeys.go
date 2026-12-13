package blob

import (
	"errors"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
)

// newSealer is the sealer of one object, from the key of the object that the key service derived (from the Organization's data
// key, or from a root key the customer holds): the key and its commitment are the key service's, the chunk format this part's.
func newSealer(k crypt.ObjectKey, b Binding, total int64) (*sealer, error) {
	if k.IsZero() {
		return nil, errors.New("blob: no key for the object")
	}
	aead := k.AEAD()
	if aead.NonceSize() != nonceSize || aead.Overhead() != TagSize {
		return nil, errors.New("blob: the cipher is not a 12-byte-nonce, 16-byte-tag AEAD")
	}
	return &sealer{aead: aead, commit: k.Commitment(), aad: b.AAD(), prefix: noncePrefix(b.Object), total: total}, nil
}
