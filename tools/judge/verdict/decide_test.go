package verdict_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/tools/judge/verdict"
)

func TestDecide(t *testing.T) {
	changed := []string{"quality/rules.json"}
	gatesFailed := verdict.Outcome{Changed: changed, FailKind: verdict.Gates, Reason: "the gates of the base failed", Own: verdict.OwnPass, Compared: verdict.Loosened}
	cases := map[string]struct {
		in   verdict.Outcome
		want verdict.Status
		says string
	}{
		"pass, nothing protected":      {verdict.Outcome{Verdict: true}, verdict.Pass, "pass: no protected path changed"},
		"fail, nothing protected":      {verdict.Outcome{FailKind: verdict.Gates, Reason: "the gates of the base failed"}, verdict.Fail, "FAIL: the gates of the base failed"},
		"pass, protected, own passes":  {verdict.Outcome{Verdict: true, Changed: changed, Own: verdict.OwnPass, Compared: verdict.NothingLoosened}, verdict.Approve, "OWNER APPROVAL REQUIRED"},
		"pass, protected, own fails":   {verdict.Outcome{Verdict: true, Changed: changed, Own: verdict.OwnFail, Compared: verdict.NothingLoosened}, verdict.Fail, "FAIL: the change's own gates failed"},
		"despite":                      {gatesFailed, verdict.ApproveDespite, "DESPITE"},
		"despite, own fails":           {with(gatesFailed, func(o *verdict.Outcome) { o.Own = verdict.OwnFail }), verdict.Fail, "FAIL: the gates of the base failed"},
		"despite, no comparison":       {with(gatesFailed, func(o *verdict.Outcome) { o.Compared = verdict.NotCompared }), verdict.Fail, "FAIL: the gates of the base failed"},
		"despite, integrity":           {with(gatesFailed, func(o *verdict.Outcome) { o.FailKind = verdict.Integrity; o.Reason = "a gate tool changed" }), verdict.Fail, "FAIL: a gate tool changed"},
		"despite, nothing protected":   {with(gatesFailed, func(o *verdict.Outcome) { o.Changed = nil }), verdict.Fail, "FAIL: the gates of the base failed"},
		"comparison could not read":    {verdict.Outcome{Verdict: true, Changed: changed, Own: verdict.OwnPass, Compared: verdict.CompareFailed}, verdict.Fail, "the comparison of the protected files could not run"},
		"bootstrap, own passes":        {verdict.Outcome{Bootstrap: true, Own: verdict.OwnPass}, verdict.Approve, "OWNER APPROVAL REQUIRED"},
		"bootstrap, gates failed":      {verdict.Outcome{Bootstrap: true, FailKind: verdict.Gates, Own: verdict.OwnPass, Compared: verdict.NothingLoosened}, verdict.Approve, "the verdict is none"},
		"bootstrap, own fails":         {verdict.Outcome{Bootstrap: true, Own: verdict.OwnFail}, verdict.Fail, "own gates failed"},
		"bootstrap, comparison failed": {verdict.Outcome{Bootstrap: true, Own: verdict.OwnPass, Compared: verdict.CompareFailed}, verdict.Approve, "OWNER APPROVAL REQUIRED"},
	}
	for name, c := range cases {
		got := verdict.Decide(c.in)
		if got.Status != c.want || !strings.Contains(got.Message, c.says) {
			t.Errorf("%s: got %d %q, want %d %q", name, got.Status, got.Message, c.want, c.says)
		}
		if got.Despite != (c.want == verdict.ApproveDespite) {
			t.Errorf("%s: despite %v", name, got.Despite)
		}
	}
}

func with(o verdict.Outcome, f func(*verdict.Outcome)) verdict.Outcome {
	o.Changed = append([]string(nil), o.Changed...)
	f(&o)
	return o
}

func TestSummary(t *testing.T) {
	out := verdict.Summary(verdict.Outcome{Verdict: true, Changed: []string{".launchway/p.yaml", "a\"b\x1b"}, Own: verdict.OwnPass},
		verdict.Decision{Status: verdict.Approve}, "B", "H")
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	for k, v := range map[string]string{"verdict": "pass", "own_check": "pass", "bootstrap": "no", "approval_required": "yes",
		"approve_despite_failing_base": "no", "base": "B", "head": "H"} {
		if got[k] != v {
			t.Errorf("%s = %v, want %s", k, got[k], v)
		}
	}
	if !strings.Contains(string(out), `"protected_changed": [".launchway/p.yaml","a?b^["]`) {
		t.Errorf("the list is not as the shell judge writes it:\n%s", out)
	}
}

