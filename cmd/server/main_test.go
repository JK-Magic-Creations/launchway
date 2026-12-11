package main

import (
	"bytes"
	"errors"
	"testing"
)

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

func TestRunPrintsPlaceholder(t *testing.T) {
	var out bytes.Buffer
	if code := run(nil, &out); code != 0 {
		t.Fatalf("exit code %d, want 0", code)
	}
	if out.String() != "placeholder: no product code yet\n" {
		t.Fatalf("unexpected output %q", out.String())
	}
}

func TestRunRefusesArguments(t *testing.T) {
	if code := run([]string{"x"}, &bytes.Buffer{}); code != 2 {
		t.Fatalf("exit code %d, want 2", code)
	}
}

func TestRunReportsWriteFailure(t *testing.T) {
	if code := run(nil, failingWriter{}); code != 1 {
		t.Fatalf("exit code %d, want 1", code)
	}
}
