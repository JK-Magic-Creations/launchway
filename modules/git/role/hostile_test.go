package role

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// plant writes a script that leaves a marker file when it runs.
func plant(t *testing.T, path, marker string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho ran > "+marker+"\nexit 0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(path, info.Mode().Perm()|0o100); err != nil { // a hook must be executable
		t.Fatal(err)
	}
}

func TestTheHooksAndConfigurationOfARepositoryNeverRunOrApply(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true, writers: people("alice")})
	dir, err := h.storage.path(org, repo)
	if err != nil {
		t.Fatal(err)
	}
	marks := t.TempDir()
	// Every hook Git has for a server, in the repository's own hooks directory...
	for _, hook := range []string{"pre-receive", "update", "post-receive", "post-update", "pre-push", "reference-transaction",
		"push-to-checkout", "proc-receive", "pre-auto-gc", "post-commit", "fsmonitor-watchman"} {
		plant(t, filepath.Join(dir, "hooks", hook), filepath.Join(marks, "hook-"+hook))
	}
	// ...and again behind a core.hooksPath that the repository's own configuration names, with the programs its configuration can
	// name: a hook path, a pack-objects hook, a file-system monitor, a signature program and a transport command.
	plant(t, filepath.Join(marks, "path", "pre-receive"), filepath.Join(marks, "path-pre-receive"))
	plant(t, filepath.Join(marks, "path", "post-receive"), filepath.Join(marks, "path-post-receive"))
	plant(t, filepath.Join(marks, "path", "reference-transaction"), filepath.Join(marks, "path-reference-transaction"))
	for _, p := range []string{"pack-objects-hook", "fsmonitor", "gpg", "ssh", "askpass", "credential", "alternate-refs"} {
		plant(t, filepath.Join(marks, "prog", p), filepath.Join(marks, "prog-"+p))
	}
	hostile := "\n[core]\n\thooksPath = " + filepath.Join(marks, "path") + "\n\tfsmonitor = " + filepath.Join(marks, "prog", "fsmonitor") +
		"\n\tsshCommand = " + filepath.Join(marks, "prog", "ssh") + "\n\taskPass = " + filepath.Join(marks, "prog", "askpass") +
		"\n\talternateRefsCommand = " + filepath.Join(marks, "prog", "alternate-refs") +
		"\n[uploadpack]\n\tpackObjectsHook = " + filepath.Join(marks, "prog", "pack-objects-hook") +
		"\n[gpg]\n\tprogram = " + filepath.Join(marks, "prog", "gpg") +
		"\n[credential]\n\thelper = " + filepath.Join(marks, "prog", "credential") +
		"\n[receive]\n\tautogc = true\n\tfsckObjects = false\n\tadvertisePushOptions = true\n\tcertNonceSeed = seed\n" +
		"[gc]\n\tauto = 1\n\tautoPackLimit = 1\n[transfer]\n\tunpackLimit = 1\n[receive]\n\tunpackLimit = 1\n"
	f, err := os.OpenFile(filepath.Clean(filepath.Join(dir, "config")), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteString(hostile); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}

	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "a", "a", "one")
	alice.commit(work, "b", "b", "two")
	out, err := alice.run(work, "push", "origin", "main")
	if err != nil {
		t.Fatalf("a push to a repository with a hostile configuration failed: %v\n%s", err, out)
	}
	if strings.Contains(out, "push-options") {
		t.Fatalf("the repository's own setting advertised push options:\n%s", out)
	}
	anon := h.client("")
	copyDir := t.TempDir()
	anon.must(copyDir, "clone", "--quiet", "--filter=blob:none", h.url(org, repo), "copy")
	anon.must(copyDir, "clone", "--quiet", h.url(org, repo), "full")

	entries, err := os.ReadDir(marks)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "hook-") || strings.HasPrefix(e.Name(), "path-") || strings.HasPrefix(e.Name(), "prog-") {
			t.Errorf("%s ran: something the repository holds was run by the server", e.Name())
		}
	}
	// Nothing runs after a push, either: no automatic maintenance left a pack or a lock behind that was not asked for.
	if _, err = os.Stat(filepath.Join(dir, "gc.pid")); err == nil {
		t.Error("a push started garbage collection")
	}
}

