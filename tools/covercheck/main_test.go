package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// rulesFile writes a rules file with a floor of 80 and returns its path.
func rulesFile(t *testing.T) string {
	t.Helper()
	return testlib.WriteTree(t, map[string]string{"rules.json": `{"coverage_floor": 80}`}) + "/rules.json"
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
