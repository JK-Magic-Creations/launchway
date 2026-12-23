package role

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// A commit of files the server was given is made in two steps. PrepareWrite puts the commit together beside the repository and changes
// nothing in it; PublishWrite gives the commit's pack to the same receive-pack a push is given to, with the same checks, so there is no
// second way for a ref to move. Between the two the caller holds the rules of the repository's refs, and writes down what is about to
// happen.

const (
	// WritesAtOnce and writesPerOrg are how many commits are put together at once, in all and for one Organization. A commit's place in the
	// staging directory holds its texts, their objects and an index of the repository's files, so this bounds what one Organization takes. The
	// caller may hold a connection to the database while it asks, so the first is less than half of the connections a server has
	// (data.DefaultMaxConns, which cmd/server holds it to), and one more than may be is told to try again at once: it does not wait with a connection in its hand.
	WritesAtOnce, writesPerOrg = 4, 2
	// prepareTime is how long a commit may take to be put together, with every wait in it.
	prepareTime = 10 * time.Second
	// maxWritePack is the largest pack of a commit of files: the most text, stored without gain, and the directories.
	maxWritePack = 48 << 20
	// publishTime is how long Git may take to receive the pack and move the ref.
	publishTime = 30 * time.Second
	// publishWait is the longest a commit waits for a place at Git: the caller was asked about just before, and the answer must still be true.
	publishWait = 5 * time.Second
	// repeatedWalk is how many commits back an earlier answer to the same request is looked for.
	repeatedWalk = 20
)

func newWriteLimiter(clk clock.Clock) *limiter {
	return newLimiter(Limits{MaxConcurrent: WritesAtOnce, MaxPerCaller: writesPerOrg, MaxPending: WritesAtOnce}, clk)
}

// newUnattendedLimiter bounds the commits nobody waits for (gitview.Caller.Unattended) to one place fewer than all, for one Organization and
// for the server: a person's merge or web commit finds a place whatever the jobs of the server do.
func newUnattendedLimiter(clk clock.Clock) *limiter {
	return newLimiter(Limits{MaxConcurrent: WritesAtOnce - 1, MaxPerCaller: writesPerOrg - 1, MaxPending: WritesAtOnce - 1}, clk)
}

// writer puts one commit together.
type writer struct {
	reader
	w    gitview.Write
	area *workArea
	// ids are the blobs of the changes' texts, empty for a change with none.
	ids []string
	// tip is where the branch the commit goes to is, empty when it is not there; parent is what the commit follows.
	ref, tip, parent string
	// read is the commit the caller read: the base, or the parent when the caller named none.
	read string
}

// PrepareWrite makes the commit a write asks for and changes nothing in the repository. The answer is an *gitview.Conflict when the branch
// or a file is not what the caller read, and gitview.ErrBusy when as many commits are being made as may, or when this one took longer than
// prepareTime: it is to be sent again. Nothing is left of it whatever the end.
func (s *Server) PrepareWrite(ctx context.Context, c gitview.Caller, w gitview.Write) (gitview.Prepared, error) {
	w, err := w.Check()
	if err != nil {
		return gitview.Prepared{}, err
	}
	return s.prepared(ctx, c, w, func(ctx context.Context, wr *writer) (gitview.Prepared, error) { return wr.prepare(ctx) })
}

func (w *writer) prepare(ctx context.Context) (gitview.Prepared, error) {
	if w.w.Ref != nil {
		return w.prepareRef(ctx)
	}
	if err := w.hash(ctx); err != nil {
		return gitview.Prepared{}, err
	}
	branch, err := w.tipOf(ctx, w.w.Branch)
	if err != nil {
		return gitview.Prepared{}, err
	}
	if branch == "" {
		if err = w.first(ctx); err != nil {
			return gitview.Prepared{}, err
		}
	}
	if err = w.locate(ctx, branch); err != nil {
		return gitview.Prepared{}, err
	}
	if w.tip != "" && w.tip != w.w.Base {
		done, rerr := w.repeated(ctx)
		if rerr != nil || done.Repeated {
			return done, rerr
		}
	}
	if w.w.NewBranch != "" && w.tip != "" {
		return gitview.Prepared{}, &gitview.Conflict{Branch: w.w.NewBranch, Tip: w.tip, Detail: fmt.Sprintf("there is already a branch %s. Nothing was written", w.w.NewBranch)}
	}
	return w.commitOnto(ctx)
}

