package archtest

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/tools/internal/report"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// requiredProtected is the least the protected set must name: the gate files, the judge's own files, the
// documentation of the gates and the released contract with its approved breaks (the contract gate compares against them). The judge (scripts/ci/judge.sh) reads the list from quality/rules.json.
var requiredProtected = []string{
	"Makefile", "scripts/", "tools/", "quality/", ".golangci.yml", ".launchway/", ".gitattributes", ".gitignore",
	"internal/testlib/", "docs/gates.md", ".github/", "sqlc.yaml", "docs/cspell.json", "api/released.yaml", "api/approved-breaks.json",
}

var (
	protectedEntry = regexp.MustCompile(`^    "([^",\\]*)",?$`)
	pinCall        = regexp.MustCompile(`testlib\.PinSurface\(`)
)

// extractProtected reads the list the way scripts/ci/judge.sh does: the lines between `  "protected": [` and the
// first line that starts with `  ]`, each of the form `    "path",`.
func extractProtected(raw string) []string {
	var out []string
	in := false
	for _, line := range strings.Split(raw, "\n") {
		switch {
		case line == `  "protected": [`:
			in = true
		case in && strings.HasPrefix(line, "  ]"):
			return out
		case in:
			if m := protectedEntry.FindStringSubmatch(line); m != nil {
				out = append(out, m[1])
			}
		}
	}
	return out
}

// protectedProblems checks the protected set: its form, that the judge reads all of it, that it names the
// required paths and every test file that pins the surface of a home.
func protectedProblems(root, raw string, list []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range list {
		switch {
		case p == "" || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "./") || strings.Contains(p, "..") || strings.ContainsAny(p, "*?[ "):
			out = append(out, fmt.Sprintf("protected path %q is not a plain relative path", p))
		case seen[p]:
			out = append(out, fmt.Sprintf("protected path %q is listed twice", p))
		}
		seen[p] = true
	}
	if got := extractProtected(raw); strings.Join(got, "\n") != strings.Join(list, "\n") {
		out = append(out, "the judge would read a different protected list than the file holds: write one \"path\", per line")
	}
	for _, p := range requiredProtected {
		if !seen[p] {
			out = append(out, "the protected set lacks "+p)
		}
	}
	out = append(out, unprotectedPins(root, seen)...)
	return append(out, unprotectedDotPaths(root, seen)...)
}

// unprotectedDotPaths lists every dot-file and dot-directory that no protected path names. The judge refuses such a path in a
// change (a tool or a workflow could discover it), and main's own copy of the judge refuses every change once main holds one, so
// the change that adds the path fails here, in its own check, and not afterwards on main.
func unprotectedDotPaths(root string, seen map[string]bool) []string {
	files, err := trackedFiles(root)
	if err != nil {
		return []string{"listing the files Git tracks: " + report.Text(err)}
	}
	var out []string
	reported := map[string]bool{}
	for _, file := range files {
		parts := strings.Split(file, "/")
		for i, part := range parts {
			if !strings.HasPrefix(part, ".") {
				continue
			}
			rel := strings.Join(parts[:i+1], "/")
			if seen[rel] || seen[rel+"/"] || underProtectedDir(rel, seen) || reported[rel] {
				break
			}
			reported[rel] = true
			out = append(out, rel+" is a dot-path that no protected path names: add it to the protected list in quality/rules.json (or remove it)")
			break
		}
	}
	return out
}

// trackedFiles is what Git tracks in root. Where the judge runs the gates it names the commit under test (JUDGE_COMMIT): the
// checkout it made has no index of its own, so its files are read from that commit. Everywhere else the index is read, staged files
// included. A .gitignore anywhere cannot hide a path from either.
func trackedFiles(root string) ([]string, error) {
	// In the judge's checkout HEAD is the commit under test; JUDGE_COMMIT only says that this is the judge's checkout.
	cmd := exec.CommandContext(context.Background(), "git", "ls-files", "-z", "--cached")
	if os.Getenv("JUDGE_COMMIT") != "" {
		cmd = exec.CommandContext(context.Background(), "git", "ls-tree", "-r", "-z", "--name-only", "HEAD")
	}
	cmd.Dir = root
	raw, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range strings.Split(string(raw), "\x00") {
		if f != "" {
			out = append(out, f)
		}
	}
	return out, nil
}

// unprotectedPins lists the test files that pin an exported surface and are not protected.
func unprotectedPins(root string, seen map[string]bool) []string {
	r, err := os.OpenRoot(root)
	if err != nil {
		return []string{"opening the repository: " + report.Text(err)}
	}
	var out []string
	err = fs.WalkDir(r.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && skippedDir(rel) {
			return fs.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(rel, "_test.go") || seen[rel] || underProtectedDir(rel, seen) {
			return nil
		}
		data, readErr := r.ReadFile(rel)
		if readErr != nil {
			return readErr
		}
		if pinCall.Match(data) {
			out = append(out, rel+" pins an exported surface and is not protected")
		}
		return nil
	})
	if err != nil {
		out = append(out, "walking the repository: "+report.Text(err))
	}
	if err := r.Close(); err != nil {
		out = append(out, "closing the repository: "+report.Text(err))
	}
	return out
}

func underProtectedDir(rel string, seen map[string]bool) bool {
	for p := range seen {
		if strings.HasSuffix(p, "/") && strings.HasPrefix(rel, p) {
			return true
		}
	}
	return false
}

func TestProtectedSetHoldsInRepository(t *testing.T) {
	root := testlib.Root(t)
	raw := readRules(t, root)
	for _, p := range protectedProblems(root, raw, repoRuleFile(t).Protected) {
		t.Error(p)
	}
}

