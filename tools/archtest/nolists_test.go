package archtest

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// toleratedName matches the names of files and directories where tolerated findings
// are kept: baselines, allow-lists, exemptions, ignore files, floors per package.
var toleratedName = regexp.MustCompile(`(?i)baseline|allow[-_]?list|allowed|exempt|exception|ignore|suppress|tolerat|exclu|waiver|quarantine|known[-_]?issue|ratchet|floor|gitleaks|nolint|nosec|osv-scanner|trivy`)

// ignoreFileNames are the only files whose name may match: Git itself needs them.
var ignoreFileNames = map[string]bool{".gitignore": true}

// toleratedKey matches a configuration key that lists exclusions or a baseline.
var toleratedKey = regexp.MustCompile(`^\s*(exclusions|exclude\S*|new-from\S*|baseline\S*|presets|nolintlint|skip-\S+|paths-except|issues-exit-code)\s*:`)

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
		if d.IsDir() && p != root && (skippedTreeDirs[d.Name()]) {
			return filepath.SkipDir
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil || rel == "." {
			return relErr
		}
		if toleratedName.MatchString(d.Name()) && !ignoreFileNames[d.Name()] {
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

var skippedTreeDirs = map[string]bool{".git": true, ".cache": true, "bin": true, "node_modules": true}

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
		out = append(out, "quality/"+e.Name()+": quality/ may hold quality/rules.json and nothing else")
	}
	if !hasRules {
		out = append(out, "quality/rules.json: the one rules file is missing")
	}
	return out
}

// contentFindings reads the configuration, the Makefile, the scripts and the pipeline.
func contentFindings(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && p != root && skippedTreeDirs[d.Name()] {
			return filepath.SkipDir
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil || d.IsDir() || !readsForFailureHandling(filepath.ToSlash(rel)) {
			return relErr
		}
		found, readErr := linesMatching(p, filepath.ToSlash(rel))
		out = append(out, found...)
		return readErr
	})
	return out, err
}

// readsForFailureHandling says which files are read for tolerated keys and ignored failures.
func readsForFailureHandling(rel string) bool {
	return rel == "Makefile" || rel == ".golangci.yml" || strings.HasPrefix(rel, "scripts/") || strings.HasPrefix(rel, ".launchway/")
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
		if rel == ".golangci.yml" && toleratedKey.MatchString(line) {
			out = append(out, fmt.Sprintf("%s:%d: a lint exclusion or baseline setting: %s", rel, n+1, code))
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
	{"another rules file", map[string]string{"quality/other.json": "{}"}, "quality/other.json"},
	{"no rules file", map[string]string{"quality/README.md": "x"}, "the one rules file is missing"},
	{"lint exclusions", map[string]string{".golangci.yml": "linters:\n  exclusions:\n    paths: [x]\n"}, "exclusion"},
	{"a lint baseline setting", map[string]string{".golangci.yml": "issues:\n  new-from-rev: HEAD\n"}, "exclusion or baseline"},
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
		".golangci.yml": "linters:\n  enable:\n    - errcheck\n",
		"scripts/x.sh":  "#!/bin/sh\n# a comment that says || true is not allowed\nset -eu\n",
	}))
	if err != nil || len(findings) != 0 {
		t.Fatalf("a clean tree was refused: %v, %v", findings, err)
	}
}