// locate finds the ref the commit moves, where it is, and what the commit follows: the commit the caller read for a new branch, and the
// tip of the branch for one that is there.
func (w *writer) locate(ctx context.Context, branch string) error {
	w.ref, w.tip, w.parent = headBranch+w.w.Branch, branch, branch
	if w.w.Base != "" && w.w.Base != branch {
		_, err := w.commit(ctx, w.w.Base)
		if errors.Is(err, gitview.ErrNotFound) {
			return &gitview.Conflict{Branch: w.w.Branch, Tip: branch, Detail: "the commit you read is in no branch of this repository any more. Nothing was written"}
		}
		if err != nil {
			return err
		}
	}
	w.read = w.w.Base
	if w.w.NewBranch != "" {
		if w.w.Base != "" {
			w.parent = w.w.Base
		}
		tip, err := w.tipOf(ctx, w.w.NewBranch)
		if err != nil {
			return err
		}
		w.ref, w.tip = headBranch+w.w.NewBranch, tip
	}
	if w.read == "" {
		w.read = w.parent
	}
	return nil
}

// tipOf is the commit a branch is at, or empty when there is no such branch.
func (w *writer) tipOf(ctx context.Context, branch string) (string, error) {
	full := headBranch + branch
	raw, err := w.run(ctx, "", "for-each-ref", "--format=%(objectname) %(refname)", "--", full)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if id, name, ok := strings.Cut(line, " "); ok && name == full && gitview.CheckCommitID(id) == nil {
			return id, nil
		}
	}
	return "", nil
}

// first allows the commit of a branch that is not there: only the first commit of a repository with no branch, on its default branch.
func (w *writer) first(ctx context.Context) error {
	raw, err := w.run(ctx, "", "for-each-ref", "--count=1", "--format=%(refname)", "--", headBranch)
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(raw)) != "" {
		return gitview.Missing("there is no branch %q", w.w.Branch)
	}
	if w.w.Base != "" || w.w.NewBranch != "" {
		return gitview.Invalid("the repository is empty: its first commit has no base and goes to the default branch")
	}
	raw, err = w.run(ctx, "", "symbolic-ref", "HEAD")
	if err != nil {
		return err
	}
	if def := strings.TrimSpace(string(raw)); def != headBranch+w.w.Branch {
		return gitview.Invalid("the repository is empty: its first commit goes to the default branch, %s", strings.TrimPrefix(def, headBranch))
	}
	return nil
}

// git runs a command in the commit's own place.
func (w *writer) git(ctx context.Context, stdin string, args ...string) (string, error) {
	out, cut, err := w.execute(ctx, w.lim.MaxOutput, stdin, gitCommand{args: args, work: w.area})
	if err == nil && cut {
		err = gitview.ErrTooLarge
	}
	return strings.TrimSpace(string(out)), err
}

// hash makes the blobs of the texts, in one process.
func (w *writer) hash(ctx context.Context) error {
	w.ids = make([]string, len(w.w.Changes))
	var in strings.Builder
	var of []int
	for i, c := range w.w.Changes {
		content, size, ok := c.Content()
		if !ok {
			continue
		}
		p, err := w.area.put(i, content, size)
		if err != nil {
			return err
		}
		in.WriteString(p + "\n")
		of = append(of, i)
	}
	if len(of) == 0 {
		return nil
	}
	// The text is kept as it was given: no filter of the repository's attributes runs on it.
	out, err := w.git(ctx, in.String(), "hash-object", "-w", "--no-filters", "--stdin-paths")
	if err != nil {
		return err
	}
	ids := strings.Fields(out)
	if len(ids) != len(of) {
		return errRecord
	}
	for i, n := range of {
		w.ids[n] = ids[i]
	}
	return nil
}

