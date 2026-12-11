// Package check judges a change to the files that define the quality gates. It compares the files at
// the merge base with the files in the change and refuses any loosening: a rule, a target, a linter
// or a gate removed, a home added, a threshold relaxed, a failure made to pass. Adding rules, targets
// and gates, and making a threshold stricter, are allowed.
//
// The judge runs from the merge base, not from the change: a change cannot weaken the code that
// judges it.
package check

import (
	"fmt"
	"sort"
	"strings"
)

// Tree is the content of the protected files of one revision, by slash-separated path.
type Tree map[string]string

const (
	rulesPath    = "quality/rules.json"
	lintPath     = ".golangci.yml"
	makefilePath = "Makefile"
	pipelinePath = ".launchway/pipeline.yaml"
	scriptPrefix = "scripts/"
	judgePrefix  = "tools/protect/"
	// launcherPath starts the judge from the base revision; its lines may be added to, never removed.
	launcherPath = "scripts/quality/protect.sh"
)

// IsProtected says whether a path is one of the files the judge compares.
func IsProtected(path string) bool {
	switch path {
	case rulesPath, lintPath, makefilePath, pipelinePath:
		return true
	}
	return strings.HasPrefix(path, scriptPrefix) || strings.HasPrefix(path, judgePrefix)
}

// Compare returns what the change loosens, one message per loosening, in a stable order.
func Compare(base, head Tree) []string {
	var out []string
	for _, path := range sortedPaths(base) {
		if _, ok := head[path]; !ok {
			out = append(out, path+": a protected file was deleted")
		}
	}
	for _, path := range sortedPaths(head) {
		out = append(out, comparePath(path, base[path], head[path])...)
	}
	return out
}

func comparePath(path, base, head string) []string {
	var found []string
	switch {
	case path == rulesPath:
		found = compareRules(base, head)
	case path == lintPath:
		found = compareLint(base, head)
	case path == makefilePath:
		found = compareMakefile(base, head)
	case path == pipelinePath:
		found = comparePipeline(base, head)
	case strings.HasPrefix(path, scriptPrefix):
		found = compareScript(path, base, head)
	}
	if !strings.HasPrefix(path, judgePrefix) {
		found = append(found, comparePatterns(base, head)...)
	}
	for i, f := range found {
		found[i] = path + ": " + f
	}
	return found
}

func sortedPaths(t Tree) []string {
	paths := make([]string, 0, len(t))
	for p := range t {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths
}

// pattern is a way to make a failure pass, counted in the text of a protected file.
type pattern struct {
	name string
	has  func(line string) bool
	// inComments says the pattern is a comment that switches a check off, so comments are searched too.
	inComments bool
}

func contains(sub string) func(string) bool {
	return func(line string) bool { return strings.Contains(line, sub) }
}

func patterns() []pattern {
	return []pattern{
		{name: "`|| true`", has: contains("|| true")},
		{name: "`|| :`", has: contains("|| :")},
		{name: "`|| exit 0`", has: contains("|| exit 0")},
		{name: "`set +e`", has: contains("set +e")},
		{name: "`--exit-zero`", has: contains("--exit-zero")},
		{name: "`--exit-code 0`", has: func(l string) bool {
			return strings.Contains(l, "--exit-code 0") || strings.Contains(l, "--exit-code=0")
		}},
		{name: "`continue-on-error`", has: contains("continue-on-error")},
		{name: "`on_failure`", has: contains("on_failure")},
		{name: "`allow_failure`", has: contains("allow_failure")},
		{name: "`.IGNORE`", has: contains(".IGNORE")},
		{name: "`MAKEFLAGS`", has: contains("MAKEFLAGS")},
		{name: "`.ONESHELL`", has: contains(".ONESHELL")},
		{name: "`.SHELLFLAGS`", has: contains(".SHELLFLAGS")},
		{name: "`shellcheck disable`", inComments: true, has: func(l string) bool {
			return strings.Contains(l, "shellcheck") && strings.Contains(l, "disable")
		}},
		{name: "an environment override such as ${NAME:-default}", has: hasEnvOverride},
	}
}

// hasEnvOverride reports whether a line reads a setting from a variable that may be set from outside,
// as ${NAME:-default} with an upper-case name.
func hasEnvOverride(line string) bool {
	for rest := line; ; {
		i := strings.Index(rest, "${")
		if i < 0 {
			return false
		}
		rest = rest[i+2:]
		j := strings.IndexAny(rest, ":}")
		if j > 0 && strings.HasPrefix(rest[j:], ":-") && isUpperName(rest[:j]) {
			return true
		}
	}
}

func isUpperName(s string) bool {
	for _, c := range s {
		if (c < 'A' || c > 'Z') && c != '_' {
			return false
		}
	}
	return s != ""
}

// comparePatterns reports each pattern the head holds more often than the base.
func comparePatterns(base, head string) []string {
	var out []string
	for _, p := range patterns() {
		if count(head, p) > count(base, p) {
			out = append(out, "adds "+p.name+", a way to make a failing gate pass")
		}
	}
	return out
}

// count counts the lines that hold the pattern, skipping comments unless the pattern is a comment.
func count(text string, p pattern) int {
	n := 0
	for _, line := range strings.Split(text, "\n") {
		if t := strings.TrimSpace(line); (p.inComments || !strings.HasPrefix(t, "#")) && p.has(line) {
			n++
		}
	}
	return n
}

// missing returns what base has and head lacks.
func missing(base, head []string) []string {
	have := map[string]bool{}
	for _, h := range head {
		have[h] = true
	}
	var out []string
	for _, b := range base {
		if !have[b] {
			out = append(out, b)
		}
	}
	return out
}

// added returns what head has and base lacks.
func added(base, head []string) []string { return missing(head, base) }

func list(name string, items []string) string {
	return fmt.Sprintf("%s %s", name, strings.Join(items, ", "))
}
