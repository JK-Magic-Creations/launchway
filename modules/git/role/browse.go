package role

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/credshape"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// The read operations: refs, commits, trees, files, comparisons and blame. Each is one or a few Git processes run with the server's
// hardened invocation (the fixed environment and settings of every Git command, no hooks), with a time bound and an output bound, under
// a lease on the repository and a slot (see BrowseLimits). Every ref and path the caller gives is checked before Git sees it, comes
// after `--end-of-options` or `--`, and is a literal (never a pattern or a revision expression). Nothing here walks a whole history or
// a whole tree: each answer stops at a bound and says that it did.

// newReadLimiter makes the limiter of the reads: their own share of concurrent Git processes, and one caller's share of that.
func newReadLimiter(l Limits, clk clock.Clock) *limiter {
	return newLimiter(Limits{MaxConcurrent: l.Browse.MaxConcurrent, MaxPerCaller: l.Browse.MaxPerCaller, MaxPending: l.Browse.MaxPending}, clk)
}

// newOrgLimiter makes the limiter that keeps one Organization from taking every slot of the reads: it counts the reads of each
// Organization, in the place of the callers.
func newOrgLimiter(l Limits, clk clock.Clock) *limiter {
	return newLimiter(Limits{MaxConcurrent: l.Browse.MaxConcurrent, MaxPerCaller: l.Browse.MaxPerOrg, MaxPending: l.Browse.MaxPending}, clk)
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
	return s.readWithin(ctx, c, s.limits.Browse.Total, fn)
}

// readWithin is read for one that may take up to total.
func (s *Server) readWithin(ctx context.Context, c gitview.Caller, total time.Duration, fn func(ctx context.Context, r reader) error) error {
	if !s.requests.begin(s.stopped, 0) {
		return gitview.ErrBusy
	}
	defer s.requests.done()
	l, err := s.storage.acquire(c.Organization, c.Repository)
	switch {
	case errors.Is(err, ErrNotFound):
		return gitview.NoRepository()
	case errors.Is(err, ErrImportBusy):
		return gitview.ErrBusy
	case err != nil:
		return err
	}
	defer l.release()
	if err = l.verify(); err != nil {
		if errors.Is(err, ErrNotFound) {
			return gitview.NoRepository()
		}
		return err
	}
	lim := s.limits.Browse
	ctx, cancel := context.WithTimeout(ctx, total)
	defer cancel()
	leave, err := s.reads.admit()
	if err != nil {
		return gitview.ErrBusy
	}
	defer leave()
	org, err := s.orgReads.acquire(ctx, c.Organization.String(), lim.QueueWait, l.gone())
	if err != nil {
		return slotError(err)
	}
	defer org()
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
		return gitview.NoRepository()
	case errors.Is(err, errCallerCap), errors.Is(err, errBusy):
		return gitview.ErrBusy
	}
	return err
}

// errCut is what a writer returns when it has all it was to keep, so that the process that writes to it is ended.
var errCut = errors.New("role: the output was cut")

// capWriter keeps the first max bytes written to it and ends the writer once it has them.
type capWriter struct {
	buf io.Writer
	n   int64
	max int64
	cut bool
}

func (w *capWriter) Write(p []byte) (int, error) {
	if room := w.max - w.n; int64(len(p)) > room {
		n, err := w.buf.Write(p[:max(room, 0)])
		w.n += int64(n)
		w.cut = true
		return n, errors.Join(errCut, err)
	}
	n, err := w.buf.Write(p)
	w.n += int64(n)
	return n, err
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
	return r.execute(ctx, maxBytes, stdin, gitCommand{args: args})
}

// execute is runCut for a command that says more than its arguments; the repository is the reader's.
func (r reader) execute(ctx context.Context, maxBytes int64, stdin string, cmd gitCommand) (out []byte, cut bool, err error) {
	var stdout bytes.Buffer
	cut, err = r.executeTo(ctx, &stdout, maxBytes, stdin, cmd)
	return stdout.Bytes(), cut, err
}

// executeTo is execute with the command's output written where it is asked, at most maxBytes of it.
func (r reader) executeTo(ctx context.Context, stdout io.Writer, maxBytes int64, stdin string, cmd gitCommand) (cut bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, r.lim.Timeout)
	defer cancel()
	var stderr bytes.Buffer
	w := &capWriter{buf: stdout, max: maxBytes}
	name := cmd.args[0]
	cmd.repo, cmd.gitDir, cmd.args = r.path, r.path, append([]string{"--literal-pathspecs"}, cmd.args...)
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
		return true, nil
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return false, fmt.Errorf("%w: %w: the read took longer than %s", gitview.ErrTooSlow, gitview.ErrTooLarge, r.lim.Timeout)
	case err != nil:
		return false, &gitFailure{Args: name, Stderr: strings.TrimSpace(stderr.String()), Cause: err}
	}
	return false, nil
}

