package check

import (
	"fmt"
	"sort"
	"strings"
)

// isRecipeFile says whether a path holds gate recipes: the Makefile, the scripts and the pipeline file.
func isRecipeFile(path string) bool {
	return path == makefilePath || path == pipelinePath || strings.HasPrefix(path, scriptPrefix)
}

// Recipes lists, verbatim, every line of a gate recipe file that the change removed or added, in a stable order.
// It does not judge them: a changed recipe is shown to the owner whether or not it looks like a loosening.
func Recipes(base, head Tree) []string {
	var out []string
	paths := map[string]bool{}
	for p := range base {
		paths[p] = true
	}
	for p := range head {
		paths[p] = true
	}
	for _, path := range sortedKeys(paths) {
		if !isRecipeFile(path) || base[path] == head[path] {
			continue
		}
		lines := lineDiff(base[path], head[path])
		if len(lines) == 0 {
			lines = []string{"(only the order of the lines)"}
		}
		for _, l := range lines {
			out = append(out, fmt.Sprintf("%s: gate recipe changed: %s", path, l))
		}
	}
	return out
}

func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// lineDiff returns "- line" for each line that is in a and not in b, then "+ line" for each in b and not in a.
func lineDiff(a, b string) []string {
	var out []string
	out = append(out, onlyIn(a, b, "- ")...)
	return append(out, onlyIn(b, a, "+ ")...)
}

func onlyIn(from, other, mark string) []string {
	counts := map[string]int{}
	for _, l := range strings.Split(other, "\n") {
		counts[l]++
	}
	var out []string
	for _, l := range strings.Split(from, "\n") {
		if counts[l] > 0 {
			counts[l]--
			continue
		}
		out = append(out, mark+l)
	}
	return out
}
