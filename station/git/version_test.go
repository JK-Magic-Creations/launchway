package git

import (
	"context"
	"errors"
	"testing"
)

// versionRunner answers `git version` with text, or fails.
func versionRunner(text string, fail error) Runner {
	return scripted(func(c Command) error {
		if fail != nil {
			return fail
		}
		_, err := c.Stdout.Write([]byte(text))
		return err
	})
}

func TestTheClientRefusesAGitOlderThanTheMinimum(t *testing.T) {
	cases := []struct {
		name string
		out  string
		fail error
		ok   bool
	}{
		{"the minimum", "git version 2.55.1\n", nil, true},
		{"newer patch", "git version 2.55.2\n", nil, true},
		{"newer minor", "git version 2.56.0\n", nil, true},
		{"newer major", "git version 3.0.0\n", nil, true},
		{"a suffix", "git version 2.56.1.windows.1\n", nil, true},
		{"a vendor note", "git version 2.56.1 (Apple Git-154)\n", nil, true},
		{"one patch below", "git version 2.55.0\n", nil, false},
		{"git 2.34", "git version 2.34.1\n", nil, false},
		{"git 1.x", "git version 1.9.9\n", nil, false},
		{"two numbers below", "git version 2.54\n", nil, false},
		{"not a version", "hello\n", nil, false},
		{"no output", "", nil, false},
		{"git fails", "", errors.New("exit status 127"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := New(context.Background(), Config{Runner: versionRunner(tc.out, tc.fail), Program: testGit, Scratch: t.TempDir()})
			if tc.ok && err != nil {
				t.Fatalf("a git of this version is accepted: %v", err)
			}
			if !tc.ok && !errors.Is(err, ErrGitVersion) {
				t.Fatalf("a git of this version is refused with ErrGitVersion: %v", err)
			}
		})
	}
}

func TestTheVersionIsCheckedWithGitsOwnEnvironment(t *testing.T) {
	var got Command
	r := scripted(func(c Command) error {
		got = c
		_, err := c.Stdout.Write([]byte(fakeVersion))
		return err
	})
	if _, err := New(context.Background(), Config{Runner: r, Program: testGit, Scratch: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if len(got.Args) != 1 || got.Args[0] != "version" || got.Program != testGit {
		t.Fatalf("the check runs git version: %v", got.Args)
	}
	for _, kv := range got.Env {
		if kv == "GIT_CONFIG_NOSYSTEM=1" {
			return
		}
	}
	t.Fatal("the check runs without the system configuration")
}

func TestTheRealGitMeetsTheMinimum(t *testing.T) {
	if _, err := New(context.Background(), Config{Runner: execRunner{}, Program: testGit, Scratch: t.TempDir()}); err != nil {
		t.Fatalf("the git on this machine is accepted: %v", err)
	}
}
