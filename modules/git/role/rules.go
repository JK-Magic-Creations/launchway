package role

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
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

// judgePush is every judgement of a push before Git runs: the Gate's, which is the server's, and then the request's own, which holds
// the rules of the repository. The plan of the second is kept on the call for the command that runs Git. No judgement at all allows.
func (s *Server) judgePush(ctx context.Context, c *call, p Push) error {
	if s.gate != nil {
		if err := s.gate.BeforePush(ctx, p); err != nil {
			return err
		}
	}
	if c.judge == nil {
		return nil
	}
	plan, err := c.judge(ctx, p)
	if err != nil {
		return err
	}
	c.denyForce = plan.DenyNonFastForward
	return nil
}
