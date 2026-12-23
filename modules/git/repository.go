package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
)

// Visibility says who may read a repository. Only the value is kept today: every member who may read the Organization's
// repositories reads all of them, whatever their visibility, until permissions held per repository exist.
type Visibility string

// The visibilities.
const (
	Private  Visibility = "private"
	Internal Visibility = "internal"
	Public   Visibility = "public"
)

// valid says whether v is one of the visibilities.
func (v Visibility) valid() bool { return v == Private || v == Internal || v == Public }

// DefaultBranch is the default branch of a repository made without one.
const DefaultBranch = "main"

// The errors of the repository record. Match them with errors.Is.
var (
	// ErrInvalid is wrapped by every refusal of a value: a name, a branch name, a visibility.
	ErrInvalid = errors.New("git: a value of the repository is not allowed")
	// ErrNotFound means there is no such repository (live, or in the trash for the forms of the trash).
	ErrNotFound = errors.New("git: no such repository")
	// ErrTaken means another live repository of the Organization holds the name.
	ErrTaken = errors.New("git: another repository has the name")
	// ErrVersion means the repository changed since the version the change was made against.
	ErrVersion = errors.New("git: the repository changed since it was read")
	// ErrNotAvailable means a value the module knows and does not serve yet, such as a Git server that is not ready.
	ErrNotAvailable = errors.New("git: not yet available")
	// ErrMoved means a change was addressed to a repository by an old name: it is refused, so a change never lands on a
	// repository other than the one its sender meant without the sender seeing it.
	ErrMoved = errors.New("git: the repository has another name")
	// ErrConfirm means a purge was not confirmed by typing the repository's name.
	ErrConfirm = errors.New("git: type the name of the repository to remove it for good")
)

// Repository is a repository as the module shows it.
type Repository struct {
	ID            uuid.UUID
	Name          string
	Visibility    Visibility
	DefaultBranch string
	Archived      bool
	// DefaultPush says who may push to the default branch.
	DefaultPush DefaultPush
	// GitServer is the Git server that holds the repository's data.
	GitServer uuid.UUID
	// Version counts the changes of the repository; a change names the version it was made against.
	Version   int64
	CreatedAt time.Time
	UpdatedAt time.Time
	// TrashedAt is when the repository was moved to the trash; nil for a live one.
	TrashedAt *time.Time
}

func fromRow(r gitdb.GitRepository) Repository {
	return Repository{
		ID: r.ID, Name: r.Name, Visibility: Visibility(r.Visibility), DefaultBranch: r.DefaultBranch, Archived: r.IsArchived,
		DefaultPush: defaultPushOf(r.DefaultPushOpenedAt),
		GitServer:   r.GitServerID, Version: r.Version, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, TrashedAt: r.TrashedAt,
	}
}

// NewRepository is what a repository is made with. An empty Visibility is Private, an empty DefaultBranch is DefaultBranch and
// a zero GitServer is the Organization's default Git server. The Git server is chosen once, when the repository is made.
type NewRepository struct {
	Name          string
	Visibility    Visibility
	DefaultBranch string
	GitServer     uuid.UUID
	// Project is the Project it is made in; none means the default one.
	Project uuid.UUID
}

func invalid(err error) error {
	r := &Refusal{Reason: ErrInvalid, Detail: "the value is not valid", cause: err}
	if inner := (*Refusal)(nil); errors.As(err, &inner) {
		r.Detail = inner.Detail
	}
	return r
}

// Refusal is an error of the module that says what is wrong in words: Reason is one of the module's errors (errors.Is finds it),
// and Detail is the sentence a person reads, without the reason's text.
type Refusal struct {
	Reason error
	Detail string
	cause  error
}

func (r *Refusal) Error() string { return r.Reason.Error() + ": " + r.Detail }

// Unwrap is the reason and, for a refusal made from another, the error it was made from.
func (r *Refusal) Unwrap() []error {
	if r.cause != nil {
		return []error{r.Reason, r.cause}
	}
	return []error{r.Reason}
}

