package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

func fakeClock() clock.Clock { return clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)) }

func TestTheVersionIsPrinted(t *testing.T) {
	var out, errs bytes.Buffer
	if code := run([]string{"version"}, nil, &out, &errs, fakeClock()); code != exitOK || !strings.HasPrefix(out.String(), "station ") {
		t.Fatalf("version: exit %d, output %q, errors %q", code, out.String(), errs.String())
	}
}

func TestAnUnknownFlagIsAUsageError(t *testing.T) {
	var out, errs bytes.Buffer
	if code := run([]string{"version", "--no-such-flag"}, nil, &out, &errs, fakeClock()); code != exitUsage {
		t.Fatalf("an unknown flag: exit %d, errors %q; want a usage error", code, errs.String())
	}
}

func TestAnUnknownCommandIsAUsageError(t *testing.T) {
	for _, args := range [][]string{nil, {"execute"}, {"version", "extra"}} {
		var out, errs bytes.Buffer
		if code := run(args, nil, &out, &errs, fakeClock()); code != exitUsage || !strings.Contains(errs.String(), "usage:") {
			t.Errorf("%v: exit %d, errors %q; want a usage error", args, code, errs.String())
		}
	}
}

// TestEveryCommandThatKeepsAnIdentityNeedsTheStateDirectoryFlag runs each command without the flag: no directory is chosen for it, so
// the answer is a usage error and nothing is read or written.
func TestEveryCommandThatKeepsAnIdentityNeedsTheStateDirectoryFlag(t *testing.T) {
	cases := map[string][]string{
		"join":       {"join", "--server", "https://launchway.example.com", "--organization", "acme", "--join-code-file", "-"},
		"run":        {"run"},
		"rotate-key": {"rotate-key"},
	}
	for name, args := range cases {
		var out, errs bytes.Buffer
		if code := run(args, strings.NewReader("lwj_test-only-code"), &out, &errs, fakeClock()); code != exitUsage || !strings.Contains(errs.String(), "--state-dir is required") {
			t.Errorf("%s without --state-dir: exit %d, errors %q", name, code, errs.String())
		}
	}
}

// TestAJoinCodeFileThatOthersCanReadIsRefused keeps the code out of a file another person can read.
func TestAJoinCodeFileThatOthersCanReadIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "code")
	writeWithMode(t, path, "lwj_test-only-code\n", 0o644)
	if _, err := readJoinCode(path, nil); !errors.Is(err, errJoinCodeOpen) {
		t.Fatalf("a join code file others can read: %v, want it refused", err)
	}
}

// TestTheJoinCodeIsReadTrimmedFromAFileOrFromStandardInput reads the code both ways and keeps only its text.
func TestTheJoinCodeIsReadTrimmedFromAFileOrFromStandardInput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "code")
	writeWithMode(t, path, "  lwj_test-only-code\n\n", 0o600)
	got, err := readJoinCode(path, nil)
	if err != nil || got != "lwj_test-only-code" {
		t.Fatalf("the file's code: %q, %v", got, err)
	}
	got, err = readJoinCode("-", strings.NewReader(" lwj_test-only-code \n"))
	if err != nil || got != "lwj_test-only-code" {
		t.Fatalf("the code from standard input: %q, %v", got, err)
	}
	if _, err := readJoinCode("-", strings.NewReader(" \n")); err == nil {
		t.Fatal("an empty code was accepted")
	}
}

// writeWithMode writes a file with the mode given. The mode is a parameter, so a test that needs a file others may read can make one.
func writeWithMode(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func TestTheLogFormatIsTextOrJSON(t *testing.T) {
	var errs bytes.Buffer
	if _, err := (common{logFormat: "yaml"}).logger(&errs); err == nil {
		t.Fatal("a log format other than text or json was accepted")
	}
	for _, f := range []string{"text", "json"} {
		if _, err := (common{logFormat: f}).logger(&errs); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}

// The Station's log, in either format, and the line that reports a failed command hide a credential an error quotes.
func TestTheStationsLogHidesACredentialAnErrorQuotes(t *testing.T) {
	const token = "lwj" + "_0123456789abcdefABCDEF"
	for _, format := range []string{"text", "json"} {
		var errs bytes.Buffer
		log, err := (common{logFormat: format}).logger(&errs)
		if err != nil {
			t.Fatal(err)
		}
		log.Error("a step failed", "error", errors.New("join with "+token))
		if errs.Len() == 0 || strings.Contains(errs.String(), "0123456789") {
			t.Errorf("%s: the log says %q", format, errs.String())
		}
	}
	var errs bytes.Buffer
	if code := failed(&errs, errors.New("the code "+token+" was refused")); code != exitFailed || errs.Len() == 0 || strings.Contains(errs.String(), "0123456789") {
		t.Errorf("failed wrote %q (%d)", errs.String(), code)
	}
}
