package role

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// A merge is made in the two steps of every commit the server makes (write.go): PrepareMerge puts it together beside the repository and
// changes nothing in it, and PublishWrite gives it to receive-pack as a push, which moves the target only if it is where the merge was made
// from. A push that reaches the target in between is so never lost: the merge is refused and made again on the new tip. The source is merged
// at the commit that was looked at: one that moved since refuses the merge.

// merger makes one merge.
type merger struct {
	*writer
	m    gitview.Merge
	base string // the tip of the target
}

// PrepareMerge makes the commits of a merge and changes nothing in the repository. The answer is an *gitview.NoMerge when the merge cannot be
// made as the branches are, and gitview.ErrBusy when as many commits are being made as may, or when this one took too long.
func (s *Server) PrepareMerge(ctx context.Context, c gitview.Caller, m gitview.Merge) (gitview.Prepared, error) {
	if err := m.Check(); err != nil {
		return gitview.Prepared{}, err
	}
	if m.Try { // its commit goes nowhere, so it is nobody's and says nothing
		m.By, m.When, m.Message = gitview.Person{Name: "nobody", Address: "nobody@example.invalid"}, time.Unix(1_000_000_000, 0), "try"
	}
	return s.prepared(ctx, c, gitview.Write{By: m.By, When: m.When, Message: m.Message}, func(ctx context.Context, w *writer) (gitview.Prepared, error) {
		return (&merger{writer: w, m: m}).prepare(ctx)
	})
}

func (g *merger) prepare(ctx context.Context) (gitview.Prepared, error) {
	if err := g.find(ctx); err != nil {
		return gitview.Prepared{}, err
	}
	out := gitview.Prepared{Ref: headBranch + g.m.Target, Old: g.base, Parent: g.base}
	if g.m.Keep != "" {
		if err := g.keepAt(ctx, &out); err != nil {
			return gitview.Prepared{}, err
		}
	}
	if g.m.DeleteSource {
		out.Drop, out.DropAt = headBranch+g.m.Source, g.m.Head
	}
	var err error
	if g.m.Method == gitview.Rebase {
		out.Commit, err = g.rebase(ctx)
	} else {
		out.Commit, err = g.join(ctx)
	}
	if err != nil || g.m.Try {
		return out, err
	}
	// The objects of the source are in the repository already: only what the merge made is sent.
	out.Pack, out.Held, err = g.packWithout(ctx, out.Commit, g.base, g.m.Head)
	return out, err
}

// keepAt has the merge kept under a ref of the server's own, from wherever that ref is now.
func (g *merger) keepAt(ctx context.Context, out *gitview.Prepared) error {
	at, err := g.run(ctx, "", readTip(g.m.Keep)...)
	if err != nil {
		return err
	}
	out.Ref, out.Kept, out.Old = g.m.Keep, true, tipIn(string(at), g.m.Keep)
	if out.Old == "" {
		out.Old = strings.Repeat("0", len(g.base))
	}
	return nil
}

// find reads both branches, and refuses what no method can merge.
func (g *merger) find(ctx context.Context) error {
	source, err := g.tipOf(ctx, g.m.Source)
	if err != nil {
		return err
	}
	if g.base, err = g.tipOf(ctx, g.m.Target); err != nil {
		return err
	}
	switch {
	case g.base == "":
		return gitview.Unmergeable(gitview.TargetGone, "the target branch %s is not there any more", g.m.Target)
	case source == "":
		return gitview.Unmergeable(gitview.SourceGone, "the source branch %s is not there any more; push it again to merge it", g.m.Source)
	case source != g.m.Head:
		return gitview.Unmergeable(gitview.SourceMoved, "%s moved since it was looked at; look at what changed before merging", g.m.Source)
	}
	root, err := g.mergeBase(ctx, g.base, g.m.Head)
	switch {
	case err != nil:
		return err
	case root == "":
		return gitview.Unmergeable(gitview.Unrelated, "%s and %s share no history, so there is nothing to compare them by", g.m.Source, g.m.Target)
	case root == g.m.Head:
		return gitview.Unmergeable(gitview.NothingToMerge, "everything in %s is already in %s; there is nothing to merge", g.m.Source, g.m.Target)
	}
	return nil
}

