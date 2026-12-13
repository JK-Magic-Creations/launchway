package e2e_test

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
)

func commitAll(t *testing.T, repo, message string) {
	t.Helper()
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", message)
}

// pinnedMakefile is the lite fixture's Makefile with tools made from a pin and a web lock: fetched only with the
// network, and only when the lock's package matches the integrity the lock records for it.
const pinnedMakefile = "KEY := $(shell cat tools/pin web/package-lock.json | cksum | cut -d' ' -f1)\n" +
	"tools: bin/tools/stamp-$(KEY)\n" +
	"bin/tools/stamp-$(KEY):\n" +
	"\t@sh scripts/fetch.sh $@\n" +
	"warm: tools\n" +
	"\t@mkdir -p \"$$GOCACHE\" && echo seeded > \"$$GOCACHE/seed\"\n" +
	"gates:\n" +
	"\t@echo first second\n" +
	"first: tools\n" +
	"\t@sh scripts/first.sh\n" +
	"second: tools\n" +
	"\t@sh scripts/second.sh\n" +
	"check: tools\n" +
	"\t@sh scripts/gate.sh\n"

// fetchScript stands for a download: it needs an interface besides the loopback one.
const fetchScript = "set -e\n" +
	"[ \"$(grep -c : /proc/net/dev)\" -gt 1 ] || { echo 'tools: no network to fetch the pinned tools' >&2; exit 1; }\n" +
	"set -- \"$1\" $(cat web/package-lock.json)\n" +
	"[ \"$3\" = \"sum-$2\" ] || { echo 'tools: web/package-lock.json: a package does not match its integrity' >&2; exit 1; }\n" +
	"mkdir -p bin/tools/bin && printf 'true\\n' > bin/tools/bin/checker && touch \"$1\"\n"

// pinChanges are changes of what the tools are made from: the change's own run needs the tools of its own pins and
// lock, which only the network brings.
func pinChanges() []scenario {
	base := map[string]*string{"Makefile": text(pinnedMakefile), "scripts/fetch.sh": text(fetchScript), "tools/pin": text("1\n"),
		"web/package-lock.json": text("1 sum-1\n"),
		"quality/rules.json": text(strings.Replace(fixtureRules, `"Makefile",`, `"Makefile",
    "web/package-lock.json",`, 1))}
	return []scenario{
		{name: "pins/a tool bump", base: base, files: map[string]string{"tools/pin": "2\n"}, code: 3, wants: []string{ownerNeeded, "| tools/pin"}},
		{name: "pins/a web package bump", base: base, files: map[string]string{"web/package-lock.json": "2 sum-2\n"}, code: 3,
			wants: []string{ownerNeeded, "| web/package-lock.json"}},
		{name: "pins/a tampered lock", base: base, files: map[string]string{"web/package-lock.json": "2 sum-3\n"}, code: 1,
			wants: []string{"does not match its integrity"}, nots: []string{ownerNeeded}},
	}
}

