package source

// The commits of a change (docs/guide/changes.md): which files a Launch changes, which paths it touches, who wrote the
// commits, read from the mirror of the Repository the Flight was made from. The change record judges risk from them and
// separates duties by them.

import (
	"context"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
)

const (
	maxRangePaths   = 500
	maxRangeCommits = 500
)

// ChangeRange reads the commits from the commit the Environment ran before (from, which may be empty) to the commit launched
// (to). With no earlier commit, only the commit launched is read. It reports false when the Repository or the commits cannot
// be read: the change then says it was judged without them.
func (m *Manager) ChangeRange(project, to, from string) (engine.ChangeRange, bool) {
	p := m.c().projects[project]
	if p == nil || !pipeline.IsCommitID(to) {
		return engine.ChangeRange{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := gitOut(ctx, p.dir, "cat-file", "-e", to+"^{commit}"); err != nil {
		return engine.ChangeRange{}, false
	}
	span, base := to, to+"^"
	if pipeline.IsCommitID(from) {
		if _, err := gitOut(ctx, p.dir, "cat-file", "-e", from+"^{commit}"); err == nil {
			span, base = from+".."+to, from
		}
	}
	out := engine.ChangeRange{}
	files, err := gitOut(ctx, p.dir, "diff", "--name-only", "-z", "--no-renames", base, to)
	if err != nil && span == to { // the first commit has no parent
		files, err = gitOut(ctx, p.dir, "show", "--name-only", "--format=", "-z", "--no-renames", to)
	}
	if err != nil {
		return engine.ChangeRange{}, false
	}
	seen := map[string]bool{}
	for _, f := range strings.Split(files, "\x00") {
		if f = strings.TrimSpace(f); f != "" && !seen[f] {
			seen[f] = true
			out.Files++
			if len(out.Paths) < maxRangePaths {
				out.Paths = append(out.Paths, f)
			}
		}
	}
	out.Kinds = kindsOf(out.Paths)
	limit := "500"
	if span == to {
		limit = "1" // no earlier commit: only the one launched
	}
	log, err := gitOut(ctx, p.dir, "log", "-n", limit, "--format=%aN%x1f%aE%x1e", span)
	if err != nil {
		return engine.ChangeRange{}, false
	}
	have := map[string]bool{}
	for _, rec := range strings.Split(log, "\x1e") {
		parts := strings.Split(strings.TrimSpace(rec), "\x1f")
		if len(parts) != 2 {
			continue
		}
		key := strings.ToLower(parts[1])
		if key == "" || have[key] {
			continue
		}
		have[key] = true
		out.Authors = append(out.Authors, engine.CommitAuthor{Name: parts[0], Email: parts[1]})
	}
	sort.Slice(out.Authors, func(i, j int) bool { return out.Authors[i].Email < out.Authors[j].Email })
	return out, true
}

// kindsOf says what kinds of thing the paths touch, for the rules that ask: database (migrations, SQL), infrastructure
// (Terraform, Ansible) and chart (Helm).
func kindsOf(paths []string) []string {
	got := map[string]bool{}
	for _, p := range paths {
		lp := strings.ToLower(p)
		switch {
		case strings.HasPrefix(lp, "migrations/") || strings.Contains(lp, "/migrations/") || path.Ext(lp) == ".sql":
			got["database"] = true
		case path.Ext(lp) == ".tf" || strings.HasPrefix(lp, "terraform/") || strings.HasPrefix(lp, "infra/") || strings.HasPrefix(lp, "ansible/"):
			got["infrastructure"] = true
		case strings.HasPrefix(lp, "charts/") || strings.HasSuffix(lp, "chart.yaml"):
			got["chart"] = true
		}
	}
	var out []string
	for k := range got {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
