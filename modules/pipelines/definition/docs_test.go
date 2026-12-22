package definition

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

func readDoc(t *testing.T, rel string) string {
	t.Helper()
	b, err := openRoot(t, testlib.Root(t)).ReadFile("docs/" + rel)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The reference page lists every key, limit and code of the parser, so a key added to the parser without a
// line in the reference fails here.
func TestTheReferencePageListsTheParser(t *testing.T) {
	page := readDoc(t, "reference/pipeline-file.md")
	for _, o := range theGrammar().objects() {
		for _, k := range o.keys {
			cell := "| `" + k.name + "` |"
			if !strings.Contains(page, cell) {
				t.Errorf("the reference does not list %s of %s", k.name, o.id)
			}
			if k.later != "" && !strings.Contains(page, cell+" "+strings.ToUpper(k.later[:1])+k.later[1:]) {
				t.Errorf("the reference does not give the sentence for %s of %s", k.name, o.id)
			}
		}
	}
	for _, c := range Codes() {
		if !strings.Contains(page, "| `"+string(c)+"` |") {
			t.Errorf("the reference does not list the code %s", c)
		}
	}
	l := DefaultLimits()
	for field, value := range map[string]string{
		"FileBytes": "256 KiB", "YAMLDepth": "32", "YAMLNodes": "20,000", "Steps": "500", "ImplicitNeeds": "10,000", "NeedsDepth": "100",
		"DescriptionRunes": "200", "EnvVars": "100", "EnvBytes": "64 KiB", "Secrets": "50", "ReferenceBytes": "512",
		"Artifacts": "10", "KeyBytes": "256", "InlineLines": "10 lines of commands in a step", "Patterns": "100", "PatternBytes": "256", "ImageBytes": "512", "NormalizedBytes": "4 MiB",
	} {
		if !strings.Contains(page, "| `"+field+"` | "+value+" |") {
			t.Errorf("the reference does not give %s as %s", field, value)
		}
	}
	if l.FileBytes != 256<<10 || l.NormalizedBytes != 4<<20 || l.EnvBytes != 64<<10 {
		t.Errorf("the defaults changed: update the reference and this test: %+v", l)
	}
}

// The worked example of the guide is the file the first slice is built to accept.
func TestTheGuideExampleIsAValidDefinition(t *testing.T) {
	guide := readDoc(t, "guide/pipelines.md")
	start := strings.Index(guide, "# .launchway/pipeline.yaml\n")
	if start < 0 {
		t.Fatal("the example is not in the guide")
	}
	end := strings.Index(guide[start:], "```")
	block := guide[start : start+end]
	// the block is indented under a list item
	var lines []string
	for _, l := range strings.Split(block, "\n") {
		lines = append(lines, strings.TrimPrefix(l, "   "))
	}
	src := strings.Join(lines, "\n")
	r := parseText(src)
	if r.Definition == nil || len(r.Problems) != 0 {
		t.Fatalf("the example of the guide is refused:\n%s", r.Problems.Format([]byte(src)))
	}
	if got := fmt.Sprint(len(r.Definition.Steps), r.Definition.Steps[1].Needs); got != "2 [test]" {
		t.Fatalf("got %s", got)
	}
}

// The site reads a bare < as the start of an element, so the reference keeps it inside code.
func TestTheReferencePageHasNoBareAngleBrackets(t *testing.T) {
	inCode := false
	for i, line := range strings.Split(readDoc(t, "reference/pipeline-file.md"), "\n") {
		if strings.HasPrefix(line, "```") {
			inCode = !inCode
		}
		if inCode {
			continue
		}
		parts := strings.Split(line, "`")
		for j := 0; j < len(parts); j += 2 { // the parts outside code spans
			if strings.ContainsAny(parts[j], "<>") {
				t.Errorf("line %d has a bare angle bracket: %s", i+1, line)
			}
		}
	}
}
