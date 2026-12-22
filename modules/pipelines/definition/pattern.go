package definition

import (
	"path"
	"slices"
	"strings"
	"unicode/utf8"
)

// MatchPattern says whether a pattern of a trigger (branches, tags, paths) covers the whole of a name: a branch or a tag without refs/heads/ or
// refs/tags/, or the path of a file. In a pattern
//
//   - * is any run of characters within one part of the name, between slashes, none included;
//   - ** is any run of characters, slashes included, so release/** covers all that is below release/, at any depth;
//   - **/ at the start of a part is any number of whole parts, none included, so **/go.mod covers go.mod in every folder and in the root;
//   - ? is one character, [a-z] and [^a-z] one character in or not in the range, and none of them is a slash.
//
// It is the meaning globMatch gives them in an expression. The match goes over the name once for each part of the pattern, so its time is the
// length of the one times the length of the other and no pattern makes it more. A pattern the parser refused covers nothing.
//
// It is not the match of the refs a secret may be used on (secret_refs), where * and ** both stay within one part of the name.
func MatchPattern(pattern, name string) bool {
	text := []rune(name)
	// at[j] says that what was read of the pattern covers the first j characters of the name.
	at := make([]bool, len(text)+1)
	at[0] = true
	atStart := true
	for pattern != "" {
		token := nextToken(pattern, atStart)
		if token == "" {
			return false
		}
		pattern = pattern[len(token):]
		atStart = token == "/" || token == "**/"
		if matchToken(token, at, text); !slices.Contains(at, true) {
			return false
		}
	}
	return at[len(text)]
}

// nextToken is the first token of a pattern that is not empty: **/ at the start of a part, **, *, a range in brackets, or one character. It is
// empty when a bracket is not closed.
func nextToken(pattern string, atStart bool) string {
	switch {
	case atStart && strings.HasPrefix(pattern, "**/"):
		return "**/"
	case strings.HasPrefix(pattern, "**"):
		return "**"
	case pattern[0] == '[':
		return pattern[:strings.IndexByte(pattern, ']')+1]
	}
	for i := range pattern {
		if i > 0 {
			return pattern[:i]
		}
	}
	return pattern
}

// matchToken moves the table of MatchPattern on by one more token, in place.
func matchToken(token string, at []bool, text []rune) {
	switch token {
	case "**":
		for j := 1; j < len(at); j++ {
			at[j] = at[j] || at[j-1]
		}
	case "**/":
		begun := at[0] // the run may have begun before here
		for j := 1; j < len(at); j++ {
			here := at[j]
			at[j] = here || begun && text[j-1] == '/'
			begun = begun || here
		}
	case "*":
		for j := 1; j < len(at); j++ {
			at[j] = at[j] || at[j-1] && text[j-1] != '/'
		}
	default:
		one := matchOne(token)
		for j := len(at) - 1; j > 0; j-- {
			at[j] = at[j-1] && one(text[j-1])
		}
		at[0] = false
	}
}

// matchOne is the test of one character by a token that stands for one.
func matchOne(token string) func(r rune) bool {
	switch {
	case token == "?":
		return func(r rune) bool { return r != '/' }
	case token[0] == '[':
		return func(r rune) bool {
			ok, err := path.Match(token, string(r))
			return ok && err == nil && r != '/'
		}
	}
	want, _ := utf8.DecodeRuneInString(token)
	return func(r rune) bool { return r == want }
}
