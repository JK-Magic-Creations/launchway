package source

// The commits of a change (docs/guide/changes.md): which files a Launch changes, which paths it touches, who wrote the
// commits, read from the mirror of the Repository the Flight was made from. The change record judges risk from them and
// separates duties by them.

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
)

const maxRangePaths = 500

// maxRangeCommits is how many commits deep a range is read (a variable so that a test can lower it).
var maxRangeCommits = 500

// trailerEmail reads the address of a "Co-authored-by: Name <address>" trailer.
var trailerEmail = regexp.MustCompile(`<([^<>\s]+@[^<>\s]+)>`)

// ChangeRange reads the commits from the commit the Environment ran before (from, which may be empty) to the commit launched
// (to). Everyone who wrote or committed a commit in it, or is named as a co-author in one, is an author. With no earlier
// commit, the history up to the commit launched is read, at most maxRangeCommits commits deep: a longer history marks the range
// partial, and a partial range is judged as an unknown one. It reports false when the Repository or the commits cannot be read,
// and when from was given and cannot be read: the change then says it was judged without them.
func (m *Manager) ChangeRange(project, to, from string) (engine.ChangeRange, bool) {
	p := m.c().projects[project]
	if p == nil || !pipeline.IsCommitID(to) {
		return engine.ChangeRange{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := gitOut(ctx, p.dir, "cat-file", "-e", to+"^{commit}"); err != nil {
		return engine.ChangeRange{}, false
	}
	span := to
	if from != "" {
		if !pipeline.IsCommitID(from) {
			return engine.ChangeRange{}, false
		}
		if _, err := gitOut(ctx, p.dir, "cat-file", "-e", from+"^{commit}"); err != nil {
			return engine.ChangeRange{}, false // the earlier Launch's commit is not here: what changed since is not known
		}
		span = from + ".." + to
	}
	out := engine.ChangeRange{}
	// How many commits there are, up to one more than is read.
	count, err := gitOut(ctx, p.dir, "rev-list", "--count", "-n", strconv.Itoa(maxRangeCommits+1), span)
	if err != nil {
		return engine.ChangeRange{}, false
	}
	if n, _ := strconv.Atoi(strings.TrimSpace(count)); n > maxRangeCommits {
		out.Partial, out.Note = true, fmt.Sprintf("more than %d commits", maxRangeCommits)
	}
	var files string
	if from != "" {
		files, err = gitOut(ctx, p.dir, "diff", "--name-only", "-z", "--no-renames", from, to)
	} else {
		files, err = gitOut(ctx, p.dir, "log", "-n", strconv.Itoa(maxRangeCommits), "--name-only", "--format=", "-z", "--no-renames", to)
	}
	if err != nil {
		return engine.ChangeRange{}, false
	}
	seen := map[string]bool{}
	var all []string
	for _, f := range strings.Split(files, "\x00") {
		if f = strings.TrimSpace(f); f != "" && !seen[f] {
			seen[f] = true
			all = append(all, f)
		}
	}
	out.Files = len(all)
	out.Kinds = kindsOf(all) // over every file, before the list of paths is cut
	out.Paths = all[:min(len(all), maxRangePaths)]
	log, err := gitOut(ctx, p.dir, "log", "-n", strconv.Itoa(maxRangeCommits), "--format=%aN%x1f%aE%x1f%cN%x1f%cE%x1f%(trailers:key=Co-authored-by,valueonly,separator=%x1d)%x1e", span)
	if err != nil {
		return engine.ChangeRange{}, false
	}
	have := map[string]bool{}
	add := func(name, email string) {
		key := strings.ToLower(strings.TrimSpace(email))
		if key == "" || have[key] {
			return
		}
		have[key] = true
		out.Authors = append(out.Authors, engine.CommitAuthor{Name: name, Email: strings.TrimSpace(email)})
	}
	for _, rec := range strings.Split(log, "\x1e") {
		parts := strings.Split(strings.TrimSpace(rec), "\x1f")
		if len(parts) < 4 {
			continue
		}
		add(parts[0], parts[1])
		add(parts[2], parts[3])
		if len(parts) > 4 {
			for _, t := range strings.Split(parts[4], "\x1d") {
				if m := trailerEmail.FindStringSubmatch(t); m != nil {
					add(strings.TrimSpace(strings.Split(t, "<")[0]), m[1])
				}
			}
		}
	}
	sort.Slice(out.Authors, func(i, j int) bool {
		return strings.ToLower(out.Authors[i].Email) < strings.ToLower(out.Authors[j].Email)
	})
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