// mergeBase is a commit both follow, or empty when there is none.
func (g *merger) mergeBase(ctx context.Context, a, b string) (string, error) {
	out, err := g.git(ctx, "", "merge-base", a, b)
	if saysAbsent(err) {
		return "", nil
	}
	return out, err
}

// combine merges two commits into a tree, the way Git does it with no files on disk. base, when set, is the commit both are compared to.
func (g *merger) combine(ctx context.Context, onto, from, base string) (string, *gitview.NoMerge, error) {
	args := []string{"merge-tree", "--write-tree", "--name-only", "--no-messages", "-z"}
	if base != "" {
		args = append(args, "--merge-base="+base)
	}
	raw, cut, err := g.execute(ctx, g.lim.MaxOutput, "", gitCommand{args: append(args, onto, from), work: g.area})
	parts := strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
	clash := saysAbsent(err)
	switch {
	case err != nil && !clash:
		return "", nil, err
	case gitview.CheckCommitID(parts[0]) != nil:
		return "", nil, errRecord
	case !clash && !cut:
		return parts[0], nil, nil
	}
	files := slices.DeleteFunc(slices.Compact(parts[1:]), func(p string) bool { return p == "" })
	no := &gitview.NoMerge{Why: gitview.Conflicts, Files: files, More: cut}
	if len(files) > gitview.MaxConflictFiles {
		no.Files, no.More = files[:gitview.MaxConflictFiles], true
	}
	return "", no, nil
}

// join makes the one commit of a merge or a squash.
func (g *merger) join(ctx context.Context) (string, error) {
	tree, no, err := g.combine(ctx, g.base, g.m.Head, "")
	if err != nil {
		return "", err
	}
	if no != nil {
		no.Detail = "it has conflicts in " + listed(no) + "; bring " + g.m.Target + " into " + g.m.Source + " and resolve them"
		return "", no
	}
	message, args := g.m.Message, []string{"commit-tree", tree, "-F", "-", "-p", g.base}
	if g.m.Method == gitview.MergeCommit {
		args = append(args, "-p", g.m.Head)
	} else if g.m.CreditAuthors {
		credit, cerr := g.credit(ctx)
		if cerr != nil {
			return "", cerr
		}
		message = strings.TrimRight(message, "\n") + "\n" + credit
	}
	return g.git(ctx, message, args...)
}

// listed names the files in conflict in a sentence: a few, and how many more there are.
func listed(no *gitview.NoMerge) string {
	const few = 5
	if len(no.Files) <= few && !no.More {
		return strings.Join(no.Files, ", ")
	}
	shown := no.Files[:min(few, len(no.Files))]
	if no.More {
		return strings.Join(shown, ", ") + " and many more files"
	}
	return strings.Join(shown, ", ") + " and " + strconv.Itoa(len(no.Files)-len(shown)) + " more"
}

// maxCredited is the most authors a squash names.
const maxCredited = 100

// credit is the lines that name the authors of the commits, but for the one the commit is by.
func (g *merger) credit(ctx context.Context) (string, error) {
	raw, _, err := g.runCut(ctx, g.lim.MaxOutput, "", "log", "-z", "--no-merges", "-n", strconv.Itoa(gitview.MaxRebased*10), "--format=%an <%ae>", g.m.Head, "^"+g.base, "--")
	if err != nil {
		return "", err
	}
	names := slices.DeleteFunc(strings.Split(string(raw), "\x00"), func(n string) bool {
		return strings.TrimSpace(n) == "" || strings.ContainsAny(n, "\r\n") || strings.HasSuffix(n, " <"+g.m.By.Address+">")
	})
	slices.Sort(names)
	names = slices.Compact(names)
	var b strings.Builder
	for i, n := range names {
		if i == 0 {
			b.WriteString("\n")
		}
		if i == maxCredited {
			break
		}
		b.WriteString("Co-authored-by: " + strings.TrimSpace(n) + "\n")
	}
	return b.String(), nil
}