// touched are the paths the write reads and writes.
func (w *writer) touched() []string {
	var out []string
	for _, c := range w.w.Changes {
		if c.From != "" {
			out = append(out, c.From)
		}
		out = append(out, c.Path)
	}
	return out
}

// commitOnto makes the commit on its parent.
func (w *writer) commitOnto(ctx context.Context) (gitview.Prepared, error) {
	now, err := w.view(ctx, w.parent, w.touched())
	if err != nil {
		return gitview.Prepared{}, err
	}
	if err = w.unmoved(ctx, now); err != nil {
		return gitview.Prepared{}, err
	}
	format, err := w.run(ctx, "", "rev-parse", "--show-object-format")
	if err != nil {
		return gitview.Prepared{}, err
	}
	zero := strings.Repeat("0", objectFormat(strings.TrimSpace(string(format))).hexLen())
	e := &edit{view: now, folded: map[string]map[string]string{}, want: map[string]treeEntry{}, zero: zero}
	if err = e.apply(w.w.Changes, w.ids); err != nil {
		return gitview.Prepared{}, err
	}
	out := gitview.Prepared{Ref: w.ref, Old: w.tip, Parent: w.parent, BaseMoved: w.read != w.parent}
	if out.Old == "" {
		out.Old = zero
	}
	if out.Commit, err = w.make(ctx, e); err != nil {
		return gitview.Prepared{}, err
	}
	out.Pack, out.Held, err = w.pack(ctx, out.Commit)
	return out, err
}

// unmoved refuses the commit when a file of it is not, on the commit's parent, what the caller read.
func (w *writer) unmoved(ctx context.Context, now treeView) error {
	was := now
	if w.read != w.parent {
		var err error
		if was, err = w.view(ctx, w.read, w.touched()); err != nil {
			return err
		}
	}
	var moved []gitview.MovedFile
	check := func(p, blob string) {
		a, hadA := was.at(p)
		b, hadB := now.at(p)
		if hadA != hadB || a != b || (blob != "" && blob != b.id) {
			moved = append(moved, gitview.MovedFile{Path: p, Blob: b.id})
		}
	}
	for _, c := range w.w.Changes {
		if c.From != "" {
			check(c.From, c.Blob)
			check(c.Path, "")
			continue
		}
		check(c.Path, c.Blob)
	}
	if len(moved) > 0 {
		return gitview.Moved(w.w.Branch, w.parent, moved)
	}
	return nil
}

// make writes the tree and the commit. Git's own check of a name, with the protections of every system on, is made here.
func (w *writer) make(ctx context.Context, e *edit) (string, error) {
	if w.parent != "" {
		if _, err := w.git(ctx, "", "read-tree", w.parent); err != nil {
			return "", err
		}
	}
	if _, err := w.git(ctx, e.index.String(), "update-index", "-z", "--index-info"); err != nil {
		return "", err
	}
	if err := w.took(ctx, e.want); err != nil {
		return "", err
	}
	tree, err := w.git(ctx, "", "write-tree")
	if err != nil {
		return "", err
	}
	args := []string{"commit-tree", tree, "-F", "-"}
	if w.parent != "" {
		old, oerr := w.git(ctx, "", "rev-parse", "--verify", "--end-of-options", w.parent+"^{tree}")
		if oerr != nil {
			return "", oerr
		}
		if old == tree {
			return "", gitview.Invalid("the files are already so: the commit would change nothing")
		}
		args = append(args, "-p", w.parent)
	}
	return w.git(ctx, w.w.Message, args...)
}

