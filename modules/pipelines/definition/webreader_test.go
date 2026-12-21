package definition

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// The web application draws a pipeline's file as a runway with a small reader of its own (web/src/pipelines/fileshape.ts), which must
// never draw a picture that disagrees with what this parser reads: it draws the same graph or says it cannot. This test writes what the
// parser does with a table of files (the fixtures of this package and the forms that tripped the reader) to testdata/web-reader.json,
// which the web test reads. It fails when that file is stale: go test ./modules/pipelines/definition -update rewrites it.

// webCase is one file as the reader meets it.
type webCase struct {
	Name string `json:"name"`
	// Text is the file. PadTo, when set, is the length in bytes the file is made up to with a comment (the text is then kept short here).
	Text  string `json:"text"`
	PadTo int    `json:"pad_to,omitempty"`
	// Key is the pipeline key the file's path gives (Options.Key): what names the pipeline when the file writes no name.
	Key    string    `json:"key"`
	Server webServer `json:"server"`
}

// webServer is what the parser makes of a case: the graph the picture draws, or the refusal.
type webServer struct {
	Accepted bool      `json:"accepted"`
	Problem  string    `json:"problem,omitempty"`
	Name     string    `json:"name,omitempty"`
	Starts   []string  `json:"starts,omitempty"`
	Steps    []webStep `json:"steps,omitempty"`
}

type webStep struct {
	Name        string   `json:"name"`
	Needs       []string `json:"needs"`
	Description string   `json:"description"`
	Conditional bool     `json:"conditional"`
}

// paddedText is the text of a case as the parser and the reader both read it.
func paddedText(text string, padTo int) string {
	if padTo <= len(text) {
		return text
	}
	return text + "\n#" + strings.Repeat("x", padTo-len(text)-2)
}

func serverReads(c webCase) webServer {
	r := Parse([]byte(paddedText(c.Text, c.PadTo)), Options{File: DefaultPath, Key: c.Key})
	if r.Definition == nil {
		first := ""
		if errs := r.Problems.Errors(); len(errs) > 0 {
			first = errs[0].Message
		}
		return webServer{Problem: first}
	}
	d := r.Definition
	out := webServer{Accepted: true, Name: d.Name}
	if d.On.Push != nil {
		out.Starts = append(out.Starts, "push")
	}
	if d.On.PullRequest != nil {
		out.Starts = append(out.Starts, "pull_request")
	}
	for _, s := range d.Steps {
		out.Steps = append(out.Steps, webStep{Name: s.Name, Needs: s.Needs, Description: s.Description, Conditional: s.When != nil})
	}
	return out
}

