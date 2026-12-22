// Package owners reads an owners file and says who owns which files.
//
// The file is one constant, File, at the base commit of a pull request and never at the pull request's own branch, so a
// change cannot give itself an owner (GIT-23). The package is pure: it takes the text of the file and a list of changed
// paths and gives back the owners, with the problems of the file in plain words and with their lines. It reads no
// repository; the part of the Git module that does hands it the text.
package owners

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// File is where a repository says who owns which files, read from the base commit of a pull request. The settings help,
// the linter and the documents name this file from this constant.
const File = ".launchway/owners"

// GroupPrefix opens the name of a group owner once the @ is taken off: "@group:writers" is the owner "group:writers".
const GroupPrefix = "group:"

// The limits of the file.
const (
	maxBytes   = 64 * 1024
	maxRules   = 1000
	maxPerRule = 50
	maxPattern = 300
	maxName    = 100
)

// workBudget bounds the matching of one answer: the bytes of every pattern times the bytes of every path, which is what matching costs at
// worst (a pattern is tried against each path, and each byte of the path may meet every part of the pattern). A file of patterns made to be
// slow is so refused by what it asks for, before any of it is done, and never by a clock. A file of a hundred ordinary lines is far below
// it for the most files a comparison lists.
const workBudget = 256 * 1024 * 1024

// anyFolders is the pattern of any number of folders, none included.
const anyFolders = "**/"

// Rule is one line of the owners file: a path pattern and who owns what it matches. A pattern with no owners makes what it
// matches unowned again.
type Rule struct {
	Line    int
	Pattern string
	Owners  []string
	re      *regexp.Regexp
}

// Problem is one thing wrong with an owners file, in plain words. Line 0 is the whole file.
type Problem struct {
	Line    int
	Message string
}

// Doc is a parsed owners file.
type Doc struct {
	Rules    []Rule
	Problems []Problem
}

// validPattern checks a path pattern: docs/, *.go, /cmd/**, src/*/gen.
// say is the plain words of a problem with a line of the file.
func say(format string, a ...any) string { return fmt.Sprintf(format, a...) }

func validPattern(p string) string {
	switch {
	case p == "":
		return say("a path pattern is empty")
	case len(p) > maxPattern:
		return say("the pattern %q is longer than %d characters", p[:40]+"...", maxPattern)
	case p == "/":
		return say("%q names no path: write ** for every file, or a folder such as docs/", p)
	case strings.HasPrefix(p, "!"):
		return say("%q: patterns cannot be negated; list the files that are owned, and end the list with a pattern with no owners to make files unowned again", p)
	case strings.ContainsAny(p, "[]{}\\ \t\x00\n\r"):
		return say("%q: patterns use only names, * (within a name), ** (any folders), ? and a trailing / for a folder", p)
	case p == ".." || strings.Contains(p, "../") || strings.HasSuffix(p, "/.."):
		return say("%q: a pattern cannot leave the repository with ..", p)
	case strings.Contains(p, "***"):
		return say("%q: use ** for any folders and * for part of a name", p)
	}
	return ""
}

