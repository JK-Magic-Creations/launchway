package role

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// versionRunner answers the question for the version with a text, and refuses everything else.
type versionRunner struct{ out string }

func (r versionRunner) Run(_ context.Context, p Process) error {
	if len(p.Args) == 0 || p.Args[len(p.Args)-1] != "version" {
		return errors.New("only the version is asked for")
	}
	_, err := p.Stdout.Write([]byte(r.out))
	return err
}

func TestAGitOlderThanTheMinimumIsRefusedWhenTheStorageIsOpened(t *testing.T) {
	gitPath := "/usr/bin/git"
	for out, want := range map[string]string{
		"git version 2.54.0\n":                 "refused",
		"git version 2.55.0\n":                 "refused",
		"git version 2.50.2\n":                 "refused",
		"git version 1.9.9\n":                  "refused",
		"git version 2.55.1\n":                 "2.55.1",
		"git version 2.56.1\n":                 "2.56.1",
		"git version 2.56.1-1\n":               "2.56.1", // a Debian package revision
		"git version 2.56.1-1.fc45\n":          "2.56.1", // a Fedora package revision
		"git version 2.56.1 (Apple Git-155)\n": "2.56.1",
		"git version 2.56.1.windows.1\n":       "refused",
		"git version 2.100.0\n":                "2.100.0",
		"git version 3.0.0-rc1\n":              "refused", // a release candidate is not a release the server runs
		"git version 2.56.1rc1\n":              "refused",
		"git version 2.56.1-rc1\n":             "refused",
		"git version 2.56.1.rc1\n":             "refused",
		"git version 2.56.1.g0123abcdef\n":     "refused", // git describe output is not a release
		"git version 2.56.1-dirty\n":           "refused",
		"git version 2.56.1-1-g0123abcdef\n":   "refused",
		"git version 2.56.1-1.fc45 extra\n":    "refused",
		"git version 3.0.0\n":                  "3.0.0",
		"git version 2.56\n":                   "refused",
		"git version 2.56.1.0\n":               "refused",
		"something else entirely\n":            "refused",
		"":                                     "refused",
		"git version 2.x.1\n":                  "refused",
		"git version 2.56.1 (Apple Git)\n":     "refused",
	} {
		s, err := NewStorage(t.Context(), storageRoot(t), gitPath, versionRunner{out: out})
		if want == "refused" {
			if !errors.Is(err, ErrGitVersion) {
				t.Errorf("%q: opened the storage (%v), want ErrGitVersion", out, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v, want version %q", out, err, want)
			continue
		}
		if s.GitVersion() != want {
			t.Errorf("%q: version %q, want %q", out, s.GitVersion(), want)
		}
	}
}

func TestTheStorageRecordsTheVersionOfTheGitItRuns(t *testing.T) {
	s := newStorage(t)
	if v, ok := parseGitVersion("git version " + s.GitVersion()); !ok || v.before(minVersion()) {
		t.Fatalf("the recorded version %q is not one the server may run", s.GitVersion())
	}
}

func TestEverySubcommandTheServerRunsWorksWhereBareRepositoriesMustBeNamed(t *testing.T) {
	// Git 3.0 will not find a bare repository it was not told of; the server runs under that default already (safe.bareRepository).
	s := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	p := mustPath(t, s, org, repo)
	run := func(c gitCommand) (string, error) {
		var out, errOut bytes.Buffer
		err := s.run(t.Context(), c, &out, &errOut)
		return out.String() + errOut.String(), err
	}
	for _, req := range []request{{service: uploadPack, advertise: true}, {service: receivePack, advertise: true}} {
		if out, err := run(command(req, p, "", 0)); err != nil || !strings.Contains(out, "capabilities") {
			t.Errorf("%s: %v\n%s", req.service, err, out)
		}
	}
	if out, err := run(gitCommand{gitDir: p, args: []string{"rev-parse", "--git-dir"}}); err != nil || strings.TrimSpace(out) != p {
		t.Errorf("a command given GIT_DIR: %v %q", err, out)
	}
	if out, err := run(gitCommand{repo: p, args: []string{"rev-parse", "--git-dir"}}); err == nil || !strings.Contains(out, "safe.bareRepository") {
		t.Errorf("a command that is only run inside the repository must find none: %v %q", err, out)
	}
}

func TestAnUnknownExtensionStopsGitItselfBecauseTheFormatVersionIsOne(t *testing.T) {
	s := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	p := mustPath(t, s, org, repo)
	appendConfig(t, p, "[extensions]\n\tsomethingFromTheFuture = yes\n")
	var out, errOut bytes.Buffer
	err := s.run(t.Context(), gitCommand{gitDir: p, args: []string{"rev-parse", "--git-dir"}}, &out, &errOut)
	if err == nil || !strings.Contains(errOut.String(), "extension") {
		t.Fatalf("Git read a repository with an extension it does not know: %v %q", err, errOut.String())
	}
}

// knownHookCandidates are names a Git release has had for a hook event, kept apart from the server's own list so that the list
// is checked against something other than itself. A release that adds an event adds it here, and the test fails until it is pinned.
var knownHookCandidates = []string{"applypatch-msg", "pre-applypatch", "post-applypatch", "pre-commit", "pre-merge-commit",
	"prepare-commit-msg", "commit-msg", "post-commit", "pre-rebase", "post-checkout", "post-merge", "pre-push", "pre-receive", "update",
	"proc-receive", "post-receive", "post-update", "reference-transaction", "push-to-checkout", "pre-auto-gc", "post-rewrite",
	"sendemail-validate", "fsmonitor-watchman", "post-index-change", "receive-report", "p4-changelist", "p4-prepare-changelist",
	"p4-post-changelist", "p4-pre-submit", "post-submodule-update", "pre-merge", "pre-fetch", "post-fetch", "pre-clone", "post-clone"}

func TestEveryHookEventTheGitProgramKnowsIsSwitchedOff(t *testing.T) {
	s := newStorage(t)
	for _, name := range knownHookCandidates {
		var out, errOut bytes.Buffer
		// A name Git does not know is refused by "git hook list" unless it is told to allow unknown names.
		known := s.run(t.Context(), gitCommand{repo: s.root, args: []string{"hook", "list", name}}, &out, &errOut) == nil ||
			!strings.Contains(errOut.String(), "unknown hook event")
		if known && !contains(hookEvents(), name) {
			t.Errorf("the Git program knows the hook event %q and the server does not switch it off", name)
		}
	}
}

func TestAHookDefinedInConfigurationNeverRunsForAnyEventUnderThePinnedSettings(t *testing.T) {
	s := newStorage(t)
	for _, event := range hookEvents() {
		org, repo := newID(t), newID(t)
		if err := s.Create(t.Context(), org, repo, "main"); err != nil {
			t.Fatal(err)
		}
		dir := mustPath(t, s, org, repo)
		marks := t.TempDir()
		plant(t, filepath.Join(marks, "hook"), filepath.Join(marks, "ran"))
		appendConfig(t, dir, "\n[hook \"marker\"]\n\tevent = "+event+"\n\tcommand = "+filepath.Join(marks, "hook")+"\n")
		args := []string{"hook", "run", "--allow-unknown-hook-name", "--ignore-missing", event}
		runWith := func(p Process) {
			t.Helper()
			var errOut bytes.Buffer
			p.Stdout, p.Stderr = &errOut, &errOut
			if err := (execRunner{binary: s.git.binary}).Run(t.Context(), p); err != nil {
				t.Fatalf("%s: %v\n%s", event, err, errOut.String())
			}
		}
		// Without the settings the hook runs, which shows the event fires here and the marker works...
		control := s.git.process(gitCommand{gitDir: dir, args: args}, nil, nil, nil)
		control.Args = args
		runWith(control)
		if _, err := os.Stat(filepath.Join(marks, "ran")); err != nil {
			t.Fatalf("%s: the control did not run the configured hook, so the test proves nothing: %v", event, err)
		}
		if err := os.Remove(filepath.Join(marks, "ran")); err != nil {
			t.Fatal(err)
		}
		// ...and under the server's settings it does not.
		runWith(s.git.process(gitCommand{gitDir: dir, args: args}, nil, nil, nil))
		if _, err := os.Stat(filepath.Join(marks, "ran")); err == nil {
			t.Errorf("%s: a hook defined in the repository's configuration ran under the server's settings", event)
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
