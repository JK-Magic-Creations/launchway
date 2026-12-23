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
	After       string   `json:"after"`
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
		out.Steps = append(out.Steps, webStep{Name: s.Name, Needs: s.Needs, Description: s.Description, Conditional: s.When != nil, After: s.After})
	}
	return out
}

const webImg = "registry.example/t:1"

// webOne is a step named a.
const webOne = "  a: { image: " + webImg + ", run: x }\n"

// webFile is a file of a pipeline named demo with these steps.
func webFile(steps string) string { return "pipeline: demo\nsteps:\n" + steps }

func plus(name, text string) webCase { return webCase{Name: name, Text: text} }

// webCases is the table: every fixture of the package, then the forms of the file that the reader must read as the parser does or refuse.
func webCases(t *testing.T) []webCase {
	t.Helper()
	var cases []webCase
	for _, dir := range []string{"valid", "invalid"} {
		for _, f := range fixtureNames(t, "testdata/"+dir+"/*.yaml") {
			cases = append(cases, webCase{Name: dir + "/" + strings.TrimSuffix(filepath.Base(f), ".yaml"), Text: string(readFixture(t, f))})
		}
	}
	cases = append(cases, webForms1()...)
	cases = append(cases, webForms2()...)
	cases = append(cases, webForms3()...)
	return cases
}

// webForms1 is a part of the table of the forms of a file.
func webForms1() []webCase {
	return []webCase{
		plus("m1 flow mapping on the line after its key", webFile(webOne+"  b:\n    { image: "+webImg+", run: y, needs: a }\n")),
		plus("m2 escaped quote in a flow step", webFile(webOne+"  b: { image: "+webImg+", run: \"echo \\\"\", needs: a }\n")),
		plus("escaped quote then comma in a flow step", webFile(webOne+"  b: { image: "+webImg+", run: \"a\\\", b\", needs: a }\n")),
		plus("two needs", webFile(webOne+"  b:\n    image: "+webImg+"\n    run: y\n    needs: a\n    needs: a\n")),
		plus("two steps", webFile(webOne+"steps:\n  b: { image: "+webImg+", run: y }\n")),
		plus("two pipeline names", "pipeline: demo\npipeline: other\nsteps:\n"+webOne),
		plus("the same step twice", webFile(webOne+webOne)),
		plus("the same key twice in a flow step", webFile("  a: { image: "+webImg+", run: x, run: y }\n")),
		plus("byte order mark", "\ufeff"+webFile(webOne)),
		plus("end marker after the file", webFile(webOne)+"...\n"),
		plus("end marker then more", webFile(webOne)+"...\nsteps: {}\n"),
		plus("start marker", "---\n"+webFile(webOne)),
		plus("start marker with a comment", "--- # a pipeline\n"+webFile(webOne)),
		plus("a second document", webFile(webOne)+"---\npipeline: x\n"),
		plus("tab indent", webFile("  a:\n\timage: "+webImg+"\n\trun: x\n")),
		plus("tab after the colon", webFile("  a:\t{ image: "+webImg+", run: x }\n")),
		plus("anchor", "x: &r [1]\n"+webFile(webOne)),
		plus("alias", webFile(webOne+"  b: *r\n")),
		plus("tag", webFile("  a: !!map { image: "+webImg+", run: x }\n")),
		plus("flow sequence needs", webFile(webOne+"  b: { image: "+webImg+", run: y }\n  c: { image: "+webImg+", run: z, needs: [a, b] }\n")),
		plus("flow sequence needs on a block step", webFile(webOne+"  b:\n    image: "+webImg+"\n    run: y\n    needs: [ a ]\n")),
		plus("quoted names in a flow sequence", webFile(webOne+"  b: { image: "+webImg+", run: y, needs: [\"a\", 'a'] }\n")),
		plus("block sequence needs", webFile(webOne+"  b:\n    image: "+webImg+"\n    run: y\n    needs:\n      - a\n")),
		plus("block sequence needs at the key's indent", webFile(webOne+"  b:\n    image: "+webImg+"\n    run: y\n    needs:\n    - a\n")),
		plus("a flow sequence over two lines", webFile(webOne+"  b:\n    image: "+webImg+"\n    run: y\n    needs: [\n      a ]\n")),
		plus("a flow mapping over two lines", webFile(webOne+"  b: { image: "+webImg+",\n    run: y, needs: a }\n")),
		plus("quoted key of a step", webFile("  \"a\": { image: "+webImg+", run: x }\n")),
		plus("quoted key of a field", webFile(webOne+"  b:\n    image: "+webImg+"\n    \"run\": y\n    \"needs\": a\n")),
	}
}

