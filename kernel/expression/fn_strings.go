package expression

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/cost"
	"cel.dev/cel-go/common/types/ref"
)

// Text helpers that the cel-go strings library lacks. All of them are locale-free: the same text gives the
// same result on every machine.
// stringDocs documents one group of functions.
func stringDocs() []FuncDoc {
	return []FuncDoc{
		doc("trimPrefix", "strings", "The text without the given beginning, if it has it.", ex("'release/1.2'.trimPrefix('release/')", "'1.2'"), ex("'abc'.trimPrefix('x')", "'abc'")),
		doc("trimSuffix", "strings", "The text without the given ending, if it has it.", ex("'a.tar.gz'.trimSuffix('.gz')", "'a.tar'")),
		doc("padStart", "strings", "Pads the beginning with a character (or text) until the text is the given length. Longer text is left as it is.",
			ex("'7'.padStart(3, '0')", "'007'"), ex("'abcd'.padStart(2, '0')", "'abcd'"), bad("'7'.padStart(3, '')", "padding")),
		doc("padEnd", "strings", "Pads the end with a character (or text) until the text is the given length.", ex("'ab'.padEnd(5, '.')", "'ab...'")),
		doc("lower", "strings", "All letters in lower case, for every alphabet, the same on every machine (not just A-Z).", ex("'Hello Ärger'.lower()", "'hello ärger'")),
		doc("upper", "strings", "All letters in upper case, for every alphabet, the same on every machine.", ex("'Hello ärger'.upper()", "'HELLO ÄRGER'")),
		doc("kebabCase", "strings", "Words in lower case joined with dashes; useful for names and image tags.", ex("'Release Candidate_2'.kebabCase()", "'release-candidate-2'"), ex("'HTTPServerName'.kebabCase()", "'http-server-name'")),
		doc("snakeCase", "strings", "Words in lower case joined with underscores.", ex("'fooBar baz'.snakeCase()", "'foo_bar_baz'")),
		doc("camelCase", "strings", "Words joined with each one after the first starting in upper case.", ex("'foo-bar baz'.camelCase()", "'fooBarBaz'")),
	}
}

// caseGrowth is how many times longer text can get when its letters change case or it is cut into words and
// joined again: a letter takes at most 3 bytes more than 2, and a separator is added between words.
const caseGrowth = 3

func stringFamily(l Limits) []cel.EnvOption {
	var out []cel.EnvOption
	for _, f := range []struct {
		name string
		fn   func(string) string
	}{
		{"lower", strings.ToLower}, {"upper", strings.ToUpper},
		{"kebabCase", func(s string) string { return strings.Join(words(s), "-") }},
		{"snakeCase", func(s string) string { return strings.Join(words(s), "_") }},
		{"camelCase", camel},
	} {
		out = append(out, transformFn(f.name, f.fn, l)...)
	}
	for _, f := range []struct {
		name string
		fn   func(s, arg string) string
	}{{"trimPrefix", strings.TrimPrefix}, {"trimSuffix", strings.TrimSuffix}} {
		out = append(out, trimFn(f.name, f.fn)...)
	}
	return append(out, append(padFn("padStart", l, true), padFn("padEnd", l, false)...)...)
}

// transformFn declares a function that changes text without another argument. Text so long that the result
// might pass the limit is refused before the result is made.
func transformFn(name string, f func(string) string, l Limits) []cel.EnvOption {
	return function(name, overload("string_"+name, true, ts(cel.StringType), cel.StringType, func(a []ref.Val) (any, error) {
		s, err := textArg(name, a[0])
		if err != nil {
			return nil, err
		}
		if len(s) > l.TextBytes/caseGrowth {
			return nil, tooLong(name, "the text", l.TextBytes/caseGrowth)
		}
		return f(s), nil
	}, builds(cost.Scale(cost.Target(), caseGrowth), cost.Target())))
}

// trimFn declares a function that cuts a known piece off one end of text.
func trimFn(name string, f func(s, arg string) string) []cel.EnvOption {
	return function(name, overload("string_"+name+"_string", true, ts(cel.StringType, cel.StringType), cel.StringType, func(a []ref.Val) (any, error) {
		s, err := textArg(name, a[0])
		if err != nil {
			return nil, err
		}
		arg, err := textArg(name, a[1])
		if err != nil {
			return nil, err
		}
		return f(s, arg), nil
	}, builds(cost.Target(), cost.Target(), cost.Arg(0))))
}

func padFn(name string, l Limits, atStart bool) []cel.EnvOption {
	return function(name, overload("string_"+name+"_int_string", true, ts(cel.StringType, cel.IntType, cel.StringType), cel.StringType, func(a []ref.Val) (any, error) {
		s, err := textArg(name, a[0])
		if err != nil {
			return nil, err
		}
		width, err := intArg(name, a[1])
		if err != nil {
			return nil, err
		}
		pad, err := textArg(name, a[2])
		if err != nil {
			return nil, err
		}
		return padded(name, s, width, pad, atStart, l.TextBytes)
	}, builds(cost.Max(cost.Target(), cost.IntArg(0, unsigned(l.TextBytes))), cost.Arg(1))))
}

// padded pads s to width characters with the characters of pad, repeated. The size of the result is worked
// out first, and a result over limit bytes is refused before any of it is built.
func padded(name, s string, width int64, pad string, atStart bool, limit int) (string, error) {
	switch {
	case pad == "":
		return "", errf(name, "the padding must not be empty")
	case width < 0 || width > int64(limit):
		return "", tooLong(name, "the length asked for", limit)
	}
	have := int64(utf8.RuneCountInString(s))
	if have >= width {
		return s, nil
	}
	need := width - have
	padRunes := int64(utf8.RuneCountInString(pad))
	size := int64(len(s)) + need/padRunes*int64(len(pad)) + int64(len(runePrefix(pad, int(need%padRunes))))
	if size > int64(limit) {
		return "", tooLong(name, "the result", limit)
	}
	fill := strings.Repeat(pad, int(need/padRunes)) + runePrefix(pad, int(need%padRunes))
	if atStart {
		return fill + s, nil
	}
	return s + fill, nil
}

// runePrefix is the first n characters of s.
func runePrefix(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}

// words splits text into lower-case words at anything that is not a letter or digit, at a change from
// lower case (or a digit) to upper case, and between a run of capitals and the word after it.
func words(s string) []string {
	var out []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			out = append(out, strings.ToLower(string(cur)))
			cur = nil
		}
	}
	runes := []rune(s)
	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush()
			continue
		}
		if unicode.IsUpper(r) && len(cur) > 0 {
			prev := runes[i-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || unicode.IsUpper(prev) && nextLower {
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	return out
}

func camel(s string) string {
	ws := words(s)
	for i := 1; i < len(ws); i++ {
		r := []rune(ws[i])
		r[0] = unicode.ToUpper(r[0])
		ws[i] = string(r)
	}
	return strings.Join(ws, "")
}
