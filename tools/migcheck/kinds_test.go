package migcheck

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// kindsFile is a file of tools/migcheck/testdata/kinds.
func kindsFile(t *testing.T, name string) string {
	t.Helper()
	text, err := fs.ReadFile(os.DirFS(filepath.Join("testdata", "kinds")), name+".sql")
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// kernelFiles are migrations of the kernel source numbered from first: the base, then each change in turn.
func kernelFiles(t *testing.T, first int32, changes ...string) []data.Migration {
	t.Helper()
	files := []data.Migration{{Source: data.KernelName, Version: first, Name: "base", Transactional: true, SQL: kindsFile(t, "base")}}
	for i, sql := range changes {
		name := "change"
		if i == len(changes)-1 && sql[0] == '-' {
			name, sql = "contract_change", sql[1:]
		}
		files = append(files, data.Migration{Source: data.KernelName, Version: first + int32(i) + 1, Name: name, Transactional: true, SQL: sql})
	}
	return files
}

// A trigger on a table an earlier file made, and a function an earlier file made, replaced, change in place what an older build's
// writes do: above the files applied before the rule, an expanding file may do neither, and a removing file may, as its tightening.
func TestATriggerOnAnOlderTableAndAReplacedFunctionAreTightenings(t *testing.T) {
	rules := Rules{ScopeColumn: "org_id", KernelStatements: []KernelStatement{{Statement: "create-function"}, {Statement: "create-trig"}}}
	above := appliedThrough(data.KernelName) + 1
	for name, sql := range map[string]string{"a trigger": kindsFile(t, "trigger"), "a replaced function": kindsFile(t, "replace")} {
		if got := rulesOf(CheckStatements(kernelFiles(t, above, sql), rules)); !slices.Contains(got, RuleExpandTightens) {
			t.Errorf("%s in an expanding file was not refused: %v", name, got)
		}
		if got := rulesOf(CheckStatements(kernelFiles(t, above, "-"+sql), rules)); len(got) != 0 {
			t.Errorf("%s in a removing file was refused: %v", name, got)
		}
		// A file at or below the baseline was applied before the rule, and is judged as it was then.
		if got := rulesOf(CheckStatements(kernelFiles(t, appliedThrough(data.KernelName)-1, sql), rules)); slices.Contains(got, RuleExpandTightens) {
			t.Errorf("%s in an applied file was refused: %v", name, got)
		}
	}
	// A new function is an addition; a trigger, even on a table the same file makes, goes in a removing file: an older build's
	// delete can reach a new table through a cascade.
	if got := rulesOf(CheckStatements(kernelFiles(t, above, kindsFile(t, "function")), rules)); len(got) != 0 {
		t.Errorf("a new function was refused: %v", got)
	}
	if got := rulesOf(CheckStatements(kernelFiles(t, above, kindsFile(t, "fresh")), rules)); !slices.Contains(got, RuleExpandTightens) {
		t.Errorf("a trigger on a new table in an expanding file was not refused: %v", got)
	}
}

// A removing file exists for a rollout, and is judged by the rules of one at any number: at or below the baseline, as above it, a
// trigger or a replaced function is its work, and a new table is not, which belongs in an expanding file.
func TestARemovingFileIsJudgedByTheRolloutRulesAtAnyNumber(t *testing.T) {
	rules := Rules{ScopeColumn: "org_id", KernelStatements: []KernelStatement{{Statement: "create-function"}, {Statement: "create-trig"}}}
	for _, first := range []int32{appliedThrough(data.KernelName) - 1, appliedThrough(data.KernelName) + 1} {
		for name, sql := range map[string]string{"a trigger": kindsFile(t, "trigger"), "a replaced function": kindsFile(t, "replace")} {
			if got := rulesOf(CheckStatements(kernelFiles(t, first, "-"+sql), rules)); len(got) != 0 {
				t.Errorf("%s in removing file %d was refused: %v", name, first+1, got)
			}
		}
		if got := rulesOf(CheckStatements(kernelFiles(t, first, "-"+kindsFile(t, "function")), rules)); !slices.Contains(got, RuleRemovingShape) {
			t.Errorf("a new function in removing file %d was not refused: %v", first+1, got)
		}
	}
}

// The baseline spares a foundation file only the rules that protect an older build during a rollout: IF NOT EXISTS on a new table
// or a new column, which lets the check take one that exists for a new one, is refused at or below it as above it.
func TestIfNotExistsIsRefusedInAFoundationFileToo(t *testing.T) {
	rules := Rules{ScopeColumn: "org_id"}
	for name, sql := range map[string]string{
		"a table":  kindsFile(t, "table-if-not-exists"),
		"a column": kindsFile(t, "column-if-not-exists"),
	} {
		for _, first := range []int32{appliedThrough(data.KernelName) - 1, appliedThrough(data.KernelName) + 1} {
			if got := rulesOf(CheckStatements(kernelFiles(t, first, sql), rules)); !slices.Contains(got, RuleAlterAction) {
				t.Errorf("IF NOT EXISTS on %s in file %d was not refused: %v", name, first+1, got)
			}
		}
	}
}

// Changes that would break an older build of the kernel, each as the file after the kernel's last one, and each as the first file
// above the baseline on the files the baseline names: each is refused. The baseline only says which files predate the rules; a
// file numbered above it is held to them, however many kernel files there are.
func TestKernelChangesThatBreakAnOlderBuildAreRefused(t *testing.T) {
	files, err := data.Load(data.KernelSource())
	if err != nil {
		t.Fatal(err)
	}
	var applied []data.Migration
	for _, f := range files {
		if f.Version <= appliedThrough(data.KernelName) {
			applied = append(applied, f)
		}
	}
	for _, name := range []string{"kernel-a-table-made-again-then-a-trigger", "kernel-a-trigger-on-a-new-table-a-cascade-reaches", "kernel-a-listed-trigger-on-a-new-table-a-cascade-reaches"} {
		for _, on := range [][]data.Migration{files, applied} {
			next := data.Migration{Source: data.KernelName, Version: on[len(on)-1].Version + 1, Name: "change", Transactional: true, SQL: kindsFile(t, name)}
			if got := rulesOf(CheckStatements(append(slices.Clone(on), next), repoRules(t))); len(got) == 0 {
				t.Errorf("%s as kernel file %d was not refused", name, next.Version)
			}
		}
	}
}

// A removing file is held to what the start-up check can tell of a migration not applied yet: a trigger it creates is a new one,
// from a plain CREATE TRIGGER, and it writes none of the functions of the check at commit. A file of the shape of the kernel's own
// 0036, a new trigger on an existing table, is not refused.
func TestARemovingFileIsHeldToWhatTheStartUpCheckReadsOfItWhileItWaits(t *testing.T) {
	check := func(dir string) []string {
		files, err := data.Load(fixtureSource(t, dir))
		if err != nil {
			t.Fatal(err)
		}
		return rulesOf(CheckStatements(files, repoRules(t)))
	}
	if got := check("testdata/removing-checked/accept-a-new-trigger"); len(got) != 0 {
		t.Errorf("a new trigger in a removing file was refused: %v", got)
	}
	for _, dir := range fixtureDirs(t, "refuse", RuleRemovingChecked) {
		if got := check(dir); !slices.Contains(got, RuleRemovingChecked) {
			t.Errorf("%s was not refused by %s: %v", dir, RuleRemovingChecked, got)
		}
	}
}