// rebase makes the commits of the source again on the target, one by one, each with its author, its date and its message. When the source
// holds the target already it is the source itself. A commit that changes nothing on the new base is left out.
func (g *merger) rebase(ctx context.Context) (string, error) {
	root, err := g.mergeBase(ctx, g.base, g.m.Head)
	if err != nil || root == g.base {
		return g.m.Head, err
	}
	out, err := g.git(ctx, "", "rev-list", "--reverse", "--topo-order", "--parents", "--max-count="+strconv.Itoa(gitview.MaxRebased+1), g.m.Head, "^"+g.base)
	if err != nil {
		return "", err
	}
	lines := strings.Split(out, "\n")
	if len(lines) > gitview.MaxRebased {
		return "", gitview.Unmergeable(gitview.NotRebased, "a rebase makes at most %d commits again, and %s has more; merge or squash it instead", gitview.MaxRebased, g.m.Source)
	}
	for _, line := range lines {
		if len(strings.Fields(line)) != 2 {
			return "", gitview.Unmergeable(gitview.NotRebased, "%s holds a merge commit, which cannot be rebased; merge or squash it instead", g.m.Source)
		}
	}
	tip, tree := g.base, ""
	if tree, err = g.git(ctx, "", "rev-parse", "--verify", "--end-of-options", tip+"^{tree}"); err != nil {
		return "", err
	}
	for _, line := range lines {
		f := strings.Fields(line)
		if tip, tree, err = g.replay(ctx, tip, tree, f[0], f[1]); err != nil {
			return "", err
		}
	}
	if tip == g.base {
		return "", gitview.Unmergeable(gitview.NothingToMerge, "every change of %s is already in %s; there is nothing to merge", g.m.Source, g.m.Target)
	}
	return tip, nil
}

// replay makes one commit again on the tip, whose tree is given, and answers the new tip and its tree.
func (g *merger) replay(ctx context.Context, tip, had, commit, parent string) (string, string, error) {
	tree, no, err := g.combine(ctx, tip, commit, parent)
	if err != nil {
		return "", "", err
	}
	if no != nil {
		no.Detail = "commit " + commit[:10] + " conflicts in " + listed(no) + " when it is rebased; bring " + g.m.Target + " into " + g.m.Source + " and resolve them"
		return "", "", no
	}
	if tree == had {
		return tip, had, nil
	}
	raw, err := g.run(ctx, "", "log", "-1", "--no-walk", "-z", "--date=raw", "--format=%an%x00%ae%x00%ad%x00%B", commit, "--")
	if err != nil {
		return "", "", err
	}
	f := strings.SplitN(strings.TrimSuffix(string(raw), "\x00"), "\x00", 4)
	if len(f) != 4 {
		return "", "", errRecord
	}
	g.area.author = &signed{by: gitview.Person{Name: f[0], Address: f[1]}, date: f[2]}
	defer func() { g.area.author = nil }()
	made, err := g.git(ctx, strings.TrimRight(f[3], "\n")+"\n", "commit-tree", tree, "-F", "-", "-p", tip)
	return made, tree, err
}

// signed is who a commit is by and when, as Git wrote it.
type signed struct {
	by   gitview.Person
	date string
}

// prepared runs build in a place for a new commit, in the bounds of every commit the server makes.
func (s *Server) prepared(ctx context.Context, c gitview.Caller, w gitview.Write, build func(ctx context.Context, w *writer) (gitview.Prepared, error)) (gitview.Prepared, error) {
	if c.Unattended {
		share, serr := s.unattended.acquire(ctx, c.Organization.String(), 0, nil)
		if serr != nil {
			return gitview.Prepared{}, slotError(serr)
		}
		defer share()
	}
	leave, err := s.writes.acquire(ctx, c.Organization.String(), 0, nil)
	if err != nil {
		return gitview.Prepared{}, slotError(err)
	}
	defer leave()
	within, end := context.WithTimeout(ctx, s.prepareTime)
	defer end()
	var out gitview.Prepared
	err = s.read(within, c, func(ctx context.Context, r reader) (rerr error) {
		area, aerr := s.storage.newWorkArea(w)
		if aerr != nil {
			return aerr
		}
		defer func() { rerr = errors.Join(rerr, area.remove()) }()
		out, rerr = build(ctx, &writer{reader: r, w: w, area: area})
		return rerr
	})
	if err != nil && ctx.Err() == nil && (within.Err() != nil || errors.Is(err, context.DeadlineExceeded)) {
		s.log.Warn("a commit took too long to put together", "organization", c.Organization, "repository", c.Repository, "error", err)
		return gitview.Prepared{}, gitview.ErrBusy
	}
	return out, err
}
