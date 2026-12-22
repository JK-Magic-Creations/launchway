package role

import (
	"errors"
	"os"
	"os/exec"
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
	executable(t, path)
}

// executable lets the owner run a file: a hook must be executable.
func executable(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(path, info.Mode().Perm()|0o100); err != nil {
		t.Fatal(err)
	}
}

// hostileConfig is configuration that names a program to run, or relaxes a check, or sends Git elsewhere: every kind of setting a
// repository's own configuration can use against the server that runs Git on it. The programs are the markers in marks.
func hostileConfig(marks string) string {
	prog := func(name string) string { return filepath.Join(marks, "prog", name) }
	return "\n[core]\n\thooksPath = " + filepath.Join(marks, "path") + "\n\tfsmonitor = " + prog("fsmonitor") +
		"\n\tsshCommand = " + prog("ssh") + "\n\taskPass = " + prog("askpass") + "\n\talternateRefsCommand = " + prog("alternate-refs") +
		// A configured hook, which core.hooksPath does not turn off.
		"\n[hook \"mark\"]\n\tevent = pre-receive\n\tevent = update\n\tevent = post-receive\n\tevent = reference-transaction\n\tcommand = " +
		prog("configured-hook") +
		"\n[uploadpack]\n\tpackObjectsHook = " + prog("pack-objects-hook") +
		"\n[gpg]\n\tprogram = " + prog("gpg") +
		"\n[credential]\n\thelper = " + prog("credential") +
		"\n[receive]\n\tautogc = true\n\tfsckObjects = false\n\tadvertisePushOptions = true\n\tcertNonceSeed = seed\n\tunpackLimit = 1\n" +
		"[gc]\n\tauto = 1\n\tautoPackLimit = 1\n[transfer]\n\tunpackLimit = 1\n"
}

// plantMarkers puts a script that leaves a marker where each of the things hostileConfig names, and every hook Git has for a
// server, in the repository's hooks directory, would find one.
func plantMarkers(t *testing.T, dir, marks string) {
	t.Helper()
	for _, hook := range []string{"pre-receive", "update", "post-receive", "post-update", "pre-push", "reference-transaction",
		"push-to-checkout", "proc-receive", "pre-auto-gc", "post-commit", "fsmonitor-watchman"} {
		plant(t, filepath.Join(dir, "hooks", hook), filepath.Join(marks, "hook-"+hook))
	}
	for _, hook := range []string{"pre-receive", "post-receive", "reference-transaction"} {
		plant(t, filepath.Join(marks, "path", hook), filepath.Join(marks, "path-"+hook))
	}
	for _, p := range []string{"pack-objects-hook", "fsmonitor", "gpg", "ssh", "askpass", "credential", "alternate-refs", "configured-hook"} {
		plant(t, filepath.Join(marks, "prog", p), filepath.Join(marks, "prog-"+p))
	}
}

// appendConfig adds text to a repository's configuration file.
func appendConfig(t *testing.T, dir, text string) {
	t.Helper()
	f, err := os.OpenFile(filepath.Clean(filepath.Join(dir, "config")), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteString(text); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
}

// ranMarkers lists the markers that were left.
func ranMarkers(t *testing.T, marks string) []string {
	t.Helper()
	entries, err := os.ReadDir(marks)
	if err != nil {
		t.Fatal(err)
	}
	var ran []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "hook-") || strings.HasPrefix(e.Name(), "path-") || strings.HasPrefix(e.Name(), "prog-") {
			ran = append(ran, e.Name())
		}
	}
	return ran
}

func TestARepositoryWhoseConfigurationIsNotTheOneTheServerWroteIsNotServedAndNothingRuns(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true, writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "a", "a", "one")
	alice.must(work, "push", "--quiet", "origin", "main") // while it is as the server made it, it is served

	dir := mustPath(t, h.storage, org, repo)
	marks := t.TempDir()
	plantMarkers(t, dir, marks)
	appendConfig(t, dir, hostileConfig(marks))

	alice.commit(work, "b", "b", "two")
	out, err := alice.run(work, "push", "origin", "main")
	if err == nil || !strings.Contains(out, "cannot be served") {
		t.Fatalf("a push to a repository with a hostile configuration was served: %v\n%s", err, out)
	}
	for _, args := range [][]string{{"clone", "--quiet", h.url(org, repo), "full"}, {"clone", "--quiet", "--filter=blob:none", h.url(org, repo), "partial"}} {
		if out, err = h.client("").run(t.TempDir(), args...); err == nil {
			t.Fatalf("git %v of a repository with a hostile configuration was served:\n%s", args, out)
		}
	}
	if ran := ranMarkers(t, marks); len(ran) > 0 {
		t.Errorf("%v ran: something the repository holds was run by the server", ran)
	}
	if _, err = os.Stat(filepath.Join(dir, "gc.pid")); err == nil {
		t.Error("a push started garbage collection")
	}
	if got := h.rec.received(); len(got) != 1 {
		t.Errorf("the push that was refused was reported: %d notices", len(got))
	}
}

