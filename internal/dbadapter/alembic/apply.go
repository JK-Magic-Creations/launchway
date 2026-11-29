package alembic

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/dbadapter"
)

// Failure messages are cut to this many bytes before they enter a result.
const maxFailureText = 1000

var versionLine = regexp.MustCompile(`(?i)\balembic\s+(\d[0-9A-Za-z.+-]{0,40})`)

// Describe asks Alembic for its version. The family comes from the address.
func (r *Runner) Describe(ctx context.Context) (dbadapter.Describe, error) {
	out, err := r.Run(ctx, "--version")
	if err != nil {
		return dbadapter.Describe{}, err
	}
	m := versionLine.FindStringSubmatch(out.Stdout + "\n" + out.Stderr)
	if out.ExitCode != 0 || m == nil {
		return dbadapter.Describe{}, errors.New("could not read the Alembic version")
	}
	fam := dbadapter.Family(r.URL)
	return dbadapter.Describe{
		Engine:           "alembic",
		EngineVersion:    m[1],
		Family:           fam,
		Verbs:            []dbadapter.Verb{dbadapter.VerbDescribe, dbadapter.VerbCurrent, dbadapter.VerbPending, dbadapter.VerbPreview, dbadapter.VerbApply, dbadapter.VerbVerify},
		TransactionalDDL: fam == "postgresql",
	}, nil
}

// stateError is a failure of a read command, already shaped as a result error.
type stateError struct{ e dbadapter.Error }

func (s *stateError) Error() string { return s.e.Message }