// took refuses the commit when the index does not hold what was given: Git leaves out a path it does not take, with a word on its error
// output and no failure.
func (w *writer) took(ctx context.Context, want map[string]treeEntry) error {
	out, err := w.git(ctx, "", append([]string{"ls-files", "-s", "-z", "--"}, w.touched()...)...)
	if err != nil {
		return err
	}
	got := map[string]treeEntry{}
	for _, line := range strings.Split(strings.TrimSuffix(out, "\x00"), "\x00") {
		head, p, ok := strings.Cut(line, "\t")
		if f := strings.Fields(head); ok && len(f) == 3 {
			got[p] = treeEntry{mode: f[0], id: f[1]}
		}
	}
	for _, p := range w.touched() {
		if got[p] != want[p] {
			return gitview.Invalid("Git does not take the path %q: some system would read it as another name", p)
		}
	}
	return nil
}

// pack is the objects of the commit that its parent does not have, inline or held (see write_held.go).
func (w *writer) pack(ctx context.Context, commit string) (pack []byte, held string, err error) {
	if w.parent == "" {
		return w.packWithout(ctx, commit)
	}
	return w.packWithout(ctx, commit, w.parent)
}

// packWithout is the objects of a commit that none of the others has.
func (w *writer) packWithout(ctx context.Context, commit string, others ...string) (pack []byte, held string, err error) {
	in := commit + "\n"
	for _, o := range others {
		in += "^" + o + "\n"
	}
	return w.packOf(ctx, in)
}

// repeated looks for the commit an earlier call for the same thing made: one of the newest of the branch, since the commit the caller read,
// by the same person, with the same message, that did to the same files exactly what this one would. A caller whose answer was lost asks
// again and is given the commit, not a conflict with itself.
func (w *writer) repeated(ctx context.Context) (gitview.Prepared, error) {
	args := []string{"log", "-z", "--first-parent", "-n", fmt.Sprint(repeatedWalk), "--format=%H%x00%P%x00%ae%x00%B", w.tip}
	if w.w.Base != "" {
		args = append(args, "^"+w.w.Base)
	}
	raw, cut, err := w.runCut(ctx, w.lim.MaxOutput, "", append(args, "--")...)
	if err != nil {
		return gitview.Prepared{}, err
	}
	recs, err := splitRecords(raw, 4, cut)
	if err != nil {
		return gitview.Prepared{}, err
	}
	for _, f := range recs {
		if f[2] != w.w.By.Address || strings.TrimSpace(f[3]) != strings.TrimSpace(w.w.Message) || strings.Contains(f[1], " ") {
			continue
		}
		same, derr := w.did(ctx, f[1], f[0])
		if derr != nil {
			return gitview.Prepared{}, derr
		}
		if same {
			return gitview.Prepared{Ref: w.ref, Old: f[0], Commit: f[0], Parent: f[1], BaseMoved: w.w.Base != "" && f[1] != w.w.Base, Repeated: true}, nil
		}
	}
	return gitview.Prepared{}, nil
}

// did says whether a commit did exactly what the write asks for.
func (w *writer) did(ctx context.Context, parent, commit string) (bool, error) {
	args := []string{"diff-tree", "-r", "-z", "--raw", "--no-renames", "--no-abbrev", "--no-commit-id"}
	if parent == "" {
		args = append(args, "--root", "--end-of-options", commit)
	} else {
		args = append(args, "--end-of-options", parent, commit)
	}
	raw, cut, err := w.runCut(ctx, w.lim.MaxOutput, "", args...)
	if err != nil || cut {
		return false, err
	}
	was, err := w.view(ctx, parent, w.touched())
	if err != nil {
		return false, err
	}
	want := map[string]string{}
	for i, c := range w.w.Changes {
		id := w.ids[i]
		if c.From != "" {
			want[c.From] = ""
			if id == "" {
				old, _ := was.at(c.From)
				id = old.id
			}
		}
		want[c.Path] = id
	}
	got := map[string]string{}
	parts := strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		f := strings.Fields(parts[i])
		if len(f) != 5 {
			return false, errRecord
		}
		if isZeroID(f[3]) {
			f[3] = ""
		}
		got[parts[i+1]] = f[3]
	}
	if len(got) != len(want) {
		return false, nil
	}
	for p, id := range want {
		if have, ok := got[p]; !ok || have != id {
			return false, nil
		}
	}
	return true, nil
}

