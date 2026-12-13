package judging

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
)

// pinnedMakefile builds its tools from a pin and a web lock: only with the network, and only when the lock's package
// matches the integrity the lock records for it. Its gates need the tools of the pins of the tree they run in.
const pinnedMakefile = ".PHONY: tools warm gates first second check\n" +
	"KEY := $(shell cat tools/pin web/package-lock.json | cksum | cut -d' ' -f1)\n" +
	"tools: ; @[ -e bin/tools/$(KEY) ] || KEY=$(KEY) sh scripts/fetch.sh\n" +
	"warm: ; @true\n" +
	"gates: ; @echo first second\n" +
	"first: tools ; @true\n" +
	"second: tools ; @[ ! -e forbidden.txt ] || { echo forbidden >&2; exit 1; }\n" +
	"check: first second\n"

const fetchScript = "set -e\n" +
	"[ -n \"$" + networkMark + "\" ] || { echo 'no network to fetch the pinned tools' >&2; exit 1; }\n" +
	"set -- $(cat web/package-lock.json)\n" +
	"[ \"$2\" = \"sum-$1\" ] || { echo 'web/package-lock.json: a package does not match its integrity' >&2; exit 1; }\n" +
	"mkdir -p bin/tools && touch \"bin/tools/$KEY\"\n"

func pinnedFixture(t *testing.T) string {
	t.Helper()
	return fixture(t, map[string]string{"Makefile": pinnedMakefile, "scripts/fetch.sh": fetchScript, "tools/pin": "1\n",
		"web/package-lock.json": "1 sum-1\n", "quality/rules.json": strings.Replace(rules, `"Makefile",`, `"Makefile",
    "web/package-lock.json",`, 1)})
}

// ownToolBuilds are the steps that built a tool store with the network.
func ownToolBuilds(specs []sandbox.Spec) int {
	n := 0
	for _, s := range specs {
		if s.Program == "make" && s.Network && slices.Contains(s.Args, "tools") {
			n++
		}
	}
	return n
}

// A change that pins other tools or locks other web packages is judged as the shell judge judges it: its own run gets
// the tools of its own pins and lock, fetched with the network as main's are, and the change reaches the owner (3)
// when everything else passes. The store of the change is the run's alone: the cache keeps only main's.
func TestAChangeOfThePinsGetsItsOwnTools(t *testing.T) {
	testlib.NeedTool(t, "make")
	for name, c := range map[string]struct {
		files  map[string]string
		status int
		says   string
		builds int
	}{
		"a tool bump":                      {map[string]string{"tools/pin": "2\n"}, 3, "| tools/pin: changed", 2},
		"a web package bump":               {map[string]string{"web/package-lock.json": "2 sum-2\n"}, 3, "| web/package-lock.json: changed", 2},
		"a tampered lock":                  {map[string]string{"web/package-lock.json": "2 sum-3\n"}, 1, "does not match its integrity", 2},
		"no pin or lock moved":             {map[string]string{"docs/x.md": "x\n"}, 3, "docs/x.md", 1},
		"a kernel package no tool imports": {map[string]string{"docs/x.md": "x\n", "kernel/other/k.go": "package other\n"}, 3, "docs/x.md", 1},
		"a kernel package a tool imports":  {map[string]string{"docs/x.md": "x\n", "kernel/wait/k.go": "package wait\n"}, 3, "| kernel/wait/k.go: changed", 2},
	} {
		t.Run(name, func(t *testing.T) {
			cache := newCache(t)
			repo := pinnedFixture(t)
			commit(t, repo, c.files)
			status, out, specs := judgeWith(t, repo, cache)
			if status != c.status || !strings.Contains(out, c.says) {
				t.Fatalf("status %d, want %d with %q:\n%s", status, c.status, c.says, out)
			}
			if n := ownToolBuilds(specs); n != c.builds {
				t.Errorf("%d tool builds with the network, want %d", n, c.builds)
			}
			if stores, err := filepath.Glob(filepath.Join(cache, "repos", "*", "tools", "*")); err != nil || len(stores) != 1 {
				t.Errorf("the cache keeps the tool stores %q, want main's alone: %v", stores, err)
			}
		})
	}
}
