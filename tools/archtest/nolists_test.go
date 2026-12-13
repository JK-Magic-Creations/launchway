package archtest

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/tools/internal/report"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/tools/protect/check"
)

// toleratedName matches the names of files and directories where tolerated findings
// are kept: baselines, allow-lists, exemptions, ignore files, floors per package.
var toleratedName = regexp.MustCompile(`(?i)baseline|allow[-_]?list|allowed|exempt|exception|ignore|suppress|tolerat|exclu|waiver|quarantine|known[-_]?issue|ratchet|floor|gitleaks|nolint|nosec|osv-scanner|trivy`)

// scannerConfig is the one configuration of the secret scanner: it extends the built-in rules and says nothing else.
const scannerConfig = "quality/gitleaks.toml"

// ignoreFileNames are the only files whose name may match: Git itself needs them.
var ignoreFileNames = map[string]bool{".gitignore": true}

// shellSuppression matches a comment that switches a shell check off.
var shellSuppression = regexp.MustCompile(`shellcheck\s+disable`)

// failureIgnored matches a way to make a command or step pass when it failed.
var failureIgnored = regexp.MustCompile(`\|\|\s*(true\b|:(\s|$)|exit 0\b)|--exit-zero|--exit-code[ =]0|continue-on-error|on_failure|allow_failure|set \+e`)

// listFindings returns everything in the tree under root that would let a finding be tolerated.
func listFindings(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil || rel == "." {
			return relErr
		}
		if d.IsDir() && skippedTreeDirs[filepath.ToSlash(rel)] {
			return filepath.SkipDir
		}
		if toleratedName.MatchString(d.Name()) && !ignoreFileNames[d.Name()] && filepath.ToSlash(rel) != scannerConfig {
			out = append(out, fmt.Sprintf("%s: the name suggests a list of tolerated findings", filepath.ToSlash(rel)))
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk %s: %w", root, err)
	}
	more, err := contentFindings(root)
	return append(append(out, qualityFindings(root)...), more...), err
}

// skippedTreeDirs are the directories of the repository root that hold no source: Git's, the caches, the build output.
// Nothing is skipped by its name below the root.
var skippedTreeDirs = map[string]bool{".git": true, ".cache": true, "bin": true, ".worktrees": true}

// qualityFindings requires that quality/ holds the one rules file and nothing else.
func qualityFindings(root string) []string {
	entries, err := os.ReadDir(filepath.Join(root, "quality"))
	if err != nil {
		return []string{"quality/: the rules directory is missing"}
	}
	var out []string
	hasRules := false
	for _, e := range entries {
		if e.Name() == "rules.json" && !e.IsDir() {
			hasRules = true
			continue
		}
		if e.Name() == "stores.json" && !e.IsDir() {
			// The kinds of object store a column may name (docs/classification.md): data the migration check reads, not a list of what is tolerated.
			continue
		}
		if e.Name() == "gitleaks.toml" && !e.IsDir() {
			out = append(out, scannerConfigFindings(filepath.Join(root, scannerConfig))...)
			continue
		}
		out = append(out, "quality/"+e.Name()+": quality/ may hold quality/rules.json, stores.json and gitleaks.toml and nothing else")
	}
	if !hasRules {
		out = append(out, "quality/rules.json: the one rules file is missing")
	}
	return out
}

// scannerConfigLines is the whole of the scanner's configuration, comments and blank lines apart: the built-in rules, and the one
// narrowing of the generic rule that stops a lower-case repository path from being read as a credential value. A change to any other
// line (a path, a file, another rule, a wider pattern) is a list of tolerated findings and is refused here.
var scannerConfigLines = []string{
	"[extend]", "useDefault = true", "[[rules]]", `id = "generic-api-key"`, "[[rules.allowlists]]",
	`description = "a repository path of lower-case words is not a credential value"`, `regexTarget = "secret"`,
	`regexes = ['''^[a-z]{1,16}(?:/[a-z]{1,16}){2,}$''']`,
}

