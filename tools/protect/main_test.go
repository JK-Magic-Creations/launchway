package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

const rules = `{"coverage_floor":80,"licenses":["MIT"],"layers":["kernel"],"bans":[{"id":"a","kind":"ref","targets":["x.Y"],"scope":"all","home":[]}]}`

func tree(t *testing.T, rulesText string) string {
	t.Helper()
	return testlib.WriteTree(t, map[string]string{"quality/rules.json": rulesText})
}

func TestJudgePassesAnUnchangedTree(t *testing.T) {
	dir := tree(t, rules)
	var out, errOut bytes.Buffer
	if code := run([]string{dir, dir}, &out, &errOut); code != 0 || !strings.Contains(out.String(), "no gate was loosened") {
		t.Fatalf("code %d, out %q, err %q", code, out.String(), errOut.String())
	}
}

func TestJudgeRefusesALoosening(t *testing.T) {
	var out, errOut bytes.Buffer
	code := run([]string{tree(t, rules), tree(t, strings.Replace(rules, `"coverage_floor":80`, `"coverage_floor":70`, 1))}, &out, &errOut)
	if code != 1 || !strings.Contains(errOut.String(), "coverage floor was lowered") {
		t.Fatalf("code %d, err %q", code, errOut.String())
	}
}

func TestJudgeRefusesBadArguments(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run(nil, &out, &errOut); code != 2 {
		t.Errorf("no arguments: code %d", code)
	}
	if code := run([]string{t.TempDir(), tree(t, rules)}, &out, &errOut); code != 2 {
		t.Errorf("an empty base: code %d", code)
	}
	if code := run([]string{tree(t, rules), t.TempDir()}, &out, &errOut); code != 2 {
		t.Errorf("an empty head: code %d", code)
	}
}

func TestJudgeFailsWhenItCannotWrite(t *testing.T) {
	dir := tree(t, rules)
	if code := run([]string{dir, dir}, failingWriter{}, failingWriter{}); code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
}
