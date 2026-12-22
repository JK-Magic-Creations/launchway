package git

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/refrule"
)

const (
	// permissionPushDefault is the permission to move, make or delete the default branch of a repository, and to name another branch as it.
	permissionPushDefault = "git.push_default"

	// KindDefaultPushChanged is a change of who may push to the default branch.
	KindDefaultPushChanged entry.Kind = "git.default_branch_push_changed"

	// kindDefaultBranch is what the refusal of a push says was forbidden when it asked for the default branch.
	kindDefaultBranch = "default_branch"
	// kindDefaultDeleted is what it says when it would have deleted it, and kindBesideDefault when it asked for a name that stands in its place.
	kindDefaultDeleted = "default_branch_deleted"
	kindBesideDefault  = "beside_default_branch"
	// kindSecretRef is what it says of a ref that may use the secrets of a pipeline.
	kindSecretRef = "secret_ref"

	permissionReadPipelines = "pipelines.read"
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
		return "Everyone who may push to this repository may push to the default branch, and whoever may push there can use the secrets of this repository's runs. It is restricted again when another branch becomes the default one."
	}
	return "Maintainers and Owners push to the default branch. Everyone else pushes another branch and opens a pull request. Whoever may push there can use the secrets of this repository's runs."
}

// defaultRefusal is what one who may not move the default branch is told: what to do instead.
const defaultRefusal = "it is the default branch, which maintainers and Owners move. Push another branch instead (git push origin HEAD:refs/heads/my-change) and open a pull request"

// besideRefusal is what one who may not move the default branch is told of a name that would stand in its place.
const besideRefusal = "the name stands in the way of the default branch, or could be taken for it, so maintainers and Owners make it. Choose another name"

// deletedRefusal is what everyone is told who would delete the default branch.
const deletedRefusal = "it is the default branch, which is never deleted. Name another branch as the default one first, then delete this one"

// defaultHold is what the judge of a push knows of the default branch of a repository: its full name, as the record has it, and whether it is
// open to everyone who may push.
type defaultHold struct {
	name, ref string
	open      bool
}

// defaultHoldOf reads it in the unit that judges, so a change of the setting or of the branch holds for the next judgement.
func defaultHoldOf(ctx context.Context, u *work.Unit, repo uuid.UUID) (defaultHold, error) {
	row, err := gitdb.New(u.Tx()).LiveByID(ctx, gitdb.LiveByIDParams{OrgID: u.Organization(), ID: repo})
	if tenancy.IsNoRows(err) {
		return defaultHold{}, ErrNotFound
	}
	if err != nil {
		return defaultHold{}, err
	}
	return defaultHold{name: row.DefaultBranch, ref: branchRefPrefix + row.DefaultBranch, open: defaultPushOf(row.DefaultPushOpenedAt) == DefaultPushOpen}, nil
}

// kindOf says what a change is to the default branch: its deletion, its move or making, the making or the move of a name beside it, or nothing
// (the empty kind). A name is beside it when Git could not hold both (a branch below its name, or the branch its name is below), or when a
// client asked for the default branch by its short name would be given the other (a tag, or a ref, of its name).
func (d defaultHold) kindOf(c api.RefChange) string {
	gone := isZeroObject(c.New)
	switch {
	case c.Ref == d.ref && gone:
		return kindDefaultDeleted
	case c.Ref == d.ref:
		return kindDefaultBranch
	case gone:
		return ""
	case strings.HasPrefix(c.Ref, d.ref+"/"), strings.HasPrefix(d.ref, c.Ref+"/") && strings.HasPrefix(c.Ref, branchRefPrefix),
		c.Ref == "refs/tags/"+d.name, c.Ref == "refs/"+d.name:
		return kindBesideDefault
	}
	return ""
}

