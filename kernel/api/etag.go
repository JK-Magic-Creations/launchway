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
// x-launchway-concurrency: etag, and then the server has already answered precondition_required.
func (c *Call) CheckIfMatch(current string) error {
	header, ok := c.Header("If-Match")
	if !ok || matchesETag(header, current, false) {
		return nil
	}
	return NewError("precondition_failed", "The version you changed is not the current one. Read the object again.")
}

// matchesETag says whether a header of ETags (If-Match or If-None-Match) names current. A strong comparison (If-Match)
// never matches a weak tag; a weak one (If-None-Match) matches a weak tag with the same value.
func matchesETag(header, current string, weak bool) bool {
	for _, item := range strings.Split(header, ",") {
		item = strings.TrimSpace(item)
		if item == "*" {
			return true
		}
		if strings.HasPrefix(item, "W/") {
			if !weak {
				continue
			}
			item = strings.TrimPrefix(item, "W/")
		}
		if item == current {
			return true
		}
	}
	return false
}
