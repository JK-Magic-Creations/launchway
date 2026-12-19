package cli

import (
	"errors"
	"io"
	"strings"
)

// ErrBadToken means a token is empty, too long or holds a space or a control character.
var ErrBadToken = errors.New("cli: that is not a token: it is empty, over 4096 characters, or holds a space or a control character")

// maxToken is the most a token (or a file holding one) may be.
const maxToken = 4096

// cleanToken trims the line ends and the blanks around a token and refuses what cannot be one.
func cleanToken(text string) (string, error) {
	token := strings.TrimSpace(text)
	if token == "" || len(token) > maxToken || strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return "", ErrBadToken
	}
	return token, nil
}

// readToken reads one token from a reader: its first line, at most maxToken bytes.
func readToken(r io.Reader) (string, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxToken+2))
	if err != nil {
		return "", err
	}
	line, _, _ := strings.Cut(string(data), "\n")
	return cleanToken(line)
}
