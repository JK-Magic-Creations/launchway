package expression

import (
	"flag"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

var updateDocs = flag.Bool("update-docs", false, "rewrite the generated reference in docs/reference/expressions.md")

const (
	referenceBegin = "<!-- reference:begin -->"
	referenceEnd   = "<!-- reference:end -->"
)

// familyTitles are the sections of the reference, in order.
var familyTitles = []struct{ family, title string }{
	{"language", "Language basics"}, {"conversion", "Conversions"}, {"strings", "Text"}, {"lists", "Lists"}, {"maps", "Maps"},
	{"math", "Numbers"}, {"sets", "Sets"}, {"encoding", "Base64"}, {"json", "JSON and paths"}, {"hash", "Hashing"}, {"quote", "Quoting for a shell"}, {"url", "URLs"}, {"path", "File paths"},
	{"semver", "Versions"}, {"glob", "Glob patterns"}, {"time", "Times and durations"}, {"optional", "Optional values"},
	{"loops", "Loops and names"},
}

const docFile = "docs/reference/expressions.md"

// docRoot opens the repository's directory, so the document is read and written through it and nowhere else.
func docRoot(t *testing.T) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(testlib.Root(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cerr := root.Close(); cerr != nil {
			t.Error(cerr)
		}
	})
	return root
}

// reference writes the Markdown reference of every function from the same table the checker's description uses.
func reference(t *testing.T) string {
	t.Helper()
	described := map[string]FunctionInfo{}
	byFamily := map[string][]string{}
	for _, f := range docSurface(t).Describe().Functions {
		described[f.Name] = f
		byFamily[f.Family] = append(byFamily[f.Family], f.Name)
	}
	var out strings.Builder
	for _, ft := range familyTitles {
		names := byFamily[ft.family]
		delete(byFamily, ft.family)
		sort.Strings(names)
		fmt.Fprintf(&out, "\n### %s\n", ft.title)
		for _, name := range names {
			writeFunction(&out, described[name])
		}
	}
	if len(byFamily) > 0 {
		t.Fatalf("functions in families without a section: %v", byFamily)
	}
	return out.String()
}

func writeFunction(out *strings.Builder, f FunctionInfo) {
	fmt.Fprintf(out, "\n#### `%s`\n\n", f.Name)
	for _, sig := range f.Signatures {
		fmt.Fprintf(out, "`%s`\n\n", sig)
	}
	fmt.Fprintf(out, "%s\n\n```cel\n", f.Summary)
	for _, e := range f.Examples {
		if e.Error != "" {
			fmt.Fprintf(out, "%s => error: %s\n", e.Expr, e.Error)
		} else {
			fmt.Fprintf(out, "%s => %s\n", e.Expr, e.Result)
		}
	}
	out.WriteString("```\n")
}

func TestReferenceInTheDocumentIsCurrent(t *testing.T) {
	root := docRoot(t)
	raw, err := root.ReadFile(docFile)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	begin, end := strings.Index(text, referenceBegin), strings.Index(text, referenceEnd)
	if begin < 0 || end < begin {
		t.Fatalf("docs/reference/expressions.md needs %s and %s", referenceBegin, referenceEnd)
	}
	want := text[:begin+len(referenceBegin)] + "\n" + reference(t) + text[end:]
	if *updateDocs {
		if err := root.WriteFile(docFile, []byte(want), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	if text != want {
		t.Errorf("the reference in docs/reference/expressions.md is out of date: run `go test ./kernel/expression -run TestReferenceInTheDocumentIsCurrent -update-docs`")
	}
}

var exampleLine = regexp.MustCompile(`^(.+?)\s+=>\s+(.+)$`)

// TestEveryExampleInTheDocumentChecksAndRuns runs every line of every cel block of docs/reference/expressions.md: the
// hand-written ones on the surface with the values the page lists, and the generated reference ones as well.
func TestEveryExampleInTheDocumentChecksAndRuns(t *testing.T) {
	raw, err := docRoot(t).ReadFile(docFile)
	if err != nil {
		t.Fatal(err)
	}
	s := newSurface(t, ResultAny, Limits{})
	inBlock, count := false, 0
	for n, line := range strings.Split(string(raw), "\n") {
		switch {
		case strings.HasPrefix(line, "```cel"):
			inBlock = true
		case strings.HasPrefix(line, "```"):
			inBlock = false
		case inBlock && strings.TrimSpace(line) != "":
			m := exampleLine.FindStringSubmatch(line)
			if m == nil {
				t.Errorf("line %d: an example line is written `expression => answer`: %q", n+1, line)
				continue
			}
			count++
			e := Example{Expr: m[1], Want: m[2]}
			if fails, isError := strings.CutPrefix(m[2], "error: "); isError {
				e = Example{Expr: m[1], Fails: fails}
			}
			if msg := runDocExample(s, e); msg != "" {
				t.Errorf("line %d: %q %s", n+1, m[1], msg)
			}
		}
	}
	if count < 150 {
		t.Errorf("only %d examples found in the document", count)
	}
}

// runDocExample is runExample on a surface with values.
func runDocExample(s *Surface, e Example) string {
	text := e.Expr
	if e.Fails == "" {
		text = "(" + e.Expr + ") == (" + e.Want + ")"
	}
	c, ps := Check(s, text)
	if len(ps) > 0 {
		return refusedOutcome(e, ps)
	}
	v, err := c.Eval(testContext(), testValues())
	return exampleOutcome(e, v, err)
}

func TestDocumentStatesTheLimitsInForce(t *testing.T) {
	raw, err := docRoot(t).ReadFile(docFile)
	if err != nil {
		t.Fatal(err)
	}
	for name, n := range map[string]int{
		"source": DefaultSourceBytes, "depth": DefaultParseDepth, "check cost": DefaultCheckCost, "run cost": DefaultRunCost,
		"pattern": DefaultPatternBytes, "text": DefaultTextBytes, "result": DefaultResultBytes, "estimate size": DefaultVarSize,
		"segments": MaxSegments, "json depth": maxJSONDepth, "path steps": maxPathSteps,
		"value": DefaultValueBytes, "memory": DefaultMemoryBytes, "one text": DefaultStringBytes,
		"highest source": MaxLimits().SourceBytes, "highest depth": MaxLimits().ParseDepth, "highest pattern": MaxLimits().PatternBytes,
		"highest text": MaxLimits().TextBytes, "highest result": MaxLimits().ResultBytes, "highest value": MaxLimits().ValueBytes, "highest memory": MaxLimits().MemoryBytes, "highest one text": MaxLimits().StringBytes,
	} {
		if !strings.Contains(string(raw), fmt.Sprint(n)) {
			t.Errorf("docs/reference/expressions.md does not state the %s limit (%d)", name, n)
		}
	}
	if !strings.Contains(string(raw), "1 second,") || DefaultTimeout.Seconds() != 1 {
		t.Error("docs/reference/expressions.md does not state the time limit")
	}
	for name, n := range map[string]uint64{"check cost": MaxLimits().CheckCost, "run cost": MaxLimits().RunCost, "estimate size": MaxLimits().VarSize} {
		if !strings.Contains(string(raw), fmt.Sprint(n)) {
			t.Errorf("docs/reference/expressions.md does not state the highest %s (%d)", name, n)
		}
	}
	if !strings.Contains(string(raw), fmt.Sprintf("%.0f seconds", MaxLimits().Timeout.Seconds())) {
		t.Error("docs/reference/expressions.md does not state the highest time limit")
	}
}