// SecretsReach says, of the full refs of a repository with the default branch it has, which the secrets of a pipeline may be used on, each with
// the name of one such pipeline, and which of them a secret that is granted now reaches; in the unit given. An archived pipeline and one in the
// trash count, since each can be brought back.
type SecretsReach func(ctx context.Context, u *work.Unit, repository uuid.UUID, defaultBranch string, refs []string) (usable map[string]string, granted map[string]bool, err error)

// heldRef is a ref a push may not have for a reason that is no rule's: the kind of it for the trail, and the words.
type heldRef struct{ kind, words string }

// heldFrom says what of a push is refused for the default branch and for the refs that may use secrets, by ref. The deletion of the default
// branch is refused to everybody; the rest to one who may not move the default branch. The switch that opens the default branch opens it
// alone, and an approval of a merge (serverMove) that merge alone. An agent is refused besides what a granted secret reaches, whatever it may, unless a person set the rule of the ref. It fails when who
// may, or which refs may use secrets, cannot be told, and a push that cannot be judged is refused. A deploy key and a credential of an item never
// hold the permission.
func (h *Hosting) heldFrom(ctx context.Context, u *work.Unit, repo uuid.UUID, rules []refrule.Rule, changes []api.RefChange, merge serverMove) (map[string]heldRef, error) {
	hold, err := defaultHoldOf(ctx, u, repo)
	if err != nil {
		return nil, err
	}
	secret, granted, err := h.secretsReachOf(ctx, u, repo, hold, changes)
	if err != nil {
		return nil, err
	}
	refused, err := heldFromAgent(u.Actor(), rules, granted)
	if err != nil {
		return nil, err
	}
	needs := hold.needing(changes, secret, refused, merge)
	if len(needs) == 0 {
		return refused, nil
	}
	if may, err := h.mayPushDefault(ctx, u); err != nil || may {
		return refused, err
	}
	h.nameSecretRefs(ctx, u, needs, secret)
	maps.Copy(refused, needs)
	return refused, nil
}

// needing are the refs of a push that ask for the right to the default branch; the deletion of that branch, which nobody has a right to, goes
// into refused.
func (d defaultHold) needing(changes []api.RefChange, secret map[string]string, refused map[string]heldRef, merge serverMove) map[string]heldRef {
	needs := map[string]heldRef{}
	for _, c := range changes {
		kind := d.kindOf(c)
		_, uses := secret[c.Ref]
		switch {
		case kind == kindDefaultDeleted:
			refused[c.Ref] = heldRef{kind, deletedRefusal}
		case merge.agreed && c.Ref == merge.ref && kind != kindBesideDefault:
			// The default branch, or a ref that may use secrets, moved by a merge that one who may move it approved for this very commit.
		case kind == kindDefaultBranch && !d.open:
			needs[c.Ref] = heldRef{kind, defaultRefusal}
		case kind == kindBesideDefault && !d.open:
			needs[c.Ref] = heldRef{kind, besideRefusal}
		case uses && c.Ref != d.ref && !isZeroObject(c.New):
			needs[c.Ref] = heldRef{kindSecretRef, secretRefusal("")}
		}
	}
	return needs
}

// nameSecretRefs names the pipeline in the refusal of each ref that may use its secrets, to one who may read pipelines.
func (h *Hosting) nameSecretRefs(ctx context.Context, u *work.Unit, held map[string]heldRef, secret map[string]string) {
	of := func(r heldRef) bool { return r.kind == kindSecretRef }
	if !slices.ContainsFunc(slices.Collect(maps.Values(held)), of) || !h.mayReadPipelines(ctx, u) {
		return
	}
	for ref, r := range held {
		if of(r) {
			held[ref] = heldRef{kindSecretRef, secretRefusal(secret[ref])}
		}
	}
}

