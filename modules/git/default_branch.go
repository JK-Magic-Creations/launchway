package git

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
)

const (
	// permissionPushDefault is the permission to move, make or delete the default branch of a repository, and to name another branch as it.
	permissionPushDefault = "git.push_default"

	// KindDefaultPushChanged is a change of who may push to the default branch.
	KindDefaultPushChanged entry.Kind = "git.default_branch_push_changed"

	// kindDefaultBranch is what the refusal of a push says was forbidden when it asked for the default branch.
	kindDefaultBranch = "default_branch"
)

// DefaultPush says who may push to the default branch of a repository.
type DefaultPush string

const (
	// DefaultPushRestricted is for those who hold git.push_default. Every repository is made so.
	DefaultPushRestricted DefaultPush = "restricted"
	// DefaultPushOpen is for everyone who may push.
	DefaultPushOpen DefaultPush = "open"
)

// defaultPushOf reads the column, which is not set in a repository nobody opened: a server of the release before writes none.
func defaultPushOf(opened *time.Time) DefaultPush {
	if opened != nil {
		return DefaultPushOpen
	}
	return DefaultPushRestricted
}

// consequence is what the setting comes to, in words a page shows beside it.
func (p DefaultPush) consequence() string {
	if p == DefaultPushOpen {
		return "Everyone who may push to this repository may push to the default branch, and whoever may push there can use the secrets of this repository's runs."
	}
	return "Maintainers and Owners push to the default branch. Everyone else pushes another branch and opens a pull request. Whoever may push there can use the secrets of this repository's runs."
}

// defaultRefusal is what one who may not move the default branch is told: what to do instead.
const defaultRefusal = "it is the default branch, which maintainers and Owners move. Push another branch instead (git push origin HEAD:refs/heads/my-change) and open a pull request"

// heldDefault is the full name of the default branch of a live repository when a push to it asks for git.push_default, and empty when it is
// open to everyone who may push. It is read in the unit that judges, so a change of the setting or of the branch holds for the next push.
func heldDefault(ctx context.Context, u *work.Unit, repo uuid.UUID) (string, error) {
	row, err := gitdb.New(u.Tx()).LiveByID(ctx, gitdb.LiveByIDParams{OrgID: u.Organization(), ID: repo})
	if tenancy.IsNoRows(err) {
		return "", ErrNotFound
	}
	if err != nil || defaultPushOf(row.DefaultPushOpenedAt) == DefaultPushOpen {
		return "", err
	}
	return branchRefPrefix + row.DefaultBranch, nil
}

// refusesDefault says whether a push moves, makes or deletes the default branch in the name of one who may not. It fails when that cannot be
// told, and a push that cannot be judged is refused. A deploy key and a credential of an item never hold the permission.
func (h *Hosting) refusesDefault(ctx context.Context, u *work.Unit, held string, changes []api.RefChange) (bool, error) {
	if held == "" {
		return false, nil
	}
	for _, c := range changes {
		if c.Ref == held {
			may, err := h.mayPushDefault(ctx, u)
			return !may, err
		}
	}
	return false, nil
}

func (h *Hosting) mayPushDefault(ctx context.Context, u *work.Unit) (bool, error) {
	if h.holds == nil {
		return false, errors.New("git: the default branch asks what its caller may do, and the server gave the module no way to ask")
	}
	return h.holds(ctx, u.Actor(), u.Slug(), permissionPushDefault)
}

// SetDefaultPush sets who may push to the default branch of a live repository, made against version, and records the change. Setting the
// value the repository has changes nothing and records nothing.
func (*Hosting) SetDefaultPush(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, p DefaultPush) (Repository, error) {
	if p != DefaultPushRestricted && p != DefaultPushOpen {
		return Repository{}, refuse(ErrInvalid, fmt.Sprintf("the default branch is restricted or open, not %q", p))
	}
	q, org := gitdb.New(u.Tx()), u.Organization()
	row, err := lockLive(ctx, q, org, id, version)
	if err != nil {
		return Repository{}, err
	}
	was := defaultPushOf(row.DefaultPushOpenedAt)
	if p == was {
		return fromRow(row), nil
	}
	var opened *time.Time
	if p == DefaultPushOpen {
		now := u.Now()
		opened = &now
	}
	updated, err := q.SetDefaultPush(ctx, gitdb.SetDefaultPushParams{OrgID: org, ID: id, Version: version, DefaultPushOpenedAt: opened})
	if err != nil {
		return Repository{}, err
	}
	return fromRow(updated), u.Record(ctx, entry.Entry{Kind: KindDefaultPushChanged, Target: target(id), Facts: map[string]any{"from": string(was), "to": string(p)}})
}

// DefaultPushBody is the body of gitSetDefaultBranchPush.
type DefaultPushBody struct {
	Push string `json:"push"`
}

// DefaultBranchBody says, for the default branch, who may push to it and what that comes to.
type DefaultBranchBody struct {
	Push        string `json:"push"`
	Consequence string `json:"consequence"`
}

func (h *Hosting) setDefaultPush(ctx context.Context, call *api.OrgCall, in DefaultPushBody) (RepositoryBody, error) {
	// As for the visibility: it lets more people reach the secrets of the repository's runs, so it is made only against a version that was read.
	if header, _ := call.Header("If-Match"); strings.Contains(header, "*") {
		return RepositoryBody{}, api.NewError("precondition_failed", "Who may push to the default branch is changed against the version read; If-Match: * is not accepted. Read the repository and send its ETag.")
	}
	return h.changeRead(ctx, call, func(r Repository) (Repository, error) {
		return h.SetDefaultPush(ctx, call.Unit, r.ID, r.Version, DefaultPush(in.Push))
	})
}

// changeRead makes a change of the live repository of the route against the version the caller read, and answers with what it is then.
func (h *Hosting) changeRead(ctx context.Context, call *api.OrgCall, change func(Repository) (Repository, error)) (RepositoryBody, error) {
	r, err := h.current(ctx, call)
	if err != nil {
		return RepositoryBody{}, err
	}
	r, err = change(r)
	if err != nil {
		return RepositoryBody{}, problem(err)
	}
	call.SetETag(etagOf(r))
	return h.liveBody(call.Unit.Slug(), r), nil
}

// mayNameDefault refuses a change that names another branch as the default one by a caller who may not push to it: the branch named would
// be the one the secrets are given to.
func (h *Hosting) mayNameDefault(ctx context.Context, u *work.Unit, r Repository, branch *string) error {
	if branch == nil || *branch == r.DefaultBranch {
		return nil
	}
	may, err := h.mayPushDefault(ctx, u)
	if err != nil {
		return api.NewError("unavailable", "The request could not be authorised. Nothing was changed. Try again.").WithCause(err).WithRetryAfter(1)
	}
	if !may {
		return api.NewError("unprocessable", "Which branch is the default one is changed by maintainers and Owners.")
	}
	return nil
}
