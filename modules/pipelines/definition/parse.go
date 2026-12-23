package definition

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// Paths of the definition files in a repository.
const (
	// DefaultPath is the repository's default pipeline.
	DefaultPath = ".launchway/pipeline.yaml"
	// PipelinesDir holds further pipelines, one file each, keyed by the file name.
	PipelinesDir = ".launchway/pipelines/"
)

// PathKey returns the pipeline key a definition file path gives: "" for the default file, the file name without
// its extension for a file in PipelinesDir. ok is false for any other path, a file in a subfolder, and a file
// name that is not a valid pipeline name.
func PathKey(path string) (key string, ok bool) {
	if path == DefaultPath {
		return "", true
	}
	name, found := strings.CutPrefix(path, PipelinesDir)
	if !found || strings.Contains(name, "/") {
		return "", false
	}
	key, found = strings.CutSuffix(name, ".yaml")
	if !found || !pipelineNameRe.MatchString(key) {
		return "", false
	}
	return key, true
}

// Options say what is being read.
type Options struct {
	// File is the path the text was read from, named in every problem. It is for people to read and may be any
	// text, for example the name of an unsaved draft.
	File string
	// Key is the pipeline key the file's path gives (see PathKey): "" for the default file. It is the pipeline's
	// name when the file writes none.
	Key string
	// Limits are the limits in force; a zero field takes its default.
	Limits Limits
}

// Result is what Parse found. Definition is nil when any problem is an error. Problems holds the errors and
// the warnings, sorted by position; warnings never stop a definition from being used.
type Result struct {
	Definition *Definition
	Problems   Problems
	// Pools are the pools the file names, with their places, in the order they are written: for a caller that knows the
	// Organization's pools and can say which the file may not use.
	Pools []PoolUse
}

// PoolUse is a pool a file names: the key it is written under and where.
type PoolUse struct {
	Path, Pool   string
	Line, Column int
}

// Err returns the errors as one error, or nil. It is a Problems value, so errors.As finds it.
func (r Result) Err() error {
	if errs := r.Problems.Errors(); len(errs) > 0 {
		return errs
	}
	return nil
}

// Parse reads and checks a definition file. It reads one document of closed lists of keys, refuses anything it
// does not know or does not yet support, and reports every problem it finds, not the first. It reads no
// repository, runs nothing and resolves nothing: an image is not pulled, a secret is not read, a step is not
// planned.
func Parse(data []byte, opt Options) Result {
	p := newParser(opt)
	return p.result(p.run(data))
}

// result sorts the problems and gives the definition only when none is an error.
func (p *parser) result(def *Definition) Result {
	p.finish()
	for _, pr := range p.problems {
		if pr.Severity == SeverityError {
			return Result{Problems: p.problems}
		}
	}
	return Result{Definition: def, Problems: p.problems, Pools: p.pools}
}

func newParser(opt Options) *parser {
	return &parser{opt: opt, limits: opt.Limits.filled(), file: opt.File, g: theGrammar(), blocked: map[[2]int]bool{}, seen: map[string]bool{}}
}

type parser struct {
	opt      Options
	limits   Limits
	file     string
	g        grammar
	lines    []string
	problems Problems
	// pools are the pools the file names, for the Result.
	pools []PoolUse
	// blocked are positions where a structural problem was reported, so that the checks on the values there stay quiet.
	blocked map[[2]int]bool
	seen    map[string]bool
	// searches counts the "did you mean" searches made, dropped the problems that were not listed.
	searches                       int
	droppedErrors, droppedWarnings int
	// internal is set when the expression surface could not be built, which is a fault of this package.
	internal error
}

// finish adds the notice of the problems that were not listed, and sorts the rest by position.
func (p *parser) finish() {
	sortProblems(p.problems)
	if n := p.droppedErrors + p.droppedWarnings; n > 0 {
		sev := SeverityWarning
		if p.droppedErrors > 0 {
			sev = SeverityError
		}
		p.problems = append(p.problems, Problem{Severity: sev, Code: CodeLimitExceeded, File: p.file, Limit: "problems",
			Message: fmt.Sprintf("and %d more problems were found and are not listed", n), Suggestion: "fix the problems above and read the file again"})
	}
}

