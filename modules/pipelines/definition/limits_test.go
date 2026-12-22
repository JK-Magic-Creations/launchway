package definition

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// limitCase builds a file that holds n of something. A file with n at the limit is accepted, and one more is
// refused with the limit named, at the place a person must change.
type limitCase struct {
	name   string
	limits Limits
	limit  int
	// field is the name the refusal gives the limit.
	field string
	// path is where the refusal points.
	path  string
	build func(n int) string
}

func limitProblem(ps Problems) *Problem {
	for i := range ps {
		if ps[i].Code == CodeLimitExceeded {
			return &ps[i]
		}
	}
	return nil
}

func envOf(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "  V%d: x\n", i)
	}
	return b.String()
}

func limitCasesOfCount() []limitCase {
	return []limitCase{
		{name: "steps", limits: Limits{Steps: 3}, limit: 3, field: "steps", path: "steps", build: func(n int) string {
			var lines []string
			for i := 0; i < n; i++ {
				lines = append(lines, fmt.Sprintf("s%d", i))
			}
			return steps(lines...)
		}},
		{name: "implicit_needs", limits: Limits{ImplicitNeeds: 3}, limit: 3, field: "implicit_needs", path: "steps", build: func(n int) string {
			block := "  - parallel:\n"
			for i := range n {
				block += "      - name: b" + strconv.Itoa(i) + "\n        image: " + okImage + "\n        run: x\n"
			}
			return listFile(lstep("first", "") + block)
		}},
		{name: "env_vars counts the defaults", limits: Limits{EnvVars: 4}, limit: 4, field: "env_vars", path: "steps.s.env", build: func(n int) string {
			return "pipeline: p\ndefaults:\n  env:\n    A: 1\n    B: 1\nsteps:\n  s:\n    image: " + okImage + "\n    run: x\n    env:\n" + strings.ReplaceAll(envOf(n-2), "  V", "      V")
		}},
		{name: "secrets", limits: Limits{Secrets: 2}, limit: 2, field: "secrets", path: "steps.s.secrets", build: func(n int) string {
			var b strings.Builder
			b.WriteString("secrets:\n")
			for i := 0; i < n; i++ {
				fmt.Fprintf(&b, "  S%d: { store: kube, key: k }\n", i)
			}
			return step("image: " + okImage + "\nrun: x\n" + b.String())
		}},
		{name: "artifacts", limits: Limits{Artifacts: 2}, limit: 2, field: "artifacts", path: "steps.s.artifacts", build: func(n int) string {
			var b strings.Builder
			b.WriteString("artifacts:\n")
			for i := 0; i < n; i++ {
				fmt.Fprintf(&b, "  - { name: a%d, paths: [x] }\n", i)
			}
			return step("image: " + okImage + "\nrun: x\n" + b.String())
		}},
		{name: "patterns", limits: Limits{Patterns: 3}, limit: 3, field: "patterns", path: "on.push.branches", build: func(n int) string {
			var items []string
			for i := 0; i < n; i++ {
				items = append(items, fmt.Sprintf("b%d", i))
			}
			return "pipeline: p\non: { push: { branches: [" + strings.Join(items, ", ") + "] } }\nsteps: { s: { image: " + okImage + ", run: x } }\n"
		}},
	}
}

func limitCasesOfSize() []limitCase {
	return []limitCase{
		{name: "description_runes", limits: Limits{DescriptionRunes: 10}, limit: 10, field: "description_runes", path: "steps.s.description", build: func(n int) string {
			return step("image: " + okImage + "\nrun: x\ndescription: " + strings.Repeat("é", n))
		}},
		{name: "env_bytes", limits: Limits{EnvBytes: 20}, limit: 20, field: "env_bytes", path: "steps.s.env", build: func(n int) string {
			return step("image: " + okImage + "\nrun: x\nenv:\n  AAAA: " + strings.Repeat("v", n-4))
		}},
		{name: "reference_bytes", limits: Limits{ReferenceBytes: 8}, limit: 8, field: "reference_bytes", path: "steps.s.secrets.T.key", build: func(n int) string {
			return step("image: " + okImage + "\nrun: x\nsecrets:\n  T: { store: kube, key: " + strings.Repeat("k", n) + " }")
		}},
		{name: "pattern_bytes", limits: Limits{PatternBytes: 8}, limit: 8, field: "pattern_bytes", path: "steps.s.artifacts[0].paths", build: func(n int) string {
			return step("image: " + okImage + "\nrun: x\nartifacts: [{ name: a, paths: " + strings.Repeat("p", n) + " }]")
		}},
		{name: "image_bytes", limits: Limits{ImageBytes: 40}, limit: 40, field: "image_bytes", path: "steps.s.image", build: func(n int) string {
			return step("image: registry.example/" + strings.Repeat("a", n-len("registry.example/")-2) + ":1\nrun: x")
		}},
	}
}