// compile turns a path pattern into a matcher: a pattern with no / in it (but a trailing one) matches at any depth; one with
// a / is anchored at the root of the repository; a trailing / means a folder and all below it. Any folders of any folders are any folders:
// a repeated **/ is one, so repeating it costs nothing.
func compile(p string) (*regexp.Regexp, error) {
	for strings.Contains(p, anyFolders+anyFolders) {
		p = strings.ReplaceAll(p, anyFolders+anyFolders, anyFolders)
	}
	dir := strings.HasSuffix(p, "/")
	p = strings.TrimSuffix(p, "/")
	anchored := strings.HasPrefix(p, "/") || strings.Contains(p, "/")
	p = strings.TrimPrefix(p, "/")
	var b strings.Builder
	b.WriteString("^")
	if !anchored {
		b.WriteString("(?:.*/)?")
	}
	for i := 0; i < len(p); i++ {
		switch c := p[i]; c {
		case '*':
			if i+1 < len(p) && p[i+1] == '*' {
				i++
				if i+1 < len(p) && p[i+1] == '/' {
					i++
					b.WriteString("(?:.*/)?")
				} else {
					b.WriteString(".*")
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	if dir {
		b.WriteString("/.*")
	} else {
		b.WriteString("(?:/.*)?")
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

func validOwner(tok string) string {
	name := strings.TrimPrefix(strings.TrimPrefix(tok, "@"), GroupPrefix)
	switch {
	case !strings.HasPrefix(tok, "@"):
		return say("%q is not an owner: write a person as @name and a group as @group:name", tok)
	case name == "" || len(name) > maxName:
		return say("%q has no name after the @", tok)
	case strings.ContainsAny(name, " \t,;:/\\<>\"'`\x00"):
		return say("%q is not a valid name: use letters, digits, dashes, underscores and dots", tok)
	}
	return ""
}

// Parse reads an owners file. It never fails: what is wrong is listed in Problems with its line, and the lines that are right
// still count, but a file with problems is reported with them, and whoever decides on owner approval refuses to pass it.
func Parse(text string) Doc {
	doc := Doc{Rules: []Rule{}, Problems: []Problem{}}
	if len(text) > maxBytes {
		doc.Problems = append(doc.Problems, Problem{0, fmt.Sprintf("the file is %d KiB, more than the %d KiB allowed", len(text)/1024, maxBytes/1024)})
		return doc
	}
	text = strings.TrimPrefix(text, "\xef\xbb\xbf")
	for n, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		n++
		if i := strings.Index(line, " #"); i >= 0 {
			line = line[:i]
		} else if i := strings.Index(line, "\t#"); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		pat, who := fields[0], fields[1:]
		if msg := validPattern(pat); msg != "" {
			doc.Problems = append(doc.Problems, Problem{n, msg})
			continue
		}
		re, err := compile(pat)
		if err != nil {
			doc.Problems = append(doc.Problems, Problem{n, fmt.Sprintf("%q is not a valid pattern", pat)})
			continue
		}
		if len(who) > maxPerRule {
			doc.Problems = append(doc.Problems, Problem{n, fmt.Sprintf("%s has %d owners, more than the %d allowed", pat, len(who), maxPerRule)})
			continue
		}
		owners, bad := []string{}, false
		for _, w := range who {
			if msg := validOwner(w); msg != "" {
				doc.Problems = append(doc.Problems, Problem{n, msg})
				bad = true
			} else if o := strings.TrimPrefix(w, "@"); !slices.Contains(owners, o) {
				owners = append(owners, o)
			}
		}
		if bad {
			continue
		}
		if len(doc.Rules) >= maxRules {
			doc.Problems = append(doc.Problems, Problem{n, fmt.Sprintf("more than %d rules", maxRules)})
			break
		}
		doc.Rules = append(doc.Rules, Rule{Line: n, Pattern: pat, Owners: owners, re: re})
	}
	return doc
}

// Of returns who owns a file: the owners of the last line that matches it (nil when no line does, or the last matching line
// names no one).
func (d Doc) Of(file string) []string {
	var out []string
	for _, r := range d.Rules {
		if r.re.MatchString(file) {
			out = r.Owners
		}
	}
	return out
}

// View is the owners of a pull request's changed files.
type View struct {
	// Present says the base commit has an owners file.
	Present  bool
	Problems []Problem
	// All are the distinct owners of the changed files, sorted.
	All []string
	// OfPath are the owners of each of the changed files, by its path.
	OfPath map[string][]string
	// TooMuchWork says the patterns and the files are more than the work budget, so no file was matched: OfPath and All are empty, which
	// says nothing of who owns the files.
	TooMuchWork bool
}

// Resolve says who owns each of the changed files, each path matched once. A file with problems is reported and owns nothing for the rules
// that parsed; the owner-approval rule refuses to pass while the file is broken. A change of any number of files is resolved for every one of
// them or for none: when the matching would be more than the work budget no file is matched and the view says so (TooMuchWork), so the size
// of a change never skips an owner (GIT-23). It ends with the context's error when the context ends between two files.
func Resolve(ctx context.Context, text string, found bool, files []string) (View, error) {
	v := View{Problems: []Problem{}, All: []string{}, OfPath: map[string][]string{}}
	if !found {
		return v, nil
	}
	doc := Parse(text)
	v.Present, v.Problems = true, doc.Problems
	if doc.work(files) > workBudget {
		v.TooMuchWork = true
		return v, nil
	}
	all := map[string]bool{}
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return View{}, err
		}
		if _, done := v.OfPath[f]; done {
			continue
		}
		v.OfPath[f] = doc.Of(f)
		for _, w := range v.OfPath[f] {
			all[w] = true
		}
	}
	for w := range all {
		v.All = append(v.All, w)
	}
	sort.Strings(v.All)
	return v, nil
}

// work is what matching the files against every rule costs at worst, in the measure of workBudget.
func (d Doc) work(files []string) int64 {
	var patterns, paths int64
	for _, r := range d.Rules {
		patterns += int64(len(r.Pattern))
	}
	for _, f := range files {
		paths += int64(len(f))
	}
	return patterns * paths
}

// ChangedPaths lists the paths a change touches, sorted and without repeats: the new path of a rename and the old one, since
// both are touched. Each pair is (path, old path); an empty old path is no rename.
func ChangedPaths(pairs [][2]string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, p := range pairs {
		for _, n := range p {
			if n != "" && !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	sort.Strings(out)
	return out
}
