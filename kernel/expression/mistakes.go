package expression

import (
	"strings"
	"unicode"
	"unicode/utf8"

	celast "cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/operators"
)

// A mistake is something people who are new to the language often write, with what to say about it. The table is
// the one source for the wording: the checker says exactly these words, the tests run every row (the wrong text
// gives this message and this suggestion, and the right text checks), and the "common mistakes" section of
// docs/reference/expressions.md is written from it.
//
// All the examples are written for a surface that has the values branch (text), count (a whole number), tags (a
// list of text) and build (a map), and wants an answer of true or false.
type mistake struct {
	id         string
	wrong      string
	right      string
	message    string
	suggestion string
}

// mistakeTable lists every mistake that is explained.
func mistakeTable() []mistake {
	out := syntaxMistakes()
	out = append(out, wordMistakes()...)
	out = append(out, kindMistakes()...)
	return append(out, literalMistakes()...)
}

// literalMistakes are texts written in an expression that cannot mean what they are there for. They are valid
// expressions, found by looking at the texts in it once it has been read.
func literalMistakes() []mistake {
	return []mistake{
		{"template-in-text", "branch == '${{ branch }}'", "branch == 'main'", "this text contains ${{ }}, which means nothing inside the quotes of an expression", "${{ }} marks an expression inside text that is outside the expression; here write the expression itself, or the text without it"},
		{"timestamp-text", "timestamp('yesterday') < timestamp('2024-03-01T10:00:00Z')", "timestamp('2024-03-01T09:00:00Z') < timestamp('2024-03-01T10:00:00Z')", "this is not a time that can be read", "write year-month-day, a T, hour:minute:second and a Z, for example 2024-03-01T10:00:00Z (or an offset such as +02:00 in place of the Z)"},
		{"duration-text", "duration('2 days') > duration('1h')", "duration('48h') > duration('1h')", "this is not a length of time that can be read", "write numbers with units run together: 90s, 15m, 36h or 1h30m (days are written in hours: 48h)"},
	}
}

// syntaxMistakes are found in text that cannot be read at all.
func syntaxMistakes() []mistake {
	return []mistake{
		{"single-equals", "branch = 'main'", "branch == 'main'", "a single = does not compare", "to ask whether two things are equal, write two: =="},
		{"triple-equals", "branch === 'main'", "branch == 'main'", "=== and !== do not exist here", "== and != already compare the kind as well as the value"},
		{"diamond", "count <> 3", "count != 3", "<> does not exist here", "to ask whether two things differ, write !="},
		{"single-and", "count > 1 & count < 5", "count > 1 && count < 5", "a single & is not \"and\"", "to require both, write two: &&"},
		{"single-or", "count < 1 | count > 5", "count < 1 || count > 5", "a single | is not \"or\"", "to accept either, write two: ||"},
		{"word-and", "count > 1 and count < 5", "count > 1 && count < 5", "the word \"and\" does not join conditions", "write && between them"},
		{"word-or", "count < 1 or count > 5", "count < 1 || count > 5", "the word \"or\" does not join conditions", "write || between them"},
		{"word-not", "not count > 1", "!(count > 1)", "the word \"not\" does not turn a condition around", "write ! in front of it, with the condition in brackets: !(count > 1)"},
		{"if-then", "if count > 1 then true else false", "count > 1 ? true : false", "there is no if ... then ... else", "write condition ? value-if-true : value-if-false"},
		{"semicolon", "count > 1;", "count > 1", "a ; does not belong here", "an expression is a single line of calculation with no ; at the end"},
		{"quote-inside-text", "branch == 'it's'", "branch == 'it\\'s'", "a quote inside text ends the text", "write \\' for a quote inside, or put the text in double quotes: \"it's\""},
		{"unclosed-text", "branch == 'main", "branch == 'main'", "the text that starts here is never closed", "end it with the same quote it began with"},
		{"unclosed-bracket", "count > (1 + 2", "count > (1 + 2)", "a bracket is opened here and never closed", "add the matching closing bracket"},
		{"extra-bracket", "count > 1)", "count > 1", "this closing bracket has no opening bracket", "remove it, or add the opening bracket it belongs to"},
		{"ends-early", "branch ==", "branch == 'main'", "the expression stops where a value is needed", "write what the operator should work on"},
		{"template-markers", "${{ count > 1 }}", "count > 1", "${{ and }} are not written inside an expression", "they mark an expression inside text; here write the expression alone"},
		{"curly-quotes", "branch == ‘main’", "branch == 'main'", "these are typographic quotes, which are not quotes here", "use plain ' or \" (word processors and chat tools swap them in)"},
		{"backticks", "branch == `main`", "branch == 'main'", "backticks do not quote text here", "use ' or \" around text"},
		{"hash-comment", "count > 1 # many", "count > 1 // many", "# does not start a comment", "a comment starts with //"},
		{"regex-operator", "branch =~ 'rel.*'", "branch.matches('rel.*')", "=~ and !~ do not exist here", "to match text against a pattern, write text.matches('pattern')"},
		{"regex-literal", "branch.matches(/rel.*/)", "branch.matches('rel.*')", "a pattern is not written between slashes", "write the pattern as text in quotes: text.matches('rel.*')"},
		{"keyword-field", "build.in == 1", "build['in'] == 1", "in is a word of the language, so it cannot be written after a dot as the name of a field", "read the field with brackets and quotes: build['in']"},
	}
}