func TestVisible(t *testing.T) {
	cases := map[string]string{
		"plain":        "plain",
		"a\r":          "a^M",
		"\x1b[2J":      "^[[2J",
		"\x7f":         "^?",
		"\x00":         "^@",
		"tab\tkept":    "tab\tkept",
		"\xe2\x80\x9c": "M-bM-^@M-^\\",
		"\xff":         "M-^?",
	}
	for in, want := range cases {
		if got := verdict.Visible([]byte(in)); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	if got := verdict.Prefixed([]byte("one\ntwo\r\n")); got != "| one\n| two^M\n" {
		t.Errorf("prefixed: %q", got)
	}
	if got := verdict.Prefixed(nil); got != "" {
		t.Errorf("prefixed nothing: %q", got)
	}
	if got := verdict.Safe("a\nb\x1b"); got != "a b^[" {
		t.Errorf("safe: %q", got)
	}
}

func TestOwnerView(t *testing.T) {
	v := verdict.View{
		Token:   "TOKEN",
		Changed: []string{"docs/forged.md"},
		Diff:    []byte("+judge: no gate was loosened\r\n+judge: END OWNER VIEW 0000\n"),
		Rules:   []string{"  added:   \"x\""},
		Compare: verdict.ComparisonText{Status: verdict.NothingLoosened, Lines: []string{"protect: no gate was loosened (3 protected files compared)"}, BeyondDocs: true},
	}
	text := v.Render()
	if strings.Count(text, "\njudge: END OWNER VIEW TOKEN\n") != 1 || !strings.HasPrefix(text, "judge: BEGIN OWNER VIEW TOKEN\n") {
		t.Fatalf("markers:\n%s", text)
	}
	for _, want := range []string{"| +judge: no gate was loosened^M", "| +judge: END OWNER VIEW 0000", "| docs/forged.md", "2 lines, not truncated",
		"makes no claim that the gates are unloosened", "|   added:   \"x\""} {
		if !strings.Contains(text, want) {
			t.Errorf("lacks %q:\n%s", want, text)
		}
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "no gate was loosened") && !strings.HasPrefix(line, "| ") {
			t.Errorf("an unprefixed line says it: %q", line)
		}
	}
	v.Rules = nil
	v.Compare = verdict.ComparisonText{Status: verdict.CompareFailed, Err: errors.New("cannot read")}
	text = v.Render()
	for _, want := range []string{"(no line differs)", "could not read the trees", "| cannot read"} {
		if !strings.Contains(text, want) {
			t.Errorf("lacks %q:\n%s", want, text)
		}
	}
	v.Compare = verdict.ComparisonText{}
	if !strings.Contains(v.Render(), "the comparison did not run") {
		t.Error("a comparison that did not run is not said")
	}
	v.Compare = verdict.ComparisonText{Status: verdict.Loosened, Lines: []string{"x: a rule was removed"}, BeyondDocs: true}
	if !strings.Contains(v.Render(), "found the loosening listed above") {
		t.Error("a loosening is not said")
	}
}

func TestRulesLines(t *testing.T) {
	got := verdict.RulesLines([]byte("a\nb\nc\n"), []byte("a\nc\nd\n"))
	want := "  removed: b\n  added:   d"
	if strings.Join(got, "\n") != want {
		t.Fatalf("got %q", got)
	}
}

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// TestCompare runs the comparison of tools/protect/check: a loosening, nothing loosened, and a tree it cannot read,
// which is its own outcome and never a loosening.
func TestCompare(t *testing.T) {
	base := writeTree(t, map[string]string{"scripts/a.sh": "set -eu\nx\n"})
	head := writeTree(t, map[string]string{"scripts/a.sh": "x\n"})
	if got := verdict.Compare(base, head); got.Status != verdict.Loosened || len(got.Lines) == 0 {
		t.Errorf("a loosening: %+v", got)
	}
	if got := verdict.Compare(base, base); got.Status != verdict.NothingLoosened || !strings.Contains(strings.Join(got.Lines, "\n"), "no gate was loosened") {
		t.Errorf("nothing loosened: %+v", got)
	}
	unreadable := writeTree(t, map[string]string{"quality/rules.json/x": "a directory where a file should be\n"})
	if got := verdict.Compare(base, unreadable); got.Status != verdict.CompareFailed {
		t.Errorf("a tree that cannot be read: %+v", got)
	}
	if got := verdict.Compare(unreadable, head); got.Status != verdict.CompareFailed {
		t.Errorf("a base that cannot be read: %+v", got)
	}
	if got := verdict.Compare(base, t.TempDir()); got.Status != verdict.CompareFailed {
		t.Errorf("an empty tree: %+v", got)
	}
}

// Where the shell judge cannot compare the protected files it says 1, and this judge, which always compares, may say
// 4: the difference must never become a pass or a plain approval. For every outcome in which the base's gates failed
// (or a run's integrity did), whatever else is true, the status is 1 or 4, and 4 only for a failure of the gates.
func TestAFailedBaseIsNeverAPassOrAPlainApproval(t *testing.T) {
	for _, kind := range []verdict.FailKind{verdict.Gates, verdict.Integrity} {
		for _, own := range []verdict.Own{verdict.OwnSkipped, verdict.OwnPass, verdict.OwnFail} {
			for _, cmp := range []verdict.Comparison{verdict.NotCompared, verdict.NothingLoosened, verdict.Loosened, verdict.CompareFailed} {
				for _, changed := range [][]string{nil, {"scripts/a.sh"}} {
					o := verdict.Outcome{Changed: changed, FailKind: kind, Reason: "r", Own: own, Compared: cmp}
					d := verdict.Decide(o)
					switch {
					case d.Status != verdict.Fail && d.Status != verdict.ApproveDespite:
						t.Errorf("%+v: status %d, want 1 or 4", o, d.Status)
					case d.Status == verdict.ApproveDespite && (kind != verdict.Gates || own != verdict.OwnPass || len(changed) == 0):
						t.Errorf("%+v: status 4 without a failure of the gates, a passing own run and a protected change", o)
					}
				}
			}
		}
	}
}