// detailOf is the detail of a refusal of a name, or a plain sentence for one with none.
func detailOf(err error) string {
	if r := (*Refusal)(nil); errors.As(err, &r) {
		return r.Detail
	}
	return "the name is taken"
}

// refuse is a refusal for the reason, with the detail a person reads.
func refuse(reason error, detail string) error { return &Refusal{Reason: reason, Detail: detail} }

func checkVisibility(v Visibility) error {
	if !v.valid() {
		return refuse(ErrInvalid, fmt.Sprintf("the visibility is private, internal or public, not %q", v))
	}
	return nil
}

func target(id uuid.UUID) entry.Ref { return entry.Ref{Kind: TargetRepository, ID: id} }

// Create makes a repository of the unit's Organization, and records it. A name that was an old name of another repository
// stops leading there.
func (h *Hosting) Create(ctx context.Context, u *work.Unit, in NewRepository) (Repository, error) {
	if in.Visibility == "" {
		in.Visibility = Private
	}
	if in.DefaultBranch == "" {
		in.DefaultBranch = DefaultBranch
	}
	if err := h.ValidName(in.Name); err != nil {
		return Repository{}, invalid(err)
	}
	if err := h.ValidBranch(in.DefaultBranch); err != nil {
		return Repository{}, invalid(err)
	}
	if err := h.madePrivate(ctx, u, in.Visibility); err != nil {
		return Repository{}, err
	}
	if err := h.roomForOne(ctx, u); err != nil {
		return Repository{}, err
	}
	q, org, key := gitdb.New(u.Tx()), u.Organization(), nameKey(in.Name)
	server, err := holder(ctx, u, q, in.GitServer)
	if err != nil {
		return Repository{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Repository{}, err
	}
	if err = h.takeName(ctx, u, q, in.Name, uuid.Nil); err != nil {
		return Repository{}, err
	}
	row, err := q.CreateRepository(ctx, gitdb.CreateRepositoryParams{
		OrgID: org, ID: id, Name: in.Name, NameKey: key, Visibility: string(in.Visibility), DefaultBranch: in.DefaultBranch,
		GitServerID: server.ID,
	})
	if err != nil {
		return Repository{}, taken(err, "")
	}
	if err = h.wantDisk(ctx, u, server, id, wantPresent, in.DefaultBranch); err != nil {
		return Repository{}, err
	}
	// Before the entries of the creation, so that the last of them is still the repository's.
	if err = h.placeMade(ctx, u, id, in); err != nil {
		return Repository{}, err
	}
	// The default branch is protected from the start (no deletion, no forced update); an administrator can change or remove the rule. Its
	// entry comes before the repository's own, so that the last entry of a creation is still the repository's.
	if err = h.defaultRefRule(ctx, u, q, id, in.DefaultBranch); err != nil {
		return Repository{}, err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindCreated, Target: target(id), Facts: map[string]any{
		"name": in.Name, "visibility": string(in.Visibility), "default_branch": in.DefaultBranch, "git_server": server.ID.String(),
	}}); err != nil {
		return Repository{}, err
	}
	return fromRow(row), nil
}

// placeMade gives a repository just made its place in a Project and its node of the graph.
func (h *Hosting) placeMade(ctx context.Context, u *work.Unit, id uuid.UUID, in NewRepository) error {
	if err := h.place(ctx, u, id, in.Name, in.Project); err != nil {
		return err
	}
	return h.keep(ctx, u, id, in.Visibility, false)
}

// madePrivate refuses a new repository that is not private.
func (h *Hosting) madePrivate(ctx context.Context, u *work.Unit, v Visibility) error {
	if err := h.publicAllowed(ctx, u, v); err != nil {
		return err
	}
	if v != Private {
		return refuse(ErrInvalid, "a repository is made private; its visibility is changed afterward, by its own operation")
	}
	return nil
}