// secretsReachOf asks what the refs a push makes or moves are to the secrets of the pipelines. A server that keeps no pipelines has none to
// give, and an agent is refused there all the same: nothing says that they are not given elsewhere.
func (h *Hosting) secretsReachOf(ctx context.Context, u *work.Unit, repo uuid.UUID, hold defaultHold, changes []api.RefChange) (map[string]string, map[string]bool, error) {
	var refs []string
	for _, c := range changes {
		if !isZeroObject(c.New) {
			refs = append(refs, c.Ref)
		}
	}
	if len(refs) == 0 || h.secretsReach == nil && !u.Actor().DrivenByAgent() {
		return nil, nil, nil
	}
	err := errNoSecretsReach
	if h.secretsReach != nil {
		var usable map[string]string
		var granted map[string]bool
		if usable, granted, err = h.secretsReach(ctx, u, repo, hold.name, refs); err == nil {
			return usable, granted, nil
		}
	}
	return nil, nil, api.NewError("unavailable", "It could not be told whether the runs of this ref are given secrets, so nothing was changed. Try again in a moment.").WithCause(err).WithRetryAfter(5)
}

var errNoSecretsReach = errors.New("git: an agent writes to a ref, and the server gave the module no way to ask whether its runs are given secrets")

// writtenByAgent is what an agent is told of a ref whose runs are given secrets: what to do instead.
const writtenByAgent = "runs of it are given secrets and no rule of this repository that a person set covers it (the one a repository is made with counts once a person has changed it, and one of the Organization when it forbids direct pushes), so an agent does not write to it: push another branch and open a pull request, or ask a person to set the rule of this ref"

// heldFromAgent are the refs a granted secret reaches that an agent may not write to: no rule that a person made for
// this repository, or that forbids direct pushes, covers them. A rule of the Organization that lets everyone push says nothing about this ref.
func heldFromAgent(who entry.Actor, rules []refrule.Rule, granted map[string]bool) (map[string]heldRef, error) {
	held := map[string]heldRef{}
	if !who.DrivenByAgent() {
		return held, nil
	}
	set := slices.DeleteFunc(slices.Clone(rules), func(r refrule.Rule) bool {
		return r.Default || r.Scope == refrule.ScopeOrganization && r.AllowDirect
	})
	for ref := range granted {
		covering, err := refrule.Covering(set, ref)
		if err != nil {
			return nil, err
		}
		if len(covering) == 0 {
			held[ref] = heldRef{kindSecretRef, writtenByAgent}
		}
	}
	return held, nil
}

// mayReadPipelines says whether a refusal may name a pipeline to the one who pushes. When it cannot be told it does not.
func (h *Hosting) mayReadPipelines(ctx context.Context, u *work.Unit) bool {
	ok, err := h.may(ctx, u, permissionReadPipelines)
	return err == nil && ok
}

// secretRefusal is what one is told who may not move the default branch, of a ref that may use the secrets of the pipeline named.
func secretRefusal(pipeline string) string {
	whose := ""
	if pipeline != "" {
		whose = fmt.Sprintf(" of the pipeline %q", pipeline)
	}
	return "it is a ref that may use secrets" + whose + ", so maintainers and Owners make and move it. Push another branch and open a pull request"
}

func (h *Hosting) mayPushDefault(ctx context.Context, u *work.Unit) (bool, error) {
	if h.may == nil {
		return false, errors.New("git: the default branch asks what its caller may do, and the server gave the module no way to ask")
	}
	return h.may(ctx, u, permissionPushDefault)
}

// defaultBranchEntries are the entries of a change of the default branch: the change, and that the branch is restricted again when the one before
// was open to everyone who may push (UpdateRepository closes it).
func defaultBranchEntries(row gitdb.GitRepository, to string) []entry.Entry {
	out := []entry.Entry{{Kind: KindDefaultBranchChanged, Facts: map[string]any{"from": row.DefaultBranch, "to": to}}}
	if defaultPushOf(row.DefaultPushOpenedAt) == DefaultPushOpen {
		out = append(out, entry.Entry{Kind: KindDefaultPushChanged, Facts: map[string]any{"from": string(DefaultPushOpen), "to": string(DefaultPushRestricted)}})
	}
	return out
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
	if err := api.FreshPasskey(call.Call, stepUpWithin); err != nil {
		return RepositoryBody{}, err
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