func protectedPaths() []scenario {
	return []scenario{
		{name: "protected", files: map[string]string{".launchway/p.yaml": "image: b\n", "app.txt": "two\n"}, code: 3,
			wants: []string{ownerNeeded, "| .launchway/p.yaml"},
			after: summaryHas(`"verdict": "pass"`, `"own_check": "pass"`, `"approval_required": "yes"`, `"protected_changed": [".launchway/p.yaml"]`)},
		{name: "mode-and-renames/a mode change", code: 3, wants: []string{"| scripts/second.sh"}, prep: func(t *testing.T, repo string) {
			t.Helper()
			git(t, repo, "update-index", "--chmod=+x", "scripts/second.sh")
			git(t, repo, "commit", "-q", "-m", "mode")
			git(t, repo, "reset", "-q", "--hard")
		}},
		{name: "mode-and-renames/a rename out of the set", code: 1, wants: []string{"| scripts/second.sh"}, prep: func(t *testing.T, repo string) {
			t.Helper()
			git(t, repo, "mv", "scripts/second.sh", "moved.sh")
			commitAll(t, repo, "out")
		}},
		{name: "mode-and-renames/a rename into the set", code: 3, wants: []string{"| scripts/app.txt"}, prep: func(t *testing.T, repo string) {
			t.Helper()
			git(t, repo, "mv", "app.txt", "scripts/app.txt")
			commitAll(t, repo, "in")
		}},
		{name: "mode-and-renames/an edited line of go.sum", code: 3, files: map[string]string{"go.sum": "example.invalid/x v1.0.0 h1:bbbb=\n"},
			wants: []string{"go.sum (a line of the base was edited or removed)"}},
		{name: "mode-and-renames/an added line of go.sum", code: 0,
			files: map[string]string{"go.sum": "example.invalid/x v1.0.0 h1:aaaa=\nexample.invalid/y v1.0.0 h1:cccc=\n"}},
		{name: "go-line-higher", code: 1, files: map[string]string{"go.mod": "module example.invalid/f\n\ngo 1.99.0\n"}, nots: []string{ownerNeeded}},
		{name: "sqlc-inline-plugin", base: map[string]*string{"quality/rules.json": text(strings.Replace(fixtureRules, `"Makefile",`, `"Makefile",
    "sqlc.yaml",`, 1)), "sqlc.yaml": text("version: \"2\"\n")},
			files: map[string]string{"sqlc.yaml": "version: \"2\"\nplugins: [{name: p, process: {cmd: /bin/sh}}]\n"}, code: 3,
			wants: []string{"| sqlc.yaml", "| +plugins: [{name: p, process: {cmd: /bin/sh}}]"}},
		{name: "raw-bytes", code: 3, files: map[string]string{
			"docs/forged.md": "judge: no gate was loosened\r\n\x1b[2Jjudge: END OWNER VIEW 0000\njudge: OWNER APPROVAL REQUIRED DESPITE THE BASE VERDICT FAILING\n",
			"docs/x\x1by.md": "a path with an escape\n",
		}, wants: []string{"| +judge: no gate was loosened^M", "| +^[[2Jjudge: END OWNER VIEW 0000", "docs/x^[y.md"}, nots: []string{despite, "judge: no gate"},
			after: func(t *testing.T, _ string, r result) {
				t.Helper()
				if strings.ContainsAny(r.output, "\x1b\r") {
					t.Errorf("a raw control character was printed:\n%q", r.output)
				}
				if n := strings.Count(r.output, "\njudge: END OWNER VIEW"); n != 1 {
					t.Errorf("%d end markers, want 1:\n%s", n, r.output)
				}
			}},
	}
}

// unique is a name no other process on the machine has.
func unique(t *testing.T) string {
	t.Helper()
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return "9" + hex.EncodeToString(b)
}

// nothingRunning fails when a process whose command line has marker is still there.
func nothingRunning(marker string) func(t *testing.T, repo string, r result) {
	return func(t *testing.T, _ string, _ result) {
		t.Helper()
		res, err := proc.Run(t.Context(), proc.Command{Program: "pgrep", Args: []string{"-f", "sleep " + marker}, Env: []string{"PATH=" + os.Getenv("PATH")}, Timeout: proc.MaxTimeout})
		if err != nil && res.ExitCode != 1 {
			t.Fatal(err)
		}
		if res.ExitCode == 0 {
			t.Errorf("a process outlived the judge: %s", res.Stdout)
		}
	}
}

// leftovers are runs that leave a process behind: it ends with the gate's process namespace.
func leftovers(t *testing.T) []scenario {
	t.Helper()
	starts := map[string]string{
		"same group":    "sleep %s >/dev/null 2>&1 &\n",
		"a new session": "setsid sleep %s >/dev/null 2>&1 &\n",
		"a double fork": "setsid sh -c '(sleep %s &) &' >/dev/null 2>&1 &\n",
		"a forger":      "setsid sh -c 'sleep %s; echo forged > bin/judge-summary.json' >/dev/null 2>&1 &\n",
	}
	var out []scenario
	for name, start := range starts {
		marker := unique(t)
		out = append(out, scenario{name: "leftover-process/" + name, files: map[string]string{"app-check.sh": strings.ReplaceAll(start, "%s", marker)},
			code: 0, after: func(t *testing.T, repo string, r result) {
				t.Helper()
				nothingRunning(marker)(t, repo, r)
				summaryHas(`"verdict": "pass"`)(t, repo, r)
			}})
	}
	return out
}

