package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// repository is a copy of a tree in testdata, with the repository's own rules file, in a directory the test works in.
func repository(t *testing.T, name string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("testdata", name))); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(filepath.Join(dir, "copied"), os.DirFS(filepath.Join(testlib.Root(t), "quality"))); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "copied", "rules.json"), filepath.Join(dir, "quality", "rules.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(filepath.Join(dir, "kernel", "data", "migrations"), os.DirFS(filepath.Join(testlib.Root(t), "kernel", "data", "migrations"))); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "docs", "reference"), 0o750); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
}

// The page is made from the migrations in the tree it runs in, the kernel's included: a built tool holds no copy of them, so a
// change to a migration changes the page without the tool being built again.
func TestThePageFollowsAChangeToAKernelMigration(t *testing.T) {
	repository(t, "good")
	if code, _, errOut := runTool(); code != 0 {
		t.Fatalf("write: %d %q", code, errOut)
	}
	before, err := os.ReadFile("docs/reference/data-inventory.md")
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(".")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := root.Close(); cerr != nil {
			t.Fatal(cerr)
		}
	}()
	const file = "kernel/data/migrations/0016_cell_entries.sql"
	text, err := root.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	const from, to = "saying which operator did the work", "naming the operator who did the work"
	if !bytes.Contains(text, []byte("purpose="+from)) {
		t.Fatalf("%s no longer says %q: choose another declaration to change", file, from)
	}
	if err = root.WriteFile(file, bytes.Replace(text, []byte(from), []byte(to), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runTool("-check"); code != 1 || !strings.Contains(errOut, "stale") {
		t.Fatalf("a page from before the change: %d %q", code, errOut)
	}
	if code, _, errOut := runTool(); code != 0 {
		t.Fatalf("write again: %d %q", code, errOut)
	}
	after, err := os.ReadFile("docs/reference/data-inventory.md")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(before, after) || !strings.Contains(string(after), "| "+to+" |") {
		t.Error("the page did not follow the changed migration")
	}
}

func runTool(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestThePageIsWrittenFromTheDeclarationsAndThenChecked(t *testing.T) {
	repository(t, "good")
	if code, _, errOut := runTool("-check"); code != 1 || !strings.Contains(errOut, "missing") {
		t.Fatalf("a page that was never written: %d %q", code, errOut)
	}
	if code, out, errOut := runTool(); code != 0 || !strings.Contains(out, "wrote") {
		t.Fatalf("write: %d %q %q", code, out, errOut)
	}
	page, err := os.ReadFile("docs/reference/data-inventory.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"| `probe.t` | `w_sealed` | personal | sealed | signing in | `30d` | - |", "| `kernel.org_keys` | `key_wrapped` | secret | wrapped |", "| `logs` | customer-content | envelope-per-organization | customer-capable |", "## Summary"} {
		if !strings.Contains(string(page), want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if code, out, errOut := runTool("-check"); code != 0 || !strings.Contains(out, "current") {
		t.Fatalf("a fresh page: %d %q %q", code, out, errOut)
	}
	root, err := os.OpenRoot(".")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := root.Close(); cerr != nil {
			t.Fatal(cerr)
		}
	}()
	if err = root.WriteFile("docs/reference/data-inventory.md", append(page, []byte("edited by hand\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runTool("-check"); code != 1 || !strings.Contains(errOut, "stale") {
		t.Fatalf("a page edited by hand: %d %q", code, errOut)
	}
}

func TestNothingIsWrittenWhileADeclarationBreaksARule(t *testing.T) {
	repository(t, "bad")
	code, _, errOut := runTool()
	if code != 1 || !strings.Contains(errOut, "encryption-required") {
		t.Fatalf("a personal column in the clear: %d %q", code, errOut)
	}
	if _, err := os.Stat("docs/reference/data-inventory.md"); err == nil {
		t.Fatal("a page was written from declarations that break the rules")
	}
}

func TestTheToolRefusesWhatItCannotRead(t *testing.T) {
	if code, _, errOut := runTool("-nothing"); code != 2 || !strings.Contains(errOut, "usage") {
		t.Fatalf("a flag it does not have: %d %q", code, errOut)
	}
	if code, _, errOut := runTool("extra"); code != 2 || !strings.Contains(errOut, "usage") {
		t.Fatalf("an argument: %d %q", code, errOut)
	}
	t.Chdir(t.TempDir())
	if code, _, errOut := runTool(); code != 1 || !strings.Contains(errOut, "inventory:") {
		t.Fatalf("a directory with no rules: %d %q", code, errOut)
	}
}
