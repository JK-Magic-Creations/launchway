package gates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

const protectScript = "scripts/quality/protect.sh"

// protectFiles are the files of this repository a fixture repository needs to build the judge and run the launcher.
func protectFiles(t *testing.T) map[string]string {
	t.Helper()
	files := map[string]string{"go.mod": repoFile(t, "go.mod"), "go.sum": repoFile(t, "go.sum"), protectScript: repoFile(t, protectScript),
		"tools/internal/sink/sink.go": repoFile(t, "tools/internal/sink/sink.go")}
	root := testlib.Root(t)
	for _, pattern := range []string{"tools/protect/*.go", "tools/protect/check/*.go"} {
		matches, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil || len(matches) == 0 {
			t.Fatalf("no files for %s: %v", pattern, err)
		}
		for _, m := range matches {
			rel, relErr := filepath.Rel(root, m)
			if relErr != nil {
				t.Fatal(relErr)
			}
			if !strings.HasSuffix(rel, "_test.go") {
				files[filepath.ToSlash(rel)] = repoFile(t, filepath.ToSlash(rel))
			}
		}
	}
	files["quality/rules.json"] = `{"coverage_floor":80,"licenses":["MIT"],"layers":["kernel"],"bans":[{"id":"a","kind":"ref","targets":["x.Y"],"scope":"all","home":[]}]}` + "\n"
	return files
}

func commitAll(t *testing.T, dir, message string) {
	t.Helper()
	runIn(t, dir, "git", "add", "-A")
	runIn(t, dir, "git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", message)
}

func write(t *testing.T, dir, rel, text string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// protectRepo makes a repository whose main holds the judge, and a branch checked out from it.
func protectRepo(t *testing.T) string {
	t.Helper()
	needTools(t, "go")
	repo := gitRepo(t, protectFiles(t))
	runIn(t, repo, "git", "checkout", "-q", "-b", "change")
	return repo
}

func TestProtectGateRefusesALoosening(t *testing.T) {
	repo := protectRepo(t)
	accepts(t, runProtect(t, repo, nil))
	write(t, repo, "quality/rules.json", strings.Replace(repoFileAt(t, repo, "quality/rules.json"), `"coverage_floor":80`, `"coverage_floor":50`, 1))
	refuses(t, runProtect(t, repo, nil), "coverage floor was lowered")
}

func TestProtectGatePassesAChangeThatOnlyTightens(t *testing.T) {
	repo := protectRepo(t)
	write(t, repo, "quality/rules.json", strings.Replace(repoFileAt(t, repo, "quality/rules.json"), `"coverage_floor":80`, `"coverage_floor":90`, 1))
	commitAll(t, repo, "stricter")
	accepts(t, runProtect(t, repo, nil))
}

// A change that loosens the rules and also rewrites the judge to approve everything is still refused,
// because the judge that runs is the one built from main.
func TestProtectGateRunsTheJudgeOfTheBase(t *testing.T) {
	repo := protectRepo(t)
	write(t, repo, "quality/rules.json", strings.Replace(repoFileAt(t, repo, "quality/rules.json"), `"coverage_floor":80`, `"coverage_floor":50`, 1))
	write(t, repo, "tools/protect/check/compare.go", "package check\n\n// Tree is a fixture.\ntype Tree map[string]string\n\n// Compare approves everything.\nfunc Compare(_, _ Tree) []string { return nil }\n")
	commitAll(t, repo, "disarm")
	refuses(t, runProtect(t, repo, nil), "coverage floor was lowered")
}

func TestProtectGateCannotBeRedirectedByTheEnvironment(t *testing.T) {
	repo := protectRepo(t)
	write(t, repo, "quality/rules.json", strings.Replace(repoFileAt(t, repo, "quality/rules.json"), `"coverage_floor":80`, `"coverage_floor":50`, 1))
	commitAll(t, repo, "loosen")
	env := []string{"BASE=HEAD", "PROTECT_BASE=HEAD", "BASE_REF=HEAD", "GITHUB_BASE_REF=change", "CHANGE_TARGET=change"}
	refuses(t, runProtect(t, repo, env), "coverage floor was lowered")
}

func TestProtectGateNeedsABaseToCompareWith(t *testing.T) {
	repo := protectRepo(t)
	runIn(t, repo, "git", "branch", "-q", "-m", "main", "trunk")
	refuses(t, runProtect(t, repo, nil), "nothing to compare with")
}

func TestProtectGateComparesNothingWhenTheBaseHasNoJudge(t *testing.T) {
	files := protectFiles(t)
	judgeless := map[string]string{}
	for k, v := range files {
		if !strings.HasPrefix(k, "tools/protect/") {
			judgeless[k] = v
		}
	}
	repo := gitRepo(t, judgeless)
	runIn(t, repo, "git", "checkout", "-q", "-b", "change")
	for k, v := range files {
		write(t, repo, k, v)
	}
	write(t, repo, "quality/rules.json", strings.Replace(files["quality/rules.json"], `"coverage_floor":80`, `"coverage_floor":10`, 1))
	r := runProtect(t, repo, nil)
	accepts(t, r)
	if !strings.Contains(r.output, "has no judge") {
		t.Fatalf("the bootstrap was not announced:\n%s", r.output)
	}
}

// runProtect runs the launcher that sits in the fixture repository, as the pipeline would run its own.
func runProtect(t *testing.T, repo string, env []string) result {
	t.Helper()
	return command(t, repo, env, "sh", filepath.Join(repo, protectScript))
}

// repoFileAt returns the text of a file in a fixture repository.
func repoFileAt(t *testing.T, repo, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Clean(filepath.Join(repo, filepath.FromSlash(rel))))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