// gitFailure is a Git command of a read that ended with an error.
type gitFailure struct {
	Args, Stderr string
	Cause        error
}

// Error is what Git said of itself and what became of it: a signal is seldom told by Git. It is written to logs.
func (e *gitFailure) Error() string {
	said := ownWords(e.Stderr)
	if said != "" {
		said += " "
	}
	return "git " + e.Args + " failed: " + said + "(" + e.Cause.Error() + ")"
}

// userInfo is who an address is opened as: a token may stand there alone, which credshape does not know for one.
var userInfo = regexp.MustCompile(`://[^/\s@]+@`)

// ownWords are the lines in which Git says what is wrong, without the credentials in them and cut to maxText. The other lines are left out: in
// some of them Git repeats what a file of the repository holds, such as an attribute it does not know.
func ownWords(stderr string) string {
	var own []string
	for line := range strings.SplitSeq(stderr, "\n") {
		if strings.HasPrefix(line, "fatal: ") || strings.HasPrefix(line, "error: ") {
			own = append(own, line)
		}
	}
	return clip(userInfo.ReplaceAllString(credshape.Redact(strings.Join(own, "; ")), "://[redacted]@"))
}

func (e *gitFailure) Unwrap() error { return e.Cause }

// Is says a failed command is a gitview.ErrCommandFailed, which a reader outside the role tests for. One that did not end by itself says nothing of
// what was read: it is a Git server that did not answer (gitview.ErrUnreachable) and may at the next try.
func (e *gitFailure) Is(target error) bool {
	return target == gitview.ErrCommandFailed || (target == gitview.ErrUnreachable || target == gitview.ErrNotReady) && !e.ended()
}

// ended says whether Git ended by itself, with whatever status: it was started and was not killed.
func (e *gitFailure) ended() bool {
	var status interface{ ExitCode() int }
	return errors.As(e.Cause, &status) && status.ExitCode() > 0
}

// commit resolves a branch, a tag or a commit id to the id of a commit. A name is looked up only as a branch or a tag by its full
// ref name, never as an abbreviated object id; a commit id must be a whole one and a commit that a branch or a tag reaches, so a commit
// that no ref holds any more (a branch deleted, a history rewritten to take a secret out) is not readable by its id.
func (r reader) commit(ctx context.Context, rev string) (string, error) {
	if err := gitview.CheckRev(rev); err != nil {
		return "", err
	}
	if gitview.CheckCommitID(rev) == nil {
		return r.reachable(ctx, rev)
	}
	for _, full := range refCandidates(rev) {
		if id, err := r.commitAt(ctx, full); err != nil || id != "" {
			return id, err
		}
	}
	return "", gitview.Missing("there is no branch, tag or commit %q", rev)
}

// commitAt is the commit that the ref of a full name ends at, or empty when there is no such ref or it ends at no commit. The ref is looked for by its
// name alone: rev-parse takes refs/tags/v1, when there is no such tag, for a branch that is itself named refs/tags/v1.
func (r reader) commitAt(ctx context.Context, full string) (string, error) {
	at := full
	if full != "HEAD" {
		out, err := r.run(ctx, "", "for-each-ref", "--count=1", "--format=%(objectname) %(objecttype) %(refname)", "--", full)
		f := refLines(string(out), 3)
		if err != nil || len(f) != 1 || f[0][2] != full {
			return "", unanswered(err)
		}
		if at = f[0][0]; f[0][1] == "commit" {
			return at, nil
		}
	}
	out, err := r.run(ctx, "", "rev-parse", "--verify", "--quiet", "--end-of-options", at+"^{commit}")
	id := strings.TrimSpace(string(out))
	if err != nil || gitview.CheckCommitID(id) != nil {
		return "", unanswered(err)
	}
	return id, nil
}

// unanswered is the error of a Git command that says nothing of what was asked: it took too long, or Git could not be started or was killed. It is
// nil when Git ended by itself: it looked, and what was asked for is not there or cannot be read.
func unanswered(err error) error {
	var failed *gitFailure
	if errors.As(err, &failed) && failed.ended() {
		return nil
	}
	return err
}

// refLines cuts what for-each-ref wrote into its lines, and each into its fields, the name of the ref last. It is cut at the newline and the ASCII
// space alone: Git allows neither in a name, nor another control character of ASCII, and allows every other space.
func refLines(out string, fields int) [][]string {
	var lines [][]string
	for line := range strings.SplitSeq(out, "\n") {
		if f := strings.SplitN(line, " ", fields); line != "" && len(f) == fields {
			lines = append(lines, f)
		}
	}
	return lines
}