// takeName lets the repository self (the zero id for a new one) take a name: it refuses a name a live repository holds, and a
// name that is still an old name of another repository, which stays reserved for it until it is released or ends after the days
// set. An old name of self ends when self takes it back; one whose days have run out ends here, recorded on the repository it
// led to.
func (h *Hosting) takeName(ctx context.Context, u *work.Unit, q *gitdb.Queries, name string, self uuid.UUID) error {
	org, key := u.Organization(), nameKey(name)
	if _, err := q.LiveByKey(ctx, gitdb.LiveByKeyParams{OrgID: org, NameKey: key}); err == nil {
		return refuse(ErrTaken, fmt.Sprintf("another repository is named %q", name))
	} else if !tenancy.IsNoRows(err) {
		return err
	}
	alias, err := q.AliasByKey(ctx, gitdb.AliasByKeyParams{OrgID: org, NameKey: key})
	switch {
	case tenancy.IsNoRows(err):
		return nil
	case err != nil:
		return err
	case alias.RepositoryID != self && alias.CreatedAt.After(h.oldNameCutoff(u)):
		return refuse(ErrTaken, fmt.Sprintf("the address %q still leads to the repository %q: release that old name of it first", name, alias.RepositoryName))
	}
	if _, err = q.DeleteAlias(ctx, gitdb.DeleteAliasParams{OrgID: org, ID: alias.ID}); err != nil || alias.RepositoryID == self {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindOldNameExpired, Target: target(alias.RepositoryID), Facts: map[string]any{"name": string(key)}})
}

// oldNameCutoff is the time before which an old name has ended: none (the zero time) when old names last until released.
func (h *Hosting) oldNameCutoff(u *work.Unit) time.Time {
	if h.cfg.OldNameDays == 0 {
		return time.Time{}
	}
	return u.Now().AddDate(0, 0, -h.cfg.OldNameDays)
}

// ReleaseOldName ends an old name of a live repository of the unit's Organization, made against version: the name leads nowhere
// and is free to take. The release is a change of the repository, recorded on it.
func (*Hosting) ReleaseOldName(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, name string) (Repository, error) {
	q, org := gitdb.New(u.Tx()), u.Organization()
	row, err := lockLive(ctx, q, org, id, version)
	if err != nil {
		return Repository{}, err
	}
	key := nameKey(name)
	n, err := q.ReleaseAlias(ctx, gitdb.ReleaseAliasParams{OrgID: org, RepositoryID: id, NameKey: key})
	if err != nil {
		return Repository{}, err
	}
	if n == 0 || validName(name, nameBound) != nil {
		return Repository{}, refuse(ErrInvalid, fmt.Sprintf("%q is not an old name of the repository %q", name, row.Name))
	}
	updated, err := q.UpdateRepository(ctx, gitdb.UpdateRepositoryParams{
		OrgID: org, ID: id, Version: version, Name: row.Name, NameKey: row.NameKey, Visibility: row.Visibility,
		DefaultBranch: row.DefaultBranch, IsArchived: row.IsArchived,
	})
	if err != nil {
		return Repository{}, err
	}
	err = u.Record(ctx, entry.Entry{Kind: KindOldNameReleased, Target: target(id), Facts: map[string]any{"name": string(key)}})
	return fromRow(updated), err
}

// taken turns the refusal of the unique index (two writers of one name at once) into ErrTaken, with a hint when one is given.
func taken(err error, hint string) error {
	if tenancy.IsDuplicate(err) {
		if hint != "" {
			return refuse(ErrTaken, hint)
		}
		return ErrTaken
	}
	return err
}

// Find finds a live repository of the unit's Organization by its name, in any case, or by an old name, which it says (moved).
func (h *Hosting) Find(ctx context.Context, u *work.Unit, name string) (r Repository, moved bool, err error) {
	// A name the tables could hold is looked up, whatever the setting is now: one made under a longer setting is still found.
	if validName(name, nameBound) != nil {
		return Repository{}, false, ErrNotFound
	}
	q, org, key := gitdb.New(u.Tx()), u.Organization(), nameKey(name)
	row, err := q.LiveByKey(ctx, gitdb.LiveByKeyParams{OrgID: org, NameKey: key})
	if tenancy.IsNoRows(err) {
		row, err = q.LiveByAlias(ctx, gitdb.LiveByAliasParams{OrgID: org, NameKey: key, Cutoff: h.oldNameCutoff(u)})
		moved = true
	}
	if tenancy.IsNoRows(err) {
		return Repository{}, false, ErrNotFound
	}
	if err != nil {
		return Repository{}, false, err
	}
	return fromRow(row), moved, nil
}

