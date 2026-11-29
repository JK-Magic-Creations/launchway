// Command gitleaksbaseline compares a gitleaks JSON report with quality/gitleaks-baseline.json, the secrets
// known to be test fixtures and documentation examples. The baseline may only shrink.
//
//	gitleaksbaseline check  [-held FILE] found.json baseline.json   fail on a finding beyond the baseline, or on an entry that matches nothing
//	gitleaksbaseline update [-init] found.json baseline.json   rewrite the baseline; refuses to add an entry unless -init
//
// -held names a file of commit ids, one per line: the commits this checkout holds (and, for a scan of the checked-out
// history alone, that are in it). A baseline entry that matches nothing fails only when its commit is listed, so a
// shallow checkout cannot fail the check for history it does not have. The shell script knows Git; this program does
// not start it (only internal/gitexec may).
//
// It replaces the jq pipeline scripts/security/gitleaks.sh used, so the check runs where only Go and Git exist
// (the product's own pipeline).
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

type finding struct {
	Fingerprint string
	RuleID      string
	File        string
	StartLine   int
	Commit      string
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: gitleaksbaseline check|update [-held FILE|-init] found.json baseline.json")
		return 2
	}
	mode, args := args[0], args[1:]
	held, initial := "", false
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "-held":
			if len(args) < 2 {
				fmt.Fprintln(os.Stderr, "gitleaksbaseline: -held needs a file")
				return 2
			}
			held, args = args[1], args[1:]
		case "-init":
			initial = true
		default:
			fmt.Fprintf(os.Stderr, "gitleaksbaseline: unknown flag %s\n", args[0])
			return 2
		}
		args = args[1:]
	}
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: gitleaksbaseline check|update [-held FILE|-init] found.json baseline.json")
		return 2
	}
	found, err := read(args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, "gitleaksbaseline:", err)
		return 2
	}
	base, err := read(args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "gitleaksbaseline:", err)
		return 2
	}
	switch mode {
	case "check":
		return check(found, base, held)
	case "update":
		return update(found, base, args[1], initial)
	}
	fmt.Fprintf(os.Stderr, "gitleaksbaseline: unknown command %q\n", mode)
	return 2
}

func read(path string) ([]finding, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	// A report that is JSON null is no report: gitleaks writes a list, and a scan that failed must not read as
	// "no findings".
	if strings.TrimSpace(string(b)) == "null" {
		return nil, fmt.Errorf("%s: the report is null, not a list of findings", path)
	}
	var f []finding
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return f, nil
}

func fingerprints(f []finding) map[string]bool {
	m := map[string]bool{}
	for _, x := range f {
		m[x.Fingerprint] = true
	}
	return m
}

func sortedKeys(m map[string]bool) []string {
	var k []string
	for x := range m {
		k = append(k, x)
	}
	sort.Strings(k)
	return k
}

func heldCommits(path string) (map[string]bool, error) {
	m := map[string]bool{}
	if path == "" {
		return m, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	for _, l := range strings.Fields(string(b)) {
		m[l] = true
	}
	return m, nil
}

func check(found, base []finding, heldPath string) int {
	held, err := heldCommits(heldPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gitleaksbaseline:", err)
		return 2
	}
	baseFP, nowFP := fingerprints(base), fingerprints(found)
	newFP := map[string]bool{}
	for fp := range nowFP {
		if !baseFP[fp] {
			newFP[fp] = true
		}
	}
	var stale []string
	for _, fp := range sortedKeys(baseFP) {
		if nowFP[fp] {
			continue
		}
		commit, _, _ := strings.Cut(fp, ":")
		if !held[commit] {
			continue
		}
		stale = append(stale, fp)
	}
	fmt.Printf("gitleaks: %d findings, %d in the baseline\n", len(found), len(baseFP))
	if len(newFP) > 0 {
		fmt.Fprintln(os.Stderr, "gitleaks: findings beyond the baseline (rule, file, line; values are redacted):")
		for _, x := range found {
			if newFP[x.Fingerprint] {
				fmt.Fprintf(os.Stderr, "  %s %s:%d %.8s\n", x.RuleID, x.File, x.StartLine, x.Commit)
			}
		}
		return 1
	}
	if len(stale) > 0 {
		fmt.Fprintln(os.Stderr, "gitleaks: the baseline lists findings that are gone; run scripts/security/gitleaks.sh --update so it shrinks:")
		for _, fp := range stale {
			fmt.Fprintln(os.Stderr, "  "+fp)
		}
		return 1
	}
	fmt.Println("gitleaks: no secrets beyond the baseline")
	return 0
}

func update(found, base []finding, path string, initial bool) int {
	baseFP := fingerprints(base)
	var added []string
	for _, fp := range sortedKeys(fingerprints(found)) {
		if !baseFP[fp] {
			added = append(added, fp)
		}
	}
	if len(added) > 0 && !initial {
		fmt.Println("gitleaks: new findings; fix or remove them, the baseline does not grow:")
		fmt.Println(strings.Join(added, "\n"))
		return 1
	}
	out, err := json.MarshalIndent(found, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "gitleaksbaseline:", err)
		return 2
	}
	if err := os.WriteFile(path, append(out, '\n'), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "gitleaksbaseline:", err)
		return 2
	}
	fmt.Printf("gitleaks: baseline now has %d entries\n", len(found))
	return 0
}