// refCandidates are the full names a branch or tag name may stand for.
func refCandidates(rev string) []string {
	switch {
	case rev == "HEAD", strings.HasPrefix(rev, "refs/heads/"), strings.HasPrefix(rev, "refs/tags/"):
		return []string{rev}
	}
	return []string{"refs/heads/" + rev, "refs/tags/" + rev}
}

// reachable says the whole commit id names a commit that a branch or a tag reaches. A yes is kept for a short while.
func (r reader) reachable(ctx context.Context, id string) (string, error) {
	key := lastKey{repo: r.org.String() + "/" + r.repo.String(), commit: id}
	if r.s.lasts.reachedAt(key, r.s.clock.Now()) {
		return id, nil
	}
	out, err := r.run(ctx, "", "rev-parse", "--verify", "--quiet", "--end-of-options", id+"^{commit}")
	if lost := unanswered(err); lost != nil {
		return "", lost
	}
	if err != nil || strings.TrimSpace(string(out)) != id {
		return "", gitview.Missing("there is no branch, tag or commit %q", id)
	}
	held, err := r.run(ctx, "", "for-each-ref", "--count=1", "--format=%(refname)", "--contains="+id, "--", "refs/heads/", "refs/tags/")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(string(held)) == "" {
		return "", gitview.Missing("there is no branch, tag or commit %q", id)
	}
	r.s.lasts.reachedPut(key, r.s.clock.Now())
	return id, nil
}

// maxText is the most of a subject, an author's name or a tag's message a read keeps: a commit may hold a message of megabytes, and a
// list of thousands of entries must not carry it for each.
const maxText = 1024

// clip is the text cut to maxText bytes (at a character) and copied, so that it holds no more than it says of the output it was cut from.
func clip(s string) string {
	if len(s) > maxText {
		s = s[:maxText]
		for i := 0; i < utf8.UTFMax && !utf8.ValidString(s); i++ {
			s = s[:len(s)-1]
		}
	}
	return strings.Clone(s)
}

// errRecord is Git's output that is not the records that were asked for.
var errRecord = errors.New("role: Git wrote a record that is not a commit")

// logFormat is what a log of commits is read with, and every field of it ends with a NUL (Git's -z): id, parents, author time, committer
// time, author, committer and subject. A NUL cannot be in any of them, as Git reads a header and a subject as C strings, so each record
// is exactly logFields tokens whatever the text holds, and the ids are checked to be hexadecimal.
const (
	logFormat = "--format=%H%x00%P%x00%aI%x00%cI%x00%an%x00%cn%x00%s"
	logFields = 7
)

func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

// splitRecords splits NUL-terminated output into whole records of n fields. A cut output may end inside a record, which is dropped; the
// output of a command that ended whole holds only whole records.
func splitRecords(raw []byte, n int, cut bool) ([][]string, error) {
	toks := strings.Split(string(raw), "\x00")
	toks = toks[:len(toks)-1] // what follows the last NUL: nothing, or the start of a record that was cut
	if len(toks)%n != 0 {
		if !cut {
			return nil, errRecord
		}
		toks = toks[:len(toks)/n*n]
	}
	out := make([][]string, 0, len(toks)/n)
	for i := 0; i < len(toks); i += n {
		out = append(out, toks[i:i+n])
	}
	return out, nil
}

// entryOfFields is the commit of the fields of logFormat, or an error when its id or a parent is not an object id.
func entryOfFields(f []string) (gitview.CommitEntry, error) {
	parents := strings.Fields(f[1])
	for _, id := range append([]string{f[0]}, parents...) {
		if gitview.CheckCommitID(id) != nil {
			return gitview.CommitEntry{}, errRecord
		}
	}
	return gitview.CommitEntry{
		CommitSummary: gitview.CommitSummary{ID: f[0], Author: clip(f[4]), AuthoredAt: parseTime(f[2]), Subject: clip(f[6])},
		Committer:     clip(f[5]), CommittedAt: parseTime(f[3]), Parents: parents,
	}, nil
}

