package graph

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// unsafeRune says whether a character is one that the graph does not keep: a control character (NUL, a line break) or a mark that
// changes the direction of writing, which makes text read as something it is not.
func unsafeRune(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) }

// plainText is the one check of every text a writer gives: valid UTF-8 with no unsafe character.
func plainText(s string) bool { return utf8.ValidString(s) && !strings.ContainsFunc(s, unsafeRune) }

// madePlain is text made to pass plainText, each unsafe character and each run of bytes that is not text a space, and cut to at most
// most bytes: for what must be recorded whatever it holds.
func madePlain(s string, most int) string {
	s = strings.Map(func(r rune) rune {
		if unsafeRune(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s[:min(len(s), 4*most)], " "))
	if len(s) > most {
		s = strings.ToValidUTF8(s[:most], "")
	}
	return s
}