// PublishWrite moves the ref of a commit that was prepared, by giving Git its pack as a push: the server's gate judges it, Git checks the
// objects and moves the ref only if it is where it was when the commit was made. It answers what a push is recorded with. Once Git has the
// pack it is ended by its own time and the server's stop and not by the caller leaving. An error that is gitview.ErrUnknown says the ref
// may have moved; any other says it did not.
func (s *Server) PublishWrite(ctx context.Context, c gitview.Caller, p gitview.Prepared) (gitview.Published, error) {
	if p.Abandon {
		return gitview.Published{}, s.storage.dropHeld(c, p.Held)
	}
	start := s.clock.Now()
	k := &call{req: request{org: c.Organization, repo: c.Repository, service: receivePack}, outcome: OutcomeError, caller: c.Key, verdict: Allow, denyForce: true}
	pack, size, closePack, err := s.storage.openPack(c, p)
	if err != nil {
		return gitview.Published{}, err
	}
	defer closePack()
	k.in.Store(size)
	if s.observe != nil {
		defer func() {
			s.observe.Observe(Observation{Transport: TransportAPI, Service: strings.TrimPrefix(receivePack, "git-"), Outcome: k.outcome, Duration: s.clock.Since(start),
				BytesIn: k.in.Load(), Organization: c.Organization, Repository: c.Repository, Caller: c.Key, Verdict: k.verdict, Push: k.push})
		}()
	}
	if !s.requests.begin(s.stopped, 0) {
		k.outcome = OutcomeBusy
		return gitview.Published{}, gitview.ErrBusy
	}
	defer s.requests.done()
	l, err := s.storage.acquire(c.Organization, c.Repository)
	if err != nil {
		return gitview.Published{}, leaseError(err)
	}
	defer l.release()
	release, err := s.slots.acquire(ctx, c.Key, min(s.limits.Browse.QueueWait, publishWait), l.gone())
	if err != nil {
		k.outcome = OutcomeBusy
		return gitview.Published{}, slotError(err)
	}
	defer release()
	return s.publish(ctx, k, l, p, pack)
}

// leaseError is why a repository could not be held, in the words of a read.
func leaseError(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return gitview.NoRepository()
	case errors.Is(err, ErrImportBusy):
		return gitview.ErrBusy
	}
	return err
}

