// Package check finds broken relative links and anchors in Markdown files.
// Links to other sites are not followed: the check needs no network.
package check

import (
	"bufio"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/tools/internal/report"
)

func linkPattern() *regexp.Regexp {
	return regexp.MustCompile(`!?\[[^\]]*\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)
}

func headingPattern() *regexp.Regexp { return regexp.MustCompile(`^#{1,6}\s+(.*?)\s*#*\s*$`) }

func slugDrop() *regexp.Regexp { return regexp.MustCompile(`[^\p{L}\p{N}\s_-]`) }

// skippedDir says whether a directory of the repository root is not part of the documentation: Git's, the caches,
// other worktrees, the build output, and the installed packages of the documentation site and the web application.
// Only these, only at their place: no directory is skipped by its name elsewhere.
func skippedDir(rel string) bool {
	switch rel {
	case ".git", ".cache", ".worktrees", "bin", "docs/node_modules", "web/node_modules":
		return true
	}
	return false
}

// rootRelative is the slash-separated path of p under root.
func rootRelative(root, p string) string {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return p
	}
	return filepath.ToSlash(rel)
}

// slug turns a heading into the anchor GitHub gives it.
func slug(heading string) string {
	s := strings.ToLower(strings.TrimSpace(heading))
	s = strings.NewReplacer("`", "", "*", "").Replace(s)
	return strings.ReplaceAll(slugDrop().ReplaceAllString(s, ""), " ", "-")
}

// scan returns the links and the heading anchors of one file, ignoring fenced code.
func scan(path string) ([]link, map[string]bool, error) {
	file, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, nil, fmt.Errorf("open %s: %w", path, err)
	}
	links, anchors, scanErr := scanLines(file)
	if closeErr := file.Close(); scanErr == nil && closeErr != nil {
		scanErr = fmt.Errorf("close %s: %w", path, closeErr)
	}
	return links, anchors, scanErr
}

func scanLines(r io.Reader) (links []link, anchors map[string]bool, err error) {
	anchors = map[string]bool{}
	heading, links2 := headingPattern(), linkPattern()
	fenced := false
	scanner := bufio.NewScanner(r)
	for n := 1; scanner.Scan(); n++ {
		line := scanner.Text()
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		if m := heading.FindStringSubmatch(line); m != nil {
			anchors[slug(m[1])] = true
		}
		for _, m := range links2.FindAllStringSubmatch(line, -1) {
			links = append(links, link{target: m[1], line: n})
		}
	}
	return links, anchors, scanner.Err()
}

type link struct {
	target string
	line   int
}

// markdownFiles lists the Markdown files under root.
func markdownFiles(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && p != root && skippedDir(rootRelative(root, p)):
			return filepath.SkipDir
		case !d.IsDir() && strings.HasSuffix(p, ".md"):
			out = append(out, p)
		}
		return nil
	})
	return out, err
}

func external(target string) bool {
	return strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:")
}

// Unwritten is the marker a page holds while it is not written. A page that holds it cannot be published.
const Unwritten = "lw:unwritten"

// Links returns one problem for every relative link under root whose file or anchor does not exist, and one for every page
// that still holds the marker Unwritten.
func Links(root string) ([]string, error) {
	files, err := markdownFiles(root)
	if err != nil {
		return nil, fmt.Errorf("list Markdown files: %w", err)
	}
	if len(files) == 0 {
		return []string{"no Markdown files found: a check that sees nothing passes nothing"}, nil
	}
	cache := map[string]map[string]bool{}
	var problems []string
	for _, f := range files {
		links, own, err := scan(f)
		if err != nil {
			return nil, err
		}
		cache[f] = own
		held, err := holdsMarker(f)
		if err != nil {
			return nil, err
		}
		if held {
			problems = append(problems, fmt.Sprintf("%s: the page is not written (it holds the marker %q)", relative(root, f), Unwritten))
		}
		for _, l := range links {
			if msg := judge(f, l, cache); msg != "" {
				problems = append(problems, fmt.Sprintf("%s:%d: %s", relative(root, f), l.line, msg))
			}
		}
	}
	return problems, nil
}

// judge returns what is wrong with one link, or "".
func judge(from string, l link, cache map[string]map[string]bool) string {
	if external(l.target) {
		return ""
	}
	pathPart, anchor, _ := strings.Cut(l.target, "#")
	dest := from
	if pathPart != "" {
		dest = filepath.Join(filepath.Dir(from), filepath.FromSlash(pathPart))
		if _, err := os.Stat(dest); err != nil {
			return "link to a file that does not exist: " + l.target
		}
	}
	if anchor == "" || !strings.HasSuffix(dest, ".md") {
		return ""
	}
	anchors, ok := cache[dest]
	if !ok {
		var err error
		if _, anchors, err = scan(dest); err != nil {
			return report.Text(err)
		}
		cache[dest] = anchors
	}
	if !anchors[anchor] {
		return "link to a heading that does not exist: " + l.target
	}
	return ""
}

// relative names a file relative to root, or as given when that is not possible.
func relative(root, file string) string {
	if rel, err := filepath.Rel(root, file); err == nil {
		return rel
	}
	return file
}

// holdsMarker says whether a file contains the marker of a page that is not written.
func holdsMarker(path string) (bool, error) {
	text, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return false, fmt.Errorf("read %s: %w", path, err)
	}
	return strings.Contains(string(text), Unwritten), nil
}