// scannerConfigFindings requires the scanner's configuration to be exactly scannerConfigLines.
func scannerConfigFindings(path string) []string {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return []string{scannerConfig + ": " + report.Text(err)}
	}
	var got []string
	for _, line := range strings.Split(string(data), "\n") {
		if code := strings.TrimSpace(line); code != "" && !strings.HasPrefix(code, "#") {
			got = append(got, code)
		}
	}
	if slices.Equal(got, scannerConfigLines) {
		return nil
	}
	return []string{scannerConfig + ": the scanner's configuration may hold only the built-in rules and the one narrowing of the generic rule, exactly as pinned in this test"}
}

// contentFindings reads the configuration, the Makefile, the scripts and the pipeline.
func contentFindings(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(root, p)
		if d.IsDir() && relErr == nil && skippedTreeDirs[filepath.ToSlash(rel)] {
			return filepath.SkipDir
		}
		if relErr != nil || d.IsDir() || !readsForFailureHandling(filepath.ToSlash(rel)) {
			return relErr
		}
		found, readErr := linesMatching(p, filepath.ToSlash(rel))
		out = append(out, found...)
		if readErr == nil && filepath.ToSlash(rel) == ".golangci.yml" {
			out = append(out, lintSchemaFindings(p)...)
		}
		return readErr
	})
	return out, err
}

// readsForFailureHandling says which files are read for tolerated keys and ignored failures.
func readsForFailureHandling(rel string) bool {
	return rel == "Makefile" || rel == ".golangci.yml" || strings.HasPrefix(rel, "scripts/") || strings.HasPrefix(rel, ".launchway/")
}

// lintSchemaFindings judges the lint configuration against the closed schema: no key that is not listed
// there, so no exclusion, preset, skip setting or baseline.
func lintSchemaFindings(path string) []string {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return []string{".golangci.yml: " + report.Text(err)}
	}
	var out []string
	for _, f := range check.LintFindings(string(data)) {
		out = append(out, ".golangci.yml: "+f)
	}
	return out
}

func linesMatching(path, rel string) ([]string, error) {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", rel, err)
	}
	var out []string
	for n, line := range strings.Split(string(data), "\n") {
		code := strings.TrimSpace(line)
		if shellSuppression.MatchString(line) {
			out = append(out, fmt.Sprintf("%s:%d: a shell check switched off: %s", rel, n+1, code))
		}
		if strings.HasPrefix(code, "#") {
			continue
		}
		if failureIgnored.MatchString(line) {
			out = append(out, fmt.Sprintf("%s:%d: a way to ignore a failure: %s", rel, n+1, code))
		}
	}
	return out, nil
}

func TestNoToleratedListsInRepository(t *testing.T) {
	root := testlib.Root(t)
	findings, err := listFindings(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		t.Error(f)
	}
}

