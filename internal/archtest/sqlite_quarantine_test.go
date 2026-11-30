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

type quarantineFile struct {
	Comment  string            `json:"comment"`
	Packages []json.RawMessage `json:"packages"`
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

// baseCopy writes the list as it is now with entries dropped (drop) or a made-up one added (extra), and returns its path.
func baseCopy(t *testing.T, drop int, extra string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "quality/sqlite-quarantine.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f quarantineFile
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Packages) <= drop {
		t.Skip("the list is shorter than the test needs")
	}
	f.Packages = f.Packages[drop:]
	if extra != "" {
		f.Packages = append(f.Packages, json.RawMessage(`{"package":"`+extra+`","template":"fails","cause":"x","reason":"x"}`))
	}
	out, _ := json.Marshal(f)
	p := filepath.Join(t.TempDir(), "base.json")
	if err := os.WriteFile(p, out, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// An entry the list at the base does not have fails; removing one passes.
func TestSQLiteQuarantineOnlyShrinks(t *testing.T) {
	// The tree against its own merge base, when the run names one (make quarantine does).
	if base := os.Getenv("LAUNCHWAY_QUARANTINE_BASE"); base != "" {
		if out, err := runQuarantine(t, base, "check"); err != nil {
			t.Errorf("the list grew since its base %s:\n%s", base, out)
		}
	}
	// A base that lacks the first entry: the list has an entry it did not have.
	out, err := runQuarantine(t, baseCopy(t, 1, ""), "check")
	if err == nil || !strings.Contains(out, "the list only shrinks") {
		t.Errorf("adding an entry was not refused (err %v):\n%s", err, out)
	}
	// A base with one more entry than the list: the list shrank.
	if out, err := runQuarantine(t, baseCopy(t, 0, "internal/never-listed"), "check"); err != nil {
		t.Errorf("removing an entry was refused:\n%s", out)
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
