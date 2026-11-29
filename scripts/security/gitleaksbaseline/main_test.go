package main

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, dir, name, text string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// A finding beyond the baseline fails, a baseline entry that matches nothing and whose commit this checkout
// holds fails, and an entry for a commit the checkout does not hold is left alone.
func TestCheck(t *testing.T) {
	dir := t.TempDir()
	one := `[{"Fingerprint":"aaaa:f.md:rule:1","RuleID":"rule","File":"f.md","StartLine":1,"Commit":"aaaa"}]`
	none := `[]`
	for _, c := range []struct {
		name, found, base string
		want              int
	}{
		{"same", one, one, 0},
		{"new finding", one, none, 1},
		{"entry for a commit this checkout does not hold", none, one, 0},
		{"entry for a commit this checkout holds", none, one, 1},
	} {
		held := write(t, dir, "held.txt", "")
		if c.name == "entry for a commit this checkout holds" {
			held = write(t, dir, "held.txt", "aaaa\n")
		}
		got := run([]string{"check", "-held", held, write(t, dir, "found.json", c.found), write(t, dir, "base.json", c.base)})
		if got != c.want {
			t.Errorf("%s: exit %d, want %d", c.name, got, c.want)
		}
	}
}

// update never adds an entry unless told it is the first run.
func TestUpdateRefusesGrowth(t *testing.T) {
	dir := t.TempDir()
	one := `[{"Fingerprint":"aaaa:f.md:rule:1","RuleID":"rule","File":"f.md","StartLine":1,"Commit":"aaaa"}]`
	found, base := write(t, dir, "found.json", one), write(t, dir, "base.json", `[]`)
	if got := run([]string{"update", found, base}); got != 1 {
		t.Fatalf("update added an entry: exit %d", got)
	}
	if got := run([]string{"update", "-init", found, base}); got != 0 {
		t.Fatalf("update -init: exit %d", got)
	}
}

// A report of "null" is refused, not read as no findings.
func TestNullReportIsRefused(t *testing.T) {
	dir := t.TempDir()
	if got := run([]string{"check", write(t, dir, "found.json", "null\n"), write(t, dir, "base.json", "[]")}); got != 2 {
		t.Fatalf("null report: exit %d, want 2", got)
	}
}
