package api

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// ETagOf makes a strong ETag from the parts that identify a version of a resource: its id and its version number or the
// time it was last changed. The parts are hashed, so the tag says nothing about the resource and two versions do not share
// one. Use something that changes whenever what the answer shows changes.
func ETagOf(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return `"` + hex.EncodeToString(h.Sum(nil))[:32] + `"`
}

// CheckIfMatch says whether the If-Match header of the request allows a change to the version whose ETag is current. It
// returns nil when the header is "*" or lists current, and the precondition_failed error when it does not: the object
// changed since the caller read it. A request with no If-Match is allowed here; an operation that needs one declares
// x-launchway-concurrency: etag, and then the server has already answered precondition_required. The weak form of current
// (W/"...") is accepted: see matchesETag.
func (c *Call) CheckIfMatch(current string) error {
	header, ok := c.Header("If-Match")
	if !ok || matchesETag(header, current) {
		return nil
	}
	return NewError("precondition_failed", "The version you changed is not the current one. Read the object again.")
}

// matchesETag says whether a header of ETags (If-Match or If-None-Match) names current. A weak tag with the same value
// matches in both: our tags name a version of an object, not the bytes of an answer, and a proxy that compresses or
// otherwise transforms an answer (a CDN) marks its tag weak, so the caller sends back W/"..." for the version it read.
func matchesETag(header, current string) bool {
	for _, item := range strings.Split(header, ",") {
		item = strings.TrimSpace(item)
		if item == "*" || strings.TrimPrefix(item, "W/") == current {
			return true
		}
	}
	return false
}
