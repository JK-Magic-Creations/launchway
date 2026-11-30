package archtest

// The shrink-only list of test packages that do not yet pass on PostgreSQL in template mode (quality/sqlite-quarantine.json,
// docs/development/sqlite-quarantine.md). The checks themselves are in scripts/quality/quarantine, which the Makefile, the
// product's pipeline and the hosted workflow also use to name the packages they run; these tests run that tool against
// the tree and against lists made for the purpose, so each rule is seen to fail.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const quarantineTool = "./scripts/quality/quarantine"

type quarantineEntry map[string]any

type quarantineFile struct {
	Comment  string            `json:"comment"`
	Packages []quarantineEntry `json:"packages"`
}

// runQuarantine runs the tool in the repository, with LAUNCHWAY_QUARANTINE_BASE set to base when it is not empty.
func runQuarantine(t *testing.T, base string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("go", append([]string{"run", quarantineTool}, args...)...)
	cmd.Dir = repoRoot(t)
	cmd.Env = append(os.Environ(), "LAUNCHWAY_QUARANTINE_BASE="+base)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func readQuarantine(t *testing.T) quarantineFile {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "quality/sqlite-quarantine.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f quarantineFile
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// baseWith writes, as a base, the list as it is now after change has altered it, and returns its path.
func baseWith(t *testing.T, change func(f *quarantineFile)) string {
	t.Helper()
	f := readQuarantine(t)
	change(&f)
	out, _ := json.Marshal(f)
	p := filepath.Join(t.TempDir(), "base.json")
	if err := os.WriteFile(p, out, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// firstFailing returns the first entry that fails in template mode with the cause cond accepts.
func firstFailing(t *testing.T, f *quarantineFile, cond func(cause string) bool) quarantineEntry {
	t.Helper()
	for _, e := range f.Packages {
		if e["template"] == "fails" && cond(e["cause"].(string)) {
			return e
		}
	}
	t.Skip("no entry of the shape the test needs")
	return nil
}

// An entry the list at the base does not have fails, and so does an entry that got worse: from passing to failing, with more
// failing tests, or with a cause it was not listed for. Removing an entry, or making one better, passes.
func TestSQLiteQuarantineOnlyShrinks(t *testing.T) {
	// The tree against its own merge base, when the run names one (make quarantine does).
	if base := os.Getenv("LAUNCHWAY_QUARANTINE_BASE"); base != "" {
		if out, err := runQuarantine(t, base, "check"); err != nil {
			t.Errorf("the list grew since its base %s:\n%s", base, out)
		}
	}
	refused := map[string]struct {
		change func(f *quarantineFile)
		want   string
	}{
		"a new entry": {func(f *quarantineFile) { f.Packages = f.Packages[1:] }, "adds "},
		"passes to fails": {func(f *quarantineFile) {
			e := firstFailing(t, f, func(string) bool { return true })
			e["template"], e["failing"] = "passes", float64(0)
		}, "from passes to fails"},
		"a rising count": {func(f *quarantineFile) {
			e := firstFailing(t, f, func(string) bool { return true })
			e["failing"] = e["failing"].(float64) - 1
		}, "rose from"},
		"a wider cause": {func(f *quarantineFile) {
			e := firstFailing(t, f, func(c string) bool { return strings.Contains(c, ",") })
			e["cause"] = strings.TrimSpace(strings.Split(e["cause"].(string), ",")[0])
		}, "gains the cause"},
	}
	for name, c := range refused {
		out, err := runQuarantine(t, baseWith(t, c.change), "check")
		if err == nil || !strings.Contains(out, c.want) {
			t.Errorf("%s was not refused (err %v):\n%s", name, err, out)
		}
	}
	accepted := map[string]func(f *quarantineFile){
		"a removed entry": func(f *quarantineFile) {
			f.Packages = append(f.Packages, quarantineEntry{"package": "internal/never-listed", "template": "fails", "failing": float64(1), "cause": "other", "reason": "x"})
		},
		"a lower count": func(f *quarantineFile) {
			e := firstFailing(t, f, func(string) bool { return true })
			e["failing"] = e["failing"].(float64) + 1
		},
		"a narrower cause": func(f *quarantineFile) {
			e := firstFailing(t, f, func(c string) bool { return strings.Contains(c, ",") })
			e["cause"] = e["cause"].(string) + ", timing"
		},
	}
	for name, change := range accepted {
		if out, err := runQuarantine(t, baseWith(t, change), "check"); err != nil {
			t.Errorf("%s was refused:\n%s", name, out)
		}
	}
}

// In CI the comparison with the base cannot be skipped: a base that cannot be found fails the check, with what to do about it;
// outside CI the same lack is said and skipped.
func TestSQLiteQuarantineCheckNeedsItsBaseInCI(t *testing.T) {
	run := func(require string) (string, error) {
		cmd := exec.Command("sh", "scripts/ci/quarantine-check.sh")
		cmd.Dir = repoRoot(t)
		cmd.Env = append(os.Environ(), "QUARANTINE_BASE=0000000000000000000000000000000000000000", "QUARANTINE_REQUIRE_BASE="+require)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := run("1"); err == nil || !strings.Contains(out, "cannot find the revision") || !strings.Contains(out, "fetch-depth: 0") {
		t.Errorf("a missing base did not fail the CI check (err %v):\n%s", err, out)
	}
	if out, err := run(""); err != nil || !strings.Contains(out, "no earlier copy") {
		t.Errorf("a missing base outside CI should be said and skipped (err %v):\n%s", err, out)
	}
}

// Every entry names a package with tests that exists, is sorted, unique and explained, and a package off the list opens no SQLite by
// itself (it would pass in template mode without reaching PostgreSQL).
func TestQuarantineListNamesRealPackages(t *testing.T) {
	if out, err := runQuarantine(t, "", "check"); err != nil {
		t.Errorf("the list is wrong:\n%s", out)
	}
}

// The packages that run in template mode are every package with tests minus the ones listed as failing there, and none of
// them is a listed one that fails.
func TestQuarantineTemplatePackagesAreEveryPackageMinusTheFailingOnes(t *testing.T) {
	out, err := runQuarantine(t, "", "packages")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	run := map[string]bool{}
	for _, p := range strings.Fields(out) {
		run[p] = true
	}
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "quality/sqlite-quarantine.json"))
	if err != nil {
		t.Fatal(err)
	}
	var l struct {
		Packages []struct{ Package, Template string } `json:"packages"`
	}
	if err := json.Unmarshal(raw, &l); err != nil {
		t.Fatal(err)
	}
	for _, e := range l.Packages {
		if listed := run["./"+e.Package]; listed == (e.Template == "fails") {
			t.Errorf("%s is %q on the list but runs in template mode: %v", e.Package, e.Template, listed)
		}
	}
	if len(run) == 0 {
		t.Error("no package runs in template mode")
	}
}