// webCases is the table: every fixture of the package, then the forms of the file that the reader must read as the parser does or refuse.
func webCases(t *testing.T) []webCase {
	t.Helper()
	var cases []webCase
	for _, dir := range []string{"valid", "invalid"} {
		for _, f := range fixtureNames(t, "testdata/"+dir+"/*.yaml") {
			cases = append(cases, webCase{Name: dir + "/" + strings.TrimSuffix(filepath.Base(f), ".yaml"), Text: string(readFixture(t, f))})
		}
	}
	const img = "registry.example/t:1"
	file := func(steps string) string { return "pipeline: demo\nsteps:\n" + steps }
	one := "  a: { image: " + img + ", run: x }\n"
	plus := func(name, text string) webCase { return webCase{Name: name, Text: text} }
	cases = append(cases,
		plus("m1 flow mapping on the line after its key", file(one+"  b:\n    { image: "+img+", run: y, needs: a }\n")),
		plus("m2 escaped quote in a flow step", file(one+"  b: { image: "+img+", run: \"echo \\\"\", needs: a }\n")),
		plus("escaped quote then comma in a flow step", file(one+"  b: { image: "+img+", run: \"a\\\", b\", needs: a }\n")),
		plus("two needs", file(one+"  b:\n    image: "+img+"\n    run: y\n    needs: a\n    needs: a\n")),
		plus("two steps", file(one+"steps:\n  b: { image: "+img+", run: y }\n")),
		plus("two pipeline names", "pipeline: demo\npipeline: other\nsteps:\n"+one),
		plus("the same step twice", file(one+one)),
		plus("the same key twice in a flow step", file("  a: { image: "+img+", run: x, run: y }\n")),
		plus("byte order mark", "\ufeff"+file(one)),
		plus("end marker after the file", file(one)+"...\n"),
		plus("end marker then more", file(one)+"...\nsteps: {}\n"),
		plus("start marker", "---\n"+file(one)),
		plus("start marker with a comment", "--- # a pipeline\n"+file(one)),
		plus("a second document", file(one)+"---\npipeline: x\n"),
		plus("tab indent", file("  a:\n\timage: "+img+"\n\trun: x\n")),
		plus("tab after the colon", file("  a:\t{ image: "+img+", run: x }\n")),
		plus("anchor", "x: &r [1]\n"+file(one)),
		plus("alias", file(one+"  b: *r\n")),
		plus("tag", file("  a: !!map { image: "+img+", run: x }\n")),
		plus("flow sequence needs", file(one+"  b: { image: "+img+", run: y }\n  c: { image: "+img+", run: z, needs: [a, b] }\n")),
		plus("flow sequence needs on a block step", file(one+"  b:\n    image: "+img+"\n    run: y\n    needs: [ a ]\n")),
		plus("quoted names in a flow sequence", file(one+"  b: { image: "+img+", run: y, needs: [\"a\", 'a'] }\n")),
		plus("block sequence needs", file(one+"  b:\n    image: "+img+"\n    run: y\n    needs:\n      - a\n")),
		plus("block sequence needs at the key's indent", file(one+"  b:\n    image: "+img+"\n    run: y\n    needs:\n    - a\n")),
		plus("a flow sequence over two lines", file(one+"  b:\n    image: "+img+"\n    run: y\n    needs: [\n      a ]\n")),
		plus("a flow mapping over two lines", file(one+"  b: { image: "+img+",\n    run: y, needs: a }\n")),
		plus("quoted key of a step", file("  \"a\": { image: "+img+", run: x }\n")),
		plus("quoted key of a field", file(one+"  b:\n    image: "+img+"\n    \"run\": y\n    \"needs\": a\n")),
		plus("quoted key in a flow step", file(one+"  b: { image: "+img+", run: y, \"needs\": a }\n")),
		plus("a flow mapping as the key", file("  { a: 1 }: { image: "+img+", run: x }\n")),
		plus("a merge key", file(one+"  b:\n    <<: { image: "+img+" }\n    run: y\n")),
		plus("a step named on", file("  on: { image: "+img+", run: x }\n  b: { image: "+img+", run: y, needs: on }\n")),
		plus("a step named yes", file("  yes: { image: "+img+", run: x }\n")),
		plus("a step named 1", file("  1: { image: "+img+", run: x }\n  b: { image: "+img+", run: y, needs: 1 }\n")),
		plus("a step named true and one named null", file("  true: { image: "+img+", run: x }\n  null: { image: "+img+", run: y }\n")),
		plus("a step named with a quoted number", file("  \"1\": { image: "+img+", run: x }\n")),
		plus("crlf lines", strings.ReplaceAll(file(one+"  b: { image: "+img+", run: y, needs: a }\n"), "\n", "\r\n")),
		plus("crlf lines in a text block", strings.ReplaceAll(file("  a:\n    image: "+img+"\n    run: |\n      needs: z\n      echo\n  b: { image: "+img+", run: y, needs: a }\n"), "\n", "\r\n")),
		plus("a double quoted value over two lines", file(one+"  b:\n    image: "+img+"\n    description: \"one\n      two\"\n    run: y\n    needs: a\n")),
		plus("a double quoted value over two lines that looks like a key", file(one+"  b:\n    image: "+img+"\n    run: \"echo\n    needs: nothing\"\n    needs: a\n")),
		plus("a single quoted value over two lines", file(one+"  b:\n    image: "+img+"\n    run: 'echo\n    needs: nothing'\n    needs: a\n")),
		plus("a quote in the middle of a plain value", file(one+"  b:\n    image: "+img+"\n    run: echo it's \"here\"\n    needs: a\n")),
		plus("a plain value that ends with a quote", file(one+"  b:\n    image: "+img+"\n    run: echo \"a\n    needs: a\n")),
		plus("an escape in a quoted description", file("  a:\n    image: "+img+"\n    description: \"say \\\"hi\\\" \\\\ now\"\n    run: x\n")),
		plus("a hex escape in a quoted description", file("  a:\n    image: "+img+"\n    description: \"caf\\xe9\"\n    run: x\n")),
		plus("a doubled quote in a single quoted description", file("  a:\n    image: "+img+"\n    description: 'it''s here'\n    run: x\n")),
		plus("a description with a colon and a hash", file("  a:\n    image: "+img+"\n    description: 'say: hello # not a comment'\n    run: x\n")),
		plus("a description as a text block", file("  a:\n    image: "+img+"\n    description: >\n      folded text\n    run: x\n")),
		plus("a description with spaces round it", file("  a:\n    image: "+img+"\n    description: '  spaced  '\n    run: x\n")),
		plus("a condition", file("  a:\n    image: "+img+"\n    run: x\n    when:\n      if: flight.branch == 'main'\n")),
		plus("a condition in a flow step", file("  a: { image: "+img+", run: x, when: { if: \"flight.branch == 'main'\" } }\n")),
		plus("a text block that holds needs", file(one+"  b:\n    image: "+img+"\n    run: |\n      needs: zzz\n      - a\n    needs: a\n")),
		plus("a comment that holds needs", file(one+"  b:\n    image: "+img+"\n    run: y\n    # needs: zzz\n    needs: a\n")),
		plus("needs left empty", file(one+"  b:\n    image: "+img+"\n    run: y\n    needs:\n")),
		plus("needs written as an empty list", file(one+"  b: { image: "+img+", run: y, needs: [] }\n")),
		plus("needs written as a mapping", file(one+"  b: { image: "+img+", run: y, needs: { a: 1 } }\n")),
		plus("needs written as a nested list", file(one+"  b: { image: "+img+", run: y, needs: [[a]] }\n")),
		plus("needs a step that is not there", file(one+"  b: { image: "+img+", run: y, needs: q }\n")),
		plus("a step that waits for itself", file("  a: { image: "+img+", run: x, needs: a }\n")),
		plus("a step with no keys", file("  a:\n")),
		plus("no steps", "pipeline: demo\n"),
		plus("steps written as a list", "pipeline: demo\nsteps:\n  - a\n"),
		plus("steps in braces on the key's line", "pipeline: demo\nsteps: { a: { image: "+img+", run: x } }\n"),
		plus("steps first, the name after", "steps:\n"+one+"pipeline: demo\n"),
		plus("steps indented by four", "pipeline: demo\nsteps:\n    a:\n        image: "+img+"\n        run: x\n    b: { image: "+img+", run: y, needs: a }\n"),
		plus("a file that is a list", "- a\n- b\n"),
		plus("an empty file", ""),
		plus("only comments", "# nothing here\n"),
		plus("the pipeline named in quotes", "pipeline: \"demo\"  # a name\nsteps:\n"+one),
		plus("the pipeline named with an escape", "pipeline: \"de\\x6do\"\nsteps:\n"+one),
		plus("the pipeline name left empty", "pipeline:\nsteps:\n"+one),
		plus("the pipeline name not a name", "pipeline: Demo Pipeline\nsteps:\n"+one),
		plus("push and pull request", "pipeline: demo\non:\n  push:\n  pull_request:\nsteps:\n"+one),
		plus("starts in braces", "pipeline: demo\non: { push: { branches: [main] }, pull_request: {} }\nsteps:\n"+one),
		plus("push with branches", "pipeline: demo\non:\n  push:\n    branches: [main, \"release/*\"]\nsteps:\n"+one),
		plus("steps and a defaults block", "pipeline: demo\ndefaults:\n  image: "+img+"\nsteps:\n  a: { run: x }\n  b: { run: y, needs: [a] }\n"),
		plus("a long double quoted value that holds a hash and braces", file("  a: { image: "+img+", run: \"echo {a: [b, c]} # x\" }\n  b: { image: "+img+", run: y, needs: a }\n")),
		plus("a plain value that holds braces", file("  a:\n    image: "+img+"\n    run: echo {a, b} [c\n  b: { image: "+img+", run: y, needs: a }\n")),
		webCase{Name: "no pipeline name, the default file", Text: "steps:\n" + one},
		webCase{Name: "no pipeline name, a file in the folder", Text: "steps:\n" + one, Key: "nightly"},
		webCase{Name: "no pipeline name, a file whose name is not a name", Text: "steps:\n" + one, Key: "Night ly"},
		webCase{Name: "the longest file", Text: file(one), PadTo: Limits{}.filled().FileBytes},
		webCase{Name: "a file one byte too long", Text: file(one), PadTo: Limits{}.filled().FileBytes + 1},
	)
	return cases
}

func TestTheWebReaderAgreesWithTheParserOnTheTable(t *testing.T) {
	cases := webCases(t)
	for i := range cases {
		cases[i].Server = serverReads(cases[i])
	}
	out, err := json.MarshalIndent(cases, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "testdata/web-reader.json", append(out, '\n'))
}

