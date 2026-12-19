package faces

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// UnsafeRune says whether a character must not reach a terminal or an agent as it is: a control character other than the line end and the tab, DEL,
// a C1 control (U+0080 to U+009F, which includes the single-byte escape U+009B) or a character that turns the text around (the
// bidirectional marks and overrides), which could make a line read differently from what it says.
func UnsafeRune(r rune) bool {
	switch {
	case r == '\n' || r == '\t':
		return false
	case r < ' ' || r == 0x7f || (r >= 0x80 && r <= 0x9f):
		return true
	case r == 0x061c || r == 0x200e || r == 0x200f || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069):
		return true
	}
	return false
}

// CleanText replaces every unsafe character of a text by a space. Everything the program prints passes through it, whoever wrote the text
// (the server, the contract, a commit message in an answer).
func CleanText(text string) string {
	return strings.Map(func(r rune) rune {
		if UnsafeRune(r) {
			return ' '
		}
		return r
	}, text)
}

// CleanJSON makes the text of a JSON answer safe to print without changing what it says: insignificant white space is removed (which
// removes any carriage return outside a string), and an unsafe character inside a string is written as its \uXXXX escape, which a JSON
// reader reads as the same character. Text that is not JSON is cleaned as plain text.
func CleanJSON(body []byte) []byte {
	var compact bytes.Buffer
	if err := json.Compact(&compact, body); err != nil {
		return []byte(CleanText(string(body)))
	}
	var out strings.Builder
	for _, r := range compact.String() {
		if UnsafeRune(r) {
			fmt.Fprintf(&out, "\\u%04x", r)
			continue
		}
		out.WriteRune(r)
	}
	return []byte(out.String())
}
