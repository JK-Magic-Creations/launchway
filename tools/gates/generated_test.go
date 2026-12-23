package gates

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

const generatedGate = "scripts/quality/generated.sh"

// sqlcTree copies the fixture project (testdata/sqlc) into a new directory and generates its code.
func sqlcTree(t *testing.T) string {
	t.Helper()
	src := filepath.Join(testlib.Root(t), "tools", "gates", "testdata", "sqlc")
	files := map[string]string{}
	for _, name := range []string{"sqlc.yaml", "migrations/0001_things.sql", "queries/things.sql"} {
		data, err := os.ReadFile(filepath.Clean(filepath.Join(src, filepath.FromSlash(name))))
		if err != nil {
			t.Fatal(err)
		}
		files[name] = string(data)
	}
	dir := testlib.WriteTree(t, files)
	runIn(t, dir, "sqlc", "generate")
	return dir
}

// overwrite replaces a file inside dir.
func overwrite(t *testing.T, dir, name string, data []byte) {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := root.Close(); err != nil {
			t.Fatal(err)
		}
	}()
	if err := root.WriteFile(name, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestGeneratedGateAcceptsCurrentCodeAndRefusesStaleCode(t *testing.T) {
	t.Parallel()
	needTools(t, "sqlc")
	dir := sqlcTree(t)
	accepts(t, runScript(t, dir, nil, generatedGate, dir))

	// A query changed and the code was not regenerated.
	changed, err := os.ReadFile(filepath.Clean(filepath.Join(testlib.Root(t), "tools", "gates", "testdata", "sqlc", "things_changed.sql")))
	if err != nil {
		t.Fatal(err)
	}
	overwrite(t, dir, "queries/things.sql", changed)
	refuses(t, runScript(t, dir, nil, generatedGate, dir), "things.sql.go")
}

func TestGeneratedGateRefusesHandEditedAndMissingCode(t *testing.T) {
	t.Parallel()
	needTools(t, "sqlc")
	edited := sqlcTree(t)
	data, err := os.ReadFile(filepath.Clean(filepath.Join(edited, "gen", "things.sql.go")))
	if err != nil {
		t.Fatal(err)
	}
	overwrite(t, edited, "gen/things.sql.go", append(data, []byte("\n// edited by hand\n")...))
	refuses(t, runScript(t, edited, nil, generatedGate, edited), "things.sql.go")

	missing := sqlcTree(t)
	if err := os.Remove(filepath.Join(missing, "gen", "things.sql.go")); err != nil {
		t.Fatal(err)
	}
	refuses(t, runScript(t, missing, nil, generatedGate, missing), "")
}

func TestGeneratedGateRefusesATreeWithNoConfiguration(t *testing.T) {
	t.Parallel()
	empty := t.TempDir()
	refuses(t, runScript(t, empty, nil, generatedGate, empty), "no sqlc.yaml")
}

// sqlc starts a program for a configuration that names a plugin: the gate refuses every such key before it runs sqlc at all.
func TestGeneratedGateRefusesAConfigurationThatNamesAPlugin(t *testing.T) {
	t.Parallel()
	for name, config := range map[string]string{
		"a plugins list":    "version: \"2\"\nplugins:\n  - name: x\n    process:\n      cmd: touch\nsql: []\n",
		"a process entry":   "version: \"2\"\nsql:\n  - codegen:\n      - plugin: x\n        out: o\n",
		"a wasm entry":      "version: \"2\"\nplugins:\n  - name: x\n    wasm:\n      url: file:///x.wasm\n",
		"the plugin engine": "version: \"2\"\nsql:\n  - engine: plugin\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := testlib.WriteTree(t, map[string]string{"sqlc.yaml": config})
			refuses(t, runScript(t, dir, nil, generatedGate, dir), "names a plugin")
		})
	}
}
