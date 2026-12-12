package migcheck

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// sqlcEntry is the part of one entry of sqlc.yaml the layout check reads.
type sqlcEntry struct {
	Queries string `yaml:"queries"`
	Gen     struct {
		Go struct {
			Out       string         `yaml:"out"`
			Overrides []sqlcOverride `yaml:"overrides"`
		} `yaml:"go"`
	} `yaml:"gen"`
}

func (e sqlcEntry) out() string { return path.Clean(e.Gen.Go.Out) }

func queryName() *regexp.Regexp { return regexp.MustCompile(`(?m)^-- name: \S+ :\w+`) }

// checkLayout holds what sqlc writes to exactly what sqlc writes: the only Go files in an output directory are db.go,
// models.go and one NAME.sql.go for each query file that names at least one query (the generated gate then holds those to
// the bytes sqlc writes, so a hand-written file cannot pass as generated code). A query file that names no query is
// refused. Each query directory belongs to one entry and each output directory to one entry, the kinds of directory
// listed in quality/rules.json are bound to their exact pair of directories, and there is no sqlc configuration but the
// root one.
func checkLayout(root string, entries []sqlcEntry, rules Rules) ([]Finding, error) {
	var out []Finding
	add := func(where, format string, args ...any) {
		out = append(out, Finding{Rule: RuleQueryLayout, Where: where, Message: fmt.Sprintf(format, args...)})
	}
	extra, err := otherSqlcConfigs(root)
	if err != nil {
		return nil, err
	}
	for _, f := range extra {
		add(f, "a second sqlc configuration: the one sqlc.yaml at the root lists every entry")
	}
	queries, outs := map[string]int{}, map[string]int{}
	for _, e := range entries {
		queries[path.Clean(e.Queries)]++
		outs[e.out()]++
	}
	for dir, n := range queries {
		if n > 1 {
			add(dir, "this query directory is used by %d entries of sqlc.yaml: one entry owns it", n)
		}
	}
	for dir, n := range outs {
		if n > 1 {
			add(dir, "this output directory is used by %d entries of sqlc.yaml: one entry owns it", n)
		}
	}
	for _, e := range entries {
		found, err := checkOutputFiles(root, e)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
		for _, d := range rules.QueryDirs {
			if (path.Clean(e.Queries) == d.Dir) != (e.out() == d.Out) {
				add(e.Queries, "the listed pair is queries %s with output %s: this entry reads %s and writes %s", d.Dir, d.Out, e.Queries, e.out())
			}
		}
	}
	return out, nil
}

// checkOutputFiles compares the Go files of one entry's output directory with the ones sqlc writes.
func checkOutputFiles(root string, e sqlcEntry) ([]Finding, error) {
	var out []Finding
	want := []string{"db.go", "models.go"}
	files, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(e.Queries)))
	if err != nil {
		return nil, fmt.Errorf("sqlc.yaml queries %s: %w", e.Queries, err)
	}
	for _, f := range files {
		name, ok := strings.CutSuffix(f.Name(), ".sql")
		if !ok {
			continue
		}
		body, rerr := os.ReadFile(filepath.Clean(filepath.Join(root, filepath.FromSlash(e.Queries), f.Name())))
		if rerr != nil {
			return nil, rerr
		}
		if !queryName().Match(body) {
			out = append(out, Finding{Rule: RuleQueryLayout, Where: path.Join(e.Queries, f.Name()),
				Message: "a query file names no query (`-- name: X :one`): it makes no generated file, and a hand-written file of the same name would pass as one"})
			continue
		}
		want = append(want, name+".sql.go")
	}
	have, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(e.out())))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for _, f := range have {
		if strings.HasSuffix(f.Name(), ".go") && !slices.Contains(want, f.Name()) {
			out = append(out, Finding{Rule: RuleQueryLayout, Where: path.Join(e.out(), f.Name()),
				Message: "a Go file in an output directory of sqlc that sqlc does not write: output directories hold generated files only"})
		}
	}
	return out, nil
}

// otherSqlcConfigs lists every sqlc configuration file below root except the root one.
func otherSqlcConfigs(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".worktrees", "testdata", "node_modules", "bin":
				return filepath.SkipDir
			}
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr == nil && rel != "sqlc.yaml" && (d.Name() == "sqlc.yaml" || d.Name() == "sqlc.yml" || d.Name() == "sqlc.json") {
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return out, err
}