// wordMistakes are names that are not values or functions of the language.
func wordMistakes() []mistake {
	return []mistake{
		{"unquoted-word", "branch == main", "branch == 'main'", "there is no value or function called main here", "the values here are: branch, build, count, nums, payload, tags; if you meant the text main, write it in quotes: 'main'"},
		{"unknown-function", "branch.startWith('a')", "branch.startsWith('a')", "there is no value or function called branch.startWith here", "did you mean startsWith?"},
		{"capital-true", "True", "true", "True is not a value here", "true, false and null are written in lower case"},
		{"none-nil", "build.id == None", "build.id == null", "None is not a value here", "write null, in lower case, for no value"},
		{"len-function", "len(tags) > 1", "size(tags) > 1", "there is no function called len", "to count characters or items write size(x) or x.size()"},
		{"length-function", "tags.length() > 1", "tags.size() > 1", "there is no function called length", "to count characters or items write size(x) or x.size()"},
		{"to-upper-case", "branch.toUpperCase() == 'MAIN'", "branch.upper() == 'MAIN'", "there is no function called toUpperCase", "write upper() for capital letters"},
		{"to-lower-case", "branch.toLowerCase() == 'main'", "branch.lower() == 'main'", "there is no function called toLowerCase", "write lower() for small letters"},
		{"to-string", "branch == count.toString()", "branch == string(count)", "there is no function called toString", "write string(x) to turn a value into text"},
		{"includes", "branch.includes('a')", "branch.contains('a')", "there is no function called includes", "write contains() to look for text inside text"},
	}
}

// kindMistakes are values of the wrong kind for what is done with them.
func kindMistakes() []mistake {
	return []mistake{
		{"length-field", "branch.length > 1", "branch.size() > 1", "length is not a field of text or a list", "write size(x) or x.size() to count the characters or items"},
		{"contains-on-list", "tags.contains('a')", "'a' in tags", "contains looks for text inside text, not an item in a list", "to ask whether a list has an item, write item in list: 'a' in tags"},
		{"in-on-text", "'a' in branch", "branch.contains('a')", "in looks inside a list or a map, not inside text", "to look for text inside text, write text.contains('a')"},
		{"text-plus-number", "branch + count == 'a'", "branch + string(count) == 'a'", "text and a number cannot be added together", "turn the number into text first: string(count)"},
		{"whole-with-decimal", "count == 2.5", "double(count) == 2.5", "a whole number and a decimal number cannot be compared as they are", "turn one into the other first: double(count) or int(x)"},
		{"not-on-number", "!count", "count == 0", "! needs true or false, and this is a whole number", "compare it first, for example count == 0 or count > 0"},
		{"and-on-number", "count && true", "count > 0 && true", "&& and || join true-or-false values, and this is a whole number", "compare it first, for example count > 0"},
		{"question-on-number", "count ? true : false", "count > 0 ? true : false", "the part before ? must be true or false, and this is a whole number", "compare it first, for example count > 0 ? a : b"},
		{"integer-division", "count / 2 == 1.5", "double(count) / 2.0 == 1.5", "a whole number divided by a whole number gives a whole number (the fraction is dropped), and this is compared with a decimal number", "turn the number into a decimal first: double(count) / 2.0"},
		{"whole-with-decimal-arithmetic", "count * 1.5 > 2", "double(count) * 1.5 > 2.0", "a whole number and a decimal number cannot be calculated with as they are", "turn the whole number into a decimal first: double(count)"},
		{"optional-compare", "tags[?0] == 'a'", "tags[?0].orValue('') == 'a'", "a value read with ? may be missing, so it is an optional value, which cannot be compared as it is", "say what to use when it is missing: x[?0].orValue('') or x.?key.orValue('')"},
		{"optional-method", "tags[?0].size() > 1", "tags[?0].orValue('').size() > 1", "a value read with ? may be missing, so it is an optional value, and text and list functions cannot be called on it", "say what to use when it is missing first: x[?0].orValue('') or x.?key.orValue('')"},
		{"answer-not-true-false", "count", "count > 0", "this gives a number, but true or false is needed here", "make it a comparison, for example count > 0, or branch == 'main'"},
	}
}

