package judging

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/tools/judge/database"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/export"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/gate"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/verdict"
)

// deps are what the judge runs things with: the sandbox (made by a probe that fails closed) and the database servers.
type deps struct {
	sandbox func(ctx context.Context, scratch string) (sandbox.Sandbox, error)
	// database is the starter of a run's server, given the judge's sandbox and the release the run's tree pins.
	database func(sb sandbox.Sandbox, pin database.Pin) database.Starter
	// stopCtx is the context a database server is stopped with: one that a judge being stopped has not ended.
	stopCtx context.Context
}

// The marks of a base that has a judge: a base with neither is the bootstrap, the change that brings the judge.
func judgeMarks() []string { return []string{"scripts/ci/judge.sh", "tools/judge/cmd/main.go"} }

// judgement is one run of the judge: what it read from Git before any code of the change ran, and what it found.
type judgement struct {
	c    Config
	d    deps
	o    *output
	sb   sandbox.Sandbox
	repo *export.Repo

	state, work      string
	scratch          string // on a tmpfs: every place a sandbox of the run writes is under it
	base, head       string
	rulesrev         string
	bootstrap        bool
	prot             []string
	baseAll, headAll []export.Entry
	changed          []string
	view             verdict.View

	setup   setup
	outcome verdict.Outcome
	report  []gate.Result // the gates of the base that failed
}

// judge runs the judge and returns the exit status of the contract.
func judge(ctx context.Context, c Config, d deps, o *output) (status int) {
	program, err := systemProgram("git")
	if err != nil {
		return o.die("the judge cannot read the trees", err)
	}
	git := export.Git{Program: program}
	if err := os.MkdirAll(c.Cache, 0o700); err != nil {
		return o.die("the judge's cache cannot be made", err)
	}
	if err := prune(c.Cache, time.Now()); err != nil {
		return o.die("the judge's cache cannot be pruned", err)
	}
	state, err := os.MkdirTemp(c.Cache, "state.")
	if err != nil {
		return o.die("the judge's state directory cannot be made", err)
	}
	defer func() {
		if rmErr := sandbox.RemoveAll(state); rmErr != nil {
			status = o.die("the judge's state directory cannot be removed", rmErr)
		}
		if o.failed() {
			status = 1
		}
	}()
	git.Home = filepath.Join(state, "home")
	if err = os.Mkdir(git.Home, 0o700); err != nil {
		return o.die("", err)
	}
	src := export.Source{Git: git, Dir: c.Dir}
	base, head, err := src.Check(ctx, c.BaseRef, c.Probe)
	if err != nil {
		return o.die("", err)
	}
	if c.Probe {
		return probe(ctx, src, state, base, head, o)
	}
	scratch := state
	if c.Scratch != "" {
		if scratch, err = os.MkdirTemp(c.Scratch, "judge."); err != nil {
			return o.die("the judge's scratch directory cannot be made", err)
		}
		defer func() {
			if rmErr := sandbox.RemoveAll(scratch); rmErr != nil {
				status = o.die("the judge's scratch directory cannot be removed", rmErr)
			}
		}()
	}
	j := &judgement{c: c, d: d, o: o, state: state, scratch: scratch, work: filepath.Join(scratch, "work"), base: base, head: head}
	return j.run(ctx, src)
}

// probe says whether a protected path differs between the working tree and the merge base. Any failure is status 1,
// which the caller reads as "changed".
func probe(ctx context.Context, src export.Source, state, base, head string, o *output) int {
	rules, ok, err := src.Show(ctx, base, "quality/rules.json")
	if err != nil || !ok {
		return o.die("quality/rules.json of the base cannot be read", err)
	}
	prot, err := verdict.ParseProtected(rules)
	if err != nil {
		return o.die("", err)
	}
	tree, err := src.WorkingTree(ctx, head, filepath.Join(state, "index"))
	if err != nil {
		return o.die("", err)
	}
	baseAll, err := src.Tree(ctx, base)
	if err != nil {
		return o.die("", err)
	}
	headAll, err := src.Tree(ctx, tree)
	if err != nil {
		return o.die("", err)
	}
	if verdict.NewlineInPath(baseAll) || verdict.NewlineInPath(headAll) {
		return o.die("a path contains a newline", nil)
	}
	if len(verdict.Changed(baseAll, headAll, prot)) > 0 {
		o.out.Println("changed")
	} else {
		o.out.Println("unchanged")
	}
	return 0
}

