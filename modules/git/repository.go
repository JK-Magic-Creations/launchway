package git

import (
	"context"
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

// PlacementKind says where the data of a repository is kept.
type PlacementKind string

// The placements.
const (
	// PlacedOnServers keeps the data on the platform's servers: the only placement built.
	PlacedOnServers PlacementKind = "server"
	// PlacedCustomerSide keeps the data in a store on the customer's side, with the platform as the place of record of its
	// name, settings and ledger. It is a known value, refused as not yet available (ErrNotAvailable).
	PlacedCustomerSide PlacementKind = "customer-side"
)

// Placement is where the data of a repository is kept. Store names the store of a customer-side placement, and is the zero id
// for every other.
type Placement struct {
	Kind  PlacementKind
	Store uuid.UUID
}

// check refuses a placement that is not well formed (ErrInvalid) and one that is not built yet (ErrNotAvailable).
func (p Placement) check() error {
	switch {
	case p.Kind == PlacedOnServers && p.Store == uuid.Nil:
		return nil
	case p.Kind == PlacedCustomerSide && p.Store != uuid.Nil:
		return refuse(ErrNotAvailable, "keeping a repository's data on the customer's side is not yet available")
	case p.Kind == PlacedCustomerSide:
		return refuse(ErrInvalid, "a customer-side placement names its store")
	case p.Kind == PlacedOnServers:
		return refuse(ErrInvalid, "a placement on the servers names no store")
	}
	return refuse(ErrInvalid, fmt.Sprintf("the placement is server or customer-side, not %q", p.Kind))
}

func placementOf(r gitdb.GitRepository) Placement {
	p := Placement{Kind: PlacementKind(r.Placement)}
	if r.StoreID != nil {
		p.Store = *r.StoreID
	}
	return p
}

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
	// ErrNotAvailable means a value the module knows and does not serve yet, such as a customer-side placement.
	ErrNotAvailable = errors.New("git: not yet available")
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
	Placement     Placement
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
		Placement: placementOf(r), Version: r.Version, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, TrashedAt: r.TrashedAt,
	}
}