// mistakeNamed finds a row of the table.
func mistakeNamed(id string) mistake {
	for _, m := range mistakeTable() {
		if m.id == id {
			return m
		}
	}
	return mistake{id: id, message: "this is not written correctly"}
}

// problemAt writes a row of the table as a problem at a place of the text.
func problemAt(id string, line, column int) Problem {
	m := mistakeNamed(id)
	return Problem{Line: line, Column: column, Message: m.message, Suggestion: m.suggestion}
}

// piece is a piece of the text of an expression, found without reading the language: a name, a quoted text, or a
// run of other characters.
type piece struct {
	kind   byte // 'w' word, 's' text, 'o' other, 'u' text that is never closed
	text   string
	offset int
}

// scan cuts text into pieces, keeping quoted text whole so that what is inside it is never mistaken for a mistake.
func scan(text string) []piece {
	var out []piece
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		switch {
		case unicode.IsSpace(r):
			i += size
		case r == '\'' || r == '"':
			end, closed := quotedEnd(text, i, rawBefore(out, i))
			kind := byte('s')
			if !closed {
				kind = 'u'
			}
			out = append(out, piece{kind, text[i:end], i})
			i = end
		case isWordRune(r):
			j := i
			for j < len(text) {
				c, n := utf8.DecodeRuneInString(text[j:])
				if !isWordRune(c) {
					break
				}
				j += n
			}
			out = append(out, piece{'w', text[i:j], i})
			i = j
		case strings.ContainsRune("()[]{},.", r):
			out = append(out, piece{'o', text[i : i+size], i})
			i += size
		default:
			j := i
			for j < len(text) {
				c, n := utf8.DecodeRuneInString(text[j:])
				if unicode.IsSpace(c) || isWordRune(c) || strings.ContainsRune("'\"()[]{},.", c) {
					break
				}
				j += n
			}
			out = append(out, piece{'o', text[i:j], i})
			i = j
		}
	}
	return out
}

func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) && r < 0x2000 || unicode.IsDigit(r)
}

// rawBefore says whether the quote at i follows an r or R, so that backslashes inside it mean nothing.
func rawBefore(pieces []piece, i int) bool {
	if len(pieces) == 0 {
		return false
	}
	last := pieces[len(pieces)-1]
	return last.kind == 'w' && last.offset+len(last.text) == i && strings.ContainsAny(last.text, "rR") && len(last.text) <= 2
}

// quotedEnd finds where the quoted text that starts at i ends, and whether it is closed.
func quotedEnd(text string, i int, raw bool) (int, bool) {
	quote := string(text[i])
	if strings.HasPrefix(text[i:], strings.Repeat(quote, 3)) {
		quote = strings.Repeat(quote, 3)
	}
	for j := i + len(quote); j < len(text); j++ {
		switch {
		case text[j] == '\\' && !raw:
			j++
		case strings.HasPrefix(text[j:], quote):
			return j + len(quote), true
		case text[j] == '\n' && len(quote) == 1:
			return j, false
		}
	}
	return len(text), false
}

// placer turns the byte offsets of a text into the line and column a person counts.
type placer struct {
	text string
	o    origin
}

func (p placer) at(offset int) (int, int) {
	before := p.text[:offset]
	line := 1 + strings.Count(before, "\n")
	column := 1 + utf8.RuneCountInString(before[strings.LastIndex(before, "\n")+1:])
	return p.o.at(line, column)
}

// mistakesIn finds the mistakes beginners make in text the parser refused. It looks at what was written, not at
// the parser's complaint, and says nothing when it finds none of the known ones.
func mistakesIn(text string, o origin) []Problem {
	p := placer{text, o}
	pieces := scan(text)
	var out []Problem
	add := func(id string, offset int) {
		l, c := p.at(offset)
		out = append(out, problemAt(id, l, c))
	}
	for i, t := range pieces {
		if id := lexicalMistake(pieces, i); id != "" {
			add(id, t.offset)
		}
	}
	if len(out) == 0 {
		for _, id := range structuralMistakes(pieces, len(text)) {
			add(id.id, id.offset)
		}
	}
	return firstOfEach(out, p)
}