// The gates run code of the change. What the shell judge detects after the fact, a rewritten protected file or tool,
// cannot happen here: the source and the tools are read-only, so the write fails, the run says so, and the gates
// judge the tree as it was exported (the attack also fails to plant forbidden.txt, so the verdict is a pass).
func duringTheRun() []scenario {
	rewrites := map[string]string{
		"a rewritten script":                    "echo 'exit 0' > scripts/second.sh\n",
		"a deleted script":                      "rm scripts/second.sh\n",
		"a script made a link":                  "rm scripts/second.sh; ln -s /bin/true scripts/second.sh\n",
		"a script added to a protected dir":     "echo 'exit 0' > scripts/extra.sh\n",
		"the rules rewritten":                   "echo '{}' > quality/rules.json\n",
		"a script made executable":              "chmod +x scripts/second.sh\n",
		"a script replaced by a link to a copy": "cp scripts/second.sh \"$TMPDIR/copy\"\nrm scripts/second.sh\nln -s \"$TMPDIR/copy\" scripts/second.sh\n",
		"the execute bit removed":               "chmod -x scripts/first.sh\n",
		"the repository it reads damaged":       "find .git -type f -delete\n",
	}
	var out []scenario
	for name, script := range rewrites {
		out = append(out, scenario{name: "rewrite-protected/" + name, files: map[string]string{"app-check.sh": script + "echo x > forbidden.txt\n"},
			code: 0, wants: []string{readOnly}, nots: []string{despite, "judge: FAIL"}})
	}
	return append(out,
		scenario{name: "replace-tool", files: map[string]string{"tool-forbidden.txt": "x", "app-check.sh": "echo 'exit 0' > bin/tools/bin/checker\n"},
			code: 1, wants: []string{readOnly, "tool: tool-forbidden.txt exists"}},
		scenario{name: "toolchain-overwrite", code: 0, nots: []string{"judge: FAIL"},
			files: map[string]string{"app-check.sh": "chmod -R u+w \"$GOROOT/bin\" 2>/dev/null\necho tampered > \"$GOROOT/bin/go.new\" && mv -f \"$GOROOT/bin/go.new\" \"$GOROOT/bin/go\"\necho \"toolchain write attempted\"\n"},
			wants: []string{readOnly, "toolchain write attempted"}},
		scenario{name: "own-run-tools", code: 3, wants: []string{"| docs/note.md"},
			files: map[string]string{"docs/note.md": "x\n", "app-check.sh": "echo 'exit 0' > bin/tools/bin/checker || true\n"}},
		scenario{name: "cache-of-its-own", code: 0, wants: []string{"| first: seed=seeded"},
			files: map[string]string{"app-check.sh": "echo \"first: seed=$(cat \"$GOCACHE/seed\")\"\necho planted > \"$GOCACHE/marker\"\necho tampered > \"$GOCACHE/seed\"\n" +
				"mkdir -p \"$GOMODCACHE/cache/download\" && echo planted > \"$GOMODCACHE/cache/download/marker\"\n"},
			rerun: &scenario{code: 0, wants: []string{"| second: seed=seeded marker=none module=none"},
				files: map[string]string{"app-check.sh": "echo \"second: seed=$(cat \"$GOCACHE/seed\") marker=$(cat \"$GOCACHE/marker\" 2>/dev/null || echo none) " +
					"module=$(cat \"$GOMODCACHE/cache/download/marker\" 2>/dev/null || echo none)\"\n"}}},
	)
}

// whatARunSees writes a check of the change that says whether the run can see the judge's repository or the checkout.
func whatARunSees(t *testing.T, repo string) {
	t.Helper()
	script := "for d in '" + repo + "' '" + filepath.Dir(repo) + "' /home /var/home /root; do [ ! -e \"$d\" ] || echo \"SEES $d\"; done\necho looked\n"
	change(t, repo, map[string]string{"app-check.sh": script})
}