// Change is a change of a repository: each field that is not nil is the new value.
type Change struct {
	Name          *string
	DefaultBranch *string
	Archived      *bool
}

// Update changes a live repository of the unit's Organization, made against version, and records each change as an entry of its
// own. A change to the values the repository has changes nothing and records nothing. After a rename the old name keeps leading
// to the repository, and stays reserved for it, until it is released or ends after the days set.
func (h *Hosting) Update(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, c Change) (Repository, error) {
	q, org := gitdb.New(u.Tx()), u.Organization()
	row, err := lockLive(ctx, q, org, id, version)
	if err != nil {
		return Repository{}, err
	}
	next, entries, err := h.apply(row, c)
	if err != nil || len(entries) == 0 {
		return fromRow(row), err
	}
	oldKey, newKey := row.NameKey, nameKey(next.Name)
	renamed := string(oldKey) != string(newKey)
	if renamed {
		if err = h.takeName(ctx, u, q, next.Name, id); err != nil {
			return Repository{}, err
		}
	}
	updated, err := q.UpdateRepository(ctx, gitdb.UpdateRepositoryParams{
		OrgID: org, ID: id, Version: version, Name: next.Name, NameKey: newKey, Visibility: next.Visibility,
		DefaultBranch: next.DefaultBranch, IsArchived: next.IsArchived,
	})
	if err != nil {
		return Repository{}, taken(err, "")
	}
	if renamed {
		if err = h.describe(ctx, u, id, updated.Name); err != nil {
			return Repository{}, err
		}
		alias, aerr := uuid.NewV7()
		if aerr != nil {
			return Repository{}, aerr
		}
		if err = q.AddAlias(ctx, gitdb.AddAliasParams{OrgID: org, ID: alias, RepositoryID: id, NameKey: oldKey, At: u.Now()}); err != nil {
			return Repository{}, err
		}
	}
	for _, e := range entries {
		e.Target = target(id)
		if err = u.Record(ctx, e); err != nil {
			return Repository{}, err
		}
	}
	if next.DefaultBranch != row.DefaultBranch { // a clone checks out what HEAD names, so the disk follows
		if err = h.onDisk(ctx, u, q, updated, wantHead); err != nil {
			return Repository{}, err
		}
	}
	return fromRow(updated), nil
}

// SetVisibility sets who may read a live repository of the unit's Organization, made against version, and records the change. It
// is its own operation, apart from Update, because it is the one change that can show a repository's code to people who were never
// given it. Setting the value the repository has changes nothing and records nothing.
func (h *Hosting) SetVisibility(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, v Visibility) (Repository, error) {
	if err := checkVisibility(v); err != nil {
		return Repository{}, err
	}
	q, org := gitdb.New(u.Tx()), u.Organization()
	row, err := lockLive(ctx, q, org, id, version)
	if err != nil {
		return Repository{}, err
	}
	if string(v) == row.Visibility {
		return fromRow(row), nil
	}
	if err = h.publicAllowed(ctx, u, v); err != nil {
		return Repository{}, err
	}
	updated, err := q.UpdateRepository(ctx, gitdb.UpdateRepositoryParams{
		OrgID: org, ID: id, Version: version, Name: row.Name, NameKey: row.NameKey, Visibility: string(v),
		DefaultBranch: row.DefaultBranch, IsArchived: row.IsArchived,
	})
	if err != nil {
		return Repository{}, err
	}
	if err = h.keep(ctx, u, id, v, false); err != nil {
		return Repository{}, err
	}
	return fromRow(updated), u.Record(ctx, entry.Entry{Kind: KindVisibilityChanged, Target: target(id),
		Facts: map[string]any{"from": row.Visibility, "to": string(v)}})
}

