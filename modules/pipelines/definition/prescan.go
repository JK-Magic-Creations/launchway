package definition

import (
	"fmt"
	"strings"
)

// prescan reads the text once, before the YAML library builds a tree of it, for what must be refused whatever
// the tree would hold: nesting far beyond the limit, a second document, and a tag. It costs one pass over text
// that is already no larger than the file limit, and it holds no tree. It follows quoted text, comments and
// block text, so that a bang or a bracket in them is not mistaken for structure.
//
// It is a guard, not the judge: it refuses only what is plainly too deep, and the exact limit is judged on the
// tree after it is built. It errs toward accepting, so a valid file is never refused here.
func (p *parser) prescan() bool {
	s := &prescanner{p: p}
	for i, line := range p.lines {
		if !s.line(i+1, line) {
			return false
		}
	}
	return true
}

type prescanner struct {
	p *parser
	// quote is the quote character of a quoted text that continues from an earlier line, or 0.
	quote rune
	// block is true inside block text (after | or >) until a line indented no more than blockIndent.
	block       bool
	blockIndent int
	flow        int
	indents     []int
	content     bool // something has been read in the current document
	ended       bool // the document was ended by ...
}

// documentMarker reports whether line is a --- or ... marker at the start of a line.
func documentMarker(line, marker string) bool {
	return strings.HasPrefix(line, marker) && (len(line) == 3 || line[3] == ' ' || line[3] == '\t')
}

func (s *prescanner) line(n int, line string) bool {
	if s.block {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || leadingSpaces(line) > s.blockIndent {
			return true
		}
		s.block = false
	}
	if s.quote == 0 {
		switch {
		case documentMarker(line, "---"):
			if s.content || s.ended {
				return s.second(n)
			}
			line = "   " + line[3:]
		case documentMarker(line, "..."):
			s.ended, s.content = true, false
			return true
		}
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimLeft(line, " "), "#") {
			return true
		}
		if s.ended {
			return s.second(n)
		}
		s.content = true
		if s.flow == 0 {
			if !s.indent(n, leadingSpaces(line)) {
				return false
			}
		}
	}
	return s.chars(n, line)
}

func leadingSpaces(line string) int {
	return len(line) - len(strings.TrimLeft(line, " "))
}

func (s *prescanner) second(n int) bool {
	s.p.failAt(n, 1, "", CodeSyntax, "the file holds more than one YAML document", "a file is one pipeline; put each pipeline in its own file under "+PipelinesDir)
	return false
}

// indent follows the block indentation. A level is a deeper indent than the line before; the count never exceeds
// the depth of the tree, apart from text that continues over several lines, so only twice the limit is refused.
func (s *prescanner) indent(n, indent int) bool {
	for len(s.indents) > 0 && indent < s.indents[len(s.indents)-1] {
		s.indents = s.indents[:len(s.indents)-1]
	}
	if len(s.indents) == 0 || indent > s.indents[len(s.indents)-1] {
		s.indents = append(s.indents, indent)
	}
	return s.depth(n, indent+1)
}

func (s *prescanner) depth(n, col int) bool {
	if len(s.indents)+s.flow > 2*s.p.limits.YAMLDepth {
		s.p.failLimitAt(n, col, "yaml_depth", fmt.Sprintf("the file nests values more than %d levels deep", s.p.limits.YAMLDepth), "flatten the structure")
		return false
	}
	return true
}

// chars reads one line character by character.
func (s *prescanner) chars(n int, line string) bool {
	runes := []rune(line)
	col := 0
	start := true // the next character starts a token
	if s.quote != 0 {
		col = s.closeQuote(runes, 0)
		if s.quote != 0 {
			return true
		}
		start = false
	}
	for col < len(runes) {
		r := runes[col]
		switch {
		case r == ' ' || r == '\t':
			col++
			continue
		case r == '#' && (col == 0 || runes[col-1] == ' ' || runes[col-1] == '\t'):
			return true
		case s.flow > 0 && (r == ']' || r == '}'):
			s.flow--
			col++
			start = false
			continue
		case !start && !isTokenOpener(runes, col):
			col++
			continue
		}
		// a token starts here
		switch {
		case r == '!':
			s.p.failAt(n, col+1, "", CodeSyntax, "a tag is not supported: every value is plain text, a number, true or false, a list or a mapping", "remove the tag")
			return false
		case r == '\'' || r == '"':
			s.quote = r
			col = s.closeQuote(runes, col+1)
			start = false
			if s.quote != 0 {
				return true
			}
			continue
		case r == '[' || r == '{':
			s.flow++
			if !s.depth(n, col+1) {
				return false
			}
			col++
			start = true
			continue
		case (r == '|' || r == '>') && blockHeader(runes[col:]):
			s.block, s.blockIndent = true, blockParent(runes, col)
			return true
		}
		col++
		start = r == ',' || r == '[' || r == '{' || (r == '-' && col < len(runes) && runes[col] == ' ') || (r == '?' && col < len(runes) && runes[col] == ' ')
		if r == ':' && (col >= len(runes) || runes[col] == ' ' || runes[col] == '\t') {
			start = true
		}
	}
	return true
}

// isTokenOpener reports whether the character at col begins a token although other text comes before it on the
// line: it does when it follows a space and the text before the space ended in an indicator (:, -, [, {, ,, ?)
// or when it follows an indicator directly inside a flow collection.
func isTokenOpener(runes []rune, col int) bool {
	i := col - 1
	spaced := false
	for i >= 0 && (runes[i] == ' ' || runes[i] == '\t') {
		i--
		spaced = true
	}
	if i < 0 {
		return true
	}
	switch runes[i] {
	case ':', '-', '?':
		return spaced
	case '[', '{', ',':
		return true
	}
	return false
}

// closeQuote reads a quoted text from from and returns the position after its closing quote. When the text goes
// on over the next line, s.quote stays set.
func (s *prescanner) closeQuote(runes []rune, from int) int {
	for i := from; i < len(runes); i++ {
		switch {
		case s.quote == '"' && runes[i] == '\\':
			i++
		case runes[i] == s.quote:
			if s.quote == '\'' && i+1 < len(runes) && runes[i+1] == '\'' {
				i++
				continue
			}
			s.quote = 0
			return i + 1
		}
	}
	return len(runes)
}

// blockHeader reports whether the text from a | or > is a block header: indicators, then nothing or a comment.
func blockHeader(runes []rune) bool {
	i := 1
	for i < len(runes) && (runes[i] == '+' || runes[i] == '-' || runes[i] >= '0' && runes[i] <= '9') {
		i++
	}
	rest := strings.TrimSpace(string(runes[i:]))
	return rest == "" || strings.HasPrefix(rest, "#")
}

// blockParent is the column of the node the block text belongs to: the key before the header, or the dash.
func blockParent(runes []rune, header int) int {
	col := 0
	for col < len(runes) && runes[col] == ' ' {
		col++
	}
	parent := col
	for col+1 < len(runes) && runes[col] == '-' && runes[col+1] == ' ' {
		parent = col
		col += 2
		for col < len(runes) && runes[col] == ' ' {
			col++
		}
	}
	if strings.Contains(string(runes[col:header]), ":") {
		parent = col
	}
	return parent
}