func TestEachKindOfRepositoryConfigurationThatCouldWeakenGitIsRefused(t *testing.T) {
	for why, text := range map[string]string{
		"a configured hook":                 "[hook \"x\"]\n\tevent = pre-receive\n\tcommand = /bin/true\n",
		"hooks disabled by the repository":  "[hook \"pre-receive\"]\n\tenabled = true\n",
		"an include":                        "[include]\n\tpath = /etc/hostname\n",
		"a conditional include":             "[includeIf \"gitdir:/\"]\n\tpath = /etc/hostname\n",
		"worktree configuration":            "[extensions]\n\tworktreeConfig = true\n",
		"a promisor remote":                 "[remote \"origin\"]\n\turl = http://127.0.0.1:1/x.git\n\tpromisor = true\n\tpartialclonefilter = blob:none\n",
		"the partial clone extension":       "[extensions]\n\tpartialClone = origin\n",
		"routing of updates to a program":   "[receive]\n\tprocReceiveRefs = refs/heads\n",
		"an exception to the fsck checks":   "[receive \"fsck\"]\n\tzeroPaddedDate = ignore\n",
		"a skip list for the fsck checks":   "[receive \"fsck\"]\n\tskipList = /dev/null\n",
		"an fsck level":                     "[fsck]\n\tbadTimezone = ignore\n",
		"checks switched off for transfers": "[transfer]\n\tfsckObjects = false\n",
		"packfile URIs":                     "[uploadpack]\n\tblobPackfileUri = 0000000000000000000000000000000000000000 0000000000000000000000000000000000000000 https://example.test/p\n",
		"every filter allowed":              "[uploadpackfilter]\n\tallow = true\n",
		"a reference in a want":             "[uploadpack]\n\tallowRefInWant = true\n",
		"a hooks path":                      "[core]\n\thooksPath = /tmp\n",
		"a mismatched object format":        "[extensions]\n\tobjectFormat = sha256\n",
		"a trailing blank line":             "\n",
		"a command run for repacking":       "[gc]\n\trecentObjectsHook = /bin/true\n",
		"a merge driver":                    "[merge \"x\"]\n\tdriver = /bin/true\n",
		"an external diff":                  "[diff]\n\texternal = /bin/true\n",
		"a filter":                          "[filter \"x\"]\n\tclean = /bin/true\n",
		"an extension from the future":      "[extensions]\n\tsomethingFromTheFuture = yes\n",
		"a section from the future":         "[somethingnew]\n\tkey = value\n",
		"a URL rewrite":                     "[url \"http://127.0.0.1:1/\"]\n\tinsteadOf = http://example.test/\n",
		"a helper program for sign-in":      "[credential]\n\thelper = /bin/true\n",
		"a proxy command":                   "[core]\n\tgitProxy = /bin/true\n",
		"advertised bundle URIs":            "[uploadpack]\n\tadvertiseBundleURIs = true\n",
		"a trusted lazy fetch":              "[uploadpack]\n\tlazyFetchTrusted = true\n",
		"a packed objects hook":             "[uploadpack]\n\tpackObjectsHook = /bin/true\n",
		"an alternate refs command":         "[core]\n\talternateRefsCommand = /bin/true\n",
	} {
		s := newStorage(t)
		org, repo := newID(t), newID(t)
		if err := s.Create(t.Context(), org, repo, "main"); err != nil {
			t.Fatal(err)
		}
		appendConfig(t, mustPath(t, s, org, repo), text)
		if _, err := s.Exists(org, repo); !errors.Is(err, ErrUnsafe) {
			t.Errorf("%s: a repository with that configuration gave %v, want ErrUnsafe", why, err)
		}
	}
}

