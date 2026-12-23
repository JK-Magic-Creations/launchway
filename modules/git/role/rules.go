package role

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"
)

const headBranch = "refs/heads/"

// defaultRef is the branch the repository's HEAD names, by its full name, or the empty string when HEAD names no branch. The
// repository has been inspected before this is read, so HEAD is a file of its own and not a link.
func (s *Storage) defaultRef(dir string) (string, error) {
	rel, err := s.relative(dir)
	if err != nil {
		return "", err
	}
	f, err := s.dirs.Open(filepath.Join(rel, "HEAD"))
	if err != nil {
		return "", lookFailed(err, "the head of the repository")
	}
	text, err := io.ReadAll(io.LimitReader(f, 4096))
	if err = errors.Join(err, f.Close()); err != nil {
		return "", fmt.Errorf("role: read the head of the repository: %w", err)
	}
	name, ok := strings.CutPrefix(strings.TrimSpace(string(text)), "ref: ")
	if !ok || !strings.HasPrefix(name, headBranch) {
		return "", nil
	}
	return name, nil
}

// touchesDefault says a push names the repository's default branch, or that its default cannot be read. Such a push runs with Git's
// refusal of non-fast-forward updates for every ref the push names (see gitCommand.denyNonFastForward).
func (s *Storage) touchesDefault(dir string, updates []RefUpdate) bool {
	def, err := s.defaultRef(dir)
	if err != nil {
		return true
	}
	for _, u := range updates {
		if def != "" && u.Ref == def {
			return true
		}
	}
	return false
}

// nameGate refuses a push that deletes the default branch, judged by the name of the ref alone.
type nameGate struct{ s *Storage }

// NewNameGate is the Gate of the transport: it refuses the deletion of a repository's default branch and allows everything else.
// The rules that need the objects of a push are inside Git's receive (see touchesDefault).
func NewNameGate(s *Storage) Gate { return nameGate{s: s} }

// msgDefaultDeleted is the words a push that deletes the default branch is refused in.
const msgDefaultDeleted = "The default branch of this repository cannot be deleted by a push, and nothing was changed. Choose another default branch first, then delete this one."

func (g nameGate) BeforePush(_ context.Context, p Push) error {
	path, err := g.s.path(p.Organization, p.Repository)
	if err != nil {
		return err
	}
	def, err := g.s.defaultRef(path)
	if err != nil {
		return err
	}
	for _, u := range p.Updates {
		if def != "" && u.Ref == def && u.Deleted() {
			return &Refusal{Message: msgDefaultDeleted}
		}
	}
	return nil
}

// judgePush is every judgement of a push before Git runs. The plan is kept on the call for the command that runs Git, and the push is, for
// the judgements that follow while its pack comes in (standing). No judgement at all allows.
func (s *Server) judgePush(ctx context.Context, c *call, p Push) error {
	plan, err := s.planPush(ctx, c.judge, p)
	if err != nil {
		return err
	}
	c.denyForce = plan.DenyNonFastForward
	c.judged.Store(&p)
	return nil
}

// planPush asks the Gate, which is the server's, and then the request's own judge, which holds the rules of the repository and what the
// pusher may do.
func (s *Server) planPush(ctx context.Context, judge Judge, p Push) (Plan, error) {
	if s.gate != nil {
		if err := s.gate.BeforePush(ctx, p); err != nil {
			return Plan{}, err
		}
	}
	if judge == nil {
		return Plan{}, nil
	}
	return judge(ctx, p)
}

// msgNotJudged is what a push is told whose judgement did not come.
const msgNotJudged = "The rules for this repository could not be checked just now, so the push was refused. Try again in a minute."

// How often a push whose pack comes in is judged again, how long one judgement may take, and how long the push goes on after the last good one
// when none comes. A judgement reads more than the question of access does, and so it has more time; one that failed is asked for again no sooner
// than one that did not, so that a database that is slow is not asked more. A pack takes as long as its sender makes it take, up to the time one
// request may last, and over a secure shell connection Git has started before the first byte of it: a right that ended meanwhile, or a rule
// that was made, ends the push within this time.
const (
	judgeEvery   = 2 * time.Second
	judgeTimeout = 10 * time.Second
	judgeKept    = 30 * time.Second
)

// msgRulesUnread is what a push is told that was ended because no judgement of it came for too long, and msgForceNow one that began when a
// forced update was let be and runs when it is not: only Git can tell whether it is one, and it is told so when it starts.
const (
	msgRulesUnread = "The rules for this repository could not be checked for a while, so the push was ended. Try again in a minute."
	msgForceNow    = "The rules of the refs you push changed while the push was running, so it was ended. Push again."
)

// standing is what the watch of a judged push asks: whether the same push would still be allowed. A refusal ends the transfer with its own words.
// It is nil when there is nothing to ask.
func (s *Server) standing(c *call) func(context.Context) error {
	judge := c.judge // a decision that is read again may put another in its place meanwhile
	if judge == nil {
		return nil
	}
	return func(ctx context.Context) error {
		p := c.judged.Load()
		if p == nil {
			return nil
		}
		plan, err := s.planPush(ctx, judge, *p)
		if err != nil {
			return err
		}
		if dir := c.mayForce.Load(); dir != nil && (plan.DenyNonFastForward || s.storage.touchesDefault(*dir, p.Updates)) {
			return &Refusal{Message: msgForceNow}
		}
		return nil
	}
}

// watchCall starts the watches of a stage: whether its caller may go on at all, and whether its push would still be allowed. Each keeps its own
// time, so that a judgement that is slow to come holds the question of access up no more than it ends the push. It returns the function that
// stops both.
func (s *Server) watchCall(ctx context.Context, cancel context.CancelCauseFunc, c *call) (stop func()) {
	stopAccess := watchAccess(ctx, cancel, s.log, s.clock, s.pacer, accessWatch(), c.still)
	stopRules := watchAccess(ctx, cancel, s.log, s.clock, s.pacer, rulesWatch(), s.standing(c))
	return func() {
		stopRules()
		stopAccess()
	}
}
