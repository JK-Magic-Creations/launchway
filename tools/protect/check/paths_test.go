package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every path the tool names is a path of this repository: a name that matches nothing is a rule that never fires, and nobody sees it.
func TestEveryPathTheToolNamesExists(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	for _, p := range []string{rulesPath, lintPath, makefilePath, pipelinePath, strings.TrimSuffix(scriptPrefix, "/"), strings.TrimSuffix(judgePrefix, "/")} {
		if missingPath(root, p) {
			t.Errorf("the tool names %q, which is not in the repository", p)
		}
	}
}

func TestAMissingPathIsFound(t *testing.T) {
	dir := t.TempDir()
	if !missingPath(dir, "scripts/quality/protect.sh") {
		t.Fatal("a missing path was not found")
	}
	if err := os.WriteFile(filepath.Join(dir, "Makefile"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if missingPath(dir, "Makefile") {
		t.Fatal("an existing path was reported missing")
	}
}

func missingPath(root, p string) bool {
	_, err := os.Stat(filepath.Join(root, filepath.FromSlash(p)))
	return err != nil
}
