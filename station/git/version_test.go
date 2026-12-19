package git

import (
	"context"
	"errors"
	"slices"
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

// TestTheClientAgreesWithTheRealGitAboutTheMinimum: on any machine, New accepts the git there when it is at least the minimum and refuses
// it with ErrGitVersion when it is older. The test fails when there is no git.
func TestTheClientAgreesWithTheRealGitAboutTheMinimum(t *testing.T) {
	program := testGit
	var out, errOut capture
	out.limit, errOut.limit = maxStderr, maxStderr
	if err := (execRunner{}).Run(context.Background(), Command{
		Program: program, Args: []string{"version"}, Env: testEnv(t), Dir: t.TempDir(), Stdout: &out, Stderr: &errOut, Timeout: localTimeout,
	}); err != nil {
		t.Fatalf("git version: %v", err)
	}
	got, ok := parseVersion(out.buf.String())
	if !ok {
		t.Fatalf("the version of this git is not readable: %q", out.buf.String())
	}
	least := MinVersion()
	_, err := New(context.Background(), Config{Runner: execRunner{}, Program: program, Scratch: t.TempDir()})
	if slices.Compare(got[:], least[:]) >= 0 {
		if err != nil {
			t.Fatalf("git %v is at least %v and is accepted: %v", got, least, err)
		}
		return
	}
	if !errors.Is(err, ErrGitVersion) {
		t.Fatalf("git %v is older than %v and is refused with ErrGitVersion: %v", got, least, err)
	}
}
