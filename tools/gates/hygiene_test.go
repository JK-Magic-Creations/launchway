package gates

import (
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

const (
	hygiene = "scripts/quality/go-hygiene.sh"
	goMod   = "module example.test/fx\n\ngo 1.27.4\n"
	goodSrc = "// Package fx is a fixture.\npackage fx\n\n// F returns one.\nfunc F() int { return 1 }\n"
)

func TestFormatGateRefusesUnformattedCode(t *testing.T) {
	t.Parallel()
	needTools(t, "goimports")
	good := testlib.WriteTree(t, map[string]string{"go.mod": goMod, "a.go": goodSrc})
	accepts(t, runScript(t, good, nil, hygiene, "fmt", good))
	bad := testlib.WriteTree(t, map[string]string{"go.mod": goMod, "a.go": "package fx\nfunc F()   int {return 1}\n"})
	refuses(t, runScript(t, bad, nil, hygiene, "fmt", bad), "a.go")
}

func TestFormatGateRefusesMissingImports(t *testing.T) {
	t.Parallel()
	needTools(t, "goimports")
	bad := testlib.WriteTree(t, map[string]string{"go.mod": goMod, "a.go": "package fx\n\nfunc F() { fmt.Println(1) }\n"})
	refuses(t, runScript(t, bad, nil, hygiene, "fmt", bad), "a.go")
}

func TestFormatGateRefusesAnEmptyTree(t *testing.T) {
	t.Parallel()
	needTools(t, "goimports")
	empty := testlib.WriteTree(t, map[string]string{"go.mod": goMod})
	refuses(t, runScript(t, empty, nil, hygiene, "fmt", empty), "no Go files")
}

// graphDir is where the vet step also vets the files built with the scale tag, so a fixture carries a package there.
const (
	graphDir   = "kernel/records/graph/"
	graphSrc   = "// Package graph is a fixture.\npackage graph\n\n// G returns one.\nfunc G() int { return 1 }\n"
	vetFinding = "func F() string { return fmt.Sprintf(\"%d\", \"x\") }\n"
)

func TestVetGateRefusesVetFindings(t *testing.T) {
	t.Parallel()
	good := testlib.WriteTree(t, map[string]string{"go.mod": goMod, "a.go": goodSrc, graphDir + "g.go": graphSrc})
	accepts(t, runScript(t, good, nil, hygiene, "vet", good))
	bad := testlib.WriteTree(t, map[string]string{"go.mod": goMod, graphDir + "g.go": graphSrc,
		"a.go": "package fx\n\nimport \"fmt\"\n\n" + vetFinding})
	refuses(t, runScript(t, bad, nil, hygiene, "vet", bad), "Sprintf")
}

func TestVetGateRefusesVetFindingsOfTheGraphBuiltWithTheScaleTag(t *testing.T) {
	t.Parallel()
	bad := testlib.WriteTree(t, map[string]string{"go.mod": goMod, "a.go": goodSrc, graphDir + "g.go": graphSrc,
		graphDir + "scale.go": "//go:build scale\n\npackage graph\n\nimport \"fmt\"\n\n// S is a fixture.\nfunc S() string { return fmt.Sprintf(\"%d\", \"x\") }\n"})
	refuses(t, runScript(t, bad, nil, hygiene, "vet", bad), "Sprintf")
}

func TestTidyGateRefusesAnUntidyModule(t *testing.T) {
	t.Parallel()
	good := testlib.WriteTree(t, map[string]string{"go.mod": goMod, "a.go": goodSrc})
	accepts(t, runScript(t, good, nil, hygiene, "tidy", good))
	untidy := goMod + "\nrequire example.test/dep v0.0.0\n\nreplace example.test/dep => ./dep\n"
	bad := testlib.WriteTree(t, map[string]string{"go.mod": untidy, "a.go": goodSrc,
		"dep/go.mod": "module example.test/dep\n\ngo 1.27.4\n"})
	refuses(t, runScript(t, bad, nil, hygiene, "tidy", bad), "example.test/dep")
}

func TestHygieneRefusesAnUnknownMode(t *testing.T) {
	t.Parallel()
	refuses(t, runScript(t, t.TempDir(), nil, hygiene, "nothing", t.TempDir()), "unknown mode")
}