// NewRepository is what a repository is made with. An empty Visibility is Private, an empty DefaultBranch is DefaultBranch and
// an empty Placement is on the servers. A placement is chosen once, when the repository is made.
type NewRepository struct {
	Name          string
	Visibility    Visibility
	DefaultBranch string
	Placement     Placement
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
func Create(ctx context.Context, u *work.Unit, in NewRepository) (Repository, error) {
	if in.Visibility == "" {
		in.Visibility = Private
	}
	if in.DefaultBranch == "" {
		in.DefaultBranch = DefaultBranch
	}
	if in.Placement.Kind == "" {
		in.Placement.Kind = PlacedOnServers
	}
	if err := ValidName(in.Name); err != nil {
		return Repository{}, invalid(err)
	}
	if err := ValidBranch(in.DefaultBranch); err != nil {
		return Repository{}, invalid(err)
	}
	if err := checkVisibility(in.Visibility); err != nil {
		return Repository{}, err
	}
	if err := in.Placement.check(); err != nil {
		return Repository{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Repository{}, err
	}
	q, org, key := gitdb.New(u.Tx()), u.Organization(), nameKey(in.Name)
	if err = takeName(ctx, q, org, key); err != nil {
		return Repository{}, err
	}
	row, err := q.CreateRepository(ctx, gitdb.CreateRepositoryParams{
		OrgID: org, ID: id, Name: in.Name, NameKey: key, Visibility: string(in.Visibility), DefaultBranch: in.DefaultBranch,
		Placement: string(in.Placement.Kind),
	})
	if err != nil {
		return Repository{}, taken(err, "")
	}
	err = u.Record(ctx, entry.Entry{Kind: KindCreated, Target: target(id), Facts: map[string]any{
		"name": in.Name, "visibility": string(in.Visibility), "default_branch": in.DefaultBranch, "placement": string(in.Placement.Kind),
	}})
	return fromRow(row), err
}

// takeName refuses a name a live repository holds, and makes the name no longer an old name of another repository.
func takeName(ctx context.Context, q *gitdb.Queries, org uuid.UUID, key []byte) error {
	if _, err := q.LiveByKey(ctx, gitdb.LiveByKeyParams{OrgID: org, NameKey: key}); err == nil {
		return ErrTaken
	} else if !tenancy.IsNoRows(err) {
		return err
	}
	_, err := q.DropAlias(ctx, gitdb.DropAliasParams{OrgID: org, NameKey: key})
	return err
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
func Find(ctx context.Context, u *work.Unit, name string) (r Repository, moved bool, err error) {
	if ValidName(name) != nil {
		return Repository{}, false, ErrNotFound
	}
	q, org, key := gitdb.New(u.Tx()), u.Organization(), nameKey(name)
	row, err := q.LiveByKey(ctx, gitdb.LiveByKeyParams{OrgID: org, NameKey: key})
	if tenancy.IsNoRows(err) {
		row, err = q.LiveByAlias(ctx, gitdb.LiveByAliasParams{OrgID: org, NameKey: key})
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
	Visibility    *Visibility
	DefaultBranch *string
	Archived      *bool
}

// Update changes a live repository of the unit's Organization, made against version, and records each change as an entry of its
// own. A change to the values the repository has changes nothing and records nothing. After a rename the old name keeps leading
// to the repository until another repository takes it.
func Update(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, c Change) (Repository, error) {
	q, org := gitdb.New(u.Tx()), u.Organization()
	row, err := lockLive(ctx, q, org, id, version)
	if err != nil {
		return Repository{}, err
	}
	next, entries, err := apply(row, c)
	if err != nil || len(entries) == 0 {
		return fromRow(row), err
	}
	oldKey, newKey := row.NameKey, nameKey(next.Name)
	renamed := string(oldKey) != string(newKey)
	if renamed {
		if err = takeName(ctx, q, org, newKey); err != nil {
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
		alias, aerr := uuid.NewV7()
		if aerr != nil {
			return Repository{}, aerr
		}
		if err = q.AddAlias(ctx, gitdb.AddAliasParams{OrgID: org, ID: alias, RepositoryID: id, NameKey: oldKey}); err != nil {
			return Repository{}, err
		}
	}
	for _, e := range entries {
		e.Target = target(id)
		if err = u.Record(ctx, e); err != nil {
			return Repository{}, err
		}
	}
	return fromRow(updated), nil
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
func apply(row gitdb.GitRepository, c Change) (gitdb.GitRepository, []entry.Entry, error) {
	next := row
	var out []entry.Entry
	if c.Name != nil && *c.Name != row.Name {
		if err := ValidName(*c.Name); err != nil {
			return row, nil, invalid(err)
		}
		next.Name = *c.Name
		out = append(out, entry.Entry{Kind: KindRenamed, Facts: map[string]any{"from": row.Name, "to": *c.Name}})
	}
	if c.Visibility != nil && string(*c.Visibility) != row.Visibility {
		if err := checkVisibility(*c.Visibility); err != nil {
			return row, nil, err
		}
		next.Visibility = string(*c.Visibility)
		out = append(out, entry.Entry{Kind: KindVisibilityChanged, Facts: map[string]any{"from": row.Visibility, "to": next.Visibility}})
	}
	if c.DefaultBranch != nil && *c.DefaultBranch != row.DefaultBranch {
		if err := ValidBranch(*c.DefaultBranch); err != nil {
			return row, nil, invalid(err)
		}
		next.DefaultBranch = *c.DefaultBranch
		out = append(out, entry.Entry{Kind: KindDefaultBranchChanged, Facts: map[string]any{"from": row.DefaultBranch, "to": next.DefaultBranch}})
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
func Trash(ctx context.Context, u *work.Unit, id uuid.UUID, version int64) (Repository, error) {
	q, org := gitdb.New(u.Tx()), u.Organization()
	row, err := lockLive(ctx, q, org, id, version)
	if err != nil {
		return Repository{}, err
	}
	trashed, err := q.TrashRepository(ctx, gitdb.TrashRepositoryParams{OrgID: org, ID: id, Version: version})
	if err != nil {
		return Repository{}, err
	}
	return fromRow(trashed), u.Record(ctx, entry.Entry{Kind: KindTrashed, Target: target(id), Facts: map[string]any{"name": row.Name}})
}

// lockTrashed locks a repository of the trash, so a restore and a purge of it run one after the other.
func lockTrashed(ctx context.Context, q *gitdb.Queries, org, id uuid.UUID) (gitdb.GitRepository, error) {
	row, err := q.LockTrashed(ctx, gitdb.LockTrashedParams{OrgID: org, ID: id})
	if tenancy.IsNoRows(err) {
		return row, ErrNotFound
	}
	return row, err
}

// Restore makes a repository of the trash live again under name, or under the name it had when name is empty, and records it.
// A name another live repository holds is refused (ErrTaken), with the hint to restore it under another name.
func Restore(ctx context.Context, u *work.Unit, id uuid.UUID, name string) (Repository, error) {
	q, org := gitdb.New(u.Tx()), u.Organization()
	row, err := lockTrashed(ctx, q, org, id)
	if err != nil {
		return Repository{}, err
	}
	if name == "" {
		name = row.Name
	}
	if err = ValidName(name); err != nil {
		return Repository{}, invalid(err)
	}
	const hint = "restore it under another name"
	key := nameKey(name)
	if err = takeName(ctx, q, org, key); errors.Is(err, ErrTaken) {
		return Repository{}, refuse(ErrTaken, hint)
	} else if err != nil {
		return Repository{}, err
	}
	restored, err := q.RestoreRepository(ctx, gitdb.RestoreRepositoryParams{OrgID: org, ID: id, Name: name, NameKey: key})
	if err != nil {
		return Repository{}, taken(err, hint)
	}
	err = u.Record(ctx, entry.Entry{Kind: KindRestored, Target: target(id), Facts: map[string]any{"name": name, "from": row.Name}})
	return fromRow(restored), err
}

// Purge removes a repository of the trash for good, with its old names, when confirm is its name exactly as it is, and records it.
func Purge(ctx context.Context, u *work.Unit, id uuid.UUID, confirm string) error {
	q, org := gitdb.New(u.Tx()), u.Organization()
	row, err := lockTrashed(ctx, q, org, id)
	if err != nil {
		return err
	}
	if confirm != row.Name {
		return ErrConfirm
	}
	if _, err = q.PurgeRepository(ctx, gitdb.PurgeRepositoryParams{OrgID: org, ID: id}); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindPurged, Target: target(id), Facts: map[string]any{"name": row.Name}})
}

// List reads a page of the live repositories of the unit's Organization in the order of their names (in lower case, byte by
// byte), after the name after (empty for the first page). With a prefix it holds only the names that start with it, in any case,
// and reads only them.
func List(ctx context.Context, u *work.Unit, prefix, after string, size int32) ([]Repository, error) {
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
func ListTrash(ctx context.Context, u *work.Unit, after uuid.UUID, size int32) ([]Repository, error) {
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