// lockLive locks a live repository at the version a change was made against.
func lockLive(ctx context.Context, q *gitdb.Queries, org, id uuid.UUID, version int64) (gitdb.GitRepository, error) {
	row, err := q.LockLive(ctx, gitdb.LockLiveParams{OrgID: org, ID: id})
	switch {
	case tenancy.IsNoRows(err):
		return row, ErrNotFound
	case err != nil:
		return row, err
	case row.Version != version:
		return row, ErrVersion
	}
	return row, nil
}

// apply checks a change against a repository and returns the repository as it would be and the entries the change makes.
func (h *Hosting) apply(row gitdb.GitRepository, c Change) (gitdb.GitRepository, []entry.Entry, error) {
	next := row
	var out []entry.Entry
	if c.Name != nil && *c.Name != row.Name {
		if err := h.ValidName(*c.Name); err != nil {
			return row, nil, invalid(err)
		}
		next.Name = *c.Name
		out = append(out, entry.Entry{Kind: KindRenamed, Facts: map[string]any{"from": row.Name, "to": *c.Name}})
	}
	if c.DefaultBranch != nil && *c.DefaultBranch != row.DefaultBranch {
		if err := h.ValidBranch(*c.DefaultBranch); err != nil {
			return row, nil, invalid(err)
		}
		next.DefaultBranch = *c.DefaultBranch
		out = append(out, defaultBranchEntries(row, next.DefaultBranch)...)
	}
	if c.Archived != nil && *c.Archived != row.IsArchived {
		next.IsArchived = *c.Archived
		kind := KindUnarchived
		if next.IsArchived {
			kind = KindArchived
		}
		out = append(out, entry.Entry{Kind: kind})
	}
	return next, out, nil
}

// Trash moves a live repository of the unit's Organization to the trash, made against version, and records it. Its name is
// free from then on; its old names stop answering until it is restored.
func (h *Hosting) Trash(ctx context.Context, u *work.Unit, id uuid.UUID, version int64) (Repository, error) {
	q, org := gitdb.New(u.Tx()), u.Organization()
	row, err := lockLive(ctx, q, org, id, version)
	if err != nil {
		return Repository{}, err
	}
	trashed, err := q.TrashRepository(ctx, gitdb.TrashRepositoryParams{OrgID: org, ID: id, Version: version})
	if err != nil {
		return Repository{}, err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindTrashed, Target: target(id), Facts: map[string]any{"name": row.Name}}); err != nil {
		return Repository{}, err
	}
	if err = h.keep(ctx, u, id, Visibility(row.Visibility), true); err != nil {
		return Repository{}, err
	}
	// A repository in the trash is not pushed to, so its mirrors stop with a reason that stays on record, and a restore does not turn
	// them on again: a person does, once they have looked at them.
	return fromRow(trashed), h.disableMirrors(ctx, u, id, ReasonTrashed)
}

// lockTrashed locks a repository of the trash, so a restore and a purge of it run one after the other, and refuses it when it
// changed since the version read (ErrVersion).
func lockTrashed(ctx context.Context, q *gitdb.Queries, org, id uuid.UUID, version int64) (gitdb.GitRepository, error) {
	row, err := q.LockTrashed(ctx, gitdb.LockTrashedParams{OrgID: org, ID: id})
	switch {
	case tenancy.IsNoRows(err):
		return row, ErrNotFound
	case err == nil && row.Version != version:
		return row, ErrVersion
	}
	return row, err
}

// FindTrashed reads a repository of the trash of the unit's Organization by its id, locked for the change that follows.
func (*Hosting) FindTrashed(ctx context.Context, u *work.Unit, id uuid.UUID) (Repository, error) {
	row, err := gitdb.New(u.Tx()).LockTrashed(ctx, gitdb.LockTrashedParams{OrgID: u.Organization(), ID: id})
	if tenancy.IsNoRows(err) {
		return Repository{}, ErrNotFound
	}
	return fromRow(row), err
}

