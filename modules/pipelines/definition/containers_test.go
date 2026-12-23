package definition

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// A step takes the image, the variables and the size of the container it names; what the step writes itself wins, and a step that names an
// image takes nothing of the container of the defaults.
func TestAStepRunsInTheContainerItNames(t *testing.T) {
	const file = `containers:
  go: { image: registry.example/go:1, env: { A: container, B: container }, cpu: 1, memory: 2Gi }
  node: { image: registry.example/node:1 }
  db: { image: registry.example/db:1, service: true }
defaults: { container: go, env: { A: defaults, C: defaults } }
steps:
  plain: { run: x }
  own: { container: go, run: x, services: all, env: { B: step }, resources: { cpu: 2 } }
  other: { container: node, run: x, services: [] }
  image: { image: registry.example/tool:1, run: x }
`
	r := Parse([]byte("pipeline: p\n"+file), Options{File: DefaultPath})
	if r.Err() != nil || r.Definition == nil {
		t.Fatalf("got %v", r.Problems)
	}
	size := &Resources{CPUMillis: 1000, CPULimitMillis: 1000, MemoryBytes: 2 << 30, MemoryLimitBytes: 2 << 30}
	for i, want := range []struct {
		image    string
		env      map[string]string
		size     *Resources
		services int
	}{
		{"registry.example/go:1", map[string]string{"A": "container", "B": "container", "C": "defaults"}, size, 1},
		{"registry.example/go:1", map[string]string{"A": "container", "B": "step", "C": "defaults"}, &Resources{CPUMillis: 2000, CPULimitMillis: 2000}, 1},
		{"registry.example/node:1", map[string]string{"A": "defaults", "C": "defaults"}, nil, 0},
		{"registry.example/tool:1", map[string]string{"A": "defaults", "C": "defaults"}, nil, 1},
	} {
		s := r.Definition.Steps[i]
		same := s.Resources == nil && want.size == nil || s.Resources != nil && want.size != nil && *s.Resources == *want.size
		if s.Image.Ref != want.image || !maps.Equal(s.Env, want.env) || !same || len(s.Services) != want.services {
			t.Errorf("%s: %q %v %+v %v", s.Name, s.Image.Ref, s.Env, s.Resources, s.Services)
		}
	}
	if len(r.Definition.Services) != 1 {
		t.Errorf("the services are %v, want the one container with service: true", r.Definition.Services)
	}
}

func TestAContainerThatCannotBeUsedIsRefused(t *testing.T) {
	steps := "steps:\n  s:\n    run: x\n"
	containers := "containers:\n  go: { image: " + okImage + " }\n  db: { image: " + okImage + ", service: true }\n"
	for name, c := range map[string]struct {
		src  string
		want []want
	}{
		"a name the file does not have": {containers + steps + "    container: ‹rust\n", []want{{code: CodeValue, path: "steps.s.container", msg: "the containers are go"}}},
		"no containers at all":          {steps + "    container: ‹go\n", []want{{code: CodeValue, path: "steps.s.container", msg: "names no container"}}},
		"a service":                     {containers + steps + "    container: ‹db\n", []want{{code: CodeValue, path: "steps.s.container", msg: "is a service"}}},
		"beside an image":               {containers + steps + "    image: " + okImage + "\n    container: ‹go\n", []want{{code: CodeValue, path: "steps.s.container", msg: "both written"}}},
		"beside an image in defaults":   {containers + "defaults:\n  image: " + okImage + "\n  container: ‹go\n" + steps, []want{{code: CodeValue, path: "defaults.container", msg: "both written"}}},
		"a service in defaults":         {containers + "defaults: { container: ‹db }\n" + steps, []want{{code: CodeValue, path: "defaults.container", msg: "is a service"}}},
		"one with no image":             {"containers:\n  ‹go: { cpu: 1 }\n" + steps + "    container: go\n", []want{{code: CodeRequired, path: "containers.go.image", msg: "no image"}}},
		"a service that was refused":    {"containers:\n  ‹db: { service: true }\n" + steps + "    image: " + okImage + "\n    services: [db]\n", []want{{code: CodeRequired, path: "containers.db.image", msg: "no image"}}},
	} {
		t.Run(name, func(t *testing.T) { expectOpen(t, "pipeline: p\n"+c.src, c.want...) })
	}
}

// The pipeline of this repository is a file as people write them: whole, but for the keys that are refused as not supported yet. The list gets
// shorter with each of them, and is empty in the end.
func TestThePipelineOfThisRepositoryIsRead(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(testlib.Root(t), DefaultPath))
	if err != nil {
		t.Fatal(err)
	}
	r := Parse(raw, Options{File: DefaultPath})
	var refused []string
	for _, p := range blocking(r.Problems) {
		if p.Severity == SeverityWarning { // the password of the throw-away database
			continue
		}
		if key := string(p.Code) + " " + p.Path[strings.LastIndex(p.Path, ".")+1:]; !slices.Contains(refused, key) {
			refused = append(refused, key)
		}
	}
	slices.Sort(refused)
	if want := []string{"not_yet_supported cache", "not_yet_supported inputs"}; !slices.Equal(refused, want) {
		t.Errorf("refused: %v, want %v\n%v", refused, want, r.Problems)
	}
}
