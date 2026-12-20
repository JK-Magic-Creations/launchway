package role

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// The read operations: refs, commits, trees, files, comparisons and blame. Each is one or a few Git processes run with the server's
// hardened invocation (the fixed environment and settings of every Git command, no hooks), with a time bound and an output bound, under
// a lease on the repository and a slot (see BrowseLimits). Every ref and path the caller gives is checked before Git sees it, comes
// after `--end-of-options` or `--`, and is a literal (never a pattern or a revision expression). Nothing here walks a whole history or
// a whole tree: each answer stops at a bound and says that it did.

// newReadLimiter makes the limiter of the reads: their own share of concurrent Git processes, and one caller's share of that.
func newReadLimiter(l Limits, clk clock.Clock) *limiter {
	return newLimiter(Limits{MaxConcurrent: l.Browse.MaxConcurrent, MaxPerCaller: l.Browse.MaxPerCaller, MaxPending: 4 * l.Browse.MaxConcurrent, RatePerCaller: 1, RateBurst: 1}, clk)
}

// reader runs the Git commands of one read.
type reader struct {
	s    *Server
	path string
	lim  BrowseLimits
	key  string
	repo uuid.UUID
	org  uuid.UUID
}

// read takes the lease on the repository and the two slots a read needs, and runs fn with the reader. The slots are held until fn
// returns.
func (s *Server) read(ctx context.Context, c gitview.Caller, fn func(ctx context.Context, r reader) error) error {
	if !s.requests.begin(s.stopped, 0) {
		return gitview.ErrBusy
	}
	defer s.requests.done()
	l, err := s.storage.acquire(c.Organization, c.Repository)
	switch {
	case errors.Is(err, ErrNotFound):
		return gitview.Missing("there is no such repository")
	case errors.Is(err, ErrImportBusy):
		return gitview.ErrBusy
	case err != nil:
		return err
	}
	defer l.release()
	if err = l.verify(); err != nil {
		if errors.Is(err, ErrNotFound) {
			return gitview.Missing("there is no such repository")
		}
		return err
	}
	lim := s.limits.Browse
	own, err := s.reads.acquire(ctx, c.Key, lim.QueueWait, l.gone())
	if err != nil {
		return slotError(err)
	}
	defer own()
	shared, err := s.slots.acquire(ctx, c.Key, lim.QueueWait, l.gone())
	if err != nil {
		return slotError(err)
	}
	defer shared()
	return fn(ctx, reader{s: s, path: l.path, lim: lim, key: c.Key, repo: c.Repository, org: c.Organization})
}

// slotError says why a read did not get a slot, in the read's own words.
func slotError(err error) error {
	switch {
	case errors.Is(err, errGone):
		return gitview.Missing("there is no such repository")
	case errors.Is(err, errCallerCap), errors.Is(err, errBusy):
		return gitview.ErrBusy
	}
	return err
}

// errCut is what a writer returns when it has all it was to keep, so that the process that writes to it is ended.
var errCut = errors.New("role: the output was cut")

// capWriter keeps the first max bytes written to it and ends the writer once it has them.
type capWriter struct {
	buf *bytes.Buffer
	max int64
	cut bool
}

func (w *capWriter) Write(p []byte) (int, error) {
	if room := w.max - int64(w.buf.Len()); int64(len(p)) > room {
		w.buf.Write(p[:max(room, 0)])
		w.cut = true
		return int(max(room, 0)), errCut
	}
	return w.buf.Write(p)
}

// run runs one Git command of a read and returns what it wrote, which is all of it or the read is refused as too large.
func (r reader) run(ctx context.Context, stdin string, args ...string) ([]byte, error) {
	out, cut, err := r.runCut(ctx, r.lim.MaxOutput, stdin, args...)
	if err == nil && cut {
		return nil, gitview.ErrTooLarge
	}
	return out, err
}

// runCut is run that keeps the first max bytes the command writes and says whether there were more.
func (r reader) runCut(ctx context.Context, maxBytes int64, stdin string, args ...string) (out []byte, cut bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, r.lim.Timeout)
	defer cancel()
	var stdout, stderr bytes.Buffer
	w := &capWriter{buf: &stdout, max: maxBytes}
	cmd := gitCommand{repo: r.path, gitDir: r.path, args: append([]string{"--literal-pathspecs"}, args...)}
	var in *strings.Reader
	if stdin != "" {
		in = strings.NewReader(stdin)
	}
	p := r.s.storage.git.process(cmd, nil, w, &limitedBuffer{buf: &stderr, max: 4 << 10})
	if in != nil {
		p.Stdin = in
	}
	err = r.s.storage.git.runner.Run(ctx, p)
	switch {
	case w.cut:
		return stdout.Bytes(), true, nil
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return nil, false, fmt.Errorf("%w: the read took longer than %s", gitview.ErrTooLarge, r.lim.Timeout)
	case err != nil:
		return stdout.Bytes(), false, &gitFailure{Args: args[0], Stderr: strings.TrimSpace(stderr.String()), Cause: err}
	}
	return stdout.Bytes(), false, nil
}