// Restore makes a repository of the trash live again under name, or under the name it had when name is empty, and records it.
// A name another live repository holds is refused (ErrTaken), with the hint to restore it under another name.
func (h *Hosting) Restore(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, name string) (Repository, error) {
	q, org := gitdb.New(u.Tx()), u.Organization()
	row, err := lockTrashed(ctx, q, org, id, version)
	if err != nil {
		return Repository{}, err
	}
	if name == "" {
		name = row.Name
	}
	if err = h.ValidName(name); err != nil {
		return Repository{}, invalid(err)
	}
	const hint = "restore it under another name"
	key := nameKey(name)
	if err = h.takeName(ctx, u, q, name, id); errors.Is(err, ErrTaken) {
		return Repository{}, refuse(ErrTaken, detailOf(err)+": "+hint)
	} else if err != nil {
		return Repository{}, err
	}
	restored, err := q.RestoreRepository(ctx, gitdb.RestoreRepositoryParams{OrgID: org, ID: id, Name: name, NameKey: key})
	if err != nil {
		return Repository{}, taken(err, hint)
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindRestored, Target: target(id), Facts: map[string]any{"name": name, "from": row.Name}}); err != nil {
		return Repository{}, err
	}
	// A restore never shows a repository to more people than the trash did: it comes back private, and the change is on the trail.
	if err = h.keep(ctx, u, id, Private, false); err != nil {
		return Repository{}, err
	}
	if row.Visibility != string(Private) {
		err = u.Record(ctx, entry.Entry{Kind: KindVisibilityChanged, Target: target(id),
			Facts: map[string]any{"from": row.Visibility, "to": string(Private)}})
	}
	return fromRow(restored), err
}

// Purge starts the removal for good of a repository of the trash, when confirm is its name exactly as it is, and records it. The pull
// requests of the repository are erased a batch at a time, each batch in a unit of its own (this one, then one job after another,
// git.repository_purge), and the repository is marked as being purged at once (purging_at), so it cannot be restored or listed half erased. Done says
// the repository is gone, which it is when its pull requests fit one batch; otherwise the job removes it after the last batch.
func (h *Hosting) Purge(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, confirm string) (done bool, err error) {
	q, org := gitdb.New(u.Tx()), u.Organization()
	if err = h.enterPurge(ctx, u, id); err != nil {
		return false, err
	}
	row, err := lockTrashed(ctx, q, org, id, version)
	if err != nil {
		return false, err
	}
	if confirm != row.Name {
		return false, ErrConfirm
	}
	if row, err = q.BeginPurge(ctx, gitdb.BeginPurgeParams{OrgID: org, ID: id}); err != nil {
		return false, err
	}
	return h.purgeStep(ctx, u, row, 0)
}

// Repurge drives again the purge of a repository that was begun and is not finished, which is what makes the purge survive a job that was
// lost: the step it takes is the one the lost job would have taken, and it queues the next. It says whether the repository is being purged
// (found); when it is not, nothing was done, and the caller purges it as a repository of the trash. The count of the pull requests erased so
// far, which only the entries say, starts again from the ones erased by this step.
func (h *Hosting) Repurge(ctx context.Context, u *work.Unit, id uuid.UUID, confirm string) (found bool, err error) {
	if err = h.enterPurge(ctx, u, id); err != nil {
		return false, err
	}
	row, err := gitdb.New(u.Tx()).LockPurging(ctx, gitdb.LockPurgingParams{OrgID: u.Organization(), ID: id})
	if tenancy.IsNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if confirm != row.Name {
		return true, ErrConfirm
	}
	_, err = h.purgeStep(ctx, u, row, 0)
	return true, err
}