func (p *parser) add(sev Severity, n *yaml.Node, path string, code Code, msg, hint string) {
	pr := Problem{Severity: sev, Code: code, File: p.file, Path: path, Message: msg, Suggestion: hint}
	if n != nil {
		pr.Line, pr.Column = n.Line, n.Column
	}
	p.record(pr)
}

// Longest text of a problem, in bytes. A message may repeat a name from the file, and a name may be any length.
const (
	maxMessageBytes    = 600
	maxSuggestionBytes = 400
	maxPathBytes       = 400
)

// clean makes text safe to print: nothing that has the shape of a credential, and no longer than limit bytes.
func clean(text string, limit int) string {
	return clip(redactSecrets(text), limit)
}

// clip cuts text to at most limit bytes at a character boundary, and marks the cut.
func clip(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + "…"
}

func (p *parser) record(pr Problem) {
	if pr.Line > 0 && len(p.lines) > 0 {
		// a position is inside the file: a node of an empty document sits after the last line
		if pr.Line > len(p.lines) {
			pr.Line, pr.Column = len(p.lines), 1
		}
		pr.Column = min(max(pr.Column, 1), runeLen(p.lines[pr.Line-1])+1)
	}
	pr.Message, pr.Suggestion, pr.Path = clean(pr.Message, maxMessageBytes), clean(pr.Suggestion, maxSuggestionBytes), clean(pr.Path, maxPathBytes)
	if pr.Severity == SeverityError && p.blocked[[2]int{pr.Line, pr.Column}] && pr.Line > 0 && pr.Code != CodeAnchor {
		return
	}
	key := fmt.Sprintf("%d:%d:%s:%s:%s", pr.Line, pr.Column, pr.Code, pr.Path, pr.Severity)
	if p.seen[key] {
		return
	}
	if len(p.problems) >= p.limits.Problems {
		if pr.Severity == SeverityError {
			p.droppedErrors++
		} else {
			p.droppedWarnings++
		}
		return
	}
	p.seen[key] = true
	p.problems = append(p.problems, pr)
}

func (p *parser) fail(n *yaml.Node, path string, code Code, msg, hint string) {
	p.add(SeverityError, n, path, code, msg, hint)
}

func (p *parser) warn(n *yaml.Node, path string, code Code, msg, hint string) {
	p.add(SeverityWarning, n, path, code, msg, hint)
}

// failAt reports an error at a line and column, for a problem found before there is a tree.
func (p *parser) failAt(line, col int, path string, code Code, msg, hint string) {
	p.record(Problem{Severity: SeverityError, Code: code, File: p.file, Line: line, Column: col, Path: path, Message: msg, Suggestion: hint})
}

// failLimitAt reports a limit exceeded at a line and column.
func (p *parser) failLimitAt(line, col int, limit, msg, hint string) {
	p.record(Problem{Severity: SeverityError, Code: CodeLimitExceeded, File: p.file, Line: line, Column: col, Message: msg, Suggestion: hint, Limit: limit})
}

// failLimit reports a limit that was exceeded, naming it.
func (p *parser) failLimit(n *yaml.Node, path, limit, msg, hint string) {
	pr := Problem{Severity: SeverityError, Code: CodeLimitExceeded, File: p.file, Path: path, Message: msg, Suggestion: hint, Limit: limit}
	if n != nil {
		pr.Line, pr.Column = n.Line, n.Column
	}
	p.record(pr)
}

// yamlError is the message of an error of the YAML library, which names a line and a message and no column.
var yamlError = regexp.MustCompile(`^yaml: (?:line (\d+): )?(.*)$`)

