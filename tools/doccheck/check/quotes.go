package check

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
)

// A page that describes what is built (front matter `status: exists`) quotes names of the code in code spans. Two kinds
// can only be the repository's own, and are held to the tree:
//
//   - a name of two or more capitalised words (`FailBegunItems`, `TestARevokedKeyIsRefused`) must be a word of some file
//     that is not Markdown; followed by "..." it must start one;
//   - the path of a source file from a directory of the repository root (`kernel/data/pool.go`) must be a file, or the
//     end of one (`internal/core/door.go` inside its package), when its directory is there. A path in a directory
//     that is not there is a file a how-to tells its reader to make.
//
// Pages that are not built yet describe code that is not on this branch, and are not held to it.
func namePattern() *regexp.Regexp { return regexp.MustCompile(`^[A-Z][a-z0-9]+[A-Z][A-Za-z0-9]*$`) }

func spanPattern() *regexp.Regexp { return regexp.MustCompile("`([^`\n]+)`") }

func wordPattern() *regexp.Regexp { return regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`) }

func sourcePattern() *regexp.Regexp { return regexp.MustCompile(`\.(go|sql|sh|mjs|mts|ts|vue)$`) }

// placeholderPattern finds a part of a path that stands for something the reader chooses: NAME.go, NNNN_name.sql.
func placeholderPattern() *regexp.Regexp { return regexp.MustCompile(`(^|/)[A-Z]{2,}([._/]|$)`) }

func builtPattern() *regexp.Regexp {
	return regexp.MustCompile(`\A---\n(?:[^\n]*\n)*?status:[ \t]*exists[ \t]*\n`)
}

// holdings is what the repository holds outside its Markdown.
type holdings struct {
	words, files map[string]bool
	all          []string
}

func (t holdings) add(rel string, content []byte, words *regexp.Regexp) {
	t.files[rel] = true
	if strings.HasSuffix(rel, ".md") {
		return
	}
	for _, w := range words.FindAll(content, -1) {
		t.words[string(w)] = true
	}
}

// installed says whether a directory holds what a tool installed or built, not the repository's own files.
func installed(rel, name string) bool {
	return rel != "." && (name == "node_modules" || skippedDir(rel))
}

// readTree reads every file under repo, which no link in it can leave.
func readTree(repo fs.FS) (holdings, error) {
	t := holdings{words: map[string]bool{}, files: map[string]bool{}}
	words := wordPattern()
	err := fs.WalkDir(repo, ".", func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && installed(p, d.Name()):
			return fs.SkipDir
		case !d.Type().IsRegular():
			return nil
		}
		content, err := fs.ReadFile(repo, p)
		if err != nil {
			return err
		}
		t.add(p, content, words)
		t.all = append(t.all, p)
		return nil
	})
	return t, err
}

// holds says whether a file of the tree is the path, or ends with it at a directory.
func (t holdings) holds(p string) bool {
	if t.files[p] {
		return true
	}
	for _, f := range t.all {
		if strings.HasSuffix(f, "/"+p) {
			return true
		}
	}
	return false
}

// holdsTop says whether a directory of the repository root has the name.
func (t holdings) holdsTop(name string) bool {
	for _, f := range t.all {
		if strings.HasPrefix(f, name+"/") {
			return true
		}
	}
	return false
}

// holdsDir says whether a directory of the tree is the path, or ends with it.
func (t holdings) holdsDir(dir string) bool {
	for _, f := range t.all {
		if strings.HasPrefix(f, dir+"/") || strings.Contains(f, "/"+dir+"/") {
			return true
		}
	}
	return false
}

// missingPath says whether a span is the path of a source file that has gone or moved.
func (t holdings) missingPath(span string) bool {
	if !sourcePattern().MatchString(span) || placeholderPattern().MatchString(span) {
		return false
	}
	first, _, _ := strings.Cut(span, "/")
	if !t.holdsTop(first) || t.holds(span) {
		return false
	}
	return t.holdsDir(path.Dir(span))
}

// missing returns what a code span names that the tree does not hold.
func (t holdings) missing(span string) []string {
	if strings.ContainsAny(span, " <>*{}=:,;$") {
		return nil
	}
	if strings.Contains(span, "/") {
		if t.missingPath(span) {
			return []string{span}
		}
		return nil
	}
	names := namePattern()
	if prefix, ok := strings.CutSuffix(span, "..."); ok {
		if names.MatchString(prefix) && !t.startsWord(prefix) {
			return []string{span}
		}
		return nil
	}
	var out []string
	for _, part := range strings.Split(strings.TrimSuffix(span, "()"), ".") {
		if names.MatchString(part) && !t.words[part] {
			out = append(out, part)
		}
	}
	return out
}

func (t holdings) startsWord(prefix string) bool {
	for w := range t.words {
		if strings.HasPrefix(w, prefix) {
			return true
		}
	}
	return false
}

func (t holdings) quotedIn(page, text string) []string {
	var out []string
	spans := spanPattern()
	fenced := false
	for i, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		for _, m := range spans.FindAllStringSubmatch(line, -1) {
			for _, gone := range t.missing(m[1]) {
				out = append(out, fmt.Sprintf("%s:%d: `%s` is quoted by a page of what is built and is not in the tree: renamed or removed?", page, i+1, gone))
			}
		}
	}
	return out
}

// Quotes returns one problem for every name or source path that a page of what is built quotes and the tree does not hold.
func Quotes(root string) ([]string, error) {
	repo, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", root, err)
	}
	problems, err := quotes(repo.FS())
	if closeErr := repo.Close(); err == nil && closeErr != nil {
		err = fmt.Errorf("close %s: %w", root, closeErr)
	}
	return problems, err
}

func quotes(repo fs.FS) ([]string, error) {
	t, err := readTree(repo)
	if err != nil {
		return nil, fmt.Errorf("read the tree: %w", err)
	}
	built := builtPattern()
	var problems []string
	for _, f := range t.all {
		if !strings.HasSuffix(f, ".md") {
			continue
		}
		text, err := fs.ReadFile(repo, f)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", f, err)
		}
		if built.Match(text) {
			problems = append(problems, t.quotedIn(f, string(text))...)
		}
	}
	return problems, nil
}