// enterPurge is how every unit of a purge begins: it warms the keys, so the payload of the job and the signals the unit queues are sealed with no
// call to the key service, and takes the repository's pull lock, before the row of the repository is locked. An opening holds the pull lock and
// then needs the row of the repository (its pull request refers to it), so a purge that took the row first would wait for the opening while the
// opening waits for it.
func (h *Hosting) enterPurge(ctx context.Context, u *work.Unit, id uuid.UUID) error {
	if err := h.warmKeys(ctx, u); err != nil {
		return err
	}
	return lockPullRepository(ctx, u, id)
}

// KindRepositoryPurge is the job that erases the next batch of the pull requests of a repository that is being purged, and removes the
// repository after the last.
const KindRepositoryPurge = "git.repository_purge"

type purgeTask struct {
	Repository string `json:"repository"`
	Erased     int64  `json:"erased"`
}

// purgeJob is one step of a purge, in a unit of its own: one batch, and the next step queued when there is more.
func (h *Hosting) purgeJob(ctx context.Context, u *work.Unit, raw []byte) error {
	var t purgeTask
	if err := json.Unmarshal(raw, &t); err != nil {
		return fmt.Errorf("git: the payload of a purge step: %w", err)
	}
	id, err := parseRepository(t.Repository)
	if err != nil {
		return err
	}
	if err = h.enterPurge(ctx, u, id); err != nil {
		return err
	}
	row, err := gitdb.New(u.Tx()).LockPurging(ctx, gitdb.LockPurgingParams{OrgID: u.Organization(), ID: id})
	if tenancy.IsNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = h.purgeStep(ctx, u, row, t.Erased)
	return err
}

// eraseReviewsOf erases a batch of what was said about the pull requests of a repository and of who pushed its branches, and says whether there may be more.
func eraseReviewsOf(ctx context.Context, q *gitdb.Queries, org, repo uuid.UUID, batch int32) (bool, error) {
	checks, err := q.ErasePullChecksOfRepository(ctx, gitdb.ErasePullChecksOfRepositoryParams{OrgID: org, RepositoryID: repo, Batch: batch})
	if err != nil || checks == int64(batch) {
		return true, err
	}
	marks, err := q.ErasePullViewedOfRepository(ctx, gitdb.ErasePullViewedOfRepositoryParams{OrgID: org, RepositoryID: repo, Batch: batch})
	if err != nil || marks == int64(batch) {
		return true, err
	}
	comments, err := q.ErasePullCommentsOfRepository(ctx, gitdb.ErasePullCommentsOfRepositoryParams{OrgID: org, RepositoryID: repo, Batch: batch})
	if err != nil || comments == int64(batch) {
		return true, err
	}
	threads, err := q.ErasePullThreadsOfRepository(ctx, gitdb.ErasePullThreadsOfRepositoryParams{OrgID: org, RepositoryID: repo, Batch: batch})
	if err != nil || threads == int64(batch) {
		return true, err
	}
	reviews, err := q.ErasePullReviewsOfRepository(ctx, gitdb.ErasePullReviewsOfRepositoryParams{OrgID: org, RepositoryID: repo, Batch: batch})
	if err != nil || reviews == int64(batch) {
		return true, err
	}
	pushes, err := q.EraseBranchPushesOfRepository(ctx, gitdb.EraseBranchPushesOfRepositoryParams{OrgID: org, RepositoryID: repo, Batch: batch})
	return pushes == int64(batch), err
}

