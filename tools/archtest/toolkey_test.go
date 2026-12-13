package archtest

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/judging"
)

// toolKeyFindings names each package of the module that a gate tool is built from and that no directory of the
// judge's tool key covers, and each directory of the key under kernel/ that no gate tool is built from: the store
// would then be kept past a change of its sources, or built again for a change that cannot touch it.
func toolKeyFindings(module string, deps, key []string) []string {
	var out []string
	covered := func(dir string) bool {
		return slices.ContainsFunc(key, func(k string) bool { return dir == k || strings.HasPrefix(dir, k+"/") })
	}
	used := map[string]bool{}
	for _, p := range deps {
		dir, ok := strings.CutPrefix(p, module+"/")
		if !ok {
			continue
		}
		if !covered(dir) {
			out = append(out, dir+": a gate tool is built from it, and the judge's tool key does not cover it")
		}
		for _, k := range key {
			if dir == k || strings.HasPrefix(dir, k+"/") {
				used[k] = true
			}
		}
	}
	for _, k := range key {
		if strings.HasPrefix(k, "kernel/") && !used[k] {
			out = append(out, k+": in the judge's tool key, but no gate tool is built from it")
		}
	}
	return out
}

func TestToolKeyFindingsNameWhatIsMissingAndWhatIsNotNeeded(t *testing.T) {
	m := "example.invalid/m"
	got := toolKeyFindings(m, []string{m + "/tools/a", m + "/kernel/x", m + "/kernel/x/sub", m + "/kernel/y", "fmt"},
		[]string{"tools", "kernel/x", "kernel/z"})
	want := []string{"kernel/y: a gate tool is built from it, and the judge's tool key does not cover it",
		"kernel/z: in the judge's tool key, but no gate tool is built from it"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// The judge keeps the gate tools by a key of exactly what they are built from: every package of the module that a
// gate tool (GATE_TOOLS of the Makefile) imports is under a directory of the key, and every kernel directory of the key
// is imported by one.
func TestTheToolKeyCoversExactlyWhatTheGateToolsAreBuiltFrom(t *testing.T) {
	root := testlib.Root(t)
	m := regexp.MustCompile(`(?m)^GATE_TOOLS := (.+)$`).FindStringSubmatch(repoFile(t, "Makefile"))
	if m == nil {
		t.Fatal("the Makefile has no GATE_TOOLS")
	}
	var patterns []string
	for _, tool := range strings.Fields(m[1]) {
		patterns = append(patterns, "./tools/"+tool)
	}
	cfg := &packages.Config{Mode: packages.NeedName | packages.NeedImports | packages.NeedDeps, Dir: root, Env: testlib.Env(root)}
	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		t.Fatal(err)
	}
	var deps []string
	packages.Visit(pkgs, nil, func(p *packages.Package) { deps = append(deps, p.PkgPath) })
	for _, f := range toolKeyFindings("github.com/jk-magic-creations/launchway-kernel", deps, judging.ToolInputs()) {
		t.Error(f)
	}
}
