package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

const report = `{"Issues": [
 {"FromLinter": "dupl", "Text": "twin", "Pos": {"Filename": "/w/gen.go", "Line": 3, "Column": 1}},
 {"FromLinter": "dupl", "Text": "twin", "Pos": {"Filename": "/w/other.go", "Line": 4, "Column": 2}},
 {"FromLinter": "revive", "Text": "bare", "Pos": {"Filename": "/w/gen.go", "Line": 5, "Column": 6}}]}`

func tree(t *testing.T, rules string) (rulesPath, reportPath string) {
	t.Helper()
	dir := testlib.WriteTree(t, map[string]string{"rules.json": rules, "report.json": report})
	return dir + "/rules.json", dir + "/report.json"
}

const listed = `{"bans": [{"id": "g", "kind": "generated", "targets": ["gen.go"]}]}`

func TestOnlyDuplicateCodeOnAListedFileIsDropped(t *testing.T) {
	rules, rep := tree(t, listed)
	var out, errOut bytes.Buffer
	if code := run([]string{rules, rep, "/w"}, &out, &errOut); code != 1 {
		t.Fatalf("code %d, %q", code, errOut.String())
	}
	got := out.String()
	if strings.Contains(got, "gen.go:3:1") || !strings.Contains(got, "other.go:4:2: twin (dupl)") || !strings.Contains(got, "gen.go:5:6: bare (revive)") {
		t.Fatalf("wrong findings kept:\n%s", got)
	}
}

func TestNothingLeftPasses(t *testing.T) {
	dir := testlib.WriteTree(t, map[string]string{"rules.json": listed, "report.json": `{"Issues": null}`})
	var out, errOut bytes.Buffer
	if code := run([]string{dir + "/rules.json", dir + "/report.json", "/w"}, &out, &errOut); code != 0 || out.Len() != 0 {
		t.Fatalf("code %d, %q", code, out.String())
	}
}

func TestBadInputsAreRefused(t *testing.T) {
	rules, rep := tree(t, listed)
	noList, _ := tree(t, `{"bans": []}`)
	broken := testlib.WriteTree(t, map[string]string{"report.json": "{"})
	for name, args := range map[string][]string{
		"usage":         {rules},
		"no rules file": {"/nonexistent", rep, "/w"},
		"no list":       {noList, rep, "/w"},
		"no report":     {rules, "/nonexistent", "/w"},
		"broken report": {rules, broken + "/report.json", "/w"},
		"broken rules":  {broken + "/report.json", rep, "/w"},
	} {
		var out, errOut bytes.Buffer
		if code := run(args, &out, &errOut); code != 2 {
			t.Errorf("%s: code %d", name, code)
		}
	}
}

type failing struct{}

func (failing) Write([]byte) (int, error) { return 0, bytes.ErrTooLarge }

func TestAWriteFailureIsAFailure(t *testing.T) {
	rules, rep := tree(t, listed)
	if code := run([]string{rules, rep, "/w"}, failing{}, &bytes.Buffer{}); code != 1 {
		t.Fatalf("code %d", code)
	}
}
