package definition

import (
	"slices"
	"strings"
	"testing"
)

const outputHead = "defaults: { image: " + okImage + " }\nsteps:\n"

func TestTheOutputsOfAStepAreReadByName(t *testing.T) {
	r := parseText(outputHead + "  build: { run: make, outputs: { version: { type: file, path: out/version.txt }, dist: { type: directory, path: dist/ } } }\n  test: { run: t, needs: [build] }\n")
	if r.Definition == nil {
		t.Fatalf("refused: %+v", r.Problems)
	}
	want := []Output{{Name: "dist", Type: OutputDirectory, Path: "dist"}, {Name: "version", Type: OutputFile, Path: "out/version.txt"}}
	for _, s := range r.Definition.Steps {
		if s.Name == "build" && !slices.Equal(s.Outputs, want) || s.Name == "test" && len(s.Outputs) != 0 {
			t.Errorf("%s has the outputs %+v", s.Name, s.Outputs)
		}
	}
}

func TestAnOutputThatCouldNotBeHandedOnIsRefused(t *testing.T) {
	eleven := make([]string, 0, maxOutputs+1)
	for i := range maxOutputs + 1 {
		c := string(rune('a' + i))
		eleven = append(eleven, c+": { type: file, path: "+c+" }")
	}
	one := func(body string) string { return "  s: { run: x, outputs: { " + body + " } }\n" }
	for name, c := range map[string]struct {
		steps string
		code  Code
		says  string
	}{
		"no type":                        {one("d: { path: d }"), CodeRequired, "needs type"},
		"no path":                        {one("d: { type: file }"), CodeRequired, "needs path"},
		"a value":                        {one("v: { type: string, path: v }"), CodeNotYet, "which is a value"},
		"no such type":                   {one("v: { type: folder, path: v }"), CodeValue, "not a type of output"},
		"a bad name":                     {one("'A b': { type: file, path: v }"), CodeValue, "not a valid output name"},
		"above the workspace":            {one("d: { type: file, path: ../d }"), CodeValue, "leaves the workspace"},
		"from the root of the machine":   {one("d: { type: file, path: /etc/passwd }"), CodeValue, "leaves the workspace"},
		"a pattern":                      {one("d: { type: directory, path: 'out/*' }"), CodeValue, "has a pattern"},
		"the whole workspace":            {one("d: { type: directory, path: ./ }"), CodeValue, "whole workspace"},
		"the repository's own directory": {one("d: { type: file, path: ./.git/config }"), CodeValue, ".git directory"},
		"too many":                       {one(strings.Join(eleven, ", ")), CodeLimitExceeded, "11 outputs"},
		"two at one path": {"  a: { run: x, outputs: { d: { type: directory, path: d } } }\n  b: { run: x, outputs: { e: { type: directory, path: d/ } } }\n",
			CodeValue, "could not hold them"},
		"one inside another": {"  a: { run: x, outputs: { d: { type: directory, path: d } } }\n  b: { run: x, outputs: { e: { type: file, path: d/e } } }\n",
			CodeValue, "could not hold them"},
		"one inside another with a third between": {"  a: { run: x, outputs: { d: { type: directory, path: d }, f: { type: file, path: d.txt } } }\n  b: { run: x, outputs: { e: { type: file, path: d/e } } }\n",
			CodeValue, "could not hold them"},
	} {
		t.Run(name, func(t *testing.T) {
			r := parseText(outputHead + c.steps)
			if r.Definition != nil || !slices.ContainsFunc(r.Problems, func(p Problem) bool { return p.Code == c.code && strings.Contains(p.Message, c.says) }) {
				t.Errorf("want %s %q, got %+v", c.code, c.says, r.Problems)
			}
		})
	}
	if r := parseText(outputHead + "  a: { run: x, outputs: { d: { type: directory, path: d } } }\n  b: { run: x, outputs: { e: { type: file, path: d2/e } } }\n"); r.Definition == nil {
		t.Errorf("two paths that only begin alike are refused: %+v", r.Problems)
	}
}
