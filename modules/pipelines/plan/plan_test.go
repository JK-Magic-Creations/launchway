package plan_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/plan"
)

const defaults = "defaults: {image: 'registry.example/tool:1'}\n"

func parse(t *testing.T, src string) *definition.Definition {
	t.Helper()
	r := definition.Parse([]byte(defaults+src), definition.Options{})
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	return r.Definition
}

func manual(t *testing.T, d *definition.Definition) plan.Plan {
	t.Helper()
	p, err := plan.Manual(d)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func sameJSON(t *testing.T, got, want any) bool {
	t.Helper()
	encode := func(value any) []byte {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	return bytes.Equal(encode(got), encode(want))
}

func graph(t *testing.T, p plan.Plan, names []string, edges []plan.Edge, roots []string) {
	t.Helper()
	var got []string
	for _, n := range p.Nodes {
		got = append(got, n.Name)
	}
	if !slices.Equal(got, names) || !slices.Equal(p.Edges, edges) || !slices.Equal(p.Roots, roots) {
		t.Fatalf("got nodes %v, edges %v, roots %v; want %v, %v, %v", got, p.Edges, p.Roots, names, edges, roots)
	}
}

func TestManualLinear(t *testing.T) {
	d := parse(t, `steps:
  build: {run: make}
  test: {run: make test, needs: build}
  package: {run: make package, needs: test}
`)
	p := manual(t, d)
	graph(t, p, []string{"checkout", "build", "test", "package"}, []plan.Edge{
		{From: "checkout", To: "build"}, {From: "build", To: "test"}, {From: "test", To: "package"},
	}, []string{"checkout"})
	if p.Nodes[0].Step != nil || !sameJSON(t, p.Nodes[0].Checkout, &d.Checkout) {
		t.Fatalf("want the default checkout options, got %+v", p.Nodes[0])
	}
	if !sameJSON(t, p.Nodes[1].Step, &d.Steps[0]) {
		t.Fatal("checkout changed an authored step")
	}
}

const fanIn = `steps:
  join: {run: join, needs: [right, left]}
  right: {run: right}
  left: {run: left}
`

func TestManualFanIn(t *testing.T) {
	edges := []plan.Edge{{From: "left", To: "join"}, {From: "right", To: "join"}}
	off := manual(t, parse(t, "checkout: false\n"+fanIn))
	graph(t, off, []string{"join", "right", "left"}, edges, []string{"right", "left"})

	on := manual(t, parse(t, "checkout: {depth: 0, sparse: [src/], submodules: recursive, large_files: true}\n"+fanIn))
	graph(t, on, []string{"checkout", "join", "right", "left"}, append(edges,
		plan.Edge{From: "checkout", To: "right"}, plan.Edge{From: "checkout", To: "left"},
	), []string{"checkout"})
	if !sameJSON(t, on.Nodes[1:], off.Nodes) {
		t.Fatal("removing checkout changed the authored nodes")
	}
	want := &definition.Checkout{
		Enabled: true, Depth: 0, Sparse: []string{"src/"}, Submodules: definition.SubmodulesRecursive, LargeFiles: true,
	}
	if on.Nodes[0].Step != nil || !sameJSON(t, on.Nodes[0].Checkout, want) {
		t.Fatalf("want the configured checkout options, got %+v", on.Nodes[0].Checkout)
	}
}

func TestManualExplicitCheckout(t *testing.T) {
	const steps = `steps:
  prepare: {run: prepare}
  checkout: {run: ./clone, needs: prepare}
  test: {run: make test, needs: checkout}
  independent: {run: echo ok}
`
	for _, header := range []string{"", "checkout: false\n"} {
		p := manual(t, parse(t, header+steps))
		graph(t, p, []string{"prepare", "checkout", "test", "independent"}, []plan.Edge{
			{From: "prepare", To: "checkout"}, {From: "checkout", To: "test"},
		}, []string{"prepare", "independent"})
		if n := p.Nodes[1]; n.Checkout != nil || n.Step == nil || n.Step.Run != "./clone" {
			t.Fatalf("the authored checkout was replaced: %+v", n)
		}
	}
}

func TestManualStableDefinitionDigestAndOrdering(t *testing.T) {
	d := parse(t, fanIn)
	p := manual(t, d)
	body, err := d.JSON()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(p.DefinitionJSON, body) || p.DefinitionDigest != sha256.Sum256(body) {
		t.Fatal("the digest must cover the normalized definition, not the plan")
	}
	equivalent := parse(t, strings.Replace(fanIn, "[right, left]", "[left, right]", 1))
	decoded, err := definition.Decode(body)
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []*definition.Definition{d, equivalent, decoded} {
		if got := manual(t, input); !sameJSON(t, got, p) {
			t.Fatal("the same normalized definition gave a different plan")
		}
	}
	changed := parse(t, strings.Replace(fanIn, "run: right", "run: right-again", 1))
	if got := manual(t, changed); got.DefinitionDigest == p.DefinitionDigest {
		t.Fatal("changing a command did not change the definition digest")
	}
}

func TestManualInvalidInput(t *testing.T) {
	r := definition.Parse([]byte(defaults+"steps: {build: {run: make, needs: missing}}\n"), definition.Options{})
	if r.Err() == nil || r.Definition != nil {
		t.Fatal("invalid graph unexpectedly produced a definition")
	}
	for _, input := range []*definition.Definition{nil, r.Definition, {}, {Schema: definition.SchemaVersion}} {
		if got, err := plan.Manual(input); !errors.Is(err, plan.ErrInvalidDefinition) || !sameJSON(t, got, plan.Plan{}) {
			t.Fatalf("want no plan and ErrInvalidDefinition, got %+v, %v", got, err)
		}
	}
	d := parse(t, fanIn)
	d.Schema = definition.SchemaVersion + 1
	if got, err := plan.Manual(d); !errors.Is(err, definition.ErrNewerSchema) || !sameJSON(t, got, plan.Plan{}) {
		t.Fatalf("want no plan and ErrNewerSchema, got %+v, %v", got, err)
	}
}

func TestManualKeepsConditionsAndReferences(t *testing.T) {
	d := parse(t, `checkout: false
on: {push: {branches: [main]}}
steps:
  build:
    run: echo ok
    when: {if: "flight.event == 'push'"}
  publish:
    needs: build
    when: {if: "flight.branch == 'main'"}
    run: 'publish "$PACKAGE_TOKEN"'
    env: {TARGET: test}
    secrets:
      PACKAGE_TOKEN: {store: vault, key: packages/publisher, field: token}
    artifacts: [{name: output, paths: [out/]}]
`)
	p := manual(t, d)
	graph(t, p, []string{"build", "publish"}, []plan.Edge{{From: "build", To: "publish"}}, []string{"build"})
	for i, n := range p.Nodes {
		if !sameJSON(t, n.Step, &d.Steps[i]) {
			t.Fatalf("step %q did not keep the normalized step", n.Name)
		}
	}
	s := p.Nodes[1].Step
	ref := keys.SecretRef{Store: "vault", Key: "packages/publisher", Field: "token"}
	if _, inEnv := s.Env["PACKAGE_TOKEN"]; s.Secrets["PACKAGE_TOKEN"] != ref || inEnv || s.Run != `publish "$PACKAGE_TOKEN"` {
		t.Fatal("the reference must remain separate from the unexpanded environment and commands")
	}
	s.When.If = "false"
	s.Secrets["PACKAGE_TOKEN"] = keys.SecretRef{}
	s.Env["TARGET"] = "changed"
	s.Needs[0] = "changed"
	s.Artifacts[0].Paths[0] = "changed"
	body, err := d.JSON()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(body, p.DefinitionJSON) {
		t.Fatal("changing the plan changed the input definition")
	}
}