func (s *Server) publish(ctx context.Context, k *call, l *lease, p gitview.Prepared, pack io.Reader) (gitview.Published, error) {
	format := l.state.format.object
	updates, err := movesOf(p, format)
	if err != nil {
		return gitview.Published{}, err
	}
	push := Push{Organization: k.req.org, Repository: k.req.repo, Caller: k.caller, Updates: updates}
	if p.Kept {
		k.keeps, k.denyForce = true, false // the merge of a newer change does not follow that of the one before
		if p.Old == p.Commit {
			k.outcome = OutcomeOK // an earlier call kept it
			return s.keptChange(ctx, l, p), nil
		}
	} else {
		err = s.bounded(ctx, "git gate", func(ctx context.Context) error { return s.judgePush(ctx, k, push) })
	}
	var refusal *Refusal
	if errors.As(err, &refusal) {
		k.outcome = OutcomeRefused
		return gitview.Published{}, gitview.Invalid("%s", refusal.Message)
	}
	if err = errors.Join(err, ctx.Err()); err != nil {
		return gitview.Published{}, err
	}
	if err = s.mayTake(ctx, k, l, push.Updates); err != nil {
		return gitview.Published{}, err
	}
	life, end := context.WithTimeout(withRequestValues(s.life, ctx), publishTime)
	defer end()
	req := pushRequest{format: format, updates: push.Updates, reportStatus: true, capabilities: []string{"report-status", "atomic", "object-format=" + string(format)}}
	rep := newReport(false)
	var stderr bytes.Buffer
	in := io.MultiReader(bytes.NewReader(req.encode()), pack)
	runErr := s.storage.git.runner.Run(life, s.packProcess(k, l, "", s.limits.MaxPushBytes, req.updates, in, reportWriter{rep}, &stderr))
	res := rep.result(req.updates)
	k.push = res.State
	s.lasts.forgetRepo(k.req.org.String() + "/" + k.req.repo.String())
	switch {
	case len(res.Updates) == len(updates):
		k.outcome = OutcomeOK
		if p.Kept {
			return s.keptChange(life, l, p), nil
		}
		changed := s.changedPaths(life, l.path, res.Updates)[p.Ref]
		return gitview.Published{Changed: changed.Paths, ChangedKnown: changed.Known}, nil
	case len(res.Refused) > 0: // both moves or none: the push is atomic
		k.outcome = OutcomeRefsRefused
		return gitview.Published{}, s.refusedWrite(life, l.path, p, rep)
	}
	k.outcome = OutcomeUnknown
	s.log.Error("a commit of files ended with no report", "organization", k.req.org, "repository", k.req.repo, "error", runErr, "stderr", stderr.String())
	return gitview.Published{}, gitview.ErrUnknown
}

// mayTake says whether the repository has room for the moves and is still held by this call.
func (s *Server) mayTake(ctx context.Context, k *call, l *lease, moves []RefUpdate) error {
	why, err := s.roomFor(ctx, k, l, moves)
	switch {
	case err != nil:
		return err
	case why != "":
		k.outcome = OutcomeRefused
		return gitview.Invalid("%s", why)
	}
	if err = l.verify(); err != nil {
		return leaseError(err)
	}
	return nil
}

// keptChange is what a merge the server keeps for itself changes in the target.
func (s *Server) keptChange(ctx context.Context, l *lease, p gitview.Prepared) gitview.Published {
	changed := s.changedPaths(ctx, l.path, []RefUpdate{{Ref: p.Ref, Old: p.Parent, New: p.Commit}})[p.Ref]
	return gitview.Published{Changed: changed.Paths, ChangedKnown: changed.Known}
}

// movesOf are the moves of the refs that a prepared commit is published with: the branch it goes to, and the one that is removed with it.
func movesOf(p gitview.Prepared, format objectFormat) ([]RefUpdate, error) {
	// No gate is asked for what the server keeps for itself, so that is never a branch, and nothing goes with it.
	if p.Kept != strings.HasPrefix(p.Ref, ServerRefs) || p.Kept && p.Drop != "" {
		return nil, gitview.Invalid("a commit is written to a branch, or kept under a ref of the server's own")
	}
	out := []RefUpdate{{Ref: p.Ref, Old: p.Old, New: p.Commit}}
	if p.Drop != "" {
		out = append(out, RefUpdate{Ref: p.Drop, Old: p.DropAt, New: strings.Repeat("0", format.hexLen())})
	}
	for _, u := range out {
		if !validRefName(u.Ref) || !validObjectID(u.Old, format) || !validObjectID(u.New, format) {
			return nil, gitview.Invalid("that is not a commit made for this repository")
		}
	}
	return out, nil
}

// reportWriter gives a report what Git writes.
type reportWriter struct{ r *report }

func (w reportWriter) Write(p []byte) (int, error) {
	w.r.write(p)
	return len(p), nil
}

