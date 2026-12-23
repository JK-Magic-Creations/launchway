package git

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// LookupCommitOnRef is the lookup of a commit on a ref, for a module that gives a commit what the ref is trusted with: a commit that was
// taken off a protected branch must not be given it any more. The key is the id of the repository, the full id a push moved the ref to or a
// Station read at it, and the full name of the ref, with a space between them. It is found when the ref holds the id at the time of the
// question (onBranch and onTag say when that is).
const LookupCommitOnRef = "git.commit_on_ref"

// commitOnRefBudget is how long the question may take: the unit that asks it holds a connection meanwhile.
const commitOnRefBudget = 3 * time.Second

// byKeyOnly is the lookup by id of a kind that has only keys: an id names nothing.
func byKeyOnly(context.Context, *work.Unit, uuid.UUID) (module.Found, bool, error) {
	return module.Found{}, false, nil
}

// lookupCommitOnRef says whether a branch or a tag of a live repository of the unit's Organization holds a commit now. A repository, a ref or a commit
// that is not there is not found; a Git server that does not answer is an error, never a no.
func (h *Hosting) lookupCommitOnRef(ctx context.Context, u *work.Unit, key string) (module.Found, bool, error) {
	parts := strings.Split(key, " ")
	if len(parts) != 3 || !strings.HasPrefix(parts[2], "refs/") {
		return module.Found{}, false, errors.New("git: the key of a commit on a ref is a repository, a commit and a full ref name")
	}
	id, err := uuid.Parse(parts[0])
	if err != nil {
		return module.Found{}, false, fmt.Errorf("git: the repository of a commit on a ref: %w", err)
	}
	row, err := gitdb.New(u.Tx()).LiveByID(ctx, gitdb.LiveByIDParams{OrgID: u.Organization(), ID: id})
	if tenancy.IsNoRows(err) {
		return module.Found{}, false, nil
	}
	if err != nil {
		return module.Found{}, false, err
	}
	b, err := h.browser()
	if err != nil {
		return module.Found{}, false, err
	}
	ctx, cancel := context.WithTimeout(ctx, commitOnRefBudget)
	defer cancel()
	holds := onBranch
	switch {
	case strings.HasPrefix(parts[2], refTag):
		holds = onTag
	case !strings.HasPrefix(parts[2], branchRefPrefix):
		return module.Found{}, false, nil
	}
	ok, err := holds(ctx, b, gitview.Caller{Key: "commit-on-ref/" + u.Organization().String(), Organization: u.Organization(), Repository: id}, parts[2], parts[1])
	if errors.Is(err, gitview.ErrNotFound) && !errors.Is(err, gitview.ErrNoRepository) { // a repository that the storage does not have yet is no answer
		return module.Found{}, false, nil
	}
	if err != nil {
		return module.Found{}, false, err
	}
	return module.Found{Name: row.Name}, ok, nil
}

// onBranch says whether a commit is in the history of a branch.
func onBranch(ctx context.Context, b Browser, c gitview.Caller, ref, commit string) (bool, error) {
	cmp, err := b.Compare(ctx, c, gitview.CompareQuery{Base: ref, Head: commit})
	return err == nil && cmp.Head == commit && cmp.MergeBase == commit, err
}

// onTag says whether a tag points at an object, or ends at it when it is a commit. A push of a tag with a message moves the ref to an object of the
// tag's own, and that id is what the push is known by. The commits before the one it ends at are not the tag's: a tag names one commit, and one that
// was made again elsewhere is another tag.
func onTag(ctx context.Context, b Browser, c gitview.Caller, ref, id string) (bool, error) {
	if strings.Trim(id, "0") == "" { // the id of nothing, which Holds asks about a ref that is gone
		return false, nil
	}
	if at, err := b.Holds(ctx, c, ref, id); err != nil || at {
		return at, err
	}
	log, err := b.Commits(ctx, c, gitview.CommitQuery{Rev: ref, Limit: 1})
	return err == nil && log.Tip == id, err
}
