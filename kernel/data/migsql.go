package data

import (
	"regexp"
	"strings"
)

// maskedSQL is the text of a migration with what the start-up check must not read blanked out, byte for byte, so that a position in
// it is a position in the file: comments (a line one, and a block one, which PostgreSQL lets nest), and the inside of a quoted
// text and of a dollar-quoted body (a quoted identifier is kept, and skipped over, so that what it holds is not read as a comment). A statement in a comment, in a function's body or in the text a function
// runs is not one of the file's own. bodies maps the start of the inside of each dollar-quoted body to its end.
type maskedSQL struct {
	text   string
	bodies map[int]int
}

func maskSQL(sql string) maskedSQL {
	out := []byte(sql)
	bodies := map[int]int{}
	blank := func(from, to int) {
		for i := from; i < to; i++ {
			if out[i] != '\n' {
				out[i] = ' '
			}
		}
	}
	for i := 0; i < len(sql); {
		switch {
		case strings.HasPrefix(sql[i:], "--"):
			end := i + lineEnd(sql[i:])
			blank(i, end)
			i = end
		case strings.HasPrefix(sql[i:], "/*"):
			end := blockCommentEnd(sql, i)
			blank(i, end)
			i = end
		case sql[i] == '\'' || sql[i] == '"':
			end := closingQuote(sql, i)
			if sql[i] == '\'' {
				blank(i+1, end-1)
			}
			i = end
		case sql[i] == '$' && dollarTag.MatchString(sql[i:]):
			tag := dollarTag.FindString(sql[i:])
			from := i + len(tag)
			end := strings.Index(sql[from:], tag)
			if end < 0 {
				i = from
				continue
			}
			bodies[from] = from + end
			blank(from, from+end)
			i = from + end + len(tag)
		default:
			i++
		}
	}
	return maskedSQL{text: string(out), bodies: bodies}
}

// lineEnd is the length of the text up to the end of its first line, the line break not counted.
func lineEnd(text string) int {
	if end := strings.IndexByte(text, '\n'); end >= 0 {
		return end
	}
	return len(text)
}

// blockCommentEnd is the position after the block comment that starts at start; PostgreSQL lets block comments nest.
func blockCommentEnd(sql string, start int) int {
	end, depth := start+2, 1
	for end < len(sql) && depth > 0 {
		switch {
		case strings.HasPrefix(sql[end:], "/*"):
			depth++
			end += 2
		case strings.HasPrefix(sql[end:], "*/"):
			depth--
			end += 2
		default:
			end++
		}
	}
	return end
}

// dollarTag is the opening of a dollar-quoted body: $$ or $name$.
var dollarTag = regexp.MustCompile(`^\$(?:[A-Za-z_][A-Za-z0-9_]*)?\$`)

// closingQuote is the position after the quote that closes the one at start; a doubled quote is part of the text.
func closingQuote(sql string, start int) int {
	quote := sql[start]
	for i := start + 1; i < len(sql); i++ {
		if sql[i] != quote {
			continue
		}
		if i+1 < len(sql) && sql[i+1] == quote {
			i++
			continue
		}
		return i + 1
	}
	return len(sql)
}

// ident is an identifier as PostgreSQL reads it: quoted, as written inside the quotes, or not, folded to lower case.
const ident = `(?:"(?:[^"]|"")+"|[A-Za-z_][A-Za-z0-9_$]*)`

// fold is an identifier of the pattern ident as PostgreSQL keeps it.
func fold(id string) string {
	if strings.HasPrefix(id, `"`) {
		return strings.ReplaceAll(id[1:len(id)-1], `""`, `"`)
	}
	return strings.ToLower(id)
}

// createTrigger finds the name and the table of a trigger a statement creates, in a migration or as the database prints it: the
// name, then the table with its schema.
var createTrigger = regexp.MustCompile(`(?is)\bCREATE\s+(?:OR\s+REPLACE\s+)?(?:CONSTRAINT\s+)?TRIGGER\s+(` + ident + `)\s+(?:BEFORE|AFTER|INSTEAD\s+OF)\s[^;]*?\sON\s+(` + ident + `)\s*\.\s*(` + ident + `)`)

// createdTriggers are the triggers the SQL of a migration creates, as "<name> <schema>.<table>" with the identifiers folded the way
// PostgreSQL folds them, in the order of the file.
func createdTriggers(sql string) []string {
	var out []string
	for _, m := range createTrigger.FindAllStringSubmatch(maskSQL(sql).text, -1) {
		out = append(out, fold(m[1])+" "+fold(m[2])+"."+fold(m[3]))
	}
	return out
}

// triggerKey is "<name> <schema>.<table>" of the trigger a printed definition creates, or "" when it creates none.
func triggerKey(printed string) string {
	if keys := createdTriggers(printed); len(keys) == 1 {
		return keys[0]
	}
	return ""
}

// functionHead is the start of a function that takes no argument, up to the dollar quote that opens its body.
var functionHead = regexp.MustCompile(`(?is)\bFUNCTION\s+(` + ident + `)\s*\.\s*(` + ident + `)\s*\(\s*\)\s+RETURNS\s[^;]*?\sAS\s+\$(?:[A-Za-z_][A-Za-z0-9_]*)?\$`)

// functionBody is the body the SQL of a migration gives kernel.name, a function that takes no argument: the last definition in the
// file, between the dollar quotes its statement opens it with, as the database keeps it.
func functionBody(sql, name string) (string, bool) {
	masked := maskSQL(sql)
	var body string
	found := false
	for _, m := range functionHead.FindAllStringSubmatchIndex(masked.text, -1) {
		if fold(sql[m[2]:m[3]]) != "kernel" || fold(sql[m[4]:m[5]]) != name {
			continue
		}
		// The inside of the body starts where the opening tag ends.
		if end, ok := masked.bodies[m[1]]; ok {
			body, found = sql[m[1]:end], true
		}
	}
	return body, found
}