// gitFailure is a Git command of a read that ended with an error.
type gitFailure struct {
	Args, Stderr string
	Cause        error
}

func (e *gitFailure) Error() string { return "git " + e.Args + " failed: " + e.Stderr }
func (e *gitFailure) Unwrap() error { return e.Cause }

// commit resolves a branch, a tag or a commit id to the id of a commit.
func (r reader) commit(ctx context.Context, rev string) (string, error) {
	if err := gitview.CheckRev(rev); err != nil {
		return "", err
	}
	out, err := r.run(ctx, "", "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")
	id := strings.TrimSpace(string(out))
	if err != nil || gitview.CheckCommitID(id) != nil {
		var f *gitFailure
		if err == nil || errors.As(err, &f) {
			return "", gitview.Missing("there is no branch, tag or commit %q", rev)
		}
		return "", err
	}
	return id, nil
}

const (
	unitSep   = "\x1f"
	recordSep = "\x1e"
)

// logFormat is what a log of commits is read with: id, author, author time, committer, committer time, parents and subject.
const logFormat = "--format=%H%x1f%an%x1f%aI%x1f%cn%x1f%cI%x1f%P%x1f%s%x1e"

func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

// parseLog reads the records of logFormat.
func parseLog(raw []byte) []gitview.CommitEntry {
	var out []gitview.CommitEntry
	for _, rec := range strings.Split(string(raw), recordSep) {
		f := strings.SplitN(strings.TrimLeft(rec, "\n"), unitSep, 7)
		if len(f) < 7 {
			continue
		}
		out = append(out, gitview.CommitEntry{
			CommitSummary: gitview.CommitSummary{ID: f[0], Author: f[1], AuthoredAt: parseTime(f[2]), Subject: f[6]},
			Committer:     f[3], CommittedAt: parseTime(f[4]), Parents: strings.Fields(f[5]),
		})
	}
	return out
}

// Refs lists branches or tags by name, a page at a time. A branch carries how far it is ahead of and behind the base, counted up to a
// bound within a time budget.
func (s *Server) Refs(ctx context.Context, c gitview.Caller, q gitview.RefQuery) (gitview.RefPage, error) {
	prefix := "refs/heads/"
	switch q.Kind {
	case "branch":
	case "tag":
		prefix = "refs/tags/"
	default:
		return gitview.RefPage{}, gitview.Invalid("kind is branch or tag")
	}
	if q.Limit < 1 || q.Limit > 500 {
		return gitview.RefPage{}, gitview.Invalid("a page holds 1 to 500 refs")
	}
	var page gitview.RefPage
	err := s.read(ctx, c, func(ctx context.Context, r reader) (err error) {
		page, err = r.refs(ctx, q, prefix)
		return err
	})
	return page, err
}

func (r reader) refs(ctx context.Context, q gitview.RefQuery, prefix string) (gitview.RefPage, error) {
	raw, err := r.run(ctx, "", "for-each-ref", "--format=%(refname)", "--", prefix)
	if err != nil {
		return gitview.RefPage{}, err
	}
	var names []string
	lq := strings.ToLower(q.Contains)
	for _, name := range strings.Fields(string(raw)) {
		short, ok := strings.CutPrefix(name, prefix)
		if !ok || short <= q.After || (lq != "" && !strings.Contains(strings.ToLower(short), lq)) {
			continue
		}
		names = append(names, name)
	}
	more := len(names) > q.Limit
	names = names[:min(len(names), q.Limit)]
	if len(names) == 0 {
		return gitview.RefPage{Items: []gitview.Ref{}}, nil
	}
	items, err := r.refDetails(ctx, names, prefix, q)
	return gitview.RefPage{Items: items, More: more}, err
}

const browseRefFormat = "--format=%(refname)%1f%(objectname)%1f%(objecttype)%1f%(*objectname)%1f%(*objecttype)%1f%(authorname)%1f%(*authorname)%1f" +
	"%(authordate:iso-strict)%1f%(*authordate:iso-strict)%1f%(subject)%1f%(*subject)%1e"

