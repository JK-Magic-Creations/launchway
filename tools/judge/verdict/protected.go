package verdict

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"

	"github.com/jk-magic-creations/launchway-kernel/tools/judge/export"
)

// The ways the protected list of quality/rules.json can fail to be read whole. A list read in part would protect
// less, so each one ends the judge.
var (
	ErrNoProtected   = errors.New("quality/rules.json of the base lists no protected paths")
	ErrProtectedEnd  = errors.New("quality/rules.json: the protected list is missing or does not end with a line of two spaces and a bracket")
	ErrProtectedLine = errors.New("quality/rules.json: a line of the protected list is not of the form '    \"path\",', and a list read in part would protect less")
)

const protectedStart = `  "protected": [`

func protectedEnd() *regexp.Regexp  { return regexp.MustCompile(`^  \]`) }
func protectedLast() *regexp.Regexp { return regexp.MustCompile(`^  \],?$`) }
func protectedLine() *regexp.Regexp { return regexp.MustCompile(`^    "([^",\\]*)",?$`) }

// ParseProtected reads the protected list by layout: the line `  "protected": [`, one line `    "path",` for each
// entry, and a line that starts with two spaces and a bracket. Any other line in the block, a block that never ends, or
// an empty list is an error.
func ParseProtected(rules []byte) ([]string, error) {
	lines := strings.Split(string(rules), "\n")
	start := slices.Index(lines, protectedStart)
	if start < 0 {
		return nil, ErrNoProtected
	}
	block := lines[start+1:]
	end := slices.IndexFunc(block, protectedEnd().MatchString)
	if end < 0 || !protectedLast().MatchString(block[end]) {
		return nil, ErrProtectedEnd
	}
	var list []string
	for _, line := range block[:end] {
		m := protectedLine().FindStringSubmatch(line)
		if m == nil {
			return nil, ErrProtectedLine
		}
		list = append(list, m[1])
	}
	if len(list) == 0 {
		return nil, ErrNoProtected
	}
	return list, nil
}

// IsProtected says whether a path is protected: it equals a file entry, or lies under a directory entry (one that
// ends in /).
func IsProtected(list []string, path string) bool {
	for _, e := range list {
		if strings.HasSuffix(e, "/") && strings.HasPrefix(path, e) || e == path {
			return true
		}
	}
	return false
}

// Split divides the entries of a revision into the protected ones and the others.
func Split(entries []export.Entry, list []string) (protected, other []export.Entry) {
	for _, e := range entries {
		if IsProtected(list, e.Path) {
			protected = append(protected, e)
		} else {
			other = append(other, e)
		}
	}
	return protected, other
}

func keys(entries []export.Entry, list []string) map[string]bool {
	out := map[string]bool{}
	prot, _ := Split(entries, list)
	for _, e := range prot {
		out[e.Path+"\t"+e.Mode+" "+e.Object] = true
	}
	return out
}