// webForms2 is a part of the table of the forms of a file.
func webForms2() []webCase {
	return []webCase{
		plus("quoted key in a flow step", webFile(webOne+"  b: { image: "+webImg+", run: y, \"needs\": a }\n")),
		plus("a flow mapping as the key", webFile("  { a: 1 }: { image: "+webImg+", run: x }\n")),
		plus("a merge key", webFile(webOne+"  b:\n    <<: { image: "+webImg+" }\n    run: y\n")),
		plus("a step named on", webFile("  on: { image: "+webImg+", run: x }\n  b: { image: "+webImg+", run: y, needs: on }\n")),
		plus("a step named yes", webFile("  yes: { image: "+webImg+", run: x }\n")),
		plus("a step named 1", webFile("  1: { image: "+webImg+", run: x }\n  b: { image: "+webImg+", run: y, needs: 1 }\n")),
		plus("a step named true and one named null", webFile("  true: { image: "+webImg+", run: x }\n  null: { image: "+webImg+", run: y }\n")),
		plus("a step named with a quoted number", webFile("  \"1\": { image: "+webImg+", run: x }\n")),
		plus("crlf lines", strings.ReplaceAll(webFile(webOne+"  b: { image: "+webImg+", run: y, needs: a }\n"), "\n", "\r\n")),
		plus("crlf lines in a text block", strings.ReplaceAll(webFile("  a:\n    image: "+webImg+"\n    run: |\n      needs: z\n      echo\n  b: { image: "+webImg+", run: y, needs: a }\n"), "\n", "\r\n")),
		plus("a double quoted value over two lines", webFile(webOne+"  b:\n    image: "+webImg+"\n    description: \"one\n      two\"\n    run: y\n    needs: a\n")),
		plus("a double quoted value over two lines that looks like a key", webFile(webOne+"  b:\n    image: "+webImg+"\n    run: \"echo\n    needs: nothing\"\n    needs: a\n")),
		plus("a single quoted value over two lines", webFile(webOne+"  b:\n    image: "+webImg+"\n    run: 'echo\n    needs: nothing'\n    needs: a\n")),
		plus("a quote in the middle of a plain value", webFile(webOne+"  b:\n    image: "+webImg+"\n    run: echo it's \"here\"\n    needs: a\n")),
		plus("a plain value that ends with a quote", webFile(webOne+"  b:\n    image: "+webImg+"\n    run: echo \"a\n    needs: a\n")),
		plus("an escape in a quoted description", webFile("  a:\n    image: "+webImg+"\n    description: \"say \\\"hi\\\" \\\\ now\"\n    run: x\n")),
		plus("a hex escape in a quoted description", webFile("  a:\n    image: "+webImg+"\n    description: \"caf\\xe9\"\n    run: x\n")),
		plus("a doubled quote in a single quoted description", webFile("  a:\n    image: "+webImg+"\n    description: 'it''s here'\n    run: x\n")),
		plus("a description with a colon and a hash", webFile("  a:\n    image: "+webImg+"\n    description: 'say: hello # not a comment'\n    run: x\n")),
		plus("a description as a text block", webFile("  a:\n    image: "+webImg+"\n    description: >\n      folded text\n    run: x\n")),
		plus("a description with spaces round it", webFile("  a:\n    image: "+webImg+"\n    description: '  spaced  '\n    run: x\n")),
		plus("a condition", webFile("  a:\n    image: "+webImg+"\n    run: x\n    when:\n      if: flight.branch == 'main'\n")),
		plus("a condition in a flow step", webFile("  a: { image: "+webImg+", run: x, when: { if: \"flight.branch == 'main'\" } }\n")),
		plus("a text block that holds needs", webFile(webOne+"  b:\n    image: "+webImg+"\n    run: |\n      needs: zzz\n      - a\n    needs: a\n")),
		plus("a comment that holds needs", webFile(webOne+"  b:\n    image: "+webImg+"\n    run: y\n    # needs: zzz\n    needs: a\n")),
		plus("needs left empty", webFile(webOne+"  b:\n    image: "+webImg+"\n    run: y\n    needs:\n")),
		plus("needs written as an empty list", webFile(webOne+"  b: { image: "+webImg+", run: y, needs: [] }\n")),
		plus("needs written as a mapping", webFile(webOne+"  b: { image: "+webImg+", run: y, needs: { a: 1 } }\n")),
	}
}