func (j *judgement) run(ctx context.Context, src export.Source) int {
	if err := os.Mkdir(j.work, 0o700); err != nil {
		return j.o.die("", err)
	}
	repo, err := export.Open(ctx, src, j.state, j.base, j.head)
	if err != nil {
		return j.o.die("", err)
	}
	j.repo = repo
	if status, done := j.read(ctx); done {
		return status
	}
	sb, err := j.d.sandbox(ctx, j.work)
	if err != nil {
		return j.o.die("", err)
	}
	j.sb = sb
	if err := j.prepare(ctx); err != nil {
		return j.o.die("", err)
	}
	if err := j.verdictRun(ctx); err != nil {
		return j.o.die("", err)
	}
	if err := j.ownRun(ctx); err != nil {
		return j.o.die("", err)
	}
	if err := j.compare(ctx); err != nil {
		return j.o.die("", err)
	}
	return j.finish()
}

// read reads everything the judge decides on from Git, before any code of the change runs: the bootstrap, the
// protected list, the two trees, the protected paths the change touches, the owner view and the refused inputs.
func (j *judgement) read(ctx context.Context) (int, bool) {
	j.bootstrap = true
	for _, mark := range judgeMarks() {
		if _, ok, err := j.repo.Object(ctx, j.base, mark); err != nil {
			return j.o.die("", err), true
		} else if ok {
			j.bootstrap = false
		}
	}
	if j.bootstrap {
		j.o.say("BOOTSTRAP: " + verdict.Safe(j.c.BaseRef) + " has no judge, so this change introduces it and only the owner can approve it")
	}
	token, err := randomHex()
	if err != nil {
		return j.o.die("", err), true
	}
	j.view.Token = token
	j.o.say("output token " + token + " (the owner view below is delimited by it; lines that start with '| ' come from the change)")
	j.rulesrev = j.base
	if j.bootstrap {
		j.rulesrev = j.head
	}
	if err := j.readTrees(ctx); err != nil {
		return j.o.die("", err), true
	}
	j.outcome = verdict.Outcome{Bootstrap: j.bootstrap, Changed: j.changed, Verdict: true}
	if len(j.changed) > 0 {
		if err := j.ownerView(ctx); err != nil {
			return j.o.die("the diff of the protected paths could not be computed", err), true
		}
	}
	return 0, false
}

func (j *judgement) readTrees(ctx context.Context) error {
	rules, ok, err := j.repo.Show(ctx, j.rulesrev, "quality/rules.json")
	if err != nil {
		return err
	}
	if !ok {
		return verdict.ErrNoProtected
	}
	if j.prot, err = verdict.ParseProtected(rules); err != nil {
		return err
	}
	if j.headAll, err = j.repo.Tree(ctx, j.head); err != nil {
		return err
	}
	if j.baseAll, err = j.repo.Tree(ctx, j.base); err != nil {
		return err
	}
	if verdict.NewlineInPath(j.headAll) || verdict.NewlineInPath(j.baseAll) {
		return errNewline
	}
	j.changed = verdict.Changed(j.baseAll, j.headAll, j.prot)
	if j.bootstrap {
		return nil
	}
	mods := make([][]byte, 0, 4)
	for _, f := range []struct{ rev, path string }{{j.base, "go.mod"}, {j.head, "go.mod"}, {j.base, "go.sum"}, {j.head, "go.sum"}} {
		text, _, err := j.repo.Show(ctx, f.rev, f.path)
		if err != nil {
			return err
		}
		mods = append(mods, text)
	}
	j.changed = append(j.changed, verdict.ModFindings(mods[0], mods[1], mods[2], mods[3])...)
	slices.Sort(j.changed)
	j.changed = slices.Compact(j.changed)
	return nil
}

var errNewline = errors.New("a path contains a newline")

// ownerView computes the diff of the protected paths and the lines of quality/rules.json the change removed or added.
func (j *judgement) ownerView(ctx context.Context) error {
	paths := slices.Clone(j.prot)
	for _, f := range []string{"go.mod", "go.sum"} {
		if slices.ContainsFunc(j.changed, func(c string) bool { return len(c) > len(f) && c[:len(f)+1] == f+" " }) {
			paths = append(paths, f)
		}
	}
	diff, err := j.repo.Diff(ctx, j.base, j.head, paths)
	if err != nil {
		return err
	}
	var rules [2][]byte
	for i, rev := range []string{j.base, j.head} {
		if rules[i], _, err = j.repo.Show(ctx, rev, "quality/rules.json"); err != nil {
			return err
		}
	}
	j.view.Changed = j.changed
	j.view.Diff = diff
	j.view.Rules = verdict.RulesLines(rules[0], rules[1])
	return nil
}
