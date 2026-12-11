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
	needTools(t, "goimports")
	good := testlib.WriteTree(t, map[string]string{"go.mod": goMod, "a.go": goodSrc})
	accepts(t, runScript(t, good, nil, hygiene, "fmt", good))
	bad := testlib.WriteTree(t, map[string]string{"go.mod": goMod, "a.go": "package fx\nfunc F()   int {return 1}\n"})
	refuses(t, runScript(t, bad, nil, hygiene, "fmt", bad), "a.go")
}

func TestFormatGateRefusesMissingImports(t *testing.T) {
	needTools(t, "goimports")
	bad := testlib.WriteTree(t, map[string]string{"go.mod": goMod, "a.go": "package fx\n\nfunc F() { fmt.Println(1) }\n"})
	refuses(t, runScript(t, bad, nil, hygiene, "fmt", bad), "a.go")
}

func TestFormatGateRefusesAnEmptyTree(t *testing.T) {
	needTools(t, "goimports")
	empty := testlib.WriteTree(t, map[string]string{"go.mod": goMod})
	refuses(t, runScript(t, empty, nil, hygiene, "fmt", empty), "no Go files")
}

func TestVetGateRefusesVetFindings(t *testing.T) {
	good := testlib.WriteTree(t, map[string]string{"go.mod": goMod, "a.go": goodSrc})
	accepts(t, runScript(t, good, nil, hygiene, "vet", good))
	bad := testlib.WriteTree(t, map[string]string{"go.mod": goMod,
		"a.go": "package fx\n\nimport \"fmt\"\n\nfunc F() string { return fmt.Sprintf(\"%d\", \"x\") }\n"})
	refuses(t, runScript(t, bad, nil, hygiene, "vet", bad), "Sprintf")
}

func TestTidyGateRefusesAnUntidyModule(t *testing.T) {
	good := testlib.WriteTree(t, map[string]string{"go.mod": goMod, "a.go": goodSrc})
	accepts(t, runScript(t, good, nil, hygiene, "tidy", good))
	untidy := goMod + "\nrequire example.test/dep v0.0.0\n\nreplace example.test/dep => ./dep\n"
	bad := testlib.WriteTree(t, map[string]string{"go.mod": untidy, "a.go": goodSrc,
		"dep/go.mod": "module example.test/dep\n\ngo 1.27.4\n"})
	refuses(t, runScript(t, bad, nil, hygiene, "tidy", bad), "example.test/dep")
}

func TestHygieneRefusesAnUnknownMode(t *testing.T) {
	refuses(t, runScript(t, t.TempDir(), nil, hygiene, "nothing", t.TempDir()), "unknown mode")
}