// webForms3 is a part of the table of the forms of a file.
func webForms3() []webCase {
	return []webCase{
		plus("needs written as a nested list", webFile(webOne+"  b: { image: "+webImg+", run: y, needs: [[a]] }\n")),
		plus("needs a step that is not there", webFile(webOne+"  b: { image: "+webImg+", run: y, needs: q }\n")),
		plus("a step that waits for itself", webFile("  a: { image: "+webImg+", run: x, needs: a }\n")),
		plus("a step with no keys", webFile("  a:\n")),
		plus("no steps", "pipeline: demo\n"),
		plus("steps written as a list", "pipeline: demo\nsteps:\n  - a\n"),
		plus("steps in braces on the key's line", "pipeline: demo\nsteps: { a: { image: "+webImg+", run: x } }\n"),
		plus("steps first, the name after", "steps:\n"+webOne+"pipeline: demo\n"),
		plus("steps indented by four", "pipeline: demo\nsteps:\n    a:\n        image: "+webImg+"\n        run: x\n    b: { image: "+webImg+", run: y, needs: a }\n"),
		plus("a file that is a list", "- a\n- b\n"),
		plus("an empty file", ""),
		plus("only comments", "# nothing here\n"),
		plus("the pipeline named in quotes", "pipeline: \"demo\"  # a name\nsteps:\n"+webOne),
		plus("the pipeline named with an escape", "pipeline: \"de\\x6do\"\nsteps:\n"+webOne),
		plus("the pipeline name left empty", "pipeline:\nsteps:\n"+webOne),
		plus("the pipeline name not a name", "pipeline: Demo Pipeline\nsteps:\n"+webOne),
		plus("push and pull request", "pipeline: demo\non:\n  push:\n  pull_request:\nsteps:\n"+webOne),
		plus("starts in braces", "pipeline: demo\non: { push: { branches: [main] }, pull_request: {} }\nsteps:\n"+webOne),
		plus("push with branches", "pipeline: demo\non:\n  push:\n    branches: [main, \"release/*\"]\nsteps:\n"+webOne),
		plus("steps and a defaults block", "pipeline: demo\ndefaults:\n  image: "+webImg+"\nsteps:\n  a: { run: x }\n  b: { run: y, needs: [a] }\n"),
		plus("a long double quoted value that holds a hash and braces", webFile("  a: { image: "+webImg+", run: \"echo {a: [b, c]} # x\" }\n  b: { image: "+webImg+", run: y, needs: a }\n")),
		plus("a plain value that holds braces", webFile("  a:\n    image: "+webImg+"\n    run: echo {a, b} [c\n  b: { image: "+webImg+", run: y, needs: a }\n")),
		plus("list form, flow steps and a block", listFile("  - { name: a, image: "+webImg+", run: x }\n  - parallel:\n      - { name: b, image: "+webImg+", run: y }\n      - { name: c, image: "+webImg+", run: z, needs: [] }\n  - { name: d, image: "+webImg+", run: w }\n")),
		plus("list form at the key's indent", listFile("- name: a\n  image: "+webImg+"\n  run: |\n    - name: not a step\n- parallel:\n  - name: b\n    image: "+webImg+"\n    run: y\n  - name: c\n    image: "+webImg+"\n    run: z\n-\n  name: d\n  image: "+webImg+"\n  run: w\n  needs: a\n")),
		plus("list form that needs a step below", listFile("  - { name: a, image: "+webImg+", run: x, needs: b }\n  - { name: b, image: "+webImg+", run: y }\n")),
		plus("list form that needs a step of its block", listFile("  - parallel:\n      - { name: a, image: "+webImg+", run: x }\n      - { name: b, image: "+webImg+", run: y, needs: a }\n")),
		plus("list form with a block of one", listFile("  - parallel:\n      - { name: a, image: "+webImg+", run: x }\n")),
		plus("list form with a block in a block", listFile("  - parallel:\n      - parallel:\n          - { name: a, image: "+webImg+", run: x }\n          - { name: b, image: "+webImg+", run: x }\n      - { name: c, image: "+webImg+", run: x }\n")),
		plus("list form with a block that has other keys", listFile("  - parallel:\n      - { name: a, image: "+webImg+", run: x }\n      - { name: b, image: "+webImg+", run: x }\n    run: z\n")),
		plus("list form with a name used twice", listFile("  - { name: a, image: "+webImg+", run: x }\n  - { name: a, image: "+webImg+", run: y }\n")),
		plus("list form with the key name twice", listFile("  - name: a\n    name: b\n    image: "+webImg+"\n    run: x\n")),
		plus("list form with a step without a name", listFile("  - image: "+webImg+"\n    run: x\n")),
		plus("list form with a step named gate", listFile("  - { name: gate, image: "+webImg+", run: x }\n")),
		plus("list form with a text item", listFile("  - build\n")),
		{Name: "no pipeline name, the default file", Text: "steps:\n" + webOne},
		{Name: "no pipeline name, a file in the folder", Text: "steps:\n" + webOne, Key: "nightly"},
		{Name: "no pipeline name, a file whose name is not a name", Text: "steps:\n" + webOne, Key: "Night ly"},
		{Name: "the longest file", Text: webFile(webOne), PadTo: Limits{}.filled().FileBytes},
		{Name: "a file one byte too long", Text: webFile(webOne), PadTo: Limits{}.filled().FileBytes + 1},
	}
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