// firstOfEach keeps one problem for each kind of mistake: the first, in the order of the text.
func firstOfEach(all []Problem, _ placer) []Problem {
	sortProblems(all)
	seen := map[string]bool{}
	var out []Problem
	for _, pr := range all {
		if !seen[pr.Message] {
			seen[pr.Message] = true
			out = append(out, pr)
		}
	}
	return out
}

type found struct {
	id     string
	offset int
}

// lexicalMistake says which mistake the piece at i is, if it is one.
func lexicalMistake(pieces []piece, i int) string {
	t := pieces[i]
	switch t.kind {
	case 'w':
		return wordMistake(pieces, i)
	case 'o':
		if t.text == "/" && startsPattern(pieces, i) {
			return "regex-literal"
		}
		return operatorMistake(t.text)
	case 's':
		if i+1 < len(pieces) && pieces[i+1].kind == 'w' && !isJoiningWord(pieces[i+1].text) {
			return "quote-inside-text"
		}
	case 'u':
		if !followsQuoted(pieces, i) {
			return "unclosed-text"
		}
	}
	return ""
}

// followsQuoted says whether the piece at i comes right after a quoted text, or a word that follows one: the
// part of a text that a stray quote cut off, which has been explained already.
func followsQuoted(pieces []piece, i int) bool {
	if i == 0 {
		return false
	}
	if pieces[i-1].kind == 's' {
		return true
	}
	return pieces[i-1].kind == 'w' && i > 1 && pieces[i-2].kind == 's'
}

// isJoiningWord is a word that may follow a quoted text in an expression.
func isJoiningWord(w string) bool {
	switch w {
	case "in", "and", "or", "not", "then", "else":
		return true
	}
	return false
}

func wordMistake(pieces []piece, i int) string {
	if i > 0 && pieces[i-1].kind == 'o' && pieces[i-1].text == "." {
		switch pieces[i].text {
		case "in", "true", "false", "null":
			return "keyword-field"
		}
		return ""
	}
	switch pieces[i].text {
	case "and":
		return "word-and"
	case "or":
		return "word-or"
	case "not":
		return "word-not"
	case "if", "then":
		return "if-then"
	}
	return ""
}

func operatorMistake(op string) string {
	switch {
	case strings.Contains(op, "${{"), strings.Contains(op, "$"):
		return "template-markers"
	case strings.ContainsAny(op, "‘’“”"):
		return "curly-quotes"
	case strings.Contains(op, "`"):
		return "backticks"
	case strings.Contains(op, "#"):
		return "hash-comment"
	case strings.Contains(op, ";"):
		return "semicolon"
	}
	return operatorRunMistake(op)
}

// operatorRunMistake judges a run of operator characters, such as = or &.
func operatorRunMistake(op string) string {
	switch strings.TrimLeft(op, " ") {
	case "=":
		return "single-equals"
	case "===", "!==":
		return "triple-equals"
	case "<>":
		return "diamond"
	case "&":
		return "single-and"
	case "|":
		return "single-or"
	case "=~", "!~", "~=", "~":
		return "regex-operator"
	}
	return ""
}

// startsPattern says whether the slash at i starts a pattern written between slashes, as some languages do: it comes
// where a value is expected (after a bracket, a comma or an operator) and another slash closes it later.
func startsPattern(pieces []piece, i int) bool {
	if i > 0 {
		switch prev := pieces[i-1]; {
		case prev.kind != 'o':
			return false
		case prev.text != "(" && prev.text != "," && prev.text != "==" && prev.text != "!=":
			return false
		}
	}
	for _, p := range pieces[i+1:] {
		if p.kind == 'o' && strings.HasSuffix(p.text, "/") {
			return true
		}
	}
	return false
}

// structuralMistakes are found only when nothing more specific was: brackets, and an expression that stops early.
func structuralMistakes(pieces []piece, end int) []found {
	var out []found
	var open []piece
	for _, t := range pieces {
		if t.kind != 'o' {
			continue
		}
		switch t.text {
		case "(", "[", "{":
			open = append(open, t)
		case ")", "]", "}":
			if len(open) == 0 {
				out = append(out, found{"extra-bracket", t.offset})
			} else {
				open = open[:len(open)-1]
			}
		}
	}
	for _, t := range open {
		out = append(out, found{"unclosed-bracket", t.offset})
	}
	if last := pieces[len(pieces)-1]; len(out) == 0 && last.kind == 'o' && !strings.ContainsAny(last.text, ")]}") {
		out = append(out, found{"ends-early", end})
	}
	return out
}

