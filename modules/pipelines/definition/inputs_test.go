package definition

import (
	"slices"
	"strings"
	"testing"
)

const withInputs = `
inputs:
  region: { from: region, default: eu }
  replicas: { type: number, default: 2 }
  target: { type: choice, options: [dev, prod], required: true }
  dry-run: { type: boolean }
steps:
  build: { image: registry.example/tool:1, run: make }
`

func TestInputsAreReadAndResolved(t *testing.T) {
	r := Parse([]byte(withInputs), Options{})
	if r.Definition == nil || len(r.Definition.Inputs) != 4 || r.Definition.Inputs[3].EnvName() != "LAUNCHWAY_INPUT_DRY_RUN" {
		t.Fatalf("%s", r.Problems.Format([]byte(withInputs)))
	}
	in := r.Definition.Inputs
	got, refused := ResolveInputs(in, map[string]string{"target": "prod"}, map[string]VariableValue{"region": {Value: "us"}})
	want := []InputValue{
		{Name: "region", Value: "us", Source: FromVariable, Variable: "region"}, {Name: "replicas", Value: "2", Source: FromDefault},
		{Name: "target", Value: "prod", Source: FromStart}, {Name: "dry-run", Source: FromNothing}}
	if len(refused) != 0 || !slices.Equal(got, want) {
		t.Fatalf("%v %v", got, refused)
	}
	for _, c := range []struct {
		given  map[string]string
		locked bool
		want   string
	}{
		{nil, false, "target: a value is required"},
		{map[string]string{"target": "qa"}, false, "target: the value is one of dev, prod"},
		{map[string]string{"target": "dev", "replicas": "many"}, false, "replicas: the value is not a number"},
		{map[string]string{"target": "dev", "other": "x"}, false, "other: the pipeline declares no input"},
		{map[string]string{"target": "dev", "region": "ap"}, true, "region: the variable region is locked"},
	} {
		_, refused := ResolveInputs(in, c.given, map[string]VariableValue{"region": {Value: "us", Locked: c.locked}})
		if len(refused) != 1 || !strings.HasPrefix(refused[0], c.want) {
			t.Errorf("%v: %v, want %s", c.given, refused, c.want)
		}
	}
}

func TestInputsThatCannotBeAreRefused(t *testing.T) {
	for _, body := range []string{
		"a: { type: nope }", "a: { type: choice }", "a: { type: string, options: [x] }", "a: { type: number, default: x }", "1a: {}",
		"a-b: {}\n  a.b: {}", "a: { from: \"not a name\" }",
	} {
		src := "inputs:\n  " + body + "\nsteps:\n  s: { image: registry.example/tool:1, run: make }\n"
		if r := Parse([]byte(src), Options{}); r.Definition != nil {
			t.Errorf("%q was accepted", body)
		}
	}
}
