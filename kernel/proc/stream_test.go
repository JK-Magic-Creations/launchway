package proc_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
)

func validStreamCommand(t *testing.T) proc.StreamCommand {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return proc.StreamCommand{Program: self, Env: []string{}, Timeout: time.Minute, MaxTimeout: time.Hour}
}

func TestStreamRefusesAnIncompleteOrUnboundedCommand(t *testing.T) {
	ok := validStreamCommand(t)
	with := func(f func(*proc.StreamCommand)) proc.StreamCommand {
		c := ok
		f(&c)
		return c
	}
	for name, tc := range map[string]struct {
		c    proc.StreamCommand
		want error
	}{
		"no program":              {with(func(c *proc.StreamCommand) { c.Program = "" }), proc.ErrNoProgram},
		"a relative program":      {with(func(c *proc.StreamCommand) { c.Program = "true" }), proc.ErrNotAbsolute},
		"no environment":          {with(func(c *proc.StreamCommand) { c.Env = nil }), proc.ErrNoEnv},
		"no timeout":              {with(func(c *proc.StreamCommand) { c.Timeout = 0 }), proc.ErrNoStreamTimeout},
		"no maximum":              {with(func(c *proc.StreamCommand) { c.MaxTimeout = 0 }), proc.ErrNoStreamTimeout},
		"a maximum past the ceil": {with(func(c *proc.StreamCommand) { c.MaxTimeout = proc.StreamCeiling + time.Second }), proc.ErrNoStreamTimeout},
		"a timeout past the max":  {with(func(c *proc.StreamCommand) { c.Timeout = 2 * time.Hour }), proc.ErrTimeoutAboveMax},
		"a shell":                 {with(func(c *proc.StreamCommand) { c.Program = "/bin/sh"; c.Args = []string{"-c", "true"} }), proc.ErrShell},
		"an interpreter":          {with(func(c *proc.StreamCommand) { c.Program = "/usr/bin/python3"; c.Args = []string{"-c", "1"} }), proc.ErrShell},
	} {
		if _, err := proc.Stream(t.Context(), tc.c); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", name, err, tc.want)
		}
	}
	for name, grace := range map[string]time.Duration{"a negative grace": -time.Second, "an excessive grace": time.Minute + time.Second} {
		c := with(func(c *proc.StreamCommand) { c.Grace = grace })
		if _, err := proc.Stream(t.Context(), c); !errors.Is(err, proc.ErrStreamGrace) {
			t.Errorf("%s: got %v, want ErrStreamGrace", name, err)
		}
	}
	for name, change := range map[string]func(*proc.StreamCommand){
		"negative stderr":  func(c *proc.StreamCommand) { c.StderrKeep = -1 },
		"excessive stderr": func(c *proc.StreamCommand) { c.StderrKeep = 16<<20 + 1 },
	} {
		c := with(change)
		if _, err := proc.Stream(t.Context(), c); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	missing := ok
	missing.Program = "/not/started"
	if _, err := proc.Stream(t.Context(), missing); err == nil {
		t.Error("a missing program was accepted")
	}
}

func TestStreamEnvironmentEntriesAreExactAndWellFormed(t *testing.T) {
	base := validStreamCommand(t)
	for _, entry := range []string{
		"", "NOVALUE", "=empty", "9STARTS_WITH_DIGIT=x", "HAS-DASH=x", "HAS SPACE=x", "NUL=value\x00x", "NUL\x00KEY=value",
	} {
		c := base
		c.Env = []string{entry}
		if _, err := proc.Stream(t.Context(), c); !errors.Is(err, proc.ErrStreamEnv) {
			t.Errorf("entry %q: got %v, want ErrStreamEnv", entry, err)
		}
	}
	c := base
	c.Env = []string{"GIT_ALLOW_PROTOCOL=", "GIT_ALLOW_PROTOCOL=git"}
	if _, err := proc.Stream(t.Context(), c); !errors.Is(err, proc.ErrStreamEnv) {
		t.Fatalf("a duplicate key: got %v, want ErrStreamEnv", err)
	}
}

func TestStreamShellCheckFollowsSymbolicLinks(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	interpreter := filepath.Join(dir, "python3")
	if err := os.Symlink(self, interpreter); err != nil {
		t.Fatal(err)
	}
	// The original basename is checked without needing a platform's Python installation.
	c := validStreamCommand(t)
	c.Program, c.Args = interpreter, []string{"-c", "text"}
	if _, err := proc.Stream(t.Context(), c); !errors.Is(err, proc.ErrShell) {
		t.Fatalf("an interpreter under an eval flag: got %v, want ErrShell", err)
	}
	// The resolved basename is checked too, so an innocuous alias cannot hide a shell's real name.
	alias := filepath.Join(dir, "harmless-name")
	if err := os.Symlink(testlib.NeedTool(t, "sh"), alias); err != nil {
		t.Fatal(err)
	}
	c.Program = alias
	if _, err := proc.Stream(t.Context(), c); !errors.Is(err, proc.ErrShell) {
		t.Fatalf("a symbolic link to an interpreter: got %v, want ErrShell", err)
	}
}