// parseLog reads the records of logFormat.
func parseLog(raw []byte, cut bool) ([]gitview.CommitEntry, error) {
	recs, err := splitRecords(raw, logFields, cut)
	if err != nil {
		return nil, err
	}
	out := make([]gitview.CommitEntry, 0, len(recs))
	for _, f := range recs {
		e, err := entryOfFields(f)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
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

// Names are every branch and tag by full name. The commit of a tag with a message of its own is what the tag points to.
func (s *Server) Names(ctx context.Context, c gitview.Caller) ([]gitview.RefAt, error) {
	var out []gitview.RefAt
	err := s.read(ctx, c, func(ctx context.Context, r reader) error {
		raw, err := r.run(ctx, "", "for-each-ref", "--format=%(objectname) %(*objectname) %(refname)", "--", headBranch, tagRefs)
		if err != nil {
			return err
		}
		out = namesIn(string(raw))
		return nil
	})
	return out, err
}

const tagRefs = "refs/tags/"

// namesIn reads the lines of for-each-ref: the object of a ref, what that points to when it is a tag with a message and else nothing, and the full ref.
func namesIn(lines string) []gitview.RefAt {
	var out []gitview.RefAt
	for _, f := range refLines(lines, 3) {
		out = append(out, gitview.RefAt{Ref: f[2], Commit: cmp.Or(f[1], f[0])})
	}
	return out
}

func (r reader) refs(ctx context.Context, q gitview.RefQuery, prefix string) (gitview.RefPage, error) {
	raw, err := r.run(ctx, "", "for-each-ref", "--format=%(refname)", "--", prefix)
	if err != nil {
		return gitview.RefPage{}, err
	}
	var names []string
	lq := strings.ToLower(q.Contains)
	for _, f := range refLines(string(raw), 1) {
		name := f[0]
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
	page := gitview.RefPage{Items: items, More: more}
	if err == nil {
		err = fits(page, r.lim.MaxAnswer)
	}
	return page, err
}

// browseRefFormat is what the tips of refs are read with, one line for each ref and a NUL after each field. A line cannot hold a NUL or a
// newline in a name or a subject (Git reads them as one-line C strings), so a line is exactly refFields fields whatever the text holds.
const (
	browseRefFormat = "--format=%(refname)%00%(objectname)%00%(objecttype)%00%(*objectname)%00%(*objecttype)%00%(authorname)%00%(*authorname)%00" +
		"%(authordate:iso-strict)%00%(*authordate:iso-strict)%00%(subject)%00%(*subject)"
	refFields = 11
)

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
	for _, line := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		if line == "" {
			continue
		}
		f := strings.Split(line, "\x00")
		if len(f) != refFields || !want[f[0]] || gitview.CheckCommitID(f[1]) != nil || (f[3] != "" && gitview.CheckCommitID(f[3]) != nil) {
			return nil, errRecord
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
	name := strings.Clone(strings.TrimPrefix(f[0], prefix))
	ref := gitview.Ref{Name: name, Kind: q.Kind, IsDefault: q.Kind == "branch" && name == q.Default, Ahead: -1, Behind: -1}
	tip := gitview.CommitSummary{ID: f[1], Author: clip(f[5]), AuthoredAt: parseTime(f[7]), Subject: clip(f[9])}
	if f[2] == "tag" {
		ref.Annotated, ref.TagMessage = true, clip(f[9])
		tip = gitview.CommitSummary{ID: f[3], Author: clip(f[6]), AuthoredAt: parseTime(f[8]), Subject: clip(f[10])}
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
	if base == "" && q.Default != "" {
		base = headBranch + q.Default // the full name: a branch may be named "@", or as a commit id is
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
		args := []string{"log", "-z", "--skip=" + strconv.Itoa(q.Skip), "-n", strconv.Itoa(q.Limit + 1), logFormat, tip, "--"}
		if p != "" {
			args = append(args, p)
		}
		raw, rerr := r.run(ctx, "", args...)
		if rerr != nil {
			return rerr
		}
		items, rerr := parseLog(raw, false)
		if rerr != nil {
			return rerr
		}
		page = gitview.CommitPage{Tip: tip, More: len(items) > q.Limit, Items: items[:min(len(items), q.Limit)]}
		return fits(page, r.lim.MaxAnswer)
	})
	return page, err
}

// fits refuses an answer that is larger than the bound once written as JSON.
func fits(v any, maxBytes int64) error {
	// The answer is encoded into a writer that only counts and that ends the encoding at the bound, so the check never holds the answer
	// a second time in memory, and a huge one costs no more than the bound.
	w := &countWriter{max: maxBytes}
	if err := json.NewEncoder(w).Encode(v); err != nil {
		if errors.Is(err, errCut) {
			return gitview.ErrTooLarge
		}
		return err
	}
	return nil
}

// countWriter counts what is written to it and fails with errCut once it is more than max.
type countWriter struct{ n, max int64 }

func (w *countWriter) Write(p []byte) (int, error) {
	w.n += int64(len(p))
	if w.n > w.max {
		return 0, errCut
	}
	return len(p), nil
}
