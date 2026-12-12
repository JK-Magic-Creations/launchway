package expression

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"cel.dev/cel-go/cel"
)

// Description is the machine-readable form of a surface, for editors and the API to offer completion and
// help. It is built from the same declarations the checker uses, so it cannot drift from them.
type Description struct {
	Surface   string         `json:"surface"`
	Doc       string         `json:"doc"`
	Result    string         `json:"result"`
	Values    []ValueInfo    `json:"values"`
	Functions []FunctionInfo `json:"functions"`
	Limits    LimitsInfo     `json:"limits"`
}

// ValueInfo describes one value an expression can read on the surface.
type ValueInfo struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Doc  string `json:"doc,omitempty"`
}

// FunctionInfo describes one function or macro: where it lives, how to call it, what it does.
type FunctionInfo struct {
	Name       string        `json:"name"`
	Family     string        `json:"family"`
	Signatures []string      `json:"signatures"`
	Summary    string        `json:"summary"`
	Examples   []ExampleInfo `json:"examples"`
}

// ExampleInfo is one worked example: the expression and what it gives, or the error it fails with.
type ExampleInfo struct {
	Expr   string `json:"expr"`
	Result string `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

// LimitsInfo is the limits in force on the surface.
type LimitsInfo struct {
	SourceBytes  int    `json:"sourceBytes"`
	ParseDepth   int    `json:"parseDepth"`
	CheckCost    uint64 `json:"checkCost"`
	RunCost      uint64 `json:"runCost"`
	PatternBytes int    `json:"patternBytes"`
	TextBytes    int    `json:"textBytes"`
	ResultBytes  int    `json:"resultBytes"`
	TimeoutMs    int64  `json:"timeoutMs"`
}

// isPlainName says whether a function name is written with letters, digits, _ and dots, starting with a letter.
func isPlainName(s string) bool {
	if s == "" || !isLetter(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !isAlnum(s[i]) && s[i] != '_' && s[i] != '.' {
			return false
		}
	}
	return true
}

// hiddenFunction says whether the library declares a function that is written as an operator.
func hiddenFunction(name string) bool { return name == "in" }

// macroNamespace says where a macro is written when it is not on a plain value.
func macroNamespace(name string) (string, bool) {
	switch name {
	case "bind":
		return "cel", true
	case "greatest", "least":
		return "math", true
	}
	return "", false
}

// Describe lists what an author can use on the surface.
func (s *Surface) Describe() Description {
	d := Description{Surface: s.name, Doc: s.doc, Result: s.result.String(), Values: []ValueInfo{}, Functions: []FunctionInfo{}}
	for _, v := range s.vars {
		d.Values = append(d.Values, ValueInfo{Name: v.Name, Type: v.Type.String(), Doc: v.Doc})
	}
	l := s.limits
	d.Limits = LimitsInfo{SourceBytes: l.SourceBytes, ParseDepth: l.ParseDepth, CheckCost: l.CheckCost, RunCost: l.RunCost,
		PatternBytes: l.PatternBytes, TextBytes: l.TextBytes, ResultBytes: l.ResultBytes, TimeoutMs: l.Timeout.Milliseconds()}
	all := allDocs()
	for _, name := range s.libraryNames() {
		d.Functions = append(d.Functions, s.describeFunction(all, name))
	}
	return d
}

// JSON is the description as JSON text.
func (d Description) JSON() ([]byte, error) { return json.MarshalIndent(d, "", "  ") }

// libraryNames lists the names of every function and macro the checker knows, without the operators.
func (s *Surface) libraryNames() []string {
	set := map[string]bool{}
	for name := range s.env.Functions() {
		if _, off := replacementFor(name); isPlainName(name) && !hiddenFunction(name) && !off {
			set[name] = true
		}
	}
	for _, m := range s.env.Macros() {
		name := m.Function()
		if ns, ok := macroNamespace(name); ok {
			name = ns + "." + name
		}
		set[name] = true
	}
	out := make([]string, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func (s *Surface) describeFunction(all []FuncDoc, name string) FunctionInfo {
	info := FunctionInfo{Name: name, Family: "undocumented", Signatures: s.signatures(name), Examples: []ExampleInfo{}}
	fd, ok := docFor(all, name)
	if !ok {
		return info
	}
	info.Family, info.Summary = fd.Family, fd.Summary
	if fd.Sig != "" {
		info.Signatures = []string{fd.Sig}
	}
	for _, e := range fd.Examples {
		info.Examples = append(info.Examples, ExampleInfo{Expr: e.Expr, Result: e.Want, Error: e.Fails})
	}
	return info
}

// signatures builds "text.trimPrefix(text) -> text" lines from the declarations.
func (s *Surface) signatures(name string) []string {
	decl, ok := s.env.Functions()[name]
	if !ok {
		return nil
	}
	var out []string
	for _, o := range decl.OverloadDecls() {
		args := o.ArgTypes()
		var parts []string
		for _, a := range args {
			parts = append(parts, typeText(a))
		}
		line := ""
		if o.IsMemberFunction() && len(parts) > 0 {
			line = fmt.Sprintf("%s.%s(%s)", parts[0], name, strings.Join(parts[1:], ", "))
		} else {
			line = fmt.Sprintf("%s(%s)", name, strings.Join(parts, ", "))
		}
		out = append(out, line+" -> "+typeText(o.ResultType()))
	}
	sort.Strings(out)
	return out
}

// unbracket turns each <T> into T.
func unbracket(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '<' {
			b.WriteByte(s[i])
			continue
		}
		end := strings.IndexByte(s[i:], '>')
		if end < 0 || !isIdentifier(s[i+1:i+end]) {
			b.WriteByte(s[i])
			continue
		}
		b.WriteString(s[i+1 : i+end])
		i += end
	}
	return b.String()
}

// typeText writes a CEL type as authors read it: <T> becomes T, protobuf names become timestamp and duration.
func typeText(t *cel.Type) string {
	text := unbracket(t.String())
	text = strings.ReplaceAll(text, "google.protobuf.Timestamp", "timestamp")
	text = strings.ReplaceAll(text, "google.protobuf.Duration", "duration")
	return strings.ReplaceAll(text, "optional_type", "optional")
}
