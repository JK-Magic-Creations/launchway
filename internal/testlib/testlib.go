// Package testlib holds the helpers shared by tests. Only test files may import it.
//
// There is no way to skip a test here, on purpose: a test that needs an outside
// tool fails when the tool is missing, so a gate can never pass by not running.
package testlib

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Root returns the directory of the repository: the nearest parent of the
// working directory that holds a go.mod and a quality directory.
func Root(t testing.TB) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("working directory: %v", err)
	}
	root, err := findRoot(dir)
	if err != nil {
		t.Fatalf("%v", err)
	}
	return root
}

func findRoot(dir string) (string, error) {
	for {
		if isFile(filepath.Join(dir, "go.mod")) && isDir(filepath.Join(dir, "quality")) {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no repository root above the working directory")
		}
		dir = parent
	}
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// FindTool returns the path of a tool: the pinned copy in bin/tools/bin of the
// repository first, then the search path.
func FindTool(root, name string) (string, error) {
	pinned := filepath.Join(root, "bin", "tools", "bin", name)
	if isFile(pinned) {
		return pinned, nil
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("tool %q is missing: run make tools", name)
	}
	return path, nil
}

// NeedTool returns the path of a tool the test cannot run without. When the
// tool is missing the test fails; it is never skipped.
func NeedTool(t testing.TB, name string) string {
	t.Helper()
	path, err := FindTool(Root(t), name)
	if err != nil {
		t.Fatalf("%v", err)
	}
	return path
}

// Env returns an environment for a child process that can never ask a person
// for a password, with the pinned tools first on the path and the caches and
// temporary directories of the parent kept.
func Env(root string) []string {
	env := os.Environ()
	return append(env,
		"GIT_ASKPASS=/bin/false",
		"GIT_TERMINAL_PROMPT=0",
		"SSH_ASKPASS_REQUIRE=never",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
		"PATH="+filepath.Join(root, "bin", "tools", "bin")+string(os.PathListSeparator)+os.Getenv("PATH"),
	)
}

// WriteTree writes the files (slash-separated paths relative to a new temporary
// directory) and returns the directory.
func WriteTree(t testing.TB, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("make directory for %s: %v", name, err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return dir
}
