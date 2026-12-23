package definition

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

const splitHead = "pipeline: p\ndefaults: { image: " + okImage + " }\nsteps:\n"

func TestSplitIsReadInItsTwoForms(t *testing.T) {
	d := valid(t, splitHead+"  a: { run: x, list: ls, split: 8 }\n  b: { run: x, list: \"ls b\", split: { time: 5m, max: 12 } }\n  c: { run: x }\n")
	want := map[string]string{"a": "&{8 0 0 ls}", "b": "&{0 300 12 ls b}", "c": "<nil>"}
	for _, s := range d.Steps {
		if got := fmt.Sprint(s.Split); got != want[s.Name] || s.Member != nil {
			t.Errorf("%s is divided as %s and is the member %v, want %s", s.Name, got, s.Member, want[s.Name])
		}
	}
	if a, b := d.Steps[0].Split.Most(), d.Steps[1].Split.Most(); a != 8 || b != 12 {
		t.Errorf("the most parts are %d and %d", a, b)
	}
}

func TestASplitThatCannotBeMadeIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		body string
		code Code
		path string
	}{
		"one part":            {"{ run: x, list: ls, split: 1 }", CodeValue, "steps.s.split"},
		"too many parts":      {"{ run: x, list: ls, split: 101 }", CodeValue, "steps.s.split"},
		"a word":              {"{ run: x, list: ls, split: many }", CodeType, "steps.s.split"},
		"nothing":             {"{ run: x, list: ls, split: }", CodeRequired, "steps.s.split"},
		"no most":             {"{ run: x, list: ls, split: { time: 5m } }", CodeRequired, "steps.s.split.max"},
		"no time":             {"{ run: x, list: ls, split: { max: 5 } }", CodeRequired, "steps.s.split.time"},
		"a bad time":          {"{ run: x, list: ls, split: { time: soon, max: 5 } }", CodeValue, "steps.s.split.time"},
		"no list":             {"{ run: x, split: 4 }", CodeRequired, "steps.s.list"},
		"an empty list":       {"{ run: x, split: 4, list: \" \" }", CodeRequired, "steps.s.list"},
		"a list and no split": {"{ run: x, list: ls }", CodeRequired, "steps.s.split"},
		"one output of all":   {"{ run: x, split: 4, list: ls, outputs: { o: { type: file, path: o.txt } } }", CodeValue, "steps.s.outputs.o.path"},
		"another variable":    {"{ run: x, split: 4, list: ls, outputs: { o: { type: file, path: o-$LAUNCHWAY_PARTS } } }", CodeValue, "steps.s.outputs.o.path"},
	} {
		t.Run(name, func(t *testing.T) {
			r := parseText(splitHead + "  s: " + c.body + "\n")
			if r.Definition != nil || !slices.ContainsFunc(r.Problems, func(p Problem) bool { return p.Code == c.code && p.Path == c.path }) {
				t.Errorf("want %s at %s, got %+v", c.code, c.path, r.Problems)
			}
		})
	}
}

// says is whether one of the problems says it.
func says(r Result, words string) bool {
	return slices.ContainsFunc(r.Problems, func(p Problem) bool { return strings.Contains(p.Message+" "+p.Suggestion, words) })
}

// The names of the parts go wherever the name of a step goes, so they are no longer than one.
func TestTheNameOfADividedStepLeavesRoomForItsParts(t *testing.T) {
	file := func(n int) string {
		return splitHead + "  " + strings.Repeat("n", n) + ": { run: x, split: 100, list: ls }\n"
	}
	d := Expand(valid(t, file(59)), func(Step) int { return 100 })
	if last := d.Steps[99].Name; len(last) != 63 {
		t.Errorf("the last part has a name of %d characters", len(last))
	}
	if r := parseText(file(60)); r.Definition != nil || !says(r, "at most 59 characters") {
		t.Errorf("a longer name is not refused: %+v", r.Problems)
	}
	for name, want := range map[string]string{"test.12": "test 12 true", "test": " 0 false", "a.b": "a 0 false"} {
		of, part, ok := PartOf(name)
		if got := fmt.Sprint(of, " ", part, " ", ok); got != want {
			t.Errorf("%s is read as %q, want %q", name, got, want)
		}
	}
}