func TestEveryLimitRefusesOneOverAndAcceptsTheBound(t *testing.T) {
	for _, c := range append(limitCasesOfCount(), limitCasesOfSize()...) {
		t.Run(c.name, func(t *testing.T) {
			opt := Options{File: DefaultPath, Limits: c.limits}
			if r := Parse([]byte(c.build(c.limit)), opt); r.Definition == nil {
				t.Fatalf("at the limit (%d) the file was refused:\n%s", c.limit, r.Problems.Format([]byte(c.build(c.limit))))
			}
			res := Parse([]byte(c.build(c.limit+1)), opt)
			p := limitProblem(res.Problems)
			if p == nil || res.Definition != nil {
				t.Fatalf("one over the limit the file was accepted: %v", res.Problems)
			}
			if p.Limit != c.field || p.Path != c.path || p.Severity != SeverityError {
				t.Errorf("got limit %q at %q, want %q at %q: %s", p.Limit, p.Path, c.field, c.path, p.Message)
			}
			if p.Line == 0 {
				t.Errorf("the refusal has no position")
			}
		})
	}
}

// The size of the definition once defaults are applied grows with the number of steps, not with the file: the
// largest accepted value is found, and one more is refused.
func TestTheGrowthOfDefaultsIsBounded(t *testing.T) {
	build := func(n int) string {
		var lines []string
		for i := 0; i < 10; i++ {
			lines = append(lines, fmt.Sprintf("s%d", i))
		}
		body := strings.Replace(steps(lines...), " image: "+okImage+",", "", 10)
		return strings.Replace(body, "steps:", "defaults:\n  image: "+okImage+"\n  env: { A: "+strings.Repeat("v", n)+" }\nsteps:", 1)
	}
	opt := Options{File: DefaultPath, Limits: Limits{NormalizedBytes: 6000}}
	lo, hi := 0, 2000 // lo is accepted, hi is refused
	if Parse([]byte(build(hi)), opt).Definition != nil {
		t.Fatal("the largest case was accepted")
	}
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if Parse([]byte(build(mid)), opt).Definition != nil {
			lo = mid
		} else {
			hi = mid
		}
	}
	if lo == 0 {
		t.Fatal("no size was accepted")
	}
	res := Parse([]byte(build(lo+1)), opt)
	if p := limitProblem(res.Problems); p == nil || p.Limit != "normalized_bytes" || res.Definition != nil {
		t.Fatalf("one over the bound: %v", res.Problems)
	}
}

func TestTheFileSizeLimit(t *testing.T) {
	base := step("image: " + okImage + "\nrun: x")
	pad := func(total int) []byte {
		return append([]byte(base), bytes.Repeat([]byte("#"), total-len(base))...)
	}
	opt := Options{File: DefaultPath, Limits: Limits{FileBytes: 300}}
	if r := Parse(pad(300), opt); r.Definition == nil {
		t.Fatalf("a file at the limit was refused: %v", r.Problems)
	}
	r := Parse(pad(301), opt)
	p := limitProblem(r.Problems)
	if p == nil || p.Limit != "file_bytes" || p.Line != 0 || !strings.Contains(p.Message, "the file is 301 bytes long and the longest allowed is 300") {
		t.Fatalf("got %v", r.Problems)
	}
	// the default is 256 KiB
	if r := Parse(pad(256<<10), Options{File: DefaultPath}); r.Definition == nil {
		t.Fatalf("256 KiB was refused: %v", limitProblem(r.Problems))
	}
	if r := Parse(pad(256<<10+1), Options{File: DefaultPath}); limitProblem(r.Problems) == nil {
		t.Fatal("256 KiB and a byte was accepted")
	}
}

