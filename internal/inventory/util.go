package inventory

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"regexp"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/store"
)

func stableHash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])[:16]
}

var nonName = regexp.MustCompile(`[^a-z0-9]+`)

// Slug makes a Squadron name from a service's name: lower-case letters, digits and hyphens.
func Slug(s string) string {
	s = strings.Trim(nonName.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 60 {
		s = strings.Trim(s[:60], "-")
	}
	return s
}

func isNotFound(err error) bool { return errors.Is(err, store.ErrNotFound) }

var errEOF = io.EOF
