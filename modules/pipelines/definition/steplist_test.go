package definition

import (
	"bytes"
	"testing"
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
