package testlib

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type recorder struct {
	testing.TB
	failed string
}

type stop struct{}

func (*recorder) Helper() {}

func (r *recorder) Fatalf(format string, _ ...any) {
	r.failed = format
	panic(stop{})
}

func catch(fn func()) (stopped bool) {
	defer func() {
		if recover() != nil {
			stopped = true
		}
	}()
	fn()
	return false
}

func TestRootFindsRepository(t *testing.T) {
	root := Root(t)
	if !isFile(filepath.Join(root, "go.mod")) {
		t.Fatalf("no go.mod in %s", root)
	}
}

func TestFindRootFailsAboveTheRepository(t *testing.T) {
	if _, err := findRoot(t.TempDir()); err == nil {
		t.Fatal("expected an error outside any repository")
	}
}

func TestFindToolMissingFails(t *testing.T) {
	if _, err := FindTool(t.TempDir(), "no-such-tool-anywhere"); err == nil {
		t.Fatal("expected an error for a missing tool")
	}
}

func TestFindToolFindsPinnedCopyFirst(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "bin", "tools", "bin")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "fake-tool")
	if err := os.WriteFile(want, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := FindTool(root, "fake-tool")
	if err != nil || got != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
}

func TestFindToolFindsSearchPath(t *testing.T) {
	if _, err := FindTool(t.TempDir(), "go"); err != nil {
		t.Fatal(err)
	}
}

func TestNeedToolFailsWhenMissing(t *testing.T) {
	r := &recorder{TB: t}
	if !catch(func() { NeedTool(r, "no-such-tool-anywhere") }) {
		t.Fatal("NeedTool must fail the test when the tool is missing")
	}
	if r.failed == "" {
		t.Fatal("NeedTool did not report a failure")
	}
}

func TestNeedToolReturnsPath(t *testing.T) {
	if NeedTool(t, "go") == "" {
		t.Fatal("empty path")
	}
}

func TestEnvNeverPrompts(t *testing.T) {
	env := strings.Join(Env(t.TempDir()), "\n")
	for _, want := range []string{"GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=/bin/false", "SSH_ASKPASS_REQUIRE=never"} {
		if !strings.Contains(env, want) {
			t.Errorf("environment lacks %s", want)
		}
	}
}

func TestWriteTreeWritesNestedFiles(t *testing.T) {
	dir := WriteTree(t, map[string]string{"a/b/c.txt": "x", "d.txt": "y"})
	data, err := os.ReadFile(filepath.Clean(filepath.Join(dir, "a", "b", "c.txt")))
	if err != nil || string(data) != "x" {
		t.Fatalf("got %q, %v", data, err)
	}
}

func TestWriteTreeFailsWhenAFileCannotBeWritten(t *testing.T) {
	r := &recorder{TB: t}
	if !catch(func() { WriteTree(r, map[string]string{"a/b": "x", "a/b/c": "y"}) }) {
		t.Fatal("WriteTree must fail the test when a file cannot be written")
	}
}