func (r *Runner) failureOf(out Output, what string) *stateError {
	if f := FindFailure(out.Stdout); f != nil || out.ExitCode != 0 {
		if f != nil && f.UnknownRevision != "" {
			return &stateError{dbadapter.Error{Kind: dbadapter.ErrUnknownRevision,
				Message: fmt.Sprintf("the database is at revision %q, which these change files do not have", f.UnknownRevision)}}
		}
		msg := what + " failed"
		if f != nil {
			msg += ": " + r.CleanText(f.Message, out.StdoutTruncated)
		} else if t := lastLine(out.Stderr); t != "" {
			msg += ": " + r.CleanText(t, out.StderrTruncated)
		}
		return &stateError{dbadapter.Error{Kind: dbadapter.ErrFailed, Message: cut(msg, maxFailureText)}}
	}
	return nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func (r *Runner) read(ctx context.Context, what string, args ...string) ([]Revision, error) {
	out, err := r.Run(ctx, args...)
	if err != nil {
		return nil, &stateError{dbadapter.Error{Kind: dbadapter.ErrFailed, Message: cut(err.Error(), maxFailureText)}}
	}
	if se := r.failureOf(out, what); se != nil {
		return nil, se
	}
	if out.StdoutTruncated {
		return nil, &stateError{dbadapter.Error{Kind: dbadapter.ErrFailed, Message: what + " printed more than the helper reads"}}
	}
	revs, perr := ParseRevisions(out.Stdout)
	if perr != nil {
		return nil, &stateError{dbadapter.Error{Kind: dbadapter.ErrFailed, Message: cut(what+": "+perr.Error(), maxFailureText)}}
	}
	return revs, nil
}

// Heads returns the heads of the change files ("alembic heads -v").
func (r *Runner) Heads(ctx context.Context) ([]Revision, error) {
	return r.read(ctx, "alembic heads", "heads", "-v")
}

// Current returns the revisions the database is at ("alembic current -v"). An
// empty database gives none. A revision the files do not know is an error of
// kind unknown_revision.
func (r *Runner) Current(ctx context.Context) ([]Revision, error) {
	return r.read(ctx, "alembic current", "current", "-v")
}

// History returns every revision of the files ("alembic history -v -r
// base:heads"), newest first.
func (r *Runner) History(ctx context.Context) ([]Revision, error) {
	return r.read(ctx, "alembic history", "history", "-v", "-r", "base:heads")
}

// ErrorOf returns the result error a failed read carries (unknown_revision,
// for one), and false for an error that is not one.
func ErrorOf(err error) (dbadapter.Error, bool) {
	var se *stateError
	if errors.As(err, &se) {
		return se.e, true
	}
	return dbadapter.Error{}, false
}

func asError(err error) dbadapter.Error {
	var se *stateError
	if errors.As(err, &se) {
		return se.e
	}
	return dbadapter.Error{Kind: dbadapter.ErrFailed, Message: cut(err.Error(), maxFailureText)}
}

// ApplyOptions controls Apply.
type ApplyOptions struct {
	Target        string // "heads" when empty
	Transactional bool   // the family's DDL is transactional: a failed try left nothing behind, so it may be retried
	Retries       int    // tries after the first, on a lock timeout only; 0 means none
	SQLPath       string // where to write the preview SQL; no preview when empty
	// Backoff is the wait before retry n (1-based). DefaultBackoff when nil.
	Backoff func(n int) time.Duration
	// Sleep waits for d or until ctx ends. It is a field so tests need not wait.
	Sleep func(ctx context.Context, d time.Duration) error
	// RetryBudget is the longest the whole retrying may take, from the first
	// failed try; DefaultRetryBudget when zero. Retries bounds the count, this
	// bounds the time.
	RetryBudget time.Duration
	// Now is the clock; time.Now when nil. A field so tests need not wait.
	Now func() time.Time
	// BeforeUpgrade is called before every try of "alembic upgrade", the first
	// and each retry. An error stops the apply with kind failed: it is how the
	// caller says "the lock is gone". Nothing has run when it is called.
	BeforeUpgrade func(ctx context.Context) error
}

// DefaultRetryBudget is the longest retrying on a lock timeout goes on.
const DefaultRetryBudget = 15 * time.Minute

// DefaultRereadTimeout is how long the re-read of "current" after a failure
// may take. It is its own short limit: the step may already be cancelled.
const DefaultRereadTimeout = 30 * time.Second

// ValidTarget says whether target is something Apply accepts: "heads", "head"
// or a revision id in the form Alembic prints. It is checked before anything
// else, because a target such as "--sql" or "+1" would be handed to Alembic as
// an option or a relative step.
func ValidTarget(target string) bool {
	if target == "heads" || target == "head" {
		return true
	}
	return validID(target) && target[0] != '-' && target[0] != '.'
}

// DefaultBackoff doubles from 5 seconds up to 2 minutes, with up to a quarter
// of jitter. Ten retries take about 13 minutes.
func DefaultBackoff(n int) time.Duration {
	d := 5 * time.Second << min(n-1, 5)
	if d > 2*time.Minute {
		d = 2 * time.Minute
	}
	return d + time.Duration(rand.Int64N(int64(d/4)+1))
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

var lockTimeout = regexp.MustCompile(`(?i)lock timeout|55P03|LockNotAvailable|could not obtain lock`)

// finalErrorLine returns the last line of s that is the error itself:
// SQLAlchemy prints "[SQL: ...]", "[parameters: ...]" and a "(Background on
// this error ...)" line after its message, and those are skipped.
func finalErrorLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" || strings.HasPrefix(l, "[SQL") || strings.HasPrefix(l, "[parameters") || strings.HasPrefix(l, "(Background on this error") {
			continue
		}
		return l
	}
	return ""
}

// safeToRetry says whether the failed attempt can be run again: it was a lock
// timeout (named by the final error line, not by anything the migration
// printed), Alembic itself said it assumed transactional DDL, and no change
// ran to its end (at most one "Running upgrade" line, the change that was in
// progress). Anything else may have left committed work behind. This is
// stricter than needed: under Alembic's default single transaction a lock
// timeout on the third of three changes rolled everything back, and is still
// not retried, because the log cannot tell that case from one that committed
// along the way.
func safeToRetry(out Output) bool {
	if !lockTimeout.MatchString(finalErrorLine(out.Stderr)) && !lockTimeout.MatchString(finalLineOf(out.Stdout)) {
		return false
	}
	if !strings.Contains(out.Stderr, "Will assume transactional DDL.") || strings.Contains(out.Stderr, "Will assume non-transactional DDL.") {
		return false
	}
	return strings.Count(out.Stderr, "Running upgrade ") <= 1
}

func finalLineOf(s string) string { return lastLine(s) }

var riskyInChange = regexp.MustCompile(`(?i)autocommit_block|\bcommit\b|\bconcurrently\b|transaction_per_migration`)

// retrySafeFiles reads the files of the pending changes and the project's
// env.py, and says whether a retry could run work twice. It is deliberately
// stricter than needed: the word "commit" in a comment, or CONCURRENTLY in a
// string, stops retries too. Work that commits by itself (autocommit_block,
// COMMIT, CREATE INDEX CONCURRENTLY, one transaction per migration, or an
// env.py that never calls begin_transaction and so relies on autocommit) can
// leave committed changes behind while "current" has not moved, and a retry
// would run them again. env.py is looked for next to the directory the change
// files are in (migrations/versions/x.py -> migrations/env.py); when it
// cannot be found there, no retry is allowed. The reason is returned for the
// message.
func (r *Runner) retrySafeFiles(changes []dbadapter.Change) (bool, string) {
	envs := map[string]bool{}
	for _, ch := range changes {
		_, b, err := ReadFile(r.Dir, ch.File)
		if err != nil {
			return false, "a change file could not be read again"
		}
		if m := riskyInChange.Find(b); m != nil {
			return false, fmt.Sprintf("change %s contains %q", ch.ID, m)
		}
		envs[filepath.ToSlash(filepath.Join(filepath.Dir(filepath.Dir(ch.File)), "env.py"))] = true
	}
	if len(envs) == 0 {
		return false, "there are no change files to look at"
	}
	for env := range envs {
		_, b, err := ReadFile(r.Dir, env)
		if err != nil {
			return false, "env.py was not found next to the change files"
		}
		if !strings.Contains(string(b), "begin_transaction") {
			return false, "env.py does not call begin_transaction"
		}
		if riskyInChange.Match(b) {
			return false, "env.py contains work that commits by itself"
		}
	}
	return true, ""
}

func fail(res dbadapter.Result, k dbadapter.ErrorKind, msg string) dbadapter.Result {
	res.OK = false
	res.Error = &dbadapter.Error{Kind: k, Message: cut(msg, maxFailureText)}
	return res
}

// Plan is what Apply works out before it changes anything.
type Plan struct {
	Current []Revision
	Before  []string           // the ids of Current
	Want    []string           // the revisions the database must be at afterwards
	Done    bool               // the database is already at the target
	Changes []dbadapter.Change // the pending changes up to the target, oldest first, with their checksums
}

// Plan reads the state and works out what is pending, running only the
// commands that read: "current", "heads" and "history". It checks that the
// target is valid and that there is one head. Its error carries the kind a
// result gets: unknown_revision, multiple_heads or failed.
func (r *Runner) Plan(ctx context.Context, target string) (Plan, *dbadapter.Error) {
	var p Plan
	if target == "" {
		target = "heads"
	}
	if !ValidTarget(target) {
		return p, &dbadapter.Error{Kind: dbadapter.ErrUnknownRevision, Message: "the target is not heads or a revision id"}
	}
	cur, err := r.Current(ctx)
	if err != nil {
		e := asError(err)
		return p, &e
	}
	p.Current, p.Before = cur, IDs(cur)
	heads, err := r.Heads(ctx)
	if err != nil {
		e := asError(err)
		return p, &e
	}
	headIDs := HeadIDs(heads)
	switch {
	case len(headIDs) == 0:
		return p, &dbadapter.Error{Kind: dbadapter.ErrFailed, Message: "the change files have no head"}
	case len(headIDs) > 1:
		sort.Strings(headIDs)
		return p, &dbadapter.Error{Kind: dbadapter.ErrMultipleHeads, Message: "the change files have more than one head: " + strings.Join(headIDs, ", ")}
	}
	p.Want = headIDs
	if target != "heads" && target != "head" {
		p.Want = []string{target}
	}
	hist, err := r.History(ctx)
	if err != nil {
		e := asError(err)
		return p, &e
	}
	if p.Want[0] == target && !contains(IDs(hist), target) {
		return p, &dbadapter.Error{Kind: dbadapter.ErrUnknownRevision, Message: fmt.Sprintf("the target %q is not a revision of these change files (a full revision id is needed)", target)}
	}
	if equalSets(p.Before, p.Want) {
		p.Done = true
		return p, nil
	}
	pending := pendingChanges(hist, p.Before, target)
	if len(pending) == 0 {
		return p, &dbadapter.Error{Kind: dbadapter.ErrFailed, Message: "the database is not at the target but no change is pending"}
	}
	changes, err := Changes(r.Dir, OldestFirst(pending))
	if err != nil {
		return p, &dbadapter.Error{Kind: dbadapter.ErrFailed, Message: cut(err.Error(), maxFailureText)}
	}
	p.Changes = changes
	return p, nil
}

// Apply brings the database to the target, in this order, and always returns
// a result (ok or not); its ExitCode is the helper's exit code.
//
//  1. read the revisions the database is at ("current"); one the files do not
//     know refuses with unknown_revision
//  2. read the heads; more than one refuses with multiple_heads
//  3. work out the pending changes from the whole history, and hash their files
//  4. nothing pending: done, nothing run
//  5. write a preview (offline SQL); when Alembic cannot, record why and go on
//  6. run "alembic upgrade", retrying on a lock timeout only when the DDL is
//     transactional and the database is still where it was
//  7. read "current" again and require it to be the target
//
// Steps 1 to 5 change nothing. Alembic's own progress lines give the time each
// change took.
func (r *Runner) Apply(ctx context.Context, opts ApplyOptions) dbadapter.Result {
	res := dbadapter.Result{Format: dbadapter.Format, Verb: dbadapter.VerbApply, Target: opts.Target}
	if res.Target == "" {
		res.Target = "heads"
	}
	finish := func(res dbadapter.Result) dbadapter.Result {
		return dbadapter.MapText(res, func(s string) string { return r.CleanText(s, false) })
	}
	if !ValidTarget(res.Target) {
		res.Target = ""
		return finish(fail(res, dbadapter.ErrUnknownRevision, "the target is not heads or a revision id"))
	}
	plan, perr := r.Plan(ctx, res.Target)
	res.RevisionBefore = plan.Before
	res.RevisionAfter = plan.Before
	if perr != nil {
		return finish(fail(res, perr.Kind, perr.Message))
	}
	cur, want := plan.Current, plan.Want
	if plan.Done {
		res.OK = true
		res.EngineMessages = []string{"no change: the database is at the target"}
		return finish(res)
	}
	for i := range plan.Changes {
		plan.Changes[i].Transactional = opts.Transactional
	}
	res.Changes = plan.Changes

	if opts.SQLPath != "" {
		r.Preview(ctx, &res, cur, res.Target, opts.SQLPath)
	}

	backoff, wait := opts.Backoff, opts.Sleep
	if backoff == nil {
		backoff = DefaultBackoff
	}
	if wait == nil {
		wait = sleep
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	budget := opts.RetryBudget
	if budget <= 0 {
		budget = DefaultRetryBudget
	}
	var firstFailure time.Time
	filesOK, filesWhy := r.retrySafeFiles(res.Changes)
	for try := 0; ; try++ {
		if opts.BeforeUpgrade != nil {
			if berr := opts.BeforeUpgrade(ctx); berr != nil {
				return finish(fail(res, dbadapter.ErrFailed, "not running the upgrade: "+berr.Error()))
			}
		}
		out, rerr := r.Run(ctx, "upgrade", res.Target)
		if rerr == nil && out.ExitCode == 0 {
			r.recordTimings(&res, out)
			break
		}
		res.EngineMessages = tail(r.CleanText(out.Stderr, out.StderrTruncated), dbadapter.MaxEngineMessages)
		if firstFailure.IsZero() {
			firstFailure = now()
		}
		// The step may have been cancelled: the re-read has its own short limit.
		rctx, rcancel := context.WithTimeout(context.WithoutCancel(ctx), orDuration(r.RereadTimeout, DefaultRereadTimeout))
		after, cerr := r.Current(rctx)
		rcancel()
		if cerr == nil {
			res.RevisionAfter = IDs(after)
		} else {
			res.RevisionAfter, res.RevisionAfterUnknown = nil, true
			res.EngineMessages = append(res.EngineMessages, "the revision after the failure could not be read; revision_after is unknown")
		}
		if rerr != nil {
			return finish(fail(res, dbadapter.ErrFailed, rerr.Error()))
		}
		if f := FindFailure(out.Stdout); f != nil && f.UnknownRevision != "" {
			return finish(fail(res, dbadapter.ErrUnknownRevision, fmt.Sprintf("alembic does not know the revision %q", f.UnknownRevision)))
		}
		if !lockTimeout.MatchString(finalErrorLine(out.Stderr)) && !lockTimeout.MatchString(finalLineOf(out.Stdout)) {
			return finish(fail(res, dbadapter.ErrFailed, "alembic upgrade failed: "+r.failureLine(out)))
		}
		// A lock timeout. Retry only if nothing was changed: the DDL is
		// transactional, so the try rolled back, and the database is where it was.
		if !opts.Transactional || !safeToRetry(out) || !filesOK || cerr != nil || !equalSets(res.RevisionAfter, res.RevisionBefore) || try >= opts.Retries || now().Sub(firstFailure) >= budget {
			msg := "alembic upgrade hit a lock timeout"
			if opts.Transactional && !filesOK {
				msg += " and is not retried: " + filesWhy
			}
			if try > 0 {
				msg += fmt.Sprintf(" and gave up after %d retries", try)
			}
			return finish(fail(res, dbadapter.ErrLockTimeout, msg))
		}
		if werr := wait(ctx, backoff(try+1)); werr != nil {
			return finish(fail(res, dbadapter.ErrFailed, "stopped while waiting to retry: "+werr.Error()))
		}
		res.EngineMessages = nil
	}

	after, err := r.Current(ctx)
	if err != nil {
		e := asError(err)
		res.RevisionAfter, res.RevisionAfterUnknown = nil, true
		return finish(fail(res, e.Kind, "alembic upgrade finished but the check failed: "+e.Message))
	}
	res.RevisionAfter = IDs(after)
	if !equalSets(res.RevisionAfter, want) {
		return finish(fail(res, dbadapter.ErrFailed,
			fmt.Sprintf("alembic upgrade finished but the database is at %s, not at %s",
				strings.Join(res.RevisionAfter, ", "), strings.Join(want, ", "))))
	}
	res.OK = true
	return finish(res)
}

func (r *Runner) failureLine(out Output) string {
	if f := FindFailure(out.Stdout); f != nil {
		return r.CleanText(f.Message, out.StdoutTruncated)
	}
	if t := lastLine(out.Stderr); t != "" {
		return cut(r.CleanText(t, out.StderrTruncated), 300)
	}
	return fmt.Sprintf("exit %d", out.ExitCode)
}

// recordTimings fills the engine messages and each change's duration from
// the arrival times of Alembic's "Running upgrade" lines.
func (r *Runner) recordTimings(res *dbadapter.Result, out Output) {
	res.EngineMessages = tail(r.CleanText(out.Stderr, out.StderrTruncated), dbadapter.MaxEngineMessages)
	type stamp struct {
		to string
		at time.Time
	}
	var stamps []stamp
	for _, lt := range out.LineTimes {
		steps, err := ParseUpgradeLog(lt.Line)
		if err != nil || len(steps) != 1 {
			continue
		}
		stamps = append(stamps, stamp{steps[0].To, lt.At})
	}
	finished := time.Now()
	dur := map[string]int64{}
	for i, s := range stamps {
		next := finished
		if i+1 < len(stamps) {
			next = stamps[i+1].at
		}
		dur[s.to] = next.Sub(s.at).Milliseconds()
	}
	for i := range res.Changes {
		res.Changes[i].DurationMS = dur[res.Changes[i].ID]
	}
}

// Preview writes the SQL "alembic upgrade <from>:<target> --sql" prints, or
// records why it could not.
func (r *Runner) Preview(ctx context.Context, res *dbadapter.Result, cur []Revision, target, path string) {
	note := func(msg string) {
		res.PreviewError = &dbadapter.Error{Kind: dbadapter.ErrNotSupported, Message: cut(msg, maxFailureText)}
	}
	from := "base"
	switch len(cur) {
	case 0:
	case 1:
		from = cur[0].ID
	default:
		note("a preview needs one starting revision and the database is at " + fmt.Sprint(len(cur)))
		return
	}
	out, err := r.Run(ctx, "upgrade", from+":"+target, "--sql")
	if err != nil {
		note("alembic could not produce the SQL: " + err.Error())
		return
	}
	if out.ExitCode != 0 {
		note("alembic could not produce the SQL: " + r.failureLine(out))
		return
	}
	if out.StdoutTruncated {
		note(fmt.Sprintf("the SQL is longer than %d bytes", len(out.Stdout)))
		return
	}
	sum, werr := dbadapter.WriteSQL(path, []byte(r.Clean(out.Stdout, false)))
	if werr != nil {
		note(werr.Error())
		return
	}
	res.SQLFile = filepath.Base(path)
	res.SQLSHA256 = sum
}

// pendingChanges returns the revisions that are not the current ones or
// anything they come after, and that the target comes after or is, in the
// order of hist.
func pendingChanges(hist []Revision, current []string, target string) []Revision {
	parents := map[string][]string{}
	for _, r := range hist {
		parents[r.ID] = append(append([]string{}, r.Parents...), r.Dependencies...)
	}
	applied := map[string]bool{}
	stack := append([]string{}, current...)
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if applied[id] {
			continue
		}
		applied[id] = true
		stack = append(stack, parents[id]...)
	}
	// up to the target: a revision is in scope when the target comes after it
	inScope := func(string) bool { return true }
	if target != "heads" && target != "head" {
		reach := map[string]bool{}
		stack := []string{target}
		for len(stack) > 0 {
			id := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if reach[id] {
				continue
			}
			reach[id] = true
			stack = append(stack, parents[id]...)
		}
		inScope = func(id string) bool { return reach[id] }
	}
	var out []Revision
	for _, r := range hist {
		if !applied[r.ID] && inScope(r.ID) {
			out = append(out, r)
		}
	}
	return out
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func equalSets(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	x, y := sorted(a), sorted(b)
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

func sorted(s []string) []string {
	out := append([]string(nil), s...)
	sort.Strings(out)
	return out
}

// tail returns the last n non-empty lines of s, each cut to the message limit.
func tail(s string, n int) []string {
	var lines []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimRight(l, "\r "); l != "" {
			lines = append(lines, cut(l, dbadapter.MaxMessageBytes))
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}