// listFixtures are trees that must each be refused, and the text of the refusal.
var listFixtures = []struct {
	name  string
	files map[string]string
	want  string
}{
	{"a baseline file", map[string]string{"quality/lint-baseline.json": "{}"}, "lint-baseline.json"},
	{"an allow-list", map[string]string{"allow-list.txt": ""}, "allow-list.txt"},
	{"an allowlist directory", map[string]string{"allowlist/x.txt": ""}, "allowlist"},
	{"an exemptions file", map[string]string{"docs/exemptions.json": ""}, "exemptions.json"},
	{"an ignore file", map[string]string{".trivyignore": ""}, ".trivyignore"},
	{"a coverage floor per package", map[string]string{"quality/coverage-floor.json": "{}"}, "coverage-floor.json"},
	{"a secret scanner config", map[string]string{".gitleaks.toml": ""}, ".gitleaks.toml"},
	{"a scanner configuration that allows a path", map[string]string{"quality/gitleaks.toml": "[extend]\nuseDefault = true\n[allowlist]\npaths = ['a']\n"}, "may hold only"},
	{"a scanner configuration whose pattern is widened", map[string]string{"quality/gitleaks.toml": strings.Replace(strings.Join(scannerConfigLines, "\n"), "{1,16}", "{1,64}", 1) + "\n"}, "may hold only"},
	{"a scanner configuration that allows a file", map[string]string{"quality/gitleaks.toml": strings.Join(scannerConfigLines, "\n") + "\n[allowlist]\npaths = ['''x''']\n"}, "may hold only"},
	{"another rules file", map[string]string{"quality/other.json": "{}"}, "quality/other.json"},
	{"no rules file", map[string]string{"quality/README.md": "x"}, "the one rules file is missing"},
	{"lint exclusions", map[string]string{".golangci.yml": "linters:\n  exclusions:\n    paths: [x]\n"}, "closed schema"},
	{"a lint baseline setting", map[string]string{".golangci.yml": "issues:\n  new-from-rev: HEAD\n"}, "closed schema"},
	{"lint presets", map[string]string{".golangci.yml": "linters:\n  exclusions:\n    presets: [comments]\n"}, "closed schema"},
	{"a lint skip setting", map[string]string{".golangci.yml": "run:\n  skip-dirs: [x]\n"}, "closed schema"},
	{"a lint skip files setting", map[string]string{".golangci.yml": "run:\n  skip-files: [x]\n"}, "closed schema"},
	{"a lint exit code setting", map[string]string{".golangci.yml": "issues:\n  issues-exit-code: 0\n"}, "closed schema"},
	{"a lint configuration that excludes generated files", map[string]string{".golangci.yml": "version: \"2\"\n"}, "generated"},
	{"a failure ignored with set plus e", map[string]string{"scripts/x.sh": "#!/bin/sh\nset +e\nfalse\n"}, "ignore a failure"},
	{"a failure ignored with exit zero", map[string]string{"Makefile": "lint:\n\tgolangci-lint run --exit-zero\n"}, "ignore a failure"},
	{"a failure ignored with exit code zero", map[string]string{"scripts/x.sh": "#!/bin/sh\ngitleaks --exit-code 0\n"}, "ignore a failure"},
	{"a failure ignored with exit zero in an or", map[string]string{"scripts/x.sh": "#!/bin/sh\nfalse || exit 0\n"}, "ignore a failure"},
	{"a step allowed to fail", map[string]string{".launchway/pipeline.yaml": "steps:\n  a:\n    allow_failure: true\n"}, "ignore a failure"},
	{"a step that continues on error", map[string]string{".launchway/pipeline.yaml": "steps:\n  a:\n    continue-on-error: true\n"}, "ignore a failure"},
	{"a failure ignored in the Makefile", map[string]string{"Makefile": "lint:\n\tgolangci-lint run || true\n"}, "ignore a failure"},
	{"a shell check switched off", map[string]string{"scripts/x.sh": "#!/bin/sh\n# shellcheck disable=SC2086\nls $1\n"}, "switched off"},
	{"a failure ignored in a script", map[string]string{"scripts/x.sh": "#!/bin/sh\nfalse || :\n"}, "ignore a failure"},
	{"a step that may fail", map[string]string{".launchway/pipeline.yaml": "steps:\n  a:\n    on_failure: continue\n"}, "ignore a failure"},
}

func TestListCheckRefusesTolerance(t *testing.T) {
	for _, c := range listFixtures {
		t.Run(c.name, func(t *testing.T) {
			files := map[string]string{"quality/rules.json": "{}"}
			for k, v := range c.files {
				files[k] = v
			}
			if c.name == "no rules file" {
				delete(files, "quality/rules.json")
			}
			findings, err := listFindings(writeTree(t, files))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(strings.Join(findings, "\n"), c.want) {
				t.Fatalf("expected a finding containing %q, got %v", c.want, findings)
			}
		})
	}
}

func TestListCheckPassesACleanTree(t *testing.T) {
	findings, err := listFindings(writeTree(t, map[string]string{
		"quality/rules.json": "{}", ".gitignore": "/bin/\n", "Makefile": "lint:\n\tgolangci-lint run\n",
		".golangci.yml": repoFile(t, ".golangci.yml"),
		"scripts/x.sh":  "#!/bin/sh\n# a comment that says || true is not allowed\nset -eu\n",
	}))
	if err != nil || len(findings) != 0 {
		t.Fatalf("a clean tree was refused: %v, %v", findings, err)
	}
}

// repoFile returns the text of a file of the repository.
func repoFile(t *testing.T, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Clean(filepath.Join(testlib.Root(t), filepath.FromSlash(rel))))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
