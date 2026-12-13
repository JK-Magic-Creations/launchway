package blob

import (
	"bytes"
	"crypto/sha256"
	"testing"

	"github.com/google/uuid"
)

// What the blind index is made of holds the content scope: the same digest in two scopes is two values, so an index never matches
// across scopes, whatever else a statement filters on.
func TestTheBlindValueOfADigestHoldsItsScope(t *testing.T) {
	d := sha256.Sum256([]byte("content"))
	one, two := uuid.NewSHA1(uuid.NameSpaceURL, []byte("one")), uuid.NewSHA1(uuid.NameSpaceURL, []byte("two"))
	if bytes.Equal(blindValue(one, d[:]), blindValue(two, d[:])) {
		t.Error("one digest in two scopes has one blind value")
	}
	if !bytes.Equal(blindValue(one, d[:]), blindValue(one, d[:])) {
		t.Error("one digest in one scope has two blind values")
	}
	other := sha256.Sum256([]byte("other content"))
	if bytes.Equal(blindValue(one, d[:]), blindValue(one, other[:])) {
		t.Error("two digests in one scope have one blind value")
	}
}
