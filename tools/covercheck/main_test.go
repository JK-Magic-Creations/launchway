package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// rulesFile writes a repository with a rules file with a floor of 80 and returns the path of the file.
func rulesFile(t *testing.T) string {
	t.Helper()
	return rulesTree(t, nil, nil)
}

// rulesTree is rulesFile with the generated-files list and more files of the repository (path to text).
func rulesTree(t *testing.T, generated []string, files map[string]string) string {
	t.Helper()
	list, err := json.Marshal(generated)
	if err != nil {
		t.Fatal(err)
	}
	tree := map[string]string{
		"go.mod":             "module example.test/m\n\ngo 1.27.4\n",
		"quality/rules.json": `{"coverage_floor": 80, "bans": [{"id": "g", "kind": "generated", "targets": ` + string(list) + `}]}`,
	}
	for name, text := range files {
		tree[name] = text
	}
	return testlib.WriteTree(t, tree) + "/quality/rules.json"
}

func TestRunPassesAtTheFloor(t *testing.T) {
	var out, errOut bytes.Buffer
	in := strings.NewReader("ok  \tx/a\t0.1s\tcoverage: 80.0% of statements\n")
	if code := run([]string{rulesFile(t)}, in, &out, &errOut); code != 0 || !strings.Contains(out.String(), "1 packages") {
		t.Fatalf("code %d, out %q, err %q", code, out.String(), errOut.String())
	}
}

func TestRunRefusesBelowTheFloor(t *testing.T) {
	var out, errOut bytes.Buffer
	in := strings.NewReader("ok  \tx/a\t0.1s\tcoverage: 50.0% of statements\n")
	if code := run([]string{rulesFile(t)}, in, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "below the floor") {
		t.Fatalf("code %d, err %q", code, errOut.String())
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errors.New("unreadable") }

func TestRunRefusesBadInput(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run(nil, strings.NewReader(""), &out, &errOut); code != 2 {
		t.Fatalf("usage: code %d, want 2", code)
	}
	if code := run([]string{"/nonexistent/rules.json"}, strings.NewReader(""), &out, &errOut); code != 2 {
		t.Fatalf("missing rules: code %d, want 2", code)
	}
	if code := run([]string{rulesFile(t)}, brokenReader{}, &out, &errOut); code != 2 {
		t.Fatalf("unreadable: code %d, want 2", code)
	}
}

type closedWriter struct{}

func (closedWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

func TestRunFailsWhenOutputCannotBeWritten(t *testing.T) {
	in := strings.NewReader("ok  \tx/a\t0.1s\tcoverage: 99.0% of statements\n")
	if code := run([]string{rulesFile(t)}, in, closedWriter{}, &bytes.Buffer{}); code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
}

func TestAPackageOfOnlyGeneratedFilesIsNotJudgedAndOneHandWrittenFileBringsTheFloorBack(t *testing.T) {
	report := "\texample.test/m/gen\t\tcoverage: 0.0% of statements\nok  \texample.test/m/a\t0.1s\tcoverage: 90.0% of statements\n"
	generated := []string{"gen/db.go", "gen/q.sql.go"}
	for name, c := range map[string]struct {
		files map[string]string
		code  int
	}{
		"only generated files":          {map[string]string{"gen/db.go": "package gen\n", "gen/q.sql.go": "package gen\n"}, 0},
		"one hand-written file":         {map[string]string{"gen/db.go": "package gen\n", "gen/q.sql.go": "package gen\n", "gen/mine.go": "package gen\n"}, 1},
		"a hand-written test file":      {map[string]string{"gen/db.go": "package gen\n", "gen/q.sql.go": "package gen\n", "gen/q_test.go": "package gen\n"}, 1},
		"a listed file that is missing": {map[string]string{"gen/db.go": "package gen\n", "gen/other.go": "package gen\n"}, 1},
		"no Go file at all":             {map[string]string{"gen/readme.txt": "x"}, 1},
	} {
		var out, errOut bytes.Buffer
		if code := run([]string{rulesTree(t, generated, c.files)}, strings.NewReader(report), &out, &errOut); code != c.code {
			t.Errorf("%s: code %d, want %d (%s)", name, code, c.code, errOut.String())
		}
	}
}

func TestTheNameOfAPackageGivesNoExemption(t *testing.T) {
	report := "\texample.test/m/internal/dbq\t\tcoverage: 0.0% of statements\n"
	path := rulesTree(t, nil, map[string]string{"internal/dbq/db.go": "package dbq\n"})
	var out, errOut bytes.Buffer
	if code := run([]string{path}, strings.NewReader(report), &out, &errOut); code != 1 {
		t.Fatalf("code %d, want 1: %s", code, errOut.String())
	}
}
