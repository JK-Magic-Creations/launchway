package api

import (
	"fmt"
	"strings"
)

// A protocol route's pattern is the path after the door's prefix, in segments: a word is a literal segment, {name} is one segment of
// any value, {name...} is one or more segments (at most one in a pattern, which is how a repository's name of several segments is read
// when words follow it), and {org} (first, and only first) is the Organization's slug. A pattern that ends in a slash answers only an
// address that ends in one. The empty pattern is the prefix itself.
type protocolPattern struct {
	segments []patternSegment
	multi    int // the index of the segment that takes several, or -1
	trailing bool
	org      bool
}

type patternSegment struct {
	literal string
	param   string
}

// parsePattern reads a route's pattern, or says what is wrong with it.
func parsePattern(pattern string) (protocolPattern, error) {
	p := protocolPattern{multi: -1, trailing: strings.HasSuffix(pattern, "/")}
	trimmed := strings.Trim(pattern, "/")
	if trimmed == "" {
		if pattern != "" {
			return p, fmt.Errorf("%w: %q has no segment", ErrProtocolRoute, pattern)
		}
		return p, nil
	}
	for i, part := range strings.Split(trimmed, "/") {
		switch {
		case strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}"):
			name := strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(part, "{"), "}"), "...")
			if !protocolWord(name) {
				return p, fmt.Errorf("%w: %q is not a name of a parameter", ErrProtocolRoute, part)
			}
			if strings.HasSuffix(part, "...}") {
				if p.multi >= 0 {
					return p, fmt.Errorf("%w: %q takes several segments twice", ErrProtocolRoute, pattern)
				}
				p.multi = i
			}
			if name == "org" {
				if i != 0 || p.multi == 0 {
					return p, fmt.Errorf("%w: {org} is one segment and the first of %q", ErrProtocolRoute, pattern)
				}
				p.org = true
			}
			p.segments = append(p.segments, patternSegment{param: name})
		case protocolWord(part):
			p.segments = append(p.segments, patternSegment{literal: part})
		default:
			return p, fmt.Errorf("%w: %q is not a literal word or a {parameter}", ErrProtocolRoute, part)
		}
	}
	return p, nil
}

// protocolWord says s is a name or a literal of a pattern: letters, digits, '_', '-' and '.', starting with an alphanumeric or '_'.
func protocolWord(s string) bool {
	if s == "" || len(s) > 64 || s == "." || s == ".." {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !protocolWordByte(s[i], i > 0) {
			return false
		}
	}
	return true
}

// protocolWordByte says c may stand in a word, and '-' and '.' only after its first byte.
func protocolWordByte(c byte, notFirst bool) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || (notFirst && (c == '-' || c == '.'))
}

// shape is what two patterns that answer the same addresses have in common: the literals and where the parameters stand.
func (p protocolPattern) shape() string {
	var b strings.Builder
	for i, s := range p.segments {
		if s.literal != "" {
			b.WriteString(s.literal)
		} else if i == p.multi {
			b.WriteString("{...}")
		} else {
			b.WriteString("{}")
		}
		b.WriteByte('/')
	}
	if p.trailing {
		b.WriteByte('/')
	}
	return b.String()
}

// match reads the part of an address after the prefix: its parameters, and whether the pattern answers it.
func (p protocolPattern) match(rest string) (map[string]string, bool) {
	if strings.HasSuffix(rest, "/") != p.trailing && rest != "" {
		return nil, false
	}
	trimmed := strings.Trim(rest, "/")
	var segs []string
	if trimmed != "" {
		segs = strings.Split(trimmed, "/")
	}
	fixed := len(p.segments)
	if p.multi >= 0 {
		if len(segs) < fixed {
			return nil, false
		}
	} else if len(segs) != fixed {
		return nil, false
	}
	params := map[string]string{}
	at := 0
	for i, s := range p.segments {
		take := 1
		if i == p.multi {
			take = len(segs) - (fixed - 1)
		}
		got := segs[at : at+take]
		at += take
		if s.literal != "" {
			if got[0] != s.literal {
				return nil, false
			}
			continue
		}
		params[s.param] = strings.Join(got, "/")
	}
	return params, true
}

// segmentsClean says every segment of an address is one the door lets through: not empty (apart from the one a trailing slash makes), not
// a dot, no control character or backslash, and at most 255 bytes.
func segmentsClean(rest string) bool {
	if rest == "" {
		return true
	}
	segs := strings.Split(strings.TrimSuffix(rest, "/"), "/")
	for _, s := range segs {
		if s == "" || s == "." || s == ".." || len(s) > 255 || strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f || r == '\\' }) {
			return false
		}
	}
	return true
}

// overlaps says some address is answered by both patterns: two routes that share a method and overlap are ambiguous, and which of them
// serves an address would be settled by the order they were declared in, which no reader of a declaration sees. A multi-segment
// parameter takes one or more segments, so each pattern is read with it taking every length that could matter, and two readings of
// the same length overlap when each of their segments can be one value.
func (p protocolPattern) overlaps(q protocolPattern) bool {
	if p.trailing != q.trailing {
		return false
	}
	longest := len(p.segments) + len(q.segments) + 1
	for pn := 1; pn <= longest; pn++ {
		left := p.reading(pn)
		for qn := 1; qn <= longest; qn++ {
			if right := q.reading(qn); len(left) == len(right) && compatible(left, right) {
				return true
			}
		}
		if p.multi < 0 {
			break
		}
	}
	return false
}

// reading is the pattern's segments with the multi-segment parameter taking n of them: a literal is itself, and a parameter is "".
func (p protocolPattern) reading(n int) []string {
	var out []string
	for i, s := range p.segments {
		take := 1
		if i == p.multi {
			take = n
		}
		for range take {
			out = append(out, s.literal)
		}
	}
	return out
}

func compatible(a, b []string) bool {
	for i := range a {
		if a[i] != "" && b[i] != "" && a[i] != b[i] {
			return false
		}
	}
	return true
}
