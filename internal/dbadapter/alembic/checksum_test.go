package alembic

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// rebase points the "/app" of the recorded paths at a real directory.
func rebase(revs []Revision, dir string) []Revision {
	out := append([]Revision(nil), revs...)
	for i := range out {
		out[i].Path = strings.Replace(out[i].Path, "/app", dir, 1)
	}
	return out
}

func TestChecksumIgnoresLineEndings(t *testing.T) {
	unix := []byte("a = 1\nb = 2\n")
	if Checksum(unix) != Checksum([]byte("a = 1\r\nb = 2\r\n")) || Checksum(unix) != Checksum([]byte("a = 1\rb = 2\r")) {
		t.Fatal("line endings change the checksum")
	}
	if Checksum(unix) == Checksum([]byte("a = 1\nb = 3\n")) {
		t.Fatal("different content, same checksum")
	}
	if Checksum(unix) == Checksum([]byte("a = 1\nb = 2")) {
		t.Fatal("a missing final newline is a change")
	}
	if got := Checksum(nil); len(got) != 64 {
		t.Fatalf("%q", got)
	}
}

func TestChangesFromRecordedOutputAndTheFilesTheyName(t *testing.T) {
	for _, rel := range releases {
		dir, err := filepath.Abs(filepath.Join("testdata", "proj", "merge"))
		if err != nil {
			t.Fatal(err)
		}
		revs := rebase(parse(t, rel, "merge-history.stdout"), dir)
		changes, err := Changes(dir, OldestFirst(revs))
		if err != nil {
			t.Fatal(err)
		}
		if len(changes) != 4 || changes[0].ID != a || changes[3].ID != e {
			t.Fatalf("%s: %+v", rel, changes)
		}
		for _, ch := range changes {
			want := Checksum(mustRead(t, filepath.Join(dir, ch.File)))
			if ch.Checksum != want || strings.Contains(ch.File, dir) || !strings.HasPrefix(ch.File, "migrations/versions/") {
				t.Errorf("%s: %+v", rel, ch)
			}
		}
		if got := sorted(changes[3].Parents); !reflect.DeepEqual(got, []string{b, d}) {
			t.Errorf("%s merge parents: %v", rel, got)
		}
	}
}

func TestChangesCarryDependenciesAsParents(t *testing.T) {
	dir, _ := filepath.Abs(filepath.Join("testdata", "proj", "depends"))
	revs := rebase(parse(t, "1.20.1", "depends-heads.stdout"), dir)
	changes, err := Changes(dir, revs)
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range changes {
		if ch.ID == f && !reflect.DeepEqual(ch.Parents, []string{b}) {
			t.Errorf("%+v", ch)
		}
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestResolveFileStaysInsideTheDirectory(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "app")
	outside := filepath.Join(root, "secret.py")
	if err := os.MkdirAll(filepath.Join(dir, "v"), 0o755); err != nil {
		t.Fatal(err)
	}
	for p, content := range map[string]string{filepath.Join(dir, "v", "ok.py"): "x = 1\n", outside: "password\n"} {
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(dir, "v", "link.py")); err != nil {
		t.Fatal(err)
	}
	rel, sum, err := ResolveFile(dir, "v/ok.py")
	if err != nil || rel != "v/ok.py" || sum != Checksum([]byte("x = 1\n")) {
		t.Fatalf("%q %q %v", rel, sum, err)
	}
	if _, _, err := ResolveFile(dir, filepath.Join(dir, "v", "ok.py")); err != nil {
		t.Errorf("absolute path inside: %v", err)
	}
	for name, p := range map[string]string{
		"parent path":      "../secret.py",
		"absolute outside": outside,
		"symlink outside":  "v/link.py",
		"missing":          "v/none.py",
		"directory":        "v",
	} {
		if _, _, err := ResolveFile(dir, p); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	big := filepath.Join(dir, "v", "big.py")
	if err := os.WriteFile(big, make([]byte, MaxRevisionFileBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ResolveFile(dir, "v/big.py"); err == nil {
		t.Error("oversize file hashed")
	}
	if _, err := Changes(dir, []Revision{{ID: "x"}}); err == nil {
		t.Error("a revision without a path was accepted")
	}
}

func TestResolveFileErrorsHaveNoMachinePathAndARelativeDirWorks(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ok.py"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, err := ResolveFile(dir, "missing.py")
	if err == nil || strings.Contains(err.Error(), dir) || strings.Contains(err.Error(), os.TempDir()) {
		t.Fatalf("the error has a machine path: %v", err)
	}
	_, _, err = ResolveFile(filepath.Join(dir, "no-such-dir"), "ok.py")
	if err == nil || strings.Contains(err.Error(), dir) {
		t.Fatalf("the error has a machine path: %v", err)
	}
	wd, _ := os.Getwd()
	rel, err := filepath.Rel(wd, dir)
	if err != nil {
		t.Skip("no relative path to the temp dir")
	}
	if got, _, err := ResolveFile(rel, "ok.py"); err != nil || got != "ok.py" {
		t.Fatalf("relative directory: %q %v", got, err)
	}
}
