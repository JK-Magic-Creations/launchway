package definition

import (
	"bytes"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func listFile(steps string) string { return "pipeline: p\nsteps:\n" + steps }

func lstep(name string, extra string) string {
	return "  - name: " + name + "\n    image: " + okImage + "\n    run: x\n" + extra
}

const listForm = "pipeline: p\nsteps:\n" +
	"  - name: build\n    image: " + okImage + "\n    run: make\n" +
	"  - parallel:\n" +
	"      - name: lint\n        image: " + okImage + "\n        run: make lint\n" +
	"      - name: test\n        image: " + okImage + "\n        run: make test\n" +
	"  - name: package\n    image: " + okImage + "\n    run: make package\n" +
	"  - name: publish\n    image: " + okImage + "\n    run: make publish\n    needs: [build]\n"

const mapForm = "pipeline: p\nsteps:\n" +
	"  build: { image: " + okImage + ", run: make }\n" +
	"  lint: { image: " + okImage + ", run: make lint, needs: build }\n" +
	"  test: { image: " + okImage + ", run: make test, needs: build }\n" +
	"  package: { image: " + okImage + ", run: make package, needs: [lint, test] }\n" +
	"  publish: { image: " + okImage + ", run: make publish, needs: [build] }\n"

// Both forms compile to the same graph: the same meaning is the same bytes.
func TestTheListFormAndTheMappingFormGiveTheSameDefinition(t *testing.T) {
	a, b := parseText(listForm), parseText(mapForm)
	if a.Definition == nil || b.Definition == nil {
		t.Fatalf("list: %v\nmapping: %v", a.Problems, b.Problems)
	}
	if !bytes.Equal(mustJSON(t, a.Definition), mustJSON(t, b.Definition)) {
		t.Fatalf("the forms differ:\n%s\n---\n%s", mustJSON(t, a.Definition), mustJSON(t, b.Definition))
	}
}

func TestTheListRunsTopToBottomByDefault(t *testing.T) {
	r := parseText(listFile(lstep("a", "") + lstep("b", "") + lstep("c", "")))
	if r.Definition == nil {
		t.Fatal(r.Problems)
	}
	st := r.Definition.Steps
	if len(st[0].Needs) != 0 || len(st[1].Needs) != 1 || st[1].Needs[0] != "a" || st[2].Needs[0] != "b" {
		t.Errorf("needs: %v %v %v", st[0].Needs, st[1].Needs, st[2].Needs)
	}
}

func TestAnEmptyNeedsInTheListWaitsForNothing(t *testing.T) {
	r := parseText(listFile(lstep("a", "") + lstep("b", "    needs: []\n")))
	if r.Definition == nil || len(r.Definition.Steps[1].Needs) != 0 {
		t.Fatalf("got %+v %v", r.Definition, r.Problems)
	}
}

func TestTheListFormIsChecked(t *testing.T) {
	block := func(steps string) string { return "  - parallel:\n" + steps }
	sub := func(name string) string {
		return "      - name: " + name + "\n        image: " + okImage + "\n        run: x\n"
	}
	cases := []struct {
		name string
		src  string
		code Code
		path string
		msg  string
	}{
		{"a step without a name", listFile("  - image: " + okImage + "\n    run: x\n"), CodeRequired, "steps[0].name", "needs a name"},
		{"a name twice", listFile(lstep("a", "") + lstep("a", "")), CodeDuplicateKey, "steps.a", "used twice"},
		{"the key name twice in one step", listFile(lstep("a", "    name: b\n")), CodeDuplicateKey, "steps[0].name", "written twice in one step"},
		{"the key name twice in a step of a block", listFile(block(sub("a") + "        name: c\n" + sub("b"))), CodeDuplicateKey, "steps[0].parallel[0].name", "written twice in one step"},
		{"a name twice across a block", listFile(lstep("a", "") + block(sub("a")+sub("b"))), CodeDuplicateKey, "steps.a", "used twice"},
		{"a block of one", listFile(block(sub("a"))), CodeValue, "steps[0].parallel", "at least two"},
		{"a block that is not a list", listFile("  - parallel: x\n"), CodeValue, "steps[0].parallel", "at least two"},
		{"a block with other keys", listFile("  - parallel:\n" + sub("a") + sub("b") + "    run: x\n"), CodeValue, "steps[0]", "written alone"},
		{"a block in a block", listFile(block("      - parallel:\n          - name: a\n            image: " + okImage + "\n            run: x\n          - name: b\n            image: " + okImage + "\n            run: x\n" + sub("c"))), CodeValue, "steps[0].parallel[0]", "cannot hold another"},
		{"an item that is text", listFile("  - build\n"), CodeType, "steps[0]", "must be a step or a parallel block"},
		{"needs a step below", listFile(lstep("a", "    needs: [b]\n") + lstep("b", "")), CodeNeedsUnknown, "steps.a.needs[0]", "not above this step"},
		{"needs a step of the same block", listFile(block(sub("a") + "        needs: [b]\n" + sub("b"))), CodeNeedsUnknown, "steps.a.needs[0]", "do not wait for each other"},
		{"needs a step that does not exist", listFile(lstep("a", "    needs: [ghost]\n")), CodeNeedsUnknown, "steps.a.needs[0]", "no step has that name"},
		{"a problem inside a block has its place", listFile(block(sub("a") + "      - name: b\n        run: x\n")), CodeRequired, "steps.b.image", "no image"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { refuses(t, c.src, c.code, c.path, c.msg) })
	}
}

func TestTheListFormGivesLinesAndColumns(t *testing.T) {
	src := "pipeline: p\nsteps:\n  - name: a\n    image: " + okImage + "\n    run: x\n  - parallel:\n      - name: b\n        image: " + okImage + "\n        run: x\n      - name: ‹b\n        image: " + okImage + "\n        run: x\n"
	expect(t, src, want{code: CodeDuplicateKey, path: "steps.b", msg: "used twice"})
}

func TestACloneSharesNothingWithTheStep(t *testing.T) {
	d := openValid(t, string(readFixture(t, "testdata/held/kinds.yaml")))
	text := func(s Step) string {
		out, err := marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	for _, s := range d.Steps {
		before := text(s)
		c := s.Clone()
		c.Needs = append(c.Needs[:0], "x")
		for k := range c.Body {
			c.Body[k] = "changed"
		}
		for i := range c.Cache {
			c.Cache[i].Paths = append(c.Cache[i].Paths, "x")
		}
		if got := text(s); got != before {
			t.Errorf("changing the clone of %s changed the step:\n%s\n%s", s.Name, before, got)
		}
	}
}

// blockOf writes a parallel block of n steps named after prefix, each with the keys of body.
func blockOf(prefix string, n int, body string) string {
	var b strings.Builder
	b.WriteString("  - parallel:\n")
	for i := range n {
		b.WriteString("      - { name: " + prefix + strconv.Itoa(i) + ", " + body + " }\n")
	}
	return b.String()
}

// walk reads the list of steps of src as Parse does, and gives the parser, the steps it read and the needs it
// wrote for them: the work done, which a result does not show.
func walk(t *testing.T, src string) (p *parser, reads, needs int) {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatal(err)
	}
	p = newParser(Options{File: DefaultPath})
	list := doc.Content[0].Content[3]
	read := p.parseStepList(list, defaultsRead{})
	for _, r := range read {
		needs += len(r.needs)
	}
	return p, len(read), needs
}

const okKeys = "image: " + okImage + ", run: x"

func TestOneOversizedBlockIsReadNoFurtherThanTheStepLimit(t *testing.T) {
	// the step after the limit is broken: it is never looked at
	src := listFile(blockOf("a", 3000, okKeys) + "  - name: late\n    colour: blue\n")
	p, reads, _ := walk(t, src)
	if reads != 500 || len(p.problems) != 1 || p.problems[0].Limit != "steps" || p.droppedErrors != 0 {
		t.Fatalf("read %d steps and %d more problems: %v", reads, p.droppedErrors, p.problems)
	}
}

func TestTwoLargeBlocksMakeNoMoreNeedsThanTheLimit(t *testing.T) {
	// 300 and 190 steps are under the step limit and would make 57,000 needs
	src := listFile(blockOf("a", 300, okKeys) + blockOf("b", 190, okKeys))
	p, reads, needs := walk(t, src)
	if needs > 10_000 || reads > 300+10_000/300 {
		t.Fatalf("read %d steps with %d needs", reads, needs)
	}
	if len(p.problems) != 1 || p.problems[0].Limit != "implicit_needs" {
		t.Fatalf("got %v", p.problems)
	}
}

func TestStepsThatAreNamedButNotReadMakeNoProblemForEachLaterNeed(t *testing.T) {
	// 240 steps of a kind there is not, then 240 good steps and one after them
	src := listFile(blockOf("a", 240, "kind: nothing") + blockOf("b", 240, okKeys) + lstep("last", ""))
	r := parseText(src)
	found := len(r.Problems)
	for _, pr := range r.Problems {
		if pr.Code == CodeNeedsUnknown {
			t.Fatalf("a need of a step that was not read is reported: %s", pr.Message)
		}
	}
	p, _, needs := walk(t, src)
	p.checkNeeds(nil)
	if found == 0 || needs != 240 || len(p.problems)+p.droppedErrors != 240 {
		t.Fatalf("%d needs, %d problems and %d dropped", needs, len(p.problems), p.droppedErrors)
	}
}
