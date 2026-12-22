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

// LookupCommitOnRef is the lookup of a commit in the history of a ref, for a module that gives a commit what the ref is trusted with: a
// commit that was taken off a protected branch must not be given it any more. The key is the id of the repository, the full id of the commit
// and the full name of the ref, with a space between them. It is found when the ref holds the commit at the time of the question.
const LookupCommitOnRef = "git.commit_on_ref"

// commitOnRefBudget is how long the question may take: the unit that asks it holds a connection meanwhile.
const commitOnRefBudget = 3 * time.Second

// byKeyOnly is the lookup by id of a kind that has only keys: an id names nothing.
func byKeyOnly(context.Context, *work.Unit, uuid.UUID) (module.Found, bool, error) {
	return module.Found{}, false, nil
}

// lookupCommitOnRef says whether a ref of a live repository of the unit's Organization holds a commit now. A repository, a ref or a commit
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
	cmp, err := b.Compare(ctx, gitview.Caller{Key: "commit-on-ref/" + u.Organization().String(), Organization: u.Organization(), Repository: id}, gitview.CompareQuery{Base: parts[2], Head: parts[1]})
	if errors.Is(err, gitview.ErrNotFound) && !errors.Is(err, gitview.ErrNoRepository) { // a repository that the storage does not have yet is no answer
		return module.Found{}, false, nil
	}
	if err != nil {
		return module.Found{}, false, err
	}
	return module.Found{Name: row.Name}, cmp.Head == parts[1] && cmp.MergeBase == parts[1], nil
}
