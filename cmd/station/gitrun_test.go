package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/station/git"
)

// The adapter is run on two programs of coreutils, named by their absolute paths. A test cannot read the search path, and kernel/proc
// refuses a shell as the program of a run, so echo prints and ls refuses an option.
const (
	echoProgram = "/bin/echo"
	lsProgram   = "/bin/ls"
)

// errWriter fails every write, as a writer that cannot keep its output does.
type errWriter struct{ err error }

func (w errWriter) Write([]byte) (int, error) { return 0, w.err }

// gitCommand is a command for the adapter with a standard output and error the test reads.
func gitCommand(program string, args []string, stdout, stderr *bytes.Buffer) git.Command {
	return git.Command{
		Program: program,
		Args:    args,
		Env:     []string{"LC_ALL=C"},
		Dir:     "/",
		Stdout:  stdout,
		Stderr:  stderr,
		Timeout: 30 * time.Second,
	}
}

func TestTheGitRunnerRunsAProgramAndKeepsItsOutput(t *testing.T) {
	var out, errs bytes.Buffer
	if err := (gitRunner{}).Run(context.Background(), gitCommand(echoProgram, []string{"git version 0.0.0-test"}, &out, &errs)); err != nil {
		t.Fatalf("echo: %v, errors %q", err, errs.String())
	}
	if out.String() != "git version 0.0.0-test\n" {
		t.Fatalf("the output is the program's: %q", out.String())
	}
}

func TestTheGitRunnerReturnsAFailedCommandsErrorAndItsStandardError(t *testing.T) {
	var out, errs bytes.Buffer
	err := (gitRunner{}).Run(context.Background(), gitCommand(lsProgram, []string{"--no-such-option"}, &out, &errs))
	if err == nil {
		t.Fatal("an unknown option is an error")
	}
	if !strings.Contains(errs.String(), "unrecognized option") {
		t.Fatalf("the standard error says why: %q", errs.String())
	}
}

func TestTheGitRunnerReturnsAnErrorForAMissingProgram(t *testing.T) {
	var out, errs bytes.Buffer
	c := gitCommand("/nonexistent/launchway-git-not-here", []string{"--version"}, &out, &errs)
	if err := (gitRunner{}).Run(context.Background(), c); err == nil {
		t.Fatal("a program that is not there is an error")
	}
	if out.Len() != 0 {
		t.Fatalf("nothing is written: %q", out.String())
	}
}

func TestTheGitRunnerReturnsAnErrorForACancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out, errs bytes.Buffer
	if err := (gitRunner{}).Run(ctx, gitCommand(echoProgram, []string{"never"}, &out, &errs)); err == nil {
		t.Fatal("a cancelled context is an error")
	}
}

func TestTheGitRunnerReportsAStandardErrorWriterThatFails(t *testing.T) {
	sentinel := errors.New("the standard error writer is full")
	var out bytes.Buffer
	c := gitCommand(lsProgram, []string{"--no-such-option"}, &out, nil)
	c.Stderr = errWriter{err: sentinel}
	err := (gitRunner{}).Run(context.Background(), c)
	if !errors.Is(err, sentinel) {
		t.Fatalf("the writer's error is returned with the command's: %v", err)
	}
}