func TestThePinnedSettingsAloneStopConfiguredHooksAndProgramsEvenIfTheConfigurationWereServed(t *testing.T) {
	// The check of the configuration is the first defense; this is the second. Git is run here with exactly the settings the server
	// gives it, on a repository whose configuration is hostile, bypassing the check, as a local transport of a client's push and
	// clone: nothing named by the configuration may run, and a push still works.
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true, writers: people("alice")})
	dir := mustPath(t, h.storage, org, repo)
	marks := t.TempDir()
	plantMarkers(t, dir, marks)
	appendConfig(t, dir, hostileConfig(marks))

	wrapper := func(sub string) string {
		return h.gitWrapper(t, gitCommand{repo: dir, args: []string{sub}, maxInput: 1 << 30}, filepath.Join(t.TempDir(), sub))
	}
	alice := h.client("alice")
	work := t.TempDir()
	alice.must(work, "init", "--quiet", "--initial-branch=main")
	alice.commit(work, "a", "a", "one")
	alice.commit(work, "b", "b", "two")
	if out, err := alice.run(work, "push", "--receive-pack="+wrapper("receive-pack"), dir, "main"); err != nil {
		t.Fatalf("a push under the pinned settings failed: %v\n%s", err, out)
	}
	alice.must(t.TempDir(), "clone", "--quiet", "--upload-pack="+wrapper("upload-pack"), "file://"+dir, "full")
	alice.must(t.TempDir(), "clone", "--quiet", "--filter=blob:none", "--upload-pack="+wrapper("upload-pack"), "file://"+dir, "partial")
	if ran := ranMarkers(t, marks); len(ran) > 0 {
		t.Errorf("%v ran under the pinned settings", ran)
	}
}

// gitWrapper writes a script that runs the Git the server runs, with the environment and settings the server gives it, in place of
// the program a client starts on the other end of a local transport. The repository is the one the client names.
func (h *harness) gitWrapper(t *testing.T, c gitCommand, path string) string {
	t.Helper()
	p := h.storage.git.process(c, nil, nil, nil)
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	// The shell that runs the wrapper has the client's pinned PATH, which is Git's own directory (the server's environment);
	// env need not be in it, so it is named by the path it has on this host.
	env, err := exec.LookPath("env")
	if err != nil {
		t.Fatalf("a push under the pinned settings needs env: %v", err)
	}
	var b strings.Builder
	b.WriteString("#!/bin/sh\nexec " + quote(env) + " -i")
	for _, kv := range p.Env {
		b.WriteString(" " + quote(kv))
	}
	b.WriteString(" " + quote(p.Path))
	// The arguments end with the subcommand the command names; the repository comes from the client.
	for _, a := range p.Args {
		b.WriteString(" " + quote(a))
	}
	b.WriteString(` "$@"` + "\n")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	executable(t, path)
	return path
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
		"GIT_TERMINAL_PROMPT", "GIT_ASKPASS", "GIT_PAGER", "GIT_OPTIONAL_LOCKS", "GIT_NO_REPLACE_OBJECTS", "GIT_CEILING_DIRECTORIES", "GIT_PROTOCOL", "GIT_NO_LAZY_FETCH", "GIT_ALLOW_PROTOCOL"}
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
	for k, want := range map[string]string{"GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_TERMINAL_PROMPT": "0", "GIT_ASKPASS": "/bin/false", "GIT_PAGER": "cat", "GIT_NO_LAZY_FETCH": "1", "GIT_ALLOW_PROTOCOL": ""} {
		if seen[k] != want {
			t.Errorf("%s is %q, want %q", k, seen[k], want)
		}
	}
	for _, pin := range []string{"core.hooksPath=/dev/null", "core.fsmonitor=false", "receive.autogc=false", "gc.auto=0", "receive.fsckObjects=true",
		"transfer.fsckObjects=true", "uploadpack.allowAnySHA1InWant=false", "gpg.program=/bin/false", "core.alternateRefsCommand=/bin/true", "core.warnAmbiguousRefs=false",
		"hook.pre-receive.enabled=false", "hook.update.enabled=false", "hook.post-receive.enabled=false", "hook.reference-transaction.enabled=false",
		"hook.proc-receive.enabled=false", "uploadpackfilter.allow=false", "uploadpackfilter.blob:none.allow=true", "uploadpack.allowRefInWant=false"} {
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