func (p *parser) run(data []byte) *Definition {
	if len(data) > p.limits.FileBytes {
		p.failLimit(nil, "", "file_bytes", fmt.Sprintf("the file is %d bytes long and the longest allowed is %d", len(data), p.limits.FileBytes),
			"move long scripts into files of the repository and call them from run")
		return nil
	}
	if !utf8.Valid(data) {
		p.fail(nil, "", CodeSyntax, "the file is not valid text (UTF-8)", "save it as UTF-8")
		return nil
	}
	p.lines = splitLines(string(data))
	if !p.prescan() {
		return nil
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			p.fail(nil, "", CodeSyntax, "the file is empty", "a definition has at least a pipeline name and one step; see the example in the reference")
		} else {
			p.syntaxProblem(Problem{Message: err.Error()})
		}
		return nil
	}
	var second yaml.Node
	switch err := dec.Decode(&second); {
	case err == nil:
		p.fail(&second, "", CodeSyntax, "the file holds more than one YAML document", "a file is one pipeline; put each pipeline in its own file under "+PipelinesDir)
		return nil
	case !errors.Is(err, io.EOF):
		p.syntaxProblem(Problem{Message: err.Error()})
		return nil
	}
	if len(doc.Content) == 0 {
		p.fail(nil, "", CodeSyntax, "the file is empty", "")
		return nil
	}
	root := doc.Content[0]
	if !p.scan(root, "", 1, new(int)) {
		return nil
	}
	return p.document(root)
}

// syntaxProblem turns an error of the YAML library into a problem with a line and a column.
func (p *parser) syntaxProblem(raw Problem) {
	m := yamlError.FindStringSubmatch(raw.Message)
	pr := Problem{Severity: SeverityError, Code: CodeSyntax, File: p.file, Message: raw.Message, Line: 0}
	if m != nil {
		pr.Message = m[2]
		if n, err := strconv.Atoi(m[1]); err == nil {
			pr.Line = n
		}
	}
	if pr.Line >= 1 && pr.Line <= len(p.lines) {
		text := p.lines[pr.Line-1]
		indent := len(text) - len(strings.TrimLeft(text, " \t"))
		pr.Column = runeLen(text[:indent]) + 1
		if tab := strings.Index(text[:indent], "\t"); tab >= 0 {
			pr.Column = runeLen(text[:tab]) + 1
			pr.Message = "this line is indented with a tab; YAML is indented with spaces, never tabs"
			pr.Suggestion = "replace the tab with two spaces"
		}
	}
	p.record(pr)
}

// scan walks the whole tree once for what no key table can see: nesting, size, anchors, aliases, merge keys and
// tags. It reports each problem at its place and returns false when the file is too deep or too large to go on.
func (p *parser) scan(n *yaml.Node, path string, depth int, count *int) bool {
	if !p.tick(n, path, count) {
		return false
	}
	if depth > p.limits.YAMLDepth {
		p.failLimit(n, path, "yaml_depth", fmt.Sprintf("the file nests values more than %d levels deep", p.limits.YAMLDepth), "flatten the structure")
		return false
	}
	p.scanMarks(n, path)
	if n.Kind == yaml.ScalarNode {
		p.scanSecret(n, path)
	}
	switch n.Kind {
	case yaml.MappingNode:
		return p.scanMapping(n, path, depth, count)
	case yaml.SequenceNode:
		for i, c := range n.Content {
			if !p.scan(c, index(path, i), depth+1, count) {
				return false
			}
		}
	}
	return true
}

// scanMarks refuses an anchor, an alias and a tag on a node.
func (p *parser) scanMarks(n *yaml.Node, path string) {
	block := func(code Code, msg, hint string) {
		p.fail(n, path, code, msg, hint)
		p.blocked[[2]int{n.Line, n.Column}] = true
	}
	if n.Anchor != "" {
		block(CodeAnchor, fmt.Sprintf("the anchor &%s is not supported: a reviewer reads the file as it runs, and an anchor hides what a step takes", n.Anchor),
			"repeat the value, or put what steps share under defaults")
	}
	if n.Style&yaml.TaggedStyle != 0 {
		block(CodeSyntax, fmt.Sprintf("the tag %s is not supported: every value is plain text, a number, true or false, a list or a mapping", n.Tag),
			"remove the tag")
	}
	if n.Kind == yaml.AliasNode {
		block(CodeAnchor, "an alias (*name) is not supported: a reviewer reads the file as it runs, and an alias hides what a step takes",
			"repeat the value, or put what steps share under defaults")
	}
}