// refDetails reads the tip of each named ref and counts the branches against the base.
func (r reader) refDetails(ctx context.Context, names []string, prefix string, q gitview.RefQuery) ([]gitview.Ref, error) {
	raw, err := r.run(ctx, "", append([]string{"for-each-ref", browseRefFormat, "--"}, names...)...)
	if err != nil {
		return nil, err
	}
	want := make(map[string]bool, len(names))
	for _, n := range names {
		want[n] = true
	}
	var out []gitview.Ref
	for _, rec := range strings.Split(string(raw), recordSep) {
		f := strings.Split(strings.TrimLeft(rec, "\n"), unitSep)
		if len(f) < 11 || !want[f[0]] {
			continue
		}
		out = append(out, refOf(f, prefix, q))
	}
	if q.Kind == "branch" {
		r.count(ctx, out, q)
	}
	return out, nil
}

// refOf is the Ref of the fields of browseRefFormat. An annotated tag is read through to the commit it names.
func refOf(f []string, prefix string, q gitview.RefQuery) gitview.Ref {
	name := strings.TrimPrefix(f[0], prefix)
	ref := gitview.Ref{Name: name, Kind: q.Kind, IsDefault: q.Kind == "branch" && name == q.Default, Ahead: -1, Behind: -1}
	tip := gitview.CommitSummary{ID: f[1], Author: f[5], AuthoredAt: parseTime(f[7]), Subject: f[9]}
	if f[2] == "tag" {
		ref.Annotated, ref.TagMessage = true, f[9]
		tip = gitview.CommitSummary{ID: f[3], Author: f[6], AuthoredAt: parseTime(f[8]), Subject: f[10]}
		if f[4] != "commit" {
			tip = gitview.CommitSummary{ID: f[3]}
		}
	} else if f[2] != "commit" {
		tip = gitview.CommitSummary{ID: f[1]}
	}
	ref.Tip = tip
	return ref
}

// count sets how far each branch is ahead of and behind the base, up to the bound of the read and within its time budget.
func (r reader) count(ctx context.Context, refs []gitview.Ref, q gitview.RefQuery) {
	base := q.Base
	if base == "" {
		base = q.Default
	}
	if base == "" {
		return
	}
	baseID, err := r.commit(ctx, base)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, r.lim.CountBudget)
	defer cancel()
	for i := range refs {
		if ctx.Err() != nil {
			return
		}
		if refs[i].Tip.ID == baseID {
			refs[i].Ahead, refs[i].Behind = 0, 0
			continue
		}
		refs[i].Ahead, refs[i].Behind, refs[i].CountsBounded = r.aheadBehind(ctx, baseID, refs[i].Tip.ID)
	}
}

// aheadBehind counts the commits head has that base lacks and the reverse, looking at no more than the bound; when there are more the
// counts are at least what is given, and bounded is true. It is -1 and -1 when the count failed.
func (r reader) aheadBehind(ctx context.Context, base, head string) (ahead, behind int, bounded bool) {
	out, err := r.run(ctx, "", "rev-list", "--left-right", "--max-count="+strconv.Itoa(r.lim.MaxCount+1), "--end-of-options", base+"..."+head)
	if err != nil {
		return -1, -1, false
	}
	lines := strings.Fields(string(out))
	if len(lines) > r.lim.MaxCount {
		lines, bounded = lines[:r.lim.MaxCount], true
	}
	for _, l := range lines {
		if strings.HasPrefix(l, "<") {
			behind++
		} else {
			ahead++
		}
	}
	return ahead, behind, bounded
}

// Commits lists the log of a ref a page at a time. A page starts after Skip commits of the log read from Rev, which a later page gives
// as the tip the first page was read from, so the pages of one log do not shift when the branch moves. A log is paged into no deeper
// than MaxSkip.
func (s *Server) Commits(ctx context.Context, c gitview.Caller, q gitview.CommitQuery) (gitview.CommitPage, error) {
	p, err := gitview.CleanPath(q.Path)
	if err != nil {
		return gitview.CommitPage{}, err
	}
	if q.Limit < 1 || q.Limit > 200 || q.Skip < 0 {
		return gitview.CommitPage{}, gitview.Invalid("a page holds 1 to 200 commits")
	}
	var page gitview.CommitPage
	err = s.read(ctx, c, func(ctx context.Context, r reader) error {
		if q.Skip > r.lim.MaxSkip {
			return fmt.Errorf("%w: a log is paged into no deeper than %d commits; give a path or a newer commit", gitview.ErrTooLarge, r.lim.MaxSkip)
		}
		tip, cerr := r.commit(ctx, q.Rev)
		if cerr != nil {
			return cerr
		}
		args := []string{"log", "--skip=" + strconv.Itoa(q.Skip), "-n", strconv.Itoa(q.Limit + 1), logFormat, tip, "--"}
		if p != "" {
			args = append(args, p)
		}
		raw, rerr := r.run(ctx, "", args...)
		if rerr != nil {
			return rerr
		}
		items := parseLog(raw)
		page = gitview.CommitPage{Tip: tip, More: len(items) > q.Limit, Items: items[:min(len(items), q.Limit)]}
		return nil
	})
	return page, err
}
