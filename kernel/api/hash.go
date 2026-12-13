package api

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/google/uuid"
)

// hashParts names a list of texts: the same list always, and no other.
func hashParts(parts []string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func newID() (uuid.UUID, error) { return uuid.NewV7() }
