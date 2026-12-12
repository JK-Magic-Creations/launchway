package expression

import (
	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/cost"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
)

// Glob patterns for branch names and paths. The match is by dynamic programming over the text and the
// pattern, so no pattern can make it run for long, and both are limited in length.
func globDocs() []FuncDoc {
	return append(globListDocs(), globOneDocs()...)
}

func globOneDocs() []FuncDoc {
	return []FuncDoc{doc("globMatch", "glob",
		"True when the whole text matches the pattern. * matches any run of characters except /, ** matches any run including /, **/ matches nothing or any folders (a run ending in /), ? matches one character other than /, [abc] and [a-z] match one of the characters (a leading ! or ^ means any other), and \\ takes the next character literally. The dialect is exactly this, and nothing else: there are no {a,b} alternatives, no (a|b) groups and no ?(...), +(...) or !(...) forms, and the characters { } ( ) | in a pattern are an error rather than plain characters (write \\{ to mean the character itself; to accept several patterns write one globMatch for each and join them with ||). A pattern that is not valid is an error.",
		ex("'release/1.2'.globMatch('release/*')", "true"), ex("'release/1/2'.globMatch('release/*')", "false"), ex("'release/1/2'.globMatch('release/**')", "true"),
		ex("'v7'.globMatch('v[0-9]')", "true"), ex("'a.go'.globMatch('?.go')", "true"), ex("'a*b'.globMatch('a\\\\*b')", "true"), bad("'a'.globMatch('[a')", "pattern"), bad("'a'.globMatch('{a,b}')", "not supported"), ex("'a{b'.globMatch('a\\\\{b')", "true"))}
}

// globListDocs are the functions that match a list of text against one pattern in one pass.
func globListDocs() []FuncDoc {
	return []FuncDoc{
		doc("anyMatch", "glob", "True when at least one text of the list matches the glob pattern (the dialect of globMatch). One pass over the list, so a long list of branch names is checked with one call, not a loop. The total of the lengths of the texts, times the length of the pattern, is limited.",
			ex("['main', 'release/1.2'].anyMatch('release/*')", "true"), ex("['main', 'dev'].anyMatch('release/*')", "false"), ex("[].anyMatch('*')", "false")),
		doc("allMatch", "glob", "True when every text of the list matches the glob pattern, and true for an empty list.",
			ex("['release/1', 'release/2'].allMatch('release/*')", "true"), ex("['release/1', 'main'].allMatch('release/*')", "false"), ex("[].allMatch('*')", "true")),
		doc("countMatch", "glob", "How many texts of the list match the glob pattern.",
			ex("['release/1', 'main', 'release/2'].countMatch('release/*')", "2"), ex("[].countMatch('*')", "0")),
	}
}

// maxGlobText is the longest text a glob is matched against, in bytes.
const maxGlobText = 16384

func globFamily(l Limits) []cel.EnvOption {
	return function("globMatch", overload("string_globMatch_string", true, ts(cel.StringType, cel.StringType), cel.BoolType, func(a []ref.Val) (any, error) {
		text, err := textArg("globMatch", a[0])
		if err != nil {
			return nil, err
		}
		pattern, err := textArg("globMatch", a[1])
		if err != nil {
			return nil, err
		}
		switch {
		case len(pattern) > l.PatternBytes:
			return nil, tooLong("globMatch", "the pattern", l.PatternBytes)
		case len(text) > maxGlobText:
			return nil, tooLong("globMatch", "the text", maxGlobText)
		}
		toks, err := compileGlob(pattern)
		if err != nil {
			return nil, err
		}
		return matchGlob(toks, []rune(text)), nil
	}, globPrice(cost.Target(), cost.Arg(0))))
}

// globUnitsPerStep is how many (byte of text, token of pattern) pairs the matching takes in one step: about three
// nanoseconds each, so eight to a step is some twenty-five nanoseconds, a tenth of what a step may take.
const globUnitsPerStep = 8

// maxGlobWork is the most (byte of text, token of pattern) pairs one call matches: about a tenth of a second, and
// as many steps as the default run limit allows.
const maxGlobWork = 40_000_000

// globPrice prices matching texts of the given total size against a pattern: by the bytes scanned, for each token.
func globPrice(texts, pattern cost.QuantityExpr) price {
	return reads(cost.Scale(cost.Mul(cost.Sum(texts, cost.Const(1)), cost.Sum(pattern, cost.Const(1))), 1.0/globUnitsPerStep), pattern)
}

// globListFamily is anyMatch, allMatch and countMatch: the texts of a list matched against one pattern, compiled once.
func globListFamily(l Limits) []cel.EnvOption {
	run := func(name string, finish func(matched, total int) any) impl {
		return func(a []ref.Val) (any, error) {
			list, err := listArg(name, a[0])
			if err != nil {
				return nil, err
			}
			pattern, err := textArg(name, a[1])
			if err != nil {
				return nil, err
			}
			if len(pattern) > l.PatternBytes {
				return nil, tooLong(name, "the pattern", l.PatternBytes)
			}
			texts, work := make([][]rune, 0, sizeOf(list)), uint64(0)
			for i := int64(0); i < sizeOf(list); i++ {
				text, terr := textArg(name, list.Get(types.Int(i)))
				if terr != nil {
					return nil, terr
				}
				if len(text) > maxGlobText {
					return nil, tooLong(name, "each text", maxGlobText)
				}
				if work = satAdd(work, unsigned(len(text)+1)*unsigned(len(pattern)+1)); work > maxGlobWork {
					return nil, hinted(errf(name, "the texts are too long for one pattern: the total of their lengths times the pattern's is more than %d", maxGlobWork), "match fewer texts at a time")
				}
				texts = append(texts, []rune(text))
			}
			toks, err := compileGlob(pattern)
			if err != nil {
				return nil, err
			}
			matched := 0
			for _, text := range texts {
				if matchGlob(toks, text) {
					matched++
				}
			}
			return finish(matched, len(texts)), nil
		}
	}
	scanned := globPrice(cost.ElemTotal(cost.Target()), cost.Arg(0))
	listOfText := cel.ListType(cel.StringType)
	out := function("anyMatch", overload("list_anyMatch_string", true, ts(listOfText, cel.StringType), cel.BoolType, run("anyMatch", func(m, _ int) any { return m > 0 }), scanned))
	out = append(out, function("allMatch", overload("list_allMatch_string", true, ts(listOfText, cel.StringType), cel.BoolType, run("allMatch", func(m, n int) any { return m == n }), scanned))...)
	return append(out, function("countMatch", overload("list_countMatch_string", true, ts(listOfText, cel.StringType), cel.IntType, run("countMatch", func(m, _ int) any { return int64(m) }), scanned))...)
}