// scanMapping walks the keys and values of a mapping, refusing a merge key and a key that is not plain text.
func (p *parser) scanMapping(n *yaml.Node, path string, depth int, count *int) bool {
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if !p.tick(k, path, count) {
			return false
		}
		p.scanMarks(k, path)
		if k.Kind == yaml.ScalarNode {
			p.scanKey(k, path)
		}
		at := join(path, k.Value)
		switch {
		case k.Kind == yaml.ScalarNode && k.Tag == "!!merge":
			at = join(path, "<<")
			p.fail(k, at, CodeAnchor, "the merge key << is not supported: it hides what a step takes",
				"repeat the keys, or put what steps share under defaults")
			p.blocked[[2]int{k.Line, k.Column}] = true
		case k.Kind != yaml.ScalarNode:
			p.fail(k, path, CodeType, "a key must be plain text, not a list or a mapping", "")
			p.blocked[[2]int{k.Line, k.Column}] = true
			continue
		}
		if !p.scan(v, at, depth+1, count) {
			return false
		}
	}
	return true
}

// scanSecret refuses a scalar that has the shape of a credential, before anything else reads or repeats it.
func (p *parser) scanSecret(n *yaml.Node, path string) {
	kind, off := findSecret(n.Value)
	if kind == "" {
		return
	}
	line, col := p.offsetPosition(n, n.Value, off)
	p.record(Problem{Severity: SeverityError, Code: CodeInlineSecret, File: p.file, Line: line, Column: col, Path: path,
		Message:    fmt.Sprintf("this looks like %s, and a definition is stored in Git where everyone with access reads it", kind),
		Suggestion: "keep the value in a secret store the Station reads, and name it with secrets: { NAME: { store: ..., key: ... } }; if it was committed, treat it as exposed and replace it"})
	p.blocked[[2]int{n.Line, n.Column}] = true
}

// scanKey checks a key for its length and for the shape of a credential.
func (p *parser) scanKey(k *yaml.Node, path string) {
	if len(k.Value) > p.limits.KeyBytes {
		p.failLimit(k, path, "key_bytes", fmt.Sprintf("a key is %d bytes long and the longest allowed is %d", len(k.Value), p.limits.KeyBytes), "")
		p.blocked[[2]int{k.Line, k.Column}] = true
		return
	}
	p.scanSecret(k, path)
}

// nearest is the candidate closest to word, or "". A file may make only a few such searches: each compares a
// word with every candidate, and a file can hold many words that match none.
func (p *parser) nearest(word string, candidates []string) string {
	if p.searches >= p.limits.SuggestionSearches {
		return ""
	}
	p.searches++
	return closest(word, candidates)
}

// tick counts one value of the file against the limit.
func (p *parser) tick(n *yaml.Node, path string, count *int) bool {
	*count++
	if *count > p.limits.YAMLNodes {
		p.failLimit(n, path, "yaml_nodes", fmt.Sprintf("the file holds more than %d values", p.limits.YAMLNodes), "split it into several pipelines")
		return false
	}
	return true
}

// join appends a key to a path: steps.build.image. A key that is not a plain word is written steps["a.b"].
func join(path, key string) string {
	key = clip(key, 64)
	if plainKey(strings.TrimSuffix(key, "…")) {
		if path == "" {
			return key
		}
		return path + "." + key
	}
	return path + "[" + strconv.Quote(key) + "]"
}

func index(path string, i int) string { return path + "[" + strconv.Itoa(i) + "]" }

func plainKey(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !plainRune(r) {
			return false
		}
	}
	return true
}

