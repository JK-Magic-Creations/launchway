package source

import (
	"context"
	"errors"
	"fmt"
	"github.com/jk-magic-creations/launchway/internal/egress"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/redact"
	"log/slog"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

// RepositoryCheck is what looking at a repository before connecting it found.
type RepositoryCheck struct {
	OK bool `json:"ok"`
	// Problem says in plain words why the repository could not be read.
	Problem string `json:"problem,omitempty"`
	// Blocked: the address is one this server refuses to fetch from
	// (internal, or local without the server's say-so); BlockedHost is the
	// host an administrator may add to the allowed hosts.
	Blocked       bool     `json:"blocked,omitempty"`
	BlockedHost   string   `json:"blocked_host,omitempty"`
	DefaultBranch string   `json:"default_branch,omitempty"`
	Branches      []string `json:"branches"`
	// HasPipelineFile: the branch (the default branch if none was asked
	// for) has .launchway/pipeline.yaml.
	HasPipelineFile bool `json:"has_pipeline_file"`
	// PipelineFile is the path found, Commit the commit it was read at,
	// Valid whether the file passes the checks a run would make of it, and
	// Problems what does not, each with its file, line and the commit.
	PipelineFile string            `json:"pipeline_file,omitempty"`
	Commit       string            `json:"commit,omitempty"`
	Valid        bool              `json:"valid"`
	Problems     []PipelineProblem `json:"problems"`
}

// PipelineProblem is something wrong in the pipeline file, where it is.
type PipelineProblem struct {
	File    string `json:"file"`
	Line    int    `json:"line,omitempty"`
	Column  int    `json:"column,omitempty"`
	Commit  string `json:"commit"`
	Message string `json:"message"`
}

// CheckRepository reads a repository the way the server would, with the
// server's own Git credentials, without keeping anything: its branches,
// its default branch and whether a branch has a pipeline file. A repository
// that cannot be read is reported in Problem, not as an error.
func CheckRepository(ctx context.Context, repo, branch string) RepositoryCheck {
	out := RepositoryCheck{Branches: []string{}, Problems: []PipelineProblem{}}
	repo = strings.TrimSpace(repo)
	switch {
	case repo == "":
		out.Problem = "give the repository's address"
		return out
	case strings.HasPrefix(repo, "-") || transportRE.MatchString(repo):
		out.Problem = "that is not a Git address; use an https:// or ssh address"
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	env, err := egress.Default.CheckRepo(ctx, repo)
	if err != nil {
		out.Problem = explainBlocked(err)
		if errors.Is(err, egress.ErrBlocked) {
			out.Blocked = true
			if t, perr := egress.ParseRepo(repo); perr == nil {
				out.BlockedHost = t.Host
			}
		}
		slog.Warn("repository check refused", "reason", redact.URLs(err.Error()))
		return out
	}
	text, err := gitRun(ctx, "", env, "", "ls-remote", "--symref", "--heads", "--", repo)
	if err != nil {
		slog.Warn("repository check failed", "git", clipMsg(err.Error()))
		out.Problem = explainGit(err)
		return out
	}
	for _, line := range strings.Split(text, "\n") {
		switch {
		case strings.HasPrefix(line, "ref: refs/heads/"):
			if name, _, ok := strings.Cut(strings.TrimPrefix(line, "ref: refs/heads/"), "\tHEAD"); ok {
				out.DefaultBranch = name
			}
		default:
			if _, ref, ok := strings.Cut(line, "\t"); ok && strings.HasPrefix(ref, "refs/heads/") {
				out.Branches = append(out.Branches, strings.TrimPrefix(ref, "refs/heads/"))
			}
		}
	}
	sort.Strings(out.Branches)
	if len(out.Branches) == 0 {
		out.Problem = "the repository can be reached but has no branches yet; push a first commit"
		return out
	}
	if out.DefaultBranch == "" {
		out.DefaultBranch = out.Branches[0]
		for _, b := range out.Branches {
			if b == "main" || b == "master" {
				out.DefaultBranch = b
				break
			}
		}
	}
	want := branch
	if want == "" {
		want = out.DefaultBranch
	}
	found := false
	for _, b := range out.Branches {
		found = found || b == want
	}
	if !found {
		out.Problem = fmt.Sprintf("the repository has no branch %q; it has %s", want, strings.Join(clipList(out.Branches, 8), ", "))
		return out
	}
	out.OK = true
	files, sha := pipelineFilesOn(ctx, repo, want, env)
	out.Commit = sha
	for _, f := range files {
		if out.PipelineFile == "" {
			out.PipelineFile = f.Path
		}
		out.HasPipelineFile = true
		var err error
		if f.Problem != "" {
			err = errors.New(f.Problem)
		} else {
			_, err = pipeline.Parse([]byte(f.text))
		}
		if err == nil {
			continue
		}
		var ps pipeline.Problems
		if errors.As(err, &ps) {
			for _, p := range ps {
				file := f.Path
				if p.File != "" {
					file = p.File
				}
				out.Problems = append(out.Problems, PipelineProblem{File: file, Line: p.Line, Column: p.Column, Commit: sha, Message: problemText(p)})
			}
		} else {
			out.Problems = append(out.Problems, PipelineProblem{File: f.Path, Commit: sha, Message: err.Error()})
		}
	}
	out.Valid = out.HasPipelineFile && len(out.Problems) == 0
	return out
}

func clipList(l []string, n int) []string {
	if len(l) <= n {
		return l
	}
	return append(append([]string{}, l[:n]...), "...")
}

// checkedFile is a pipeline file of a checked repository with its text.
type checkedFile struct {
	pipelineFile
	text string
}

// pipelineFilesOn fetches the branch's tip into a temporary repository and
// reads every pipeline file there, with the commit. A file that cannot be
// read keeps its Problem. The list is empty if there are none or the tip
// cannot be read.
func pipelineFilesOn(ctx context.Context, repo, branch string, env []string) ([]checkedFile, string) {
	dir, err := os.MkdirTemp("", "launchway-check-")
	if err != nil {
		return nil, ""
	}
	defer os.RemoveAll(dir)
	if _, err := gitRun(ctx, dir, nil, "", "init", "-q"); err != nil {
		return nil, ""
	}
	if _, err := gitRun(ctx, dir, env, "", "fetch", "-q", "--depth=1", "--filter=blob:none", "--", repo, "refs/heads/"+branch); err != nil {
		// A host that cannot filter: fetch the full tip.
		if _, err := gitRun(ctx, dir, env, "", "fetch", "-q", "--depth=1", "--", repo, "refs/heads/"+branch); err != nil {
			return nil, ""
		}
	}
	head, _ := gitRun(ctx, dir, nil, "", "rev-parse", "FETCH_HEAD")
	sha := strings.TrimSpace(head)
	p := &project{dir: dir}
	files, err := p.pipelineFilesAt(ctx, sha)
	if err != nil {
		return nil, sha
	}
	out := make([]checkedFile, 0, len(files))
	for _, f := range files {
		cf := checkedFile{pipelineFile: f}
		if f.Problem == "" {
			text, err := p.readBlob(ctx, f.Blob)
			if err != nil {
				cf.Problem = fmt.Sprintf("%q could not be read", f.Path)
			}
			cf.text = text
		}
		out = append(out, cf)
	}
	return out, sha
}

// explainBlocked says, without detail, that an address is refused.
func explainBlocked(err error) string {
	if errors.Is(err, egress.ErrBlocked) {
		return "this server does not fetch from that address: it is internal to the server's network, or a path on the server. If it is your own Git host, an administrator can add it to the allowed hosts"
	}
	return "that is not an address this server can read; use an https:// or ssh address"
}

// explainGit turns what Git said into a short answer a person can act on.
// What Git said can name hosts, ports and paths of the server's network and
// is not returned; the caller logs it (redacted).
func explainGit(err error) string {
	low := strings.ToLower(err.Error())
	switch {
	case errors.Is(err, context.DeadlineExceeded), strings.Contains(low, "timed out"):
		return "reading the repository took too long"
	case strings.Contains(low, "authentication failed"), strings.Contains(low, "could not read username"),
		strings.Contains(low, "permission denied"), strings.Contains(low, "terminal prompts disabled"):
		return "the server could not sign in to that repository; it uses the Git credentials of the account the server runs as (an SSH key or a credential helper), and they do not give access"
	case strings.Contains(low, "not found"), strings.Contains(low, "does not appear to be a git repository"):
		return "no repository is there; check the address"
	}
	return "the server could not read that repository; check the address and that the server can reach it"
}

func clipMsg(s string) string {
	s = redact.URLs(s)
	s = strings.TrimSpace(s)
	if len(s) > 300 {
		s = s[:300] + "..."
	}
	return s
}

// transportRE finds Git's helper transports (ext::, fd::), which run commands.
var transportRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*::`)

func problemText(p pipeline.Problem) string {
	if p.Path != "" {
		return p.Path + ": " + p.Message
	}
	return p.Message
}
