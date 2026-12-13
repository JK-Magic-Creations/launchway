package access

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"strings"

	"github.com/google/uuid"
)

// A token is what a cookie carries: the id of its row and a random secret, as URL-safe base64. The row keeps only the SHA-256 of
// the secret under a label of the token's purpose, sealed with the row's id as the row: a copy of the table is no token, and a
// verifier made for one purpose is no verifier for another.
const (
	secretBytes = 32
	tokenChars  = 64
)

// The purposes a verifier is made for.
const (
	purposeSession  = "session"
	purposeCeremony = "ceremony"
	purposeCode     = "host code"
)

// newSecret returns n random bytes.
func newSecret(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}

// newRowID returns a random id: a row a cookie names is not found by guessing from the time it was made.
func newRowID() (uuid.UUID, error) { return uuid.NewRandom() }

// newToken makes a token for a new row: its id, its secret and the text the cookie carries.
func newToken() (uuid.UUID, []byte, string, error) {
	id, err := newRowID()
	if err != nil {
		return uuid.Nil, nil, "", err
	}
	secret, err := newSecret(secretBytes)
	if err != nil {
		return uuid.Nil, nil, "", err
	}
	return id, secret, base64.RawURLEncoding.EncodeToString(append(id[:], secret...)), nil
}

// parseToken reads the text of a cookie; false for anything that is not a token.
func parseToken(text string) (uuid.UUID, []byte, bool) {
	if len(text) != tokenChars {
		return uuid.Nil, nil, false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(text)
	if err != nil || len(raw) != 16+secretBytes {
		return uuid.Nil, nil, false
	}
	id, err := uuid.FromBytes(raw[:16])
	if err != nil || id == uuid.Nil {
		return uuid.Nil, nil, false
	}
	return id, raw[16:], true
}

// verifier is what a row keeps of a secret: the SHA-256 of the purpose's label and the secret.
func verifier(purpose string, secret []byte) []byte {
	h := sha256.New()
	h.Write([]byte("launchway access " + purpose + "\x00"))
	h.Write(secret)
	return h.Sum(nil)
}

// sameVerifier compares in constant time.
func sameVerifier(a, b []byte) bool {
	return len(a) == sha256.Size && subtle.ConstantTimeCompare(a, b) == 1
}

// The host codes: 128 random bits written as "lwc_" and lower-case base32 in groups of four, which a person can type. The
// decoding is strict: the last character carries 3 bits and 2 unused ones, and a text whose unused bits are set is not a code,
// so one code has one spelling (up to case, dashes and spaces).
const (
	codePrefix = "lwc_"
	codeBytes  = 16
)

func codeEncoding() *base32.Encoding {
	return base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)
}

// newCode makes a host code: its secret and the text the host prints.
func newCode() ([]byte, string, error) {
	secret, err := newSecret(codeBytes)
	if err != nil {
		return nil, "", err
	}
	plain := codeEncoding().EncodeToString(secret)
	var groups []string
	for i := 0; i < len(plain); i += 4 {
		groups = append(groups, plain[i:min(i+4, len(plain))])
	}
	return secret, codePrefix + strings.Join(groups, "-"), nil
}

// parseCode reads a code as a person typed it: the prefix, then the groups, with the dashes and spaces they may or may not have
// typed, in either case. Only the code's own alphabet is read: a character that folds to one of its letters (the Kelvin sign
// to k) or space that is not ASCII is no code.
func parseCode(text string) ([]byte, bool) {
	for i := range len(text) {
		if !inCodeAlphabet(text[i]) {
			return nil, false
		}
	}
	body, ok := strings.CutPrefix(strings.ToLower(strings.Trim(text, " \t")), codePrefix)
	if !ok {
		return nil, false
	}
	body = strings.NewReplacer("-", "", " ", "").Replace(body)
	secret, err := codeEncoding().DecodeString(body)
	if err != nil || len(secret) != codeBytes || codeEncoding().EncodeToString(secret) != body {
		return nil, false
	}
	return secret, true
}

// inCodeAlphabet says whether a byte can be in a typed host code: an ASCII letter, a digit, the underscore of the prefix, a
// dash, a space or a tab. The decoding then refuses what is not in the code's own alphabet.
func inCodeAlphabet(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '_' || c == '-' || c == ' ' || c == '\t'
}

// personCodePrefix starts a person's recovery code, which carries the code's id: a code is found by its id, so the tries of one
// person's code never touch another's.
const personCodePrefix = "lwp_"

// newPersonCode makes a person's recovery code for the row id: its secret and the text the host prints.
func newPersonCode(id uuid.UUID) ([]byte, string, error) {
	secret, err := newSecret(codeBytes)
	if err != nil {
		return nil, "", err
	}
	return secret, personCodeText(id, secret), nil
}

// personCodeText is the text of a person's recovery code: its prefix, then the id and the secret in groups of four.
func personCodeText(id uuid.UUID, secret []byte) string {
	plain := codeEncoding().EncodeToString(append(append([]byte{}, id[:]...), secret...))
	var groups []string
	for i := 0; i < len(plain); i += 4 {
		groups = append(groups, plain[i:min(i+4, len(plain))])
	}
	return personCodePrefix + strings.Join(groups, "-")
}

// parsePersonCode reads a person's recovery code in its one spelling: the id and the secret.
func parsePersonCode(text string) (uuid.UUID, []byte, bool) {
	for i := range len(text) {
		if !inCodeAlphabet(text[i]) {
			return uuid.Nil, nil, false
		}
	}
	body, ok := strings.CutPrefix(strings.ToLower(strings.Trim(text, " \t")), personCodePrefix)
	if !ok {
		return uuid.Nil, nil, false
	}
	body = strings.NewReplacer("-", "", " ", "").Replace(body)
	raw, err := codeEncoding().DecodeString(body)
	if err != nil || len(raw) != 16+codeBytes || codeEncoding().EncodeToString(raw) != body {
		return uuid.Nil, nil, false
	}
	id, err := uuid.FromBytes(raw[:16])
	if err != nil || id == uuid.Nil {
		return uuid.Nil, nil, false
	}
	return id, raw[16:], true
}