// What one part writes must not be where another step writes, whichever part it is.
func TestTheOutputOfAPartIsHeldAgainstTheOthers(t *testing.T) {
	src := splitHead + "  s: { run: x, split: 4, list: ls, outputs: { o: { type: file, path: o-$LAUNCHWAY_PART } } }\n  z: { run: x, outputs: { o: { type: file, path: %s } } }\n"
	if r := parseText(fmt.Sprintf(src, "o-3")); r.Definition != nil || !says(r, "could not hold them") {
		t.Errorf("a file of the third part is written by another step too: %+v", r.Problems)
	}
	valid(t, fmt.Sprintf(src, "o-5"))
}

func TestTheLimitsCountTheParts(t *testing.T) {
	two := splitHead + "  a: { run: x, split: 3, list: ls }\n  b: { run: x, split: { time: 1m, max: 3 }, list: ls, needs: [a] }\n"
	for name, c := range map[string]struct {
		limits Limits
		field  string
	}{
		"as many steps as allowed": {Limits{Steps: 6}, ""},
		"one step more":            {Limits{Steps: 5}, "steps"},
		"as many needs as allowed": {Limits{ImplicitNeeds: 9}, ""},
		"one need more":            {Limits{ImplicitNeeds: 8}, "implicit_needs"},
	} {
		r := Parse([]byte(two), Options{File: DefaultPath, Limits: c.limits})
		got := ""
		if len(r.Problems) > 0 {
			got = r.Problems[0].Limit
		}
		if got != c.field || (r.Definition == nil) != (c.field != "") {
			t.Errorf("%s: the limit is %q, want %q (%+v)", name, got, c.field, r.Problems)
		}
	}
	long := splitHead + "  a: { run: '" + strings.Repeat("x", 3000) + "', split: 100, list: ls }\n"
	if r := Parse([]byte(long), Options{File: DefaultPath, Limits: Limits{NormalizedBytes: 200_000}}); r.Definition != nil || r.Problems[0].Limit != "normalized_bytes" {
		t.Errorf("a hundred copies of a long step are not counted: %+v", r.Problems)
	}
}

func TestADividedStepBecomesItsParts(t *testing.T) {
	d := valid(t, splitHead+`  first: { run: x }
  a: { run: x, split: { time: 1m, max: 5 }, list: ls, needs: [first], env: { K: v }, outputs: { o: { type: file, path: o/$LAUNCHWAY_PART/$LAUNCHWAY_PART.txt } } }
  b: { run: x, needs: [a, first] }
`)
	before, err := d.JSON()
	if err != nil {
		t.Fatal(err)
	}
	asked := 0
	out := Expand(d, func(Step) int { asked++; return 3 })
	got := make([]string, 0, len(out.Steps))
	for _, s := range out.Steps {
		line := s.Name + " needs " + strings.Join(s.Needs, " ")
		if s.Member != nil {
			line += fmt.Sprintf(" is %d of %d of %s at %s", s.Member.Part, s.Member.Parts, s.Member.Of, s.Outputs[0].Path)
		}
		got = append(got, line)
	}
	want := []string{
		"first needs ",
		"a.1 needs first is 1 of 3 of a at o/1/1.txt",
		"a.2 needs first is 2 of 3 of a at o/2/2.txt",
		"a.3 needs first is 3 of 3 of a at o/3/3.txt",
		"b needs a.1 a.2 a.3 first",
	}
	if !slices.Equal(got, want) || asked != 1 {
		t.Errorf("asked %d times, and the steps are\n%s", asked, strings.Join(got, "\n"))
	}
	out.Steps[1].Env["K"] = "changed"
	if after, aerr := d.JSON(); aerr != nil || string(after) != string(before) {
		t.Errorf("the definition of the file changed: %v\n%s", aerr, after)
	}
	if again := Expand(out, func(Step) int { t.Error("asked again"); return 9 }); len(again.Steps) != len(out.Steps) {
		t.Errorf("the parts were divided again into %d steps", len(again.Steps))
	}
	raw, err := out.JSON()
	if err != nil {
		t.Fatal(err)
	}
	if back, err := Decode(raw); err != nil || back.Steps[2].Member.Part != 2 {
		t.Errorf("the parts do not read back: %v", err)
	}
	if none := Expand(out, nil); none != out {
		t.Error("a definition with nothing to divide is made anew")
	}
	for asked, want := range map[int]int{0: 1, -3: 1, 99: 5} {
		if got := len(Expand(d, func(Step) int { return asked }).Steps) - 2; got != want {
			t.Errorf("%d parts asked for make %d, want %d", asked, got, want)
		}
	}
}
