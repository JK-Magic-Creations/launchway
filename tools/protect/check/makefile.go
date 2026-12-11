package check

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// makeTarget is one rule of a Makefile.
type makeTarget struct {
	prereqs []string
	recipe  []string
}

// makefile is the parts of a Makefile the judge compares.
type makefile struct {
	targets map[string]*makeTarget
	gates   []string
}

func targetHeader() *regexp.Regexp { return regexp.MustCompile(`^([A-Za-z_.][^:=\s]*)\s*:([^=].*)?$`) }

func parseMakefile(text string) makefile {
	mk := makefile{targets: map[string]*makeTarget{}}
	header := targetHeader()
	var current *makeTarget
	for _, line := range strings.Split(text, "\n") {
		switch {
		case strings.HasPrefix(line, "\t"):
			if current != nil {
				current.recipe = append(current.recipe, strings.TrimPrefix(line, "\t"))
			}
		case strings.HasPrefix(line, "GATES"):
			_, value, _ := strings.Cut(line, ":=")
			mk.gates = strings.Fields(value)
			current = nil
		default:
			current = nil
			if m := header.FindStringSubmatch(line); m != nil && !strings.Contains(m[1], "$") {
				current = mk.targets[m[1]]
				if current == nil {
					current = &makeTarget{}
					mk.targets[m[1]] = current
				}
				current.prereqs = append(current.prereqs, strings.Fields(m[2])...)
			}
		}
	}
	return mk
}

// commandName is the first word of a recipe or script line, after the prefixes that change how failure is read.
func commandName(line string) string {
	line = strings.TrimLeft(strings.TrimSpace(line), "@-+")
	for _, w := range strings.Fields(line) {
		if strings.Contains(w, "=") && !strings.HasPrefix(w, "-") {
			continue // an environment assignment before the command
		}
		return w
	}
	return ""
}

// ignoresFailure reports whether a recipe line starts with - : make then ignores the command's failure.
func ignoresFailure(line string) bool {
	return strings.HasPrefix(strings.TrimLeft(strings.TrimSpace(line), "@+"), "-")
}

// onlyPrints reports whether a command does nothing that can fail.
func onlyPrints(line string) bool {
	switch commandName(line) {
	case "echo", "printf", "true", ":", "":
		return true
	}
	return false
}

// tokens are the flags and tools a script or recipe runs: every word that starts with -, the command at
// the start of each line, the word after exec, go, sh and make, and every path into tools/ or scripts/.
// A gate that loses one of them runs less than before.
func tokens(lines []string) []string {
	set := map[string]bool{}
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		words := strings.Fields(strings.TrimLeft(line, "@-+"))
		set["cmd:"+commandName(line)] = true
		for i, w := range words {
			switch {
			case strings.HasPrefix(w, "-") && len(w) > 1:
				name, _, _ := strings.Cut(w, "=")
				set["flag:"+name] = true
			case strings.Contains(w, "tools/") || strings.Contains(w, "scripts/"):
				set["path:"+strings.Trim(w, "\"'")] = true
			case (w == "exec" || w == "go" || w == "sh" || w == "make") && i+1 < len(words):
				set["then:"+w+" "+words[i+1]] = true
			}
		}
	}
	out := make([]string, 0, len(set))
	for t := range set {
		out = append(out, t)
	}
	slices.Sort(out)
	return out
}

func describeToken(t string) string {
	kind, name, _ := strings.Cut(t, ":")
	switch kind {
	case "flag":
		return "the flag " + name
	case "cmd":
		return "the command " + name
	}
	return name
}

func lostTokens(base, head []string) []string {
	var out []string
	for _, t := range missing(tokens(base), tokens(head)) {
		out = append(out, describeToken(t))
	}
	return out
}

// compareMakefile refuses a gate or a target removed, a prerequisite dropped, a recipe that loses a flag,
// a tool or a script, a recipe line made to ignore failure with a - prefix, and a recipe reduced to echo.
func compareMakefile(base, head string) []string {
	b, h := parseMakefile(base), parseMakefile(head)
	var out []string
	if gone := missing(b.gates, h.gates); len(gone) > 0 {
		out = append(out, list("gates removed from GATES:", gone))
	}
	names := make([]string, 0, len(b.targets))
	for name := range b.targets {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		ht, ok := h.targets[name]
		if !ok {
			out = append(out, "target "+name+" was removed")
			continue
		}
		out = append(out, compareTarget(name, b.targets[name], ht)...)
	}
	return out
}

func compareTarget(name string, b, h *makeTarget) []string {
	var out []string
	if gone := missing(b.prereqs, h.prereqs); len(gone) > 0 {
		out = append(out, fmt.Sprintf("target %s: %s", name, list("prerequisites removed:", gone)))
	}
	if gone := lostTokens(b.recipe, h.recipe); len(gone) > 0 {
		out = append(out, fmt.Sprintf("target %s: the recipe no longer has %s", name, strings.Join(gone, ", ")))
	}
	if countLines(h.recipe, ignoresFailure) > countLines(b.recipe, ignoresFailure) {
		out = append(out, fmt.Sprintf("target %s: a recipe line starts with -, so make ignores its failure", name))
	}
	if countLines(b.recipe, func(l string) bool { return !onlyPrints(l) }) > 0 && countLines(h.recipe, func(l string) bool { return !onlyPrints(l) }) == 0 {
		out = append(out, fmt.Sprintf("target %s: the recipe only prints, it runs nothing", name))
	}
	return out
}

func countLines(lines []string, f func(string) bool) int {
	n := 0
	for _, l := range lines {
		if f(l) {
			n++
		}
	}
	return n
}