func TestGitIsGivenAFixedEnvironmentAndFixedSettingsAndNothingOfTheServersOwn(t *testing.T) {
	// Variables of the test process that would change Git's behavior if they were passed on.
	for k, v := range map[string]string{
		"GIT_EXTERNAL_DIFF": "/bin/false", "GIT_EXEC_PATH": "/nonexistent", "GIT_TRACE": "/nonexistent/trace", "GIT_PAGER": "/bin/false",
		"GIT_SSH_COMMAND": "/bin/false", "GIT_ASKPASS": "/bin/echo", "GIT_TEMPLATE_DIR": "/nonexistent", "GIT_DIR": "/nonexistent",
		"GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "core.hooksPath", "GIT_CONFIG_VALUE_0": "/nonexistent", "HTTP_PROXY": "http://127.0.0.1:1",
		"GIT_PROTOCOL": "version=2:evil=1", "PAGER": "/bin/false", "EDITOR": "/bin/false", "LD_PRELOAD": "/nonexistent.so",
	} {
		t.Setenv(k, v)
	}
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true, writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "a", "a", "one")
	alice.must(work, "push", "--quiet", "origin", "main")
	h.client("").must(t.TempDir(), "clone", "--quiet", h.url(org, repo), "x")

	runs := h.runner.processes()
	if len(runs) < 4 {
		t.Fatalf("only %d processes were run", len(runs))
	}
	var sawProtocol bool
	for _, p := range runs {
		sawProtocol = checkGitProcess(t, p, h.git, org.String()) || sawProtocol
	}
	if !sawProtocol {
		t.Error("no process was given the protocol version the client asked for")
	}
}

// checkGitProcess checks one process the server ran against what Git may be given, and says whether it was given a protocol version.
func checkGitProcess(t *testing.T, p Process, git, org string) bool {
	t.Helper()
	allowed := []string{"PATH", "HOME", "XDG_CONFIG_HOME", "TMPDIR", "TZ", "LC_ALL", "GIT_CONFIG_NOSYSTEM", "GIT_CONFIG_SYSTEM", "GIT_CONFIG_GLOBAL",
		"GIT_TERMINAL_PROMPT", "GIT_ASKPASS", "GIT_PAGER", "GIT_OPTIONAL_LOCKS", "GIT_NO_REPLACE_OBJECTS", "GIT_CEILING_DIRECTORIES", "GIT_PROTOCOL"}
	if !filepath.IsAbs(p.Path) || p.Path != git {
		t.Errorf("git was started as %q, want the configured absolute path %q", p.Path, git)
	}
	seen := map[string]string{}
	for _, kv := range p.Env {
		k, v, _ := strings.Cut(kv, "=")
		if !slices.Contains(allowed, k) {
			t.Errorf("a variable the server does not set was passed to git: %s", k)
		}
		if _, dup := seen[k]; dup {
			t.Errorf("%s is set twice", k)
		}
		seen[k] = v
	}
	if v, ok := seen["GIT_PROTOCOL"]; ok && v != "version=2" {
		t.Errorf("GIT_PROTOCOL is %q, want a client's version=2 and nothing else", v)
	}
	for k, want := range map[string]string{"GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_TERMINAL_PROMPT": "0", "GIT_ASKPASS": "/bin/false", "GIT_PAGER": "cat"} {
		if seen[k] != want {
			t.Errorf("%s is %q, want %q", k, seen[k], want)
		}
	}
	for _, pin := range []string{"core.hooksPath=/dev/null", "core.fsmonitor=false", "receive.autogc=false", "gc.auto=0", "receive.fsckObjects=true",
		"uploadpack.allowAnySHA1InWant=false", "gpg.program=/bin/false", "core.alternateRefsCommand=/bin/true"} {
		if !slices.Contains(p.Args, pin) {
			t.Errorf("%v lacks the setting %s on its command line", p.Args, pin)
		}
	}
	// The settings come first, each as -c <setting>, before the subcommand: nothing a caller wrote is among them.
	for i := 0; i+1 < len(p.Args) && p.Args[i] == "-c"; i += 2 {
		if strings.Contains(p.Args[i+1], org) {
			t.Errorf("a setting names the Organization: %s", p.Args[i+1])
		}
	}
	_, hasProtocol := seen["GIT_PROTOCOL"]
	return hasProtocol
}

func TestTheProtocolHeaderPassesOnOnlyAVersionNumber(t *testing.T) {
	for _, tc := range []struct {
		in, want string
		ok       bool
	}{
		{"", "", true},
		{"version=2", "version=2", true},
		{"version=1", "version=1", true},
		{"version=0", "version=0", true},
		{"version=2:object-format=sha1", "version=2", true},
		{"object-format=sha256", "", true},
		{"version=3", "", false},
		{"version=02", "", false},
		{"version=-1", "", false},
		{"version=2:GIT_EXEC_PATH=/tmp", "", false},
		{"version=2;touch x", "", false},
		{"version=2 ", "", false},
		{"version=2\n", "", false},
		{"=2", "", false},
		{"version=", "", false},
		{strings.Repeat("a", 129), "", false},
		{"a=1:b=2:c=3:d=4:e=5:f=6:g=7:h=8:i=9", "", false},
	} {
		got, err := checkProtocol(tc.in)
		if (err == nil) != tc.ok || got != tc.want {
			t.Errorf("checkProtocol(%q) = %q, %v; want %q, ok=%v", tc.in, got, err, tc.want, tc.ok)
		}
	}
}