func TestFiveHundredStepsAreAccepted(t *testing.T) {
	build := func(n int) string {
		var lines []string
		for i := 0; i < n; i++ {
			lines = append(lines, fmt.Sprintf("s%d", i))
		}
		return steps(lines...)
	}
	if r := parseText(build(500)); r.Definition == nil || len(r.Definition.Steps) != 500 {
		t.Fatalf("500 steps: %v", limitProblem(r.Problems))
	}
	r := parseText(build(501))
	if p := limitProblem(r.Problems); p == nil || p.Limit != "steps" || !strings.Contains(p.Message, "more than 500 steps") {
		t.Fatalf("501 steps: %v", r.Problems)
	}
}

func TestTheNestingAndSizeOfTheFileAreBounded(t *testing.T) {
	nested := func(n int) string { return "pipeline: a\nx: " + strings.Repeat("[", n) + strings.Repeat("]", n) + "\n" }
	// the value of x is at depth 2 and each list adds one
	if r := Parse([]byte(nested(31)), Options{File: DefaultPath}); limitProblem(r.Problems) != nil {
		t.Fatalf("depth 32 was refused: %v", r.Problems)
	}
	deep := Parse([]byte(nested(32)), Options{File: DefaultPath})
	if p := limitProblem(deep.Problems); p == nil || p.Limit != "yaml_depth" || p.Line != 2 {
		t.Fatalf("depth 33: %v", deep.Problems)
	}
	// a deeply nested file is refused without being read to the bottom
	if r := Parse([]byte(nested(5000)), Options{File: DefaultPath}); limitProblem(r.Problems) == nil {
		t.Fatalf("depth 5000: %v", r.Problems)
	}
	flat := func(n int) string {
		return "pipeline: a\nx: [" + strings.TrimSuffix(strings.Repeat("1, ", n), ", ") + "]\n"
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(flat(100)), &doc); err != nil {
		t.Fatal(err)
	}
	// the document node is not counted: the mapping, two keys, two values and the list items
	nodes := countNodes(doc.Content[0])
	if r := Parse([]byte(flat(100)), Options{File: DefaultPath, Limits: Limits{YAMLNodes: nodes}}); limitProblem(r.Problems) != nil {
		t.Fatalf("the exact number of values was refused: %v", r.Problems)
	}
	over := Parse([]byte(flat(100)), Options{File: DefaultPath, Limits: Limits{YAMLNodes: nodes - 1}})
	if p := limitProblem(over.Problems); p == nil || p.Limit != "yaml_nodes" {
		t.Fatalf("one over the number of values: %v", over.Problems)
	}
}

func TestTimeoutLimitsAreSettings(t *testing.T) {
	opt := Options{File: DefaultPath, Limits: Limits{MinTimeout: 10 * time.Second, MaxTimeout: 2 * time.Hour, DefaultTimeout: 5 * time.Minute}}
	for text, ok := range map[string]bool{"10s": true, "9s": false, "2h": true, "2h1s": false, "3h": false} {
		r := Parse([]byte(step("image: "+okImage+"\nrun: x\ntimeout: "+text)), opt)
		if (r.Definition != nil) != ok {
			t.Errorf("timeout %s: accepted=%v, want %v (%v)", text, r.Definition != nil, ok, r.Problems)
		}
	}
	if d := Parse([]byte(step("image: "+okImage+"\nrun: x")), opt).Definition; d == nil || d.Steps[0].TimeoutSeconds != 300 {
		t.Fatalf("got %+v", d)
	}
}

func TestEveryLimitIsASettingWithADefault(t *testing.T) {
	d := DefaultLimits()
	if d.filled() != d {
		t.Fatal("the defaults are not stable under filled")
	}
	if got := (Limits{Steps: 7}).filled(); got.Steps != 7 || got.FileBytes != d.FileBytes {
		t.Fatalf("got %+v", got)
	}
	// the headline defaults of the specification
	if d.FileBytes != 256<<10 || d.YAMLDepth != 32 || d.YAMLNodes != 20000 || d.Steps != 500 || d.MaxTimeout != 24*time.Hour || d.DefaultTimeout != time.Hour {
		t.Fatalf("the defaults changed: %+v", d)
	}
}

func countNodes(n *yaml.Node) int {
	total := 1
	for _, c := range n.Content {
		total += countNodes(c)
	}
	return total
}
