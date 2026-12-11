package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestRunPassesAtTheFloor(t *testing.T) {
	var out, errOut bytes.Buffer
	in := strings.NewReader("ok  \tx/a\t0.1s\tcoverage: 80.0% of statements\n")
	if code := run(nil, in, &out, &errOut); code != 0 || !strings.Contains(out.String(), "1 packages") {
		t.Fatalf("code %d, out %q, err %q", code, out.String(), errOut.String())
	}
}

func TestRunRefusesBelowTheFloor(t *testing.T) {
	var out, errOut bytes.Buffer
	in := strings.NewReader("ok  \tx/a\t0.1s\tcoverage: 50.0% of statements\n")
	if code := run(nil, in, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "below the floor") {
		t.Fatalf("code %d, err %q", code, errOut.String())
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errors.New("unreadable") }

func TestRunRefusesBadInput(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"x"}, strings.NewReader(""), &out, &errOut); code != 2 {
		t.Fatalf("usage: code %d, want 2", code)
	}
	if code := run(nil, brokenReader{}, &out, &errOut); code != 2 {
		t.Fatalf("unreadable: code %d, want 2", code)
	}
}

type closedWriter struct{}

func (closedWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

func TestRunFailsWhenOutputCannotBeWritten(t *testing.T) {
	in := strings.NewReader("ok  \tx/a\t0.1s\tcoverage: 99.0% of statements\n")
	if code := run(nil, in, closedWriter{}, &bytes.Buffer{}); code != 1 {
		t.Fatalf("code %d, want 1", code)
	}
}