// purgeStep erases one batch of the comments, the reviews and the revisions, or when none are left one batch of the pull requests, of a repository being purged. When a
// batch was full there may be more, and the next step is queued; otherwise the repository is removed, with its old names, and the removal
// is recorded with how many pull requests went with it.
//
// It deletes the rows of several pull requests, so the caller holds the repository's pull lock (enterPurge), taken before any row as in every unit
// that does (the invariant at the top of pullsync.go): a write of a read of the history, the follow of a push or a retip that is running waits
// for it, or it for them, and none holds a row meanwhile.
func (h *Hosting) purgeStep(ctx context.Context, u *work.Unit, row gitdb.GitRepository, erased int64) (bool, error) {
	q, org, batch := gitdb.New(u.Tx()), u.Organization(), h.cfg.EraseBatch
	more, err := eraseReviewsOf(ctx, q, org, row.ID, batch)
	if err != nil {
		return false, err
	}
	n, err := q.ErasePullRevisionsOfRepository(ctx, gitdb.ErasePullRevisionsOfRepositoryParams{OrgID: org, RepositoryID: row.ID, Batch: batch})
	if err != nil {
		return false, err
	}
	more = more || n == int64(batch)
	if !more {
		var prs int64
		if prs, err = q.ErasePullRequestsOfRepository(ctx, gitdb.ErasePullRequestsOfRepositoryParams{OrgID: org, RepositoryID: row.ID, Batch: batch}); err != nil {
			return false, err
		}
		erased += prs
		more = prs == int64(batch)
	}
	if more {
		if h.jobs == nil {
			return false, errors.New("git: the repository has more pull request rows than one batch and the module was given no job queue to erase them with")
		}
		if _, err = h.jobs.EnqueueFor(ctx, u, KindRepositoryPurge, purgeTask{Repository: row.ID.String(), Erased: erased}); err != nil {
			return false, err
		}
		return false, u.Record(ctx, entry.Entry{Kind: KindPurging, Target: target(row.ID), Facts: map[string]any{"name": row.Name, "pulls": erased}})
	}
	if _, err = q.PurgeRepository(ctx, gitdb.PurgeRepositoryParams{OrgID: org, ID: row.ID}); err != nil {
		return false, err
	}
	if err = h.onDisk(ctx, u, q, row, wantAbsent); err != nil {
		return false, err
	}
	if err = h.unplace(ctx, u, row.ID); err != nil {
		return false, err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindPurged, Target: target(row.ID), Facts: map[string]any{"name": row.Name, "pulls": erased}}); err != nil {
		return false, err
	}
	return true, h.sendRemoved(ctx, u, row.ID)
}

// List reads a page of the live repositories of the unit's Organization in the order of their names (in lower case, byte by
// byte), after the name after (empty for the first page). With a prefix it holds only the names that start with it, in any case,
// and reads only them.
func (*Hosting) List(ctx context.Context, u *work.Unit, prefix, after string, size int32) ([]Repository, error) {
	q, org, from := gitdb.New(u.Tx()), u.Organization(), append([]byte{}, nameKey(after)...)
	var rows []gitdb.GitRepository
	var err error
	if lo, hi := prefixBounds(prefix); hi != nil {
		rows, err = q.SearchLive(ctx, gitdb.SearchLiveParams{OrgID: org, Lo: lo, Hi: hi, After: from, PageSize: size})
	} else {
		rows, err = q.ListLive(ctx, gitdb.ListLiveParams{OrgID: org, After: from, PageSize: size})
	}
	return fromRows(rows), err
}

// ListTrash reads a page of the trash of the unit's Organization in the order of the repositories' ids, after the id after
// (uuid.Nil for the first page).
func (*Hosting) ListTrash(ctx context.Context, u *work.Unit, after uuid.UUID, size int32) ([]Repository, error) {
	rows, err := gitdb.New(u.Tx()).ListTrashed(ctx, gitdb.ListTrashedParams{OrgID: u.Organization(), After: after, PageSize: size})
	return fromRows(rows), err
}

func fromRows(rows []gitdb.GitRepository) []Repository {
	out := make([]Repository, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r))
	}
	return out
}

// onDisk enqueues what is wanted of the disk for a repository that has its record, when its Git server is one the platform runs: the removal
// of a purged one, or that HEAD follows the default branch.
func (h *Hosting) onDisk(ctx context.Context, u *work.Unit, q *gitdb.Queries, row gitdb.GitRepository, wanted string) error {
	if h.jobs == nil {
		return nil // a module with no queue has no disk either: records only
	}
	server, err := q.ServerByID(ctx, gitdb.ServerByIDParams{OrgID: u.Organization(), ID: row.GitServerID})
	if err != nil {
		return err
	}
	return h.wantDisk(ctx, u, serverOf(server), row.ID, wanted, "")
}