// Changed lists the protected paths whose content or mode differs, that were added or removed, or that moved into or
// out of the set, sorted.
func Changed(base, head []export.Entry, list []string) []string {
	b, h := keys(base, list), keys(head, list)
	set := map[string]bool{}
	for k := range b {
		if !h[k] {
			set[strings.SplitN(k, "\t", 2)[0]] = true
		}
	}
	for k := range h {
		if !b[k] {
			set[strings.SplitN(k, "\t", 2)[0]] = true
		}
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

func modLine() *regexp.Regexp { return regexp.MustCompile(`^(go|toolchain|tool)([ \t(]|$)`) }

func uniqueLines(text []byte) []string {
	lines := strings.Split(string(text), "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	slices.Sort(lines)
	return slices.Compact(lines)
}

// ModFindings are the protected changes of go.mod and go.sum: a go, toolchain or tool line that differs, and any line
// of the base's files that the change edited or removed (the gate tools are built from the base's module graph).
// Adding lines is not a finding.
func ModFindings(baseMod, headMod, baseSum, headSum []byte) []string {
	var out []string
	pick := func(text []byte) []string {
		var keep []string
		for _, l := range strings.Split(string(text), "\n") {
			if modLine().MatchString(l) {
				keep = append(keep, l)
			}
		}
		return keep
	}
	if !slices.Equal(pick(baseMod), pick(headMod)) {
		out = append(out, "go.mod (go, toolchain or tool lines)")
	}
	for _, f := range []struct {
		name       string
		base, head []byte
	}{{"go.mod", baseMod, headMod}, {"go.sum", baseSum, headSum}} {
		head := uniqueLines(f.head)
		for _, l := range uniqueLines(f.base) {
			if _, found := slices.BinarySearch(head, l); !found {
				out = append(out, f.name+" (a line of the base was edited or removed)")
				break
			}
		}
	}
	return out
}

// NewlineInPath says whether any path holds a newline, which the judge refuses outright.
func NewlineInPath(entries []export.Entry) bool {
	return slices.ContainsFunc(entries, func(e export.Entry) bool { return strings.Contains(e.Path, "\n") })
}

func refusedLeaf(leaf string, n int) string {
	switch leaf {
	case "makefile", "gnumakefile", "makefile.in":
		return "another makefile"
	case "staticcheck.conf", "go.work", "go.work.sum", "gitleaks.toml":
		return "a configuration file a tool would discover"
	case "go.mod", "go.sum":
		if n > 1 {
			return "a nested module"
		}
	}
	return ""
}

func refusedPart(part string) string {
	switch {
	case strings.HasPrefix(part, "."):
		return "a dot-file or dot-directory that no protected path names"
	case part == "node_modules" || part == "vendor" || part == "third_party" || part == "bin":
		return "a directory the gates skip by name"
	}
	return ""
}

func refusedEntry(e export.Entry) string {
	if e.Mode == export.Symlink || e.Mode == export.Submodule {
		return "a symlink or submodule"
	}
	parts := strings.Split(e.Path, "/")
	if why := refusedLeaf(strings.ToLower(parts[len(parts)-1]), len(parts)); why != "" {
		return why
	}
	for _, p := range parts {
		if why := refusedPart(p); why != "" {
			return why
		}
	}
	return ""
}

// allowedDirectives are the go.mod directives the repository uses. Any other is refused: replace and exclude change
// which code is built, retract and godebug change what the toolchain does, and ignore hides packages from `go list`,
// `go vet` and `go test ./...` while `go build` still compiles them into what imports them.
func allowedDirectives() []string { return []string{"module", "go", "toolchain", "require", "tool"} }

// modDirective names the first directive of go.mod that is not allowed, or says that go.mod does not parse.
func modDirective(gomod []byte) string {
	mod, err := modfile.Parse("go.mod", gomod, nil)
	if err != nil {
		return "go.mod does not parse"
	}
	for _, stmt := range mod.Syntax.Stmt {
		var tokens []string
		switch x := stmt.(type) {
		case *modfile.Line:
			tokens = x.Token
		case *modfile.LineBlock:
			tokens = x.Token
		}
		if len(tokens) > 0 && !slices.Contains(allowedDirectives(), tokens[0]) {
			return fmt.Sprintf("go.mod has a %s directive", tokens[0])
		}
	}
	return ""
}

// Refused names the first input that the judge refuses before anything runs, or returns "". The entries are the
// change's files that no protected path names; gomod is the change's go.mod. Refused: symlinks and submodules (they
// could point out of the tree), another makefile, the configuration files tools discover without a dot, a go.mod or
// go.sum below the root, any dot-file or dot-directory (the protected ones are the base's), a directory the gates skip
// by name, a go.mod that does not parse, and any go.mod directive but module, go, toolchain, require and tool.
func Refused(other []export.Entry, gomod []byte) string {
	for _, e := range other {
		if why := refusedEntry(e); why != "" {
			return why + ": " + e.Path
		}
	}
	return modDirective(gomod)
}