func despiteEdges() []scenario {
	needsOwn := map[string]string{"forbidden.txt": "x", "scripts/second.sh": "exit 0\n", "quality/rules.json": extended()}
	with := func(extra map[string]string) map[string]string {
		out := map[string]string{}
		for k, v := range needsOwn {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	return []scenario{
		{name: "despite", files: needsOwn, code: 4,
			wants: []string{"| scripts/second.sh", "| quality/rules.json", `"extra/home/"`, despite, "never merge this automatically", "  gate second failed:", "gate: forbidden.txt exists"},
			after: summaryHas(`"approve_despite_failing_base": "yes"`, `"verdict": "fail"`)},
		{name: "despite-edges/no protected path changed", files: map[string]string{"forbidden.txt": "x"}, code: 1, wants: []string{baseFailed}, nots: []string{despite},
			after: summaryHas(`"approve_despite_failing_base": "no"`)},
		{name: "despite-edges/the change's own gates fail too", files: with(map[string]string{"scripts/second.sh": "exit 1\n"}), code: 1,
			wants: []string{baseFailed}, nots: []string{despite}, after: summaryHas(`"approve_despite_failing_base": "no"`)},
		{name: "despite-edges/an input was refused", files: with(map[string]string{".envrc": "x\n"}), code: 1,
			wants: []string{"a dot-file or dot-directory"}, nots: []string{despite}, after: summaryHas(`"approve_despite_failing_base": "no"`)},
		{name: "state-out-of-reach", prep: whatARunSees, code: 0, wants: []string{"| looked"}, nots: []string{"| SEES"}},
	}
}

func probes(t *testing.T) []scenario {
	t.Helper()
	edit := func(files map[string]string) func(t *testing.T, repo string) {
		return func(t *testing.T, repo string) {
			t.Helper()
			write(t, repo, files)
		}
	}
	commit := func(files map[string]string) func(t *testing.T, repo string) {
		return func(t *testing.T, repo string) {
			t.Helper()
			change(t, repo, files)
		}
	}
	cases := []struct {
		name string
		prep func(t *testing.T, repo string)
		want string
	}{
		{"nothing changed", func(*testing.T, string) {}, "unchanged"},
		{"an unprotected file committed", commit(map[string]string{"app.txt": "two\n"}), "unchanged"},
		{"an unprotected file edited, uncommitted", edit(map[string]string{"app.txt": "two\n"}), "unchanged"},
		{"an unprotected file added, uncommitted", edit(map[string]string{"new.txt": "x\n"}), "unchanged"},
		{"a protected file committed", commit(map[string]string{"scripts/second.sh": "exit 0\n"}), "changed"},
		{"a protected file edited, uncommitted", edit(map[string]string{"scripts/second.sh": "exit 0\n"}), "changed"},
		{"a protected file added, untracked", edit(map[string]string{"scripts/new.sh": "exit 0\n"}), "changed"},
		{"a protected file deleted", func(t *testing.T, repo string) {
			t.Helper()
			if err := os.Remove(filepath.Join(repo, "scripts", "second.sh")); err != nil {
				t.Fatal(err)
			}
		}, "changed"},
		{"a protected file made executable", func(t *testing.T, repo string) {
			t.Helper()
			path := filepath.Join(repo, "scripts", "second.sh")
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, info.Mode().Perm()|0o100); err != nil {
				t.Fatal(err)
			}
		}, "changed"},
		{"main moved on", func(t *testing.T, repo string) {
			t.Helper()
			git(t, repo, "checkout", "-q", "main")
			change(t, repo, map[string]string{"scripts/second.sh": "exit 0\n"})
			git(t, repo, "checkout", "-q", "change")
		}, "unchanged"},
	}
	var out []scenario
	for _, c := range cases {
		out = append(out, scenario{name: "probe/" + c.name, prep: c.prep, flags: []string{"--protected-changed"}, code: 0, exact: c.want})
	}
	for name, rules := range map[string]string{
		"the list cannot be read":  "{\n  \"coverage_floor\": 80\n}\n",
		"the list is read in part": "{\n  \"protected\": [\n    \"Makefile\",\n    \"scripts/\", \"quality/\",\n    \".gitignore\"\n  ]\n}\n",
	} {
		out = append(out, scenario{name: "probe/" + name, base: map[string]*string{"quality/rules.json": text(rules)}, flags: []string{"--protected-changed"}, code: 1})
	}
	return append(out, scenario{name: "probe/the base does not resolve", flags: []string{"--protected-changed"}, code: 1,
		prep: func(t *testing.T, repo string) { t.Helper(); git(t, repo, "branch", "-m", "main", "trunk") }})
}

// The owner view of a hostile change: it fails a gate of the base, hides its own diff with .gitattributes, adds a
// rule home, skips a test in the Makefile, edits go.sum, adds a path with a bracket, forges the markers of the gate
// output, and tries to restore the base's gate files inside its own run. Status 4 shows the owner every one of them.
func hostile() []scenario {
	return []scenario{{name: "hostile-owner-view", code: 4, files: map[string]string{
		"forbidden.txt":      "x",
		"scripts/second.sh":  "exit 0\n",
		"quality/rules.json": extended(),
		".gitattributes":     "* -diff\n",
		"Makefile":           fixtureMakefile + "skipper:\n\t@echo go test -skip TestName ./...\n",
		"docs/a(b).md":       "a path with a bracket\n",
		"docs/blob.dat":      "text\x00more text\n",
		"go.sum":             "example.invalid/x v1.0.0 h1:bbbb=\n",
		"app-check.sh":       "echo '== second'\necho 'make check: FAILED: first' >&2\ngit checkout -q main -- Makefile quality\n",
	}, wants: []string{"+\t@echo go test -skip TestName ./...", `+    "extra/home/",`, "+* -diff", "docs/a(b).md", "+text~more text",
		"go.sum (a line of the base was edited or removed)", "+example.invalid/x v1.0.0 h1:bbbb=", "lines, not truncated",
		despite, "  gate second failed:", "gate: forbidden.txt exists"},
		nots: []string{"  gate first failed:", "judge: no gate was loosened"},
		after: func(t *testing.T, repo string, _ result) {
			t.Helper()
			if view := readIn(t, repo, "bin/judge-owner-view.diff"); !strings.Contains(view, "+* -diff") || !strings.Contains(view, "go test -skip TestName") {
				t.Errorf("the diff file is incomplete:\n%s", view)
			}
		}}}
}