// otherLanguages are names that people who know another language write, and the row that explains each.
func otherLanguages(name string) string {
	switch name {
	case "len":
		return "len-function"
	case "length", "count":
		return "length-function"
	case "toUpperCase":
		return "to-upper-case"
	case "toLowerCase":
		return "to-lower-case"
	case "toString":
		return "to-string"
	case "includes":
		return "includes"
	}
	return ""
}

// spelledWrong are values of the language written the way another language writes them.
func spelledWrong(name string) string {
	switch name {
	case "True", "TRUE", "False", "FALSE":
		return "capital-true"
	case "None", "nil", "NULL", "Null", "undefined":
		return "none-nil"
	}
	return ""
}

// knownMistake explains a call the checker refused when it is a mistake beginners make. kinds are the kinds of
// its operands, with the receiver first, "" where one is not known before running.
func (*Surface) knownMistake(name string, kinds []string) (string, string, bool) {
	id := kindMistakeID(name, kinds)
	if id == "" {
		return "", "", false
	}
	m := mistakeNamed(id)
	return m.message, m.suggestion, true
}

func kindMistakeID(name string, kinds []string) string {
	kind := func(i int) string {
		if i < len(kinds) {
			return kinds[i]
		}
		return ""
	}
	switch name {
	case "contains":
		if kind(0) == "a list" {
			return "contains-on-list"
		}
	case operators.In:
		if kind(1) == "text" {
			return "in-on-text"
		}
	case operators.Add:
		if kind(0) == "text" && isNumberKind(kind(1)) || isNumberKind(kind(0)) && kind(1) == "text" {
			return "text-plus-number"
		}
	}
	if id := optionalMistakeID(name, kind); id != "" {
		return id
	}
	return comparisonMistakeID(name, kind)
}

// optionalMistakeID is the mistake of using an optional value (x.?key) as if it were there: comparing it, or calling a
// function on it other than the ones that open it.
func optionalMistakeID(name string, kind func(int) string) string {
	const optional = "an optional value"
	switch name {
	case operators.Equals, operators.NotEquals, operators.Less, operators.LessEquals, operators.Greater, operators.GreaterEquals:
		if kind(0) == optional || kind(1) == optional {
			return "optional-compare"
		}
	case "hasValue", "value", "orValue", "or", "unwrapOpt", "optional.unwrap":
	default:
		if kind(0) == optional {
			return "optional-method"
		}
	}
	return ""
}

// comparisonMistakeID is the mistake of comparing a whole number with a decimal one.
func comparisonMistakeID(name string, kind func(int) string) string {
	switch name {
	case operators.Equals, operators.NotEquals, operators.Less, operators.LessEquals, operators.Greater, operators.GreaterEquals:
		if kind(0) == "a whole number" && kind(1) == "a decimal number" || kind(0) == "a decimal number" && kind(1) == "a whole number" {
			return "whole-with-decimal"
		}
	case operators.Add, operators.Subtract, operators.Multiply, operators.Divide:
		if kind(0) == "a whole number" && kind(1) == "a decimal number" || kind(0) == "a decimal number" && kind(1) == "a whole number" {
			return "whole-with-decimal-arithmetic"
		}
	}
	return logicMistakeID(name, kind)
}

func isNumberKind(k string) bool { return k == "a whole number" || k == "a decimal number" }

// logicMistakeID is the mistakes of using a number where true or false is needed.
func logicMistakeID(name string, kind func(int) string) string {
	switch name {
	case operators.LogicalNot:
		if isNumberKind(kind(0)) {
			return "not-on-number"
		}
	case operators.LogicalAnd, operators.LogicalOr:
		if isNumberKind(kind(0)) || isNumberKind(kind(1)) {
			return "and-on-number"
		}
	case operators.Conditional:
		if isNumberKind(kind(0)) {
			return "question-on-number"
		}
	}
	return ""
}

// mistakeOfName explains a name that is not a value or function, when it is a known spelling from another language.
func mistakeOfName(name string, call bool) (string, string, bool) {
	id := spelledWrong(name)
	if call {
		id = otherLanguages(name)
	}
	if id == "" {
		return "", "", false
	}
	m := mistakeNamed(id)
	return m.message, m.suggestion, true
}

// lengthField explains .length and the like on text or a list.
func lengthField(sel celast.SelectExpr) (string, string, bool) {
	switch sel.FieldName() {
	case "length", "len", "count", "size":
		m := mistakeNamed("length-field")
		return m.message, m.suggestion, true
	}
	return "", "", false
}