// refusedWrite says why Git did not move the ref: it is not where it was, or Git does not take the commit.
func (s *Server) refusedWrite(ctx context.Context, path string, p gitview.Prepared, rep *report) error {
	branch := strings.TrimPrefix(p.Ref, headBranch)
	var out bytes.Buffer
	err := s.storage.run(ctx, gitCommand{repo: path, gitDir: path, args: readTip(p.Ref)}, &out, &bytes.Buffer{})
	if err != nil {
		return err
	}
	tip := tipIn(out.String(), p.Ref)
	if tip != p.Old && (tip != "" || !isZeroID(p.Old)) {
		return &gitview.Conflict{Branch: branch, Tip: tip, Detail: branch + " moved while the commit was made. Nothing was written; send it again"}
	}
	if p.Drop != "" && rep.why[p.Drop] != "" {
		out.Reset()
		if err = s.storage.run(ctx, gitCommand{repo: path, gitDir: path, args: readTip(p.Drop)}, &out, &bytes.Buffer{}); err != nil {
			return err
		}
		if at := tipIn(out.String(), p.Drop); at != p.DropAt {
			gone := strings.TrimPrefix(p.Drop, headBranch)
			return &gitview.Conflict{Branch: gone, Tip: at, Detail: gone + " moved while the commit was made. Nothing was written"}
		}
	}
	why := rep.why[p.Ref]
	if rep.unpack != "ok" {
		why = clip(rep.unpack)
	}
	return gitview.Invalid("Git refused the commit, and nothing was written: %s", why)
}

// readTip are the arguments of Git that say where a ref is, and tipIn is what they answered: nothing when there is no such ref. Git reads the
// ref alone and does not open the object it names.
func readTip(ref string) []string {
	return []string{"for-each-ref", "--format=%(objectname) %(refname)", "--", ref}
}

func tipIn(out, ref string) string {
	for _, line := range strings.Split(out, "\n") {
		if id, name, ok := strings.Cut(line, " "); ok && name == ref {
			return id
		}
	}
	return ""
}

// saysAbsent says whether a quiet rev-parse ended as it does for an object that is not there: with its own status and no word. Any other
// failure (Git could not be started, was killed, or could not read the repository) says nothing of the object.
func saysAbsent(err error) bool {
	var failed *gitFailure
	var status interface{ ExitCode() int }
	return errors.As(err, &failed) && failed.Stderr == "" && errors.As(failed.Cause, &status) && status.ExitCode() == 1
}

// Holds says whether a branch holds a commit: it is at it, or at one that follows it. Where the branch is, is asked first and answers for its tip
// without the object: a commit whose file was lost was made all the same.
func (s *Server) Holds(ctx context.Context, c gitview.Caller, branch, commit string) (bool, error) {
	full := branch
	if !strings.HasPrefix(full, "refs/") {
		full = headBranch + full
	}
	if err := errors.Join(gitview.CheckRev(full), gitview.CheckCommitID(commit)); err != nil {
		return false, err
	}
	held := false
	err := s.read(ctx, c, func(ctx context.Context, r reader) error {
		at, err := r.run(ctx, "", readTip(full)...)
		if err != nil {
			return err
		}
		tip := tipIn(string(at), full)
		if isZeroID(commit) { // the commit of a deletion: held is that the ref is gone
			held = tip == ""
			return nil
		}
		if held = tip == commit; held || tip == "" || strings.HasPrefix(full, tagRefs) {
			return nil
		}
		_, err = r.run(ctx, "", "rev-parse", "--verify", "--quiet", "--end-of-options", commit+"^{commit}")
		if saysAbsent(err) {
			return nil
		}
		if err != nil {
			return err
		}
		out, err := r.run(ctx, "", "for-each-ref", "--format=%(refname)", "--contains="+commit, "--", full)
		held = slices.Contains(strings.Fields(string(out)), full)
		return err
	})
	return held, err
}