type globKind int

const (
	globLiteral globKind = iota
	globOne
	globStar
	globDoubleStar
	globDirs
	globClass
)

type globToken struct {
	kind   globKind
	r      rune
	negate bool
	ranges [][2]rune
}

func (t globToken) matches(r rune) bool {
	switch t.kind {
	case globLiteral:
		return t.r == r
	case globOne:
		return r != '/'
	case globClass:
		in := false
		for _, rg := range t.ranges {
			in = in || r >= rg[0] && r <= rg[1]
		}
		if t.negate {
			return !in && r != '/'
		}
		return in
	}
	return false
}

func compileGlob(pattern string) ([]globToken, error) {
	runes := []rune(pattern)
	var toks []globToken
	for i := 0; i < len(runes); i++ {
		switch r := runes[i]; r {
		case '*':
			switch {
			case i+2 < len(runes) && runes[i+1] == '*' && runes[i+2] == '/':
				toks = append(toks, globToken{kind: globDirs})
				i += 2
			case i+1 < len(runes) && runes[i+1] == '*':
				toks = append(toks, globToken{kind: globDoubleStar})
				i++
			default:
				toks = append(toks, globToken{kind: globStar})
			}
		case '{', '}', '(', ')', '|':
			return nil, hinted(errf("globMatch", "the character %c has a meaning in some glob dialects (alternatives, groups) that is not supported here", r),
				"write one globMatch for each alternative and join them with ||, or write \\"+string(r)+" for the character itself")
		case '?':
			toks = append(toks, globToken{kind: globOne})
		case '\\':
			if i+1 >= len(runes) {
				return nil, errf("globMatch", "the pattern ends with a \\ and nothing after it")
			}
			i++
			toks = append(toks, globToken{kind: globLiteral, r: runes[i]})
		case '[':
			tok, next, err := compileClass(runes, i)
			if err != nil {
				return nil, err
			}
			toks, i = append(toks, tok), next
		default:
			toks = append(toks, globToken{kind: globLiteral, r: r})
		}
	}
	return toks, nil
}

// compileClass reads [abc], [a-z] and [!abc] starting at the [ at position start; it returns the token and
// the position of the closing ].
func compileClass(runes []rune, start int) (globToken, int, error) {
	tok := globToken{kind: globClass}
	i := start + 1
	if i < len(runes) && (runes[i] == '!' || runes[i] == '^') {
		tok.negate = true
		i++
	}
	first := true
	for ; i < len(runes); i++ {
		if runes[i] == ']' && !first {
			return tok, i, nil
		}
		first = false
		lo := runes[i]
		if lo == '\\' && i+1 < len(runes) {
			i++
			lo = runes[i]
		}
		hi := lo
		if i+2 < len(runes) && runes[i+1] == '-' && runes[i+2] != ']' {
			hi = runes[i+2]
			i += 2
		}
		if hi < lo {
			return tok, 0, errf("globMatch", "the range %c-%c in the pattern runs backwards", lo, hi)
		}
		tok.ranges = append(tok.ranges, [2]rune{lo, hi})
	}
	return tok, 0, errf("globMatch", "the [ in the pattern has no closing ]")
}

// matchGlob reports whether the whole text matches the tokens. A "**/" token matches nothing, or any run of
// characters that ends with a slash; seen[j] says that the run of token j could have started by now.
func matchGlob(toks []globToken, text []rune) bool {
	prev, cur := make([]bool, len(toks)+1), make([]bool, len(toks)+1)
	prev[0] = true
	for j, t := range toks {
		prev[j+1] = prev[j] && t.canBeEmpty()
	}
	seen := make([]bool, len(toks))
	for _, r := range text {
		cur[0] = false
		for j, t := range toks {
			cur[j+1] = t.step(r, prev[j], prev[j+1], cur[j], &seen[j])
		}
		prev, cur = cur, prev
	}
	return prev[len(toks)]
}

func (t globToken) canBeEmpty() bool {
	return t.kind == globStar || t.kind == globDoubleStar || t.kind == globDirs
}

// step gives whether the text read so far matches the tokens up to and including this one, after reading r.
// before is the answer for the tokens before this one, and above and left are the answers for this token
// before reading r and for the tokens before it after reading r.
func (t globToken) step(r rune, before, above, left bool, seen *bool) bool {
	switch t.kind {
	case globStar:
		return left || above && r != '/'
	case globDoubleStar:
		return left || above
	case globDirs:
		*seen = *seen || before
		return left || r == '/' && *seen
	}
	return before && t.matches(r)
}