const protectedHead = "{\n  \"protected\": [\n"
const protectedTail = "  ]\n}\n"

func protectedBody(paths ...string) string {
	var b strings.Builder
	b.WriteString(protectedHead)
	for i, p := range paths {
		sep := ","
		if i == len(paths)-1 {
			sep = ""
		}
		fmt.Fprintf(&b, "    %q%s\n", p, sep)
	}
	return b.String() + protectedTail
}

func TestProtectedSetRefusesWeakeningForms(t *testing.T) {
	complete := append([]string{}, requiredProtected...)
	pinned := map[string]string{"kernel/x/x_test.go": "package x\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) {\n\ttestlib.PinSurface(t, \"x\")\n}\n"}
	cases := []struct {
		name  string
		paths []string
		raw   func([]string) string
		files map[string]string
		want  string
	}{
		{"a complete set", complete, nil, nil, ""},
		{"a missing required path", complete[1:], nil, nil, "lacks Makefile"},
		{"a glob", append([]string{"scripts/*"}, complete...), nil, nil, "not a plain relative path"},
		{"a parent path", append([]string{"../x"}, complete...), nil, nil, "not a plain relative path"},
		{"a repeat", append([]string{"Makefile"}, complete...), nil, nil, "listed twice"},
		{"a list the judge cannot read", complete, func([]string) string {
			return strings.Replace(protectedBody(complete...), "    \"Makefile\",", "    \"Makefile\" ,", 1)
		}, nil, "different protected list"},
		{"a dot-directory no protected path names", complete, nil, map[string]string{".workflows/run.yml": "x: 1\n"}, "no protected path names"},
		{"a dot-file no protected path names", complete, nil, map[string]string{"kernel/.hidden": "x\n"}, "no protected path names"},
		{"an ignored dot-directory is not a change", complete, nil, map[string]string{".gitignore": "node_modules\n", "docs/node_modules/.bin/x": "x\n"}, ""},
		{"a dot-directory under a name nothing ignores", complete, nil, map[string]string{".gitignore": "other\n", "docs/node_modules/.bin/x": "x\n"}, "no protected path names"},
		{"a .gitignore that hides dot-files is itself a dot-path", complete, nil, map[string]string{"kernel/.gitignore": ".*\n!.gitignore\n", "kernel/.hidden": "x\n"}, "kernel/.gitignore is a dot-path"},
		{"a dot-directory a protected path names", append([]string{".extra/"}, complete...), nil, map[string]string{".extra/run.yml": "x: 1\n"}, ""},
		{"a pin test left out", complete, nil, pinned, "pins an exported surface"},
		{"a pin test inside a protected directory", append([]string{"kernel/x/"}, complete...), nil, pinned, ""},
	}
	// The fixtures are repositories with an index and no commit: the judge's way of naming a commit does not apply to them.
	t.Setenv("JUDGE_COMMIT", "")
	for _, c := range cases {
		root := writeTree(t, withFiles(c.files))
		gitTrack(t, root)
		raw := protectedBody(c.paths...)
		if c.raw != nil {
			raw = c.raw(c.paths)
		}
		got := strings.Join(protectedProblems(root, raw, c.paths), "\n")
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%s: want %q, got %q", c.name, c.want, got)
		}
	}
}

// gitTrack makes the tree a repository with every file not ignored staged, as a change would be.
func gitTrack(t *testing.T, root string) {
	t.Helper()
	init := exec.CommandContext(t.Context(), "git", "init", "-q")
	init.Dir = root
	if out, err := init.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	add := exec.CommandContext(t.Context(), "git", "add", "-A")
	add.Dir = root
	if out, err := add.CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
}

func withFiles(files map[string]string) map[string]string {
	if files == nil {
		return map[string]string{}
	}
	return files
}

func readRules(t *testing.T, root string) string {
	t.Helper()
	r, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := r.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	data, err := r.ReadFile("quality/rules.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Inside the judge the checkout has no index of its own: the files of the change are the tree of the commit the judge names. The test
// must see them there, or it passes on nothing: a new dot-path is refused with the index empty exactly as with it full.
func TestProtectedSetSeesTheCommitTheJudgeNames(t *testing.T) {
	complete := append([]string{}, requiredProtected...)
	root := writeTree(t, withFiles(map[string]string{"kernel/.hidden": "x\n", "kernel/ok.txt": "y\n"}))
	gitTrack(t, root)
	commit := exec.CommandContext(t.Context(), "git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", "c")
	commit.Dir = root
	if out, err := commit.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}
	unstage := exec.CommandContext(t.Context(), "git", "rm", "-q", "--cached", "-r", ".")
	unstage.Dir = root
	if out, err := unstage.CombinedOutput(); err != nil {
		t.Fatalf("git rm: %v\n%s", err, out)
	}
	// With the index empty and no commit named, there is nothing to see: this is what a judge checkout looked like.
	t.Setenv("JUDGE_COMMIT", "")
	if got := strings.Join(protectedProblems(root, protectedBody(complete...), complete), "\n"); strings.Contains(got, "no protected path names") {
		t.Fatalf("an empty index showed a file, so the fixture is not the judge's checkout: %s", got)
	}
	t.Setenv("JUDGE_COMMIT", "HEAD")
	if got := strings.Join(protectedProblems(root, protectedBody(complete...), complete), "\n"); !strings.Contains(got, "kernel/.hidden is a dot-path that no protected path names") {
		t.Fatalf("the commit the judge names was not read: %q", got)
	}
}