func plainRune(r rune) bool {
	return r == '_' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

// describe says in words what a node is.
func describe(n *yaml.Node) string {
	switch n.Kind {
	case yaml.MappingNode:
		return "a mapping"
	case yaml.SequenceNode:
		return "a list"
	case yaml.AliasNode:
		return "an alias"
	}
	switch n.Tag {
	case "!!null":
		return "empty"
	case "!!bool":
		return "true or false"
	case "!!int", "!!float":
		return "a number"
	}
	return "text"
}

func isNull(n *yaml.Node) bool { return n.Kind == yaml.ScalarNode && n.Tag == "!!null" }

// object walks the keys of a mapping against its table: an unknown key and a key that is not supported yet are
// refused, a repeated key is refused, and fn is called once for each key that is read: the supported ones, and the
// refused ones whose values are checked. It reports false when n is not a mapping.
func (p *parser) object(n *yaml.Node, path string, obj object, fn func(name string, k, v *yaml.Node)) bool {
	if n.Kind != yaml.MappingNode {
		if n.Kind != yaml.AliasNode {
			p.fail(n, path, CodeType, fmt.Sprintf("%s must be a mapping of keys, but this is %s", pathName(path, obj.title), describe(n)),
				"the keys of "+obj.title+" are "+strings.Join(obj.supported(), ", "))
		}
		return false
	}
	first := map[string]*yaml.Node{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if k.Kind != yaml.ScalarNode || k.Tag == "!!merge" {
			continue
		}
		name, kp := k.Value, join(path, k.Value)
		if prev, dup := first[name]; dup {
			p.fail(k, kp, CodeDuplicateKey, fmt.Sprintf("%q is written twice in %s (the first is on line %d)", name, obj.title, prev.Line),
				"remove one: the file does not merge them")
			continue
		}
		first[name] = k
		spec, ok := obj.find(name)
		switch {
		case !ok:
			p.unknownKey(k, kp, name, obj)
		case spec.later != "":
			p.fail(k, kp, CodeNotYet, spec.later, "remove it for now; the name is reserved for later")
			if spec.checked {
				fn(name, k, atKeyIfEmpty(v, k))
			}
		default:
			fn(name, k, atKeyIfEmpty(v, k))
		}
	}
	return true
}

// atKeyIfEmpty gives a value that was left empty the position of its key: an empty value has none of its own
// that a person would look at.
func atKeyIfEmpty(v, k *yaml.Node) *yaml.Node {
	if !isNull(v) || v.Style != 0 {
		return v
	}
	c := *v
	c.Line, c.Column = k.Line, k.Column
	return &c
}

func pathName(path, title string) string {
	if path == "" {
		return title
	}
	return path
}

// unknownKey reports a key that is in no list, with the most useful thing to say about it: what to write
// instead when another tool's word or a slip of the keys is recognized, and otherwise the keys that exist.
func (p *parser) unknownKey(k *yaml.Node, path, name string, obj object) {
	if hint, suggest, ok := foreign(obj.id, name); ok {
		if suggest != "" {
			suggest = fmt.Sprintf("did you mean %q?", suggest)
		}
		p.fail(k, path, CodeUnknownKey, fmt.Sprintf("%q is not a key of %s: %s", name, obj.title, hint), suggest)
		return
	}
	all := make([]string, 0, len(obj.keys))
	for _, ks := range obj.keys {
		all = append(all, ks.name)
	}
	msg := fmt.Sprintf("%q is not a key of %s", name, obj.title)
	if near := p.nearest(name, all); near != "" {
		spec, _ := obj.find(near)
		if spec.later != "" {
			p.fail(k, path, CodeUnknownKey, msg+fmt.Sprintf(": did you mean %q? It is not supported yet", near), "")
		} else {
			p.fail(k, path, CodeUnknownKey, msg, fmt.Sprintf("did you mean %q?", near))
		}
		return
	}
	p.fail(k, path, CodeUnknownKey, msg, "the keys of "+obj.title+" are "+strings.Join(sortedCopy(obj.supported()), ", "))
}

// text reads a scalar as text. A number or true or false is taken as the text it was written with, so that a
// version such as 1.10 stays 1.10.
func (p *parser) text(n *yaml.Node, path string) (string, bool) {
	if n.Kind != yaml.ScalarNode {
		if n.Kind != yaml.AliasNode {
			p.fail(n, path, CodeType, fmt.Sprintf("%s must be text, but this is %s", path, describe(n)), "")
		}
		return "", false
	}
	if isNull(n) {
		return "", true
	}
	return n.Value, true
}

// boolean reads true or false. Only those two words are accepted: yes, no, on and off are text in YAML 1.2
// and a bool in older readers, which is a trap this format does not set.
func (p *parser) boolean(n *yaml.Node, path string) (value, ok bool) {
	if n.Kind == yaml.ScalarNode && (n.Value == "true" || n.Value == "false") && n.Tag == "!!bool" {
		return n.Value == "true", true
	}
	if n.Kind != yaml.AliasNode {
		got := describe(n)
		if n.Kind == yaml.ScalarNode {
			got = fmt.Sprintf("%q", n.Value)
		}
		p.fail(n, path, CodeType, fmt.Sprintf("%s must be true or false, but this is %s", path, got), "write true or false in lower case; yes and no are not accepted")
	}
	return false, false
}

// whole reads a whole number written in digits.
func (p *parser) whole(n *yaml.Node, path string, lo, hi int) (int, bool) {
	if n.Kind == yaml.ScalarNode && n.Tag == "!!int" {
		if v, err := strconv.Atoi(n.Value); err == nil {
			if v < lo || v > hi {
				p.fail(n, path, CodeValue, fmt.Sprintf("%s must be between %d and %d, not %d", path, lo, hi, v), "")
				return 0, false
			}
			return v, true
		}
	}
	if n.Kind != yaml.AliasNode {
		p.fail(n, path, CodeType, fmt.Sprintf("%s must be a whole number from %d to %d, but this is %s", path, lo, hi, describe(n)), "")
	}
	return 0, false
}

// stringList reads one text or a list of texts. Each item is returned with its node.
type listItem struct {
	value string
	node  *yaml.Node
	path  string
}

func (p *parser) stringList(n *yaml.Node, path string) ([]listItem, bool) {
	switch n.Kind {
	case yaml.ScalarNode:
		if isNull(n) {
			return nil, true
		}
		return []listItem{{value: n.Value, node: n, path: path}}, true
	case yaml.SequenceNode:
		out := make([]listItem, 0, len(n.Content))
		ok := true
		for i, c := range n.Content {
			if c.Kind != yaml.ScalarNode {
				if c.Kind != yaml.AliasNode {
					p.fail(c, index(path, i), CodeType, fmt.Sprintf("%s must be text, but this is %s", index(path, i), describe(c)), "")
				}
				ok = false
				continue
			}
			out = append(out, listItem{value: c.Value, node: c, path: index(path, i)})
		}
		return out, ok
	}
	if n.Kind != yaml.AliasNode {
		p.fail(n, path, CodeType, fmt.Sprintf("%s must be a list of text, but this is %s", path, describe(n)), "")
	}
	return nil, false
}

// sourceHolds reports whether the source line holds the text of the scalar exactly, from the column after any
// opening quote. An escape or a doubled quote makes the written text differ from the value, and then a position
// counted in the value is not a position in the line.
func (p *parser) sourceHolds(n *yaml.Node, off int) bool {
	if n.Line < 1 || n.Line > len(p.lines) {
		return false
	}
	runes := []rune(p.lines[n.Line-1])
	value := []rune(n.Value)
	from := n.Column - 1 + off
	if from < 0 || from+len(value) > len(runes) {
		return false
	}
	for i, r := range value {
		if runes[from+i] != r {
			return false
		}
	}
	return true
}

// inScalar finds where a position inside the text of a scalar is in the file. It is exact for a plain or
// quoted text on one line and for a block written with |; elsewhere it points at the scalar.
func (p *parser) inScalar(n *yaml.Node, line, col int) (int, int) {
	switch {
	case n.Style&yaml.LiteralStyle != 0:
		l := n.Line + line
		if l >= 1 && l <= len(p.lines) {
			text := p.lines[l-1]
			indent := runeLen(text) - runeLen(strings.TrimLeft(text, " "))
			return l, indent + col
		}
	case n.Style&yaml.FoldedStyle == 0 && !strings.Contains(n.Value, "\n") && line == 1:
		off := 0
		if n.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) != 0 {
			off = 1
		}
		if p.sourceHolds(n, off) {
			return n.Line, n.Column + off + col - 1
		}
	}
	return n.Line, n.Column
}

// splitLines splits text into lines the way the YAML reader counts them: a line ends at \n, \r, \r\n, and at
// the characters U+0085, U+2028 and U+2029.
func splitLines(text string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(text); {
		r, w := utf8.DecodeRuneInString(text[i:])
		switch r {
		case '\n', '\u0085', '\u2028', '\u2029':
			lines = append(lines, text[start:i])
			i += w
			start = i
		case '\r':
			lines = append(lines, text[start:i])
			i += w
			if i < len(text) && text[i] == '\n' {
				i++
			}
			start = i
		default:
			i += w
		}
	}
	return append(lines, text[start:])
}
