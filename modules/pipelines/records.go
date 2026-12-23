package pipelines

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/pattern"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// The errors of the pipeline record. Match them with errors.Is.
var (
	// ErrInvalid is wrapped by every refusal of a value: a name, an address, a credential reference, a branch, a path, the settings.
	ErrInvalid = errors.New("pipelines: a value of the pipeline is not allowed")
	// ErrNotFound means there is no such pipeline (live, or in the trash for the forms of the trash).
	ErrNotFound = errors.New("pipelines: no such pipeline")
	// ErrTaken means another live pipeline of the Organization holds the name.
	ErrTaken = errors.New("pipelines: another pipeline has the name")
	// ErrVersion means the pipeline changed since the version the change was made against.
	ErrVersion = errors.New("pipelines: the pipeline changed since it was read")
	// ErrLimit means the Organization already holds as many live pipelines as its setting allows.
	ErrLimit = errors.New("pipelines: the Organization holds its limit of pipelines")
	// ErrConfirm means a removal for good was not confirmed by typing the pipeline's name.
	ErrConfirm = errors.New("pipelines: type the name of the pipeline to remove it for good")
	// ErrOpenFlights means a pipeline still has a Flight that has not ended, so it cannot be removed for good.
	ErrOpenFlights = errors.New("pipelines: the pipeline has a Flight that has not ended")
)

// Pipeline is a pipeline as the module shows it: where its definition is read from. The credential is a reference, never a value.
type Pipeline struct {
	ID             uuid.UUID
	Name           string
	RepositoryURL  string
	Credential     keys.SecretRef
	DefaultBranch  string
	DefinitionPath string
	Settings       json.RawMessage
	// PoolID is the pool of Stations that run the pipeline's Flights; the nil id when none is named yet.
	PoolID uuid.UUID
	// RepositoryID is the hosted repository whose pushes start the pipeline's Flights; the nil id when the pipeline is linked to none.
	RepositoryID uuid.UUID
	// SecretRefs are patterns on full ref names (refs/heads/release/*, refs/tags/v*) that the pipeline's secrets may be used on besides the
	// default branch, which they always may. A Flight at any other ref gets none.
	SecretRefs []string
	Archived   bool
	Version    int64
	CreatedAt  time.Time
	UpdatedAt  time.Time
	// TrashedAt is when the pipeline was moved to the trash; nil for a live one.
	TrashedAt *time.Time
	// Purging says the pipeline is being removed for good: its removal began and a job is finishing it. A person can ask for the removal
	// again (Purge) when the job gave up.
	Purging bool
}

// NewPipeline is what a pipeline is made with. An empty DefaultBranch is DefaultBranch, an empty DefinitionPath is DefaultPath and
// empty Settings are an empty object.
type NewPipeline struct {
	Name           string
	RepositoryURL  string
	Credential     keys.SecretRef
	DefaultBranch  string
	DefinitionPath string
	Settings       json.RawMessage
	// PoolID is the pool of Stations that run the pipeline's Flights; the nil id names none, and a Flight cannot start until one is named.
	PoolID uuid.UUID
	// RepositoryID is the hosted repository whose pushes start the pipeline's Flights; the nil id links none.
	RepositoryID uuid.UUID
	// SecretRefs are the refs the pipeline's secrets may be used on besides the default branch (see Pipeline).
	SecretRefs []string
	// Project is the Project it is made in; none means beside its repository, or the default Project when it has none.
	Project uuid.UUID
	// Proof is asked when the pipeline would come to a secret; without one that is refused.
	Proof Proof
}

// Change is a change of a pipeline: each field that is not nil is the new value. A credential that is empty clears the reference.
type Change struct {
	RepositoryURL  *string
	Credential     *keys.SecretRef
	DefaultBranch  *string
	DefinitionPath *string
	Settings       json.RawMessage
	// PoolID is the new pool; a pointer to the nil id clears it.
	PoolID *uuid.UUID
	// RepositoryID is the new link to a hosted repository; a pointer to the nil id removes the link.
	RepositoryID *uuid.UUID
	// SecretRefs replaces the refs the pipeline's secrets may be used on; a pointer to an empty list means the default branch only.
	SecretRefs *[]string
	Archived   *bool
	// Proof is asked when the pipeline would come to a secret it did not have; without one that is refused.
	Proof Proof
}

// The kinds of entry the module records, and the kind of target of each.
const (
	KindCreated    entry.Kind = "pipelines.pipeline_created"
	KindChanged    entry.Kind = "pipelines.pipeline_changed"
	KindArchived   entry.Kind = "pipelines.pipeline_archived"
	KindUnarchived entry.Kind = "pipelines.pipeline_unarchived"
	KindTrashed    entry.Kind = "pipelines.pipeline_trashed"
	KindRestored   entry.Kind = "pipelines.pipeline_restored"
	KindPurged     entry.Kind = "pipelines.pipeline_purged"
	TargetPipeline            = "pipelines.pipeline"
)

// The kinds of entry a removal for good records besides the one at its end.
const (
	// KindPurgePage is one page of the removal of a pipeline that is being purged: how many rows and stored objects it removed.
	KindPurgePage entry.Kind = "pipelines.pipeline_purge_page"
	// KindPurgeStarted is a pipeline of the trash marked as being purged, which a job then removes page by page.
	KindPurgeStarted entry.Kind = "pipelines.pipeline_purge_started"
)

// SettingMaxPipelines is the setting of how many pipelines an Organization may hold: live, archived and in the trash alike, until
// each is removed for good.
const SettingMaxPipelines = "max_pipelines_per_org"

func kinds() []entry.Spec {
	name := entry.Field{Name: "name", Type: entry.FieldString, Max: nameBound}
	return []entry.Spec{
		{Kind: KindCreated, Explain: "A pipeline was made: where its definition is read from.", Fields: []entry.Field{
			name, {Name: "default_branch", Type: entry.FieldString, Max: branchBound}, {Name: "definition_path", Type: entry.FieldString, Max: pathBound},
		}},
		{Kind: KindChanged, Explain: "A field of a pipeline was changed; the entry names the field, never its value. cleared_by names the change that took the credential off, when nobody took it off by itself.",
			Fields: []entry.Field{{Name: "field", Type: entry.FieldString, Max: 40}, {Name: "cleared_by", Type: entry.FieldString, Max: 40}}},
		{Kind: KindArchived, Explain: "A pipeline was archived: it keeps its record and starts no Flight."},
		{Kind: KindUnarchived, Explain: "A pipeline was taken out of the archive."},
		{Kind: KindTrashed, Explain: "A pipeline was moved to the trash; its name is free from then on.", Fields: []entry.Field{name}},
		{Kind: KindRestored, Explain: "A pipeline was restored from the trash under the name it had.", Fields: []entry.Field{name}},
		{Kind: KindPurgeStarted, Explain: "A pipeline of the trash was marked as being purged: it is out of the trash and a job removes its Flights, logs and artifacts a page at a time.", Fields: []entry.Field{name}},
		{Kind: KindPurgePage, Explain: "A page of the removal of a pipeline being purged was done: the entry counts the attempts, Flights and skipped pushes it removed (the artifacts go with their attempts) and the stored logs and artifacts it let go of.",
			Fields: []entry.Field{{Name: "rows", Type: entry.FieldInt}, {Name: "objects", Type: entry.FieldInt}}},
		{Kind: KindPurged, Explain: "A pipeline being purged was removed for good, and its stored logs and artifacts were let go of: the entry counts the objects let go of and the pages of work the removal took",
			Fields: []entry.Field{name, {Name: "objects", Type: entry.FieldInt}, {Name: "pages", Type: entry.FieldInt}}},
	}
}

// Records is the module's work on pipelines, held to the module's settings.
type Records struct {
	settings *module.Settings
	lookups  finder
	authz    authorizer
	pools    poolFinder
	// blobs and queue are the way to the bytes of the steps and the queue of the module's jobs, which the removal of a pipeline needs; nil
	// where a server gives no bytes. releaseBatch is how many objects one step of a removal lets go of (zero: the module's bound).
	blobs        byteStore
	queue        jobEnqueuer
	releaseBatch int
	// register holds the places of pipelines in Projects and their nodes of the software graph.
	register register
}

// finder is how the module asks whether a repository exists (module.Lookups).
type finder interface {
	Find(ctx context.Context, u *work.Unit, kind string, id uuid.UUID) (module.Found, bool, error)
	FindByKey(ctx context.Context, u *work.Unit, kind, key string) (module.Found, bool, error)
}

// LookupRepository is the lookup of the Git module that says whether an id names a live repository of the Organization.
const LookupRepository = "git.repository"

// AttributeLastPush is the attribute of a found repository with the number of the last push (the Git module's AttributeLastPush, read by name).
const AttributeLastPush = "last_push_order"

// attributeDefaultBranchSet is the attribute of that lookup that says when the default branch was last made another.
const attributeDefaultBranchSet = "default_branch_set_at"

// ErrNoRepository means the repository a pipeline is to be linked to is not one of the Organization.
var ErrNoRepository = errors.New("pipelines: no such repository")

// WithLookups gives the records the way to ask the Git module whether a repository exists, which linking a pipeline to one needs.
func (r *Records) WithLookups(f finder) *Records {
	r.lookups = f
	return r
}

// checkLink holds a pipeline's link to a hosted repository to the repository: it exists in the unit's Organization, and the address the
// pipeline reads it from names it (the path of the address ends with the Organization's slug and the repository's name, a .git after
// it or not). A pipeline with no link is not asked. It answers the number of the last push, after which the link counts: a push made before
// it starts nothing, however late its signal comes. It is 0 with no link, and before the first push.
func (r *Records) checkLink(ctx context.Context, u *work.Unit, link uuid.UUID, address, branch string) (after int64, err error) {
	if link == uuid.Nil {
		return 0, nil
	}
	if r.lookups == nil {
		return 0, fmt.Errorf("%w: there is no way to ask the Git module", ErrNoRepository)
	}
	found, ok, err := r.lookups.Find(ctx, u, LookupRepository, link)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, ErrNoRepository
	}
	held, err := r.authorized(ctx, u, PermissionGitRead)
	if err != nil {
		return 0, err
	}
	if !held {
		return 0, ErrNoRepository // a repository the caller may not read is one that is not there
	}
	if found.Address == "" {
		return 0, refuse(ErrInvalid, "the server does not know its own Git address (-git-public-url), so nothing can be linked to a repository of it")
	}
	if strings.TrimSuffix(strings.TrimSuffix(address, "/"), ".git") != found.Address {
		return 0, refuse(ErrInvalid, fmt.Sprintf("the repository_url is not the address of the repository, which is %s (a .git after it is fine)", found.Address))
	}
	if branch != found.DefaultBranch {
		return 0, refuse(ErrInvalid, fmt.Sprintf("the default branch of the pipeline is not that of the repository, which is %s", found.DefaultBranch))
	}
	if after, err = strconv.ParseInt(found.Attributes[AttributeLastPush], 10, 64); err != nil {
		return 0, fmt.Errorf("the number of the last push of the repository: %w", err)
	}
	return after, nil
}

// AttributeRepository is the attribute of a repository found by its address that says its id.
const AttributeRepository = "repository_id"

// ownRepository is the repository of the Organization an address leads to, for a pipeline that is given neither a link nor a credential: without one of
// the two no Station could read it. It is none for an address that is not of this server's own Git. An address that is, and leads to no repository
// the caller may read, is refused with that.
func (r *Records) ownRepository(ctx context.Context, u *work.Unit, address string) (id uuid.UUID, branch string, err error) {
	if err = validURL(address); err != nil || r.lookups == nil {
		return uuid.Nil, "", err
	}
	found, own, err := r.lookups.FindByKey(ctx, u, LookupRepository, address)
	if err != nil || !own {
		return uuid.Nil, "", err
	}
	none := refuse(ErrInvalid, "the repository_url is an address of this server's own Git, and there is no repository there that you may read")
	if found.Attributes[AttributeRepository] == "" {
		return uuid.Nil, "", none
	}
	held, err := r.authorized(ctx, u, PermissionGitRead)
	if err != nil {
		return uuid.Nil, "", err
	}
	if !held {
		return uuid.Nil, "", none
	}
	if id, err = uuid.Parse(found.Attributes[AttributeRepository]); err != nil {
		return uuid.Nil, "", fmt.Errorf("the id of a repository: %w", err)
	}
	return id, found.DefaultBranch, nil
}

// linkOwn links a new pipeline to the repository of this server its address leads to, and takes that repository's default branch when none is given.
func (r *Records) linkOwn(ctx context.Context, u *work.Unit, in *NewPipeline) error {
	if in.RepositoryID != uuid.Nil || in.Credential != (keys.SecretRef{}) {
		return nil
	}
	own, branch, err := r.ownRepository(ctx, u, in.RepositoryURL)
	if err != nil || own == uuid.Nil {
		return err
	}
	in.RepositoryID = own
	if in.DefaultBranch == "" {
		in.DefaultBranch = branch
	}
	return nil
}

// complete gives a new pipeline what it is not given and has a default for.
func (r *Records) complete(ctx context.Context, u *work.Unit, in *NewPipeline) error {
	if err := r.linkOwn(ctx, u, in); err != nil {
		return err
	}
	in.DefaultBranch = cmp.Or(in.DefaultBranch, DefaultBranch)
	in.DefinitionPath = cmp.Or(in.DefinitionPath, DefaultPath)
	return nil
}

// relinkOwn links as linkOwn does for a change of the address of a pipeline that has no link. A credential it had is taken off with the old address.
func (r *Records) relinkOwn(ctx context.Context, u *work.Unit, row pipelinesdb.PipelinesPipeline, c *Change) error {
	named := c.Credential != nil && *c.Credential != (keys.SecretRef{})
	if c.RepositoryURL == nil || *c.RepositoryURL == row.RepositoryUrl || c.RepositoryID != nil || row.RepositoryID != nil || named {
		return nil
	}
	own, _, err := r.ownRepository(ctx, u, *c.RepositoryURL)
	if err == nil && own != uuid.Nil {
		c.RepositoryID = &own
	}
	return err
}

// PermissionGitRead is the permission to read a hosted repository, which linking a pipeline to one asks of the one who links it.
const PermissionGitRead = "git.read"

// authorizer is how the module asks whether the actor of a unit holds a permission (module.Kit.Authorize).
type authorizer interface {
	Authorize(ctx context.Context, u *work.Unit, permission string) (bool, error)
}

// WithAuthorizer gives the records the way to ask whether the one who acts holds a permission.
func (r *Records) WithAuthorizer(a authorizer) *Records {
	r.authz = a
	return r
}

func (r *Records) authorized(ctx context.Context, u *work.Unit, permission string) (bool, error) {
	if r.authz == nil {
		return false, fmt.Errorf("there is no way to ask whether the actor holds %s", permission)
	}
	return r.authz.Authorize(ctx, u, permission)
}

// New makes the module's work with its settings, which the module's Start has from the kernel.
func New(settings *module.Settings) *Records { return &Records{settings: settings} }

func target(id uuid.UUID) entry.Ref { return entry.Ref{Kind: TargetPipeline, ID: id} }

// nullable is the text of a column that holds no text when it is empty.
func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// poolOf is the pool a column holds, the nil id when it holds none.
func poolOf(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.Nil
	}
	return *id
}

// poolColumn is the value of the pool column for a pool: no value for the nil id.
func poolColumn(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

func credentialOf(store, key, field *string) keys.SecretRef {
	var ref keys.SecretRef
	if store != nil {
		ref.Store = *store
	}
	if key != nil {
		ref.Key = *key
	}
	if field != nil {
		ref.Field = *field
	}
	return ref
}

func fromRow(r pipelinesdb.PipelinesPipeline) Pipeline {
	return Pipeline{
		ID: r.ID, Name: r.Name, RepositoryURL: r.RepositoryUrl, Credential: credentialOf(r.CredentialStore, r.CredentialKey, r.CredentialField),
		DefaultBranch: r.DefaultBranch, DefinitionPath: r.DefinitionPath, Settings: json.RawMessage(r.Settings), PoolID: poolOf(r.PoolID), RepositoryID: poolOf(r.RepositoryID), SecretRefs: r.SecretRefs, Archived: r.IsArchived,
		Version: r.Version, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, TrashedAt: r.TrashedAt, Purging: r.PurgingAt != nil,
	}
}

// poolFinder answers the Organization's only pool of Stations, when it has exactly one (stations.Units).
type poolFinder interface {
	OnlyPoolIn(ctx context.Context, u *work.Unit) (uuid.UUID, bool, error)
}

// WithPools gives the records the way to choose the pool of a pipeline made with none. Without it a pipeline may be made with no pool.
func (r *Records) WithPools(p poolFinder) *Records {
	r.pools = p
	return r
}

// choosePool is the pool a new pipeline runs on: the one named, or the Organization's only one.
func (r *Records) choosePool(ctx context.Context, u *work.Unit, named uuid.UUID) (uuid.UUID, error) {
	if named != uuid.Nil || r.pools == nil {
		return named, nil
	}
	pool, only, err := r.pools.OnlyPoolIn(ctx, u)
	if err != nil {
		return uuid.Nil, err
	}
	if !only {
		return uuid.Nil, refuse(ErrInvalid, "name pool_id, the pool of Stations that runs the pipeline: it is chosen for you only when the Organization has exactly one pool")
	}
	return pool, nil
}

// Create makes a pipeline of the unit's Organization and records it. The Organization's creations run one at a time, so the quota
// is never passed by two at once.
func (r *Records) Create(ctx context.Context, u *work.Unit, in NewPipeline) (Pipeline, error) {
	if err := r.complete(ctx, u, &in); err != nil {
		return Pipeline{}, err
	}
	settings, err := validSettings(in.Settings)
	if err != nil {
		return Pipeline{}, err
	}
	after, err := r.checkNew(ctx, u, in)
	if err != nil {
		return Pipeline{}, err
	}
	if in.PoolID, err = r.choosePool(ctx, u, in.PoolID); err != nil {
		return Pipeline{}, err
	}
	q, org := pipelinesdb.New(u.Tx()), u.Organization()
	if _, err = q.LiveByKey(ctx, pipelinesdb.LiveByKeyParams{OrgID: org, NameKey: nameKey(in.Name)}); err == nil {
		return Pipeline{}, refuse(ErrTaken, fmt.Sprintf("another pipeline is named %q", in.Name))
	} else if !tenancy.IsNoRows(err) {
		return Pipeline{}, err
	}
	most, err := r.settings.Int(ctx, u, SettingMaxPipelines)
	if err != nil {
		return Pipeline{}, err
	}
	// The place is taken on the Organization's count row, in this transaction: no row back means the limit is held.
	slot, err := uuid.NewV7()
	if err != nil {
		return Pipeline{}, err
	}
	if _, err = q.ReserveSlot(ctx, pipelinesdb.ReserveSlotParams{OrgID: org, ID: slot, Most: most}); tenancy.IsNoRows(err) {
		return Pipeline{}, refuse(ErrLimit, fmt.Sprintf("this Organization holds its limit of %d pipelines, the trash included until each is removed for good", most))
	} else if err != nil {
		return Pipeline{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Pipeline{}, err
	}
	row, err := q.CreatePipeline(ctx, pipelinesdb.CreatePipelineParams{
		OrgID: org, ID: id, Name: in.Name, NameKey: nameKey(in.Name), RepositoryUrl: in.RepositoryURL,
		CredentialStore: nullable(in.Credential.Store), CredentialKey: nullable(in.Credential.Key), CredentialField: nullable(in.Credential.Field),
		DefaultBranch: in.DefaultBranch, DefinitionPath: in.DefinitionPath, Settings: settings, PoolID: poolColumn(in.PoolID), RepositoryID: poolColumn(in.RepositoryID), LinkedPushOrder: after, SecretRefs: secretRefsColumn(in.SecretRefs),
	})
	if err != nil {
		if tenancy.IsDuplicate(err) {
			return Pipeline{}, refuse(ErrTaken, fmt.Sprintf("another pipeline is named %q", in.Name))
		}
		return Pipeline{}, err
	}
	return fromRow(row), r.placeCreated(ctx, u, id, in)
}

// placeCreated places a pipeline that was just made and records it, the place first, so that the last entry of the creation is the
// pipeline's.
func (r *Records) placeCreated(ctx context.Context, u *work.Unit, id uuid.UUID, in NewPipeline) error {
	if err := r.place(ctx, u, id, in.Name, in.Project, in.RepositoryID); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindCreated, Target: target(id), Facts: map[string]any{
		"name": in.Name, "default_branch": in.DefaultBranch, "definition_path": in.DefinitionPath,
	}})
}

// checkNew holds the values of a new pipeline to their rules, and its link to a hosted repository to the repository.
func (r *Records) checkNew(ctx context.Context, u *work.Unit, in NewPipeline) (after int64, err error) {
	for _, check := range []error{validName(in.Name), validURL(in.RepositoryURL), validCredential(in.Credential),
		validBranch(in.DefaultBranch), validPath(in.DefinitionPath), validSecretRefs(in.SecretRefs)} {
		if check != nil {
			return 0, check
		}
	}
	if len(in.SecretRefs) > 0 {
		return 0, refuse(ErrInvalid, "the refs secrets may be used on are set by an administrator, in a change of the pipeline, not when it is made")
	}
	if after, err = r.checkLink(ctx, u, in.RepositoryID, in.RepositoryURL, in.DefaultBranch); err != nil {
		return 0, err
	}
	return after, r.checkSecrets(ctx, u, Pipeline{}, Pipeline{Credential: in.Credential, RepositoryID: in.RepositoryID, DefinitionPath: in.DefinitionPath}, in.Proof)
}

// Find finds a live pipeline of the unit's Organization by its name, in any case.
func (*Records) Find(ctx context.Context, u *work.Unit, name string) (Pipeline, error) {
	if validName(name) != nil {
		return Pipeline{}, ErrNotFound
	}
	row, err := pipelinesdb.New(u.Tx()).LiveByKey(ctx, pipelinesdb.LiveByKeyParams{OrgID: u.Organization(), NameKey: nameKey(name)})
	if tenancy.IsNoRows(err) {
		return Pipeline{}, ErrNotFound
	}
	if err != nil {
		return Pipeline{}, err
	}
	return fromRow(row), nil
}

// List reads a page of the live pipelines of the unit's Organization in name order, after the name key given (empty for the first
// page), at most size of them.
func (*Records) List(ctx context.Context, u *work.Unit, after []byte, size int32) ([]Pipeline, error) {
	// A nil cursor would compare as NULL and match no row, so the first page is the empty cursor, which sorts before every name.
	if after == nil {
		after = []byte{}
	}
	rows, err := pipelinesdb.New(u.Tx()).ListLive(ctx, pipelinesdb.ListLiveParams{OrgID: u.Organization(), After: after, PageSize: size})
	out := make([]Pipeline, 0, len(rows))
	for _, row := range rows {
		out = append(out, fromRow(row))
	}
	return out, err
}

// lockLive locks a live pipeline at the version a change was made against.
func lockLive(ctx context.Context, q *pipelinesdb.Queries, org, id uuid.UUID, version int64) (pipelinesdb.PipelinesPipeline, error) {
	row, err := q.LockPipeline(ctx, pipelinesdb.LockPipelineParams{OrgID: org, ID: id, State: "live"})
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

// Update changes a live pipeline of the unit's Organization, made against version, and records each change as an entry of its own.
// A change to the values a pipeline has changes nothing and records nothing. A credential is recorded as a field name only. A change of
// where the pipeline reads from takes the credential off (credentialCleared).
func (r *Records) Update(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, c Change) (Pipeline, error) {
	q, org := pipelinesdb.New(u.Tx()), u.Organization()
	row, err := lockLive(ctx, q, org, id, version)
	if err != nil {
		return Pipeline{}, err
	}
	if err = r.relinkOwn(ctx, u, row, &c); err != nil {
		return Pipeline{}, err
	}
	next, entries, err := apply(fromRow(row), c)
	if err != nil || len(entries) == 0 {
		return fromRow(row), err
	}
	linked, err := r.linkedAfter(ctx, u, row, c, next)
	if err != nil {
		return Pipeline{}, err
	}
	if err = r.checkSecrets(ctx, u, fromRow(row), next, c.Proof); err != nil {
		return Pipeline{}, err
	}
	since, err := secretRefsSince(ctx, q, row, next.SecretRefs)
	if err != nil {
		return Pipeline{}, err
	}
	updated, err := q.UpdatePipeline(ctx, pipelinesdb.UpdatePipelineParams{
		OrgID: org, ID: id, Version: version, RepositoryUrl: next.RepositoryURL,
		CredentialStore: nullable(next.Credential.Store), CredentialKey: nullable(next.Credential.Key),
		CredentialField: nullable(next.Credential.Field), DefaultBranch: next.DefaultBranch, DefinitionPath: next.DefinitionPath,
		Settings: next.Settings, PoolID: poolColumn(next.PoolID), RepositoryID: poolColumn(next.RepositoryID), LinkedPushOrder: linked, SecretRefs: secretRefsColumn(next.SecretRefs), SecretRefsSince: since,
		IsArchived: next.Archived,
	})
	if err != nil {
		return Pipeline{}, err
	}
	if err = r.afterChange(ctx, u, id, fromRow(row), next); err != nil {
		return Pipeline{}, err
	}
	for _, e := range entries {
		e.Target = target(id)
		if err = u.Record(ctx, e); err != nil {
			return Pipeline{}, err
		}
	}
	return fromRow(updated), nil
}

// linkedAfter checks the link of a change that touches it, and gives the order of pushes the pipeline is linked from.
func (r *Records) linkedAfter(ctx context.Context, u *work.Unit, row pipelinesdb.PipelinesPipeline, c Change, next Pipeline) (int64, error) {
	if c.RepositoryID == nil && c.RepositoryURL == nil && c.DefaultBranch == nil {
		return row.LinkedPushOrder.Int64, nil
	}
	after, err := r.checkLink(ctx, u, next.RepositoryID, next.RepositoryURL, next.DefaultBranch)
	if err != nil || next.RepositoryID == poolOf(row.RepositoryID) {
		return row.LinkedPushOrder.Int64, err
	}
	return after, nil
}

// apply checks a change against a pipeline and returns the pipeline as it would be and the entries the change makes.
func apply(p Pipeline, c Change) (Pipeline, []entry.Entry, error) {
	was := p
	var out []entry.Entry
	for _, step := range []func(*Pipeline, Change) (string, bool, error){
		setRepositoryURL, setCredential, setDefaultBranch, setDefinitionPath, setSettings, setPool, setRepository, setSecretRefs,
	} {
		field, changed, err := step(&p, c)
		if err != nil {
			return p, nil, err
		}
		if changed {
			out = append(out, entry.Entry{Kind: KindChanged, Facts: map[string]any{"field": field}})
		}
	}
	if by := credentialCleared(was, p, c); by != "" {
		p.Credential = keys.SecretRef{}
		out = append(out, entry.Entry{Kind: KindChanged, Facts: map[string]any{"field": "credential", "cleared_by": by}})
	}
	if c.Archived != nil && *c.Archived != p.Archived {
		p.Archived = *c.Archived
		kind := KindUnarchived
		if p.Archived {
			kind = KindArchived
		}
		out = append(out, entry.Entry{Kind: kind})
	}
	return p, out, nil
}

// credentialCleared names the field whose change takes the credential off a pipeline that names one, or nothing. The one who named the
// credential named it for the place the pipeline read from then, and a grant covers the pipeline, not a place: kept, it would be sent to
// wherever a later change points. So any other address, or another link or none, takes it off, and it is named again as a decision
// (pipelinesSetCredential). A change that names the credential itself says where it is to go.
func credentialCleared(was, is Pipeline, c Change) string {
	switch {
	case is.Credential == (keys.SecretRef{}) || c.Credential != nil:
		return ""
	case is.RepositoryURL != was.RepositoryURL:
		return "repository_url"
	case is.RepositoryID != was.RepositoryID && was.RepositoryID != uuid.Nil:
		return "repository"
	}
	return ""
}

// The steps of a change: each sets its field when the change gives a new value for it, and says the field's name and whether it
// changed. A value that is refused is an error.

func setRepositoryURL(p *Pipeline, c Change) (string, bool, error) {
	if c.RepositoryURL == nil || *c.RepositoryURL == p.RepositoryURL {
		return "", false, nil
	}
	if err := validURL(*c.RepositoryURL); err != nil {
		return "", false, err
	}
	p.RepositoryURL = *c.RepositoryURL
	return "repository_url", true, nil
}

func setCredential(p *Pipeline, c Change) (string, bool, error) {
	if c.Credential == nil || *c.Credential == p.Credential {
		return "", false, nil
	}
	if err := validCredential(*c.Credential); err != nil {
		return "", false, err
	}
	p.Credential = *c.Credential
	return "credential", true, nil
}

func setDefaultBranch(p *Pipeline, c Change) (string, bool, error) {
	if c.DefaultBranch == nil || *c.DefaultBranch == p.DefaultBranch {
		return "", false, nil
	}
	if err := validBranch(*c.DefaultBranch); err != nil {
		return "", false, err
	}
	p.DefaultBranch = *c.DefaultBranch
	return "default_branch", true, nil
}

func setDefinitionPath(p *Pipeline, c Change) (string, bool, error) {
	if c.DefinitionPath == nil || *c.DefinitionPath == p.DefinitionPath {
		return "", false, nil
	}
	if err := validPath(*c.DefinitionPath); err != nil {
		return "", false, err
	}
	p.DefinitionPath = *c.DefinitionPath
	return "definition_path", true, nil
}

func setSettings(p *Pipeline, c Change) (string, bool, error) {
	if len(c.Settings) == 0 {
		return "", false, nil
	}
	settings, err := validSettings(c.Settings)
	if err != nil {
		return "", false, err
	}
	if sameJSON(settings, p.Settings) {
		return "", false, nil
	}
	p.Settings = settings
	return "settings", true, nil
}

func setPool(p *Pipeline, c Change) (string, bool, error) {
	if c.PoolID == nil || *c.PoolID == p.PoolID {
		return "", false, nil
	}
	p.PoolID = *c.PoolID
	return "pool", true, nil
}

func setSecretRefs(p *Pipeline, c Change) (string, bool, error) {
	if c.SecretRefs == nil || slices.Equal(*c.SecretRefs, p.SecretRefs) {
		return "", false, nil
	}
	if err := validSecretRefs(*c.SecretRefs); err != nil {
		return "", false, err
	}
	p.SecretRefs = slices.Clone(*c.SecretRefs)
	return "secret_refs", true, nil
}

// maxSecretRefs is how many patterns a pipeline lists, and secretRefBound the longest of them.
const (
	maxSecretRefs  = 20
	secretRefBound = 256
)

// validSecretRefs holds the patterns a secret may be used on to what can be matched: each names a full ref (refs/heads/... or
// refs/tags/...), is a pattern pattern.Scope reads, and there are few of them.
func validSecretRefs(refs []string) error {
	if len(refs) > maxSecretRefs {
		return refuse(ErrInvalid, fmt.Sprintf("at most %d refs may be named for secrets", maxSecretRefs))
	}
	for _, p := range refs {
		err := pattern.CheckScope(p)
		heads := strings.HasPrefix(p, "refs/heads/") && len(p) > len("refs/heads/")
		tags := strings.HasPrefix(p, "refs/tags/") && len(p) > len("refs/tags/")
		if err != nil || len(p) > secretRefBound || !heads && !tags {
			return refuse(ErrInvalid, fmt.Sprintf("%q is not a pattern on a full ref: write refs/heads/... or refs/tags/..., with * within one name", p))
		}
	}
	return nil
}

// secretRefsColumn is the value of the secret refs column: no value for none.
func secretRefsColumn(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	return s
}

// secretRefsSince is the value of the column that says since when each pattern is named for secrets, for a pipeline that is locked.
func secretRefsSince(ctx context.Context, q *pipelinesdb.Queries, row pipelinesdb.PipelinesPipeline, refs []string) ([]byte, error) {
	now, err := q.TimeOfChange(ctx, pipelinesdb.TimeOfChangeParams{OrgID: row.OrgID, ID: row.ID})
	if err != nil {
		return nil, err
	}
	return timesOfRefs(row, refs, now)
}

// timesOfRefs gives a pattern that is named now and was not before the time of this change. One that stays keeps what it has, a time or none, and
// one that goes takes its time along. A time is believed only for a pattern the pipeline has: a server of the build before takes a pattern off
// and leaves its time behind.
func timesOfRefs(row pipelinesdb.PipelinesPipeline, refs []string, now time.Time) ([]byte, error) {
	had, since := map[string]time.Time{}, map[string]time.Time{}
	if len(row.SecretRefsSince) > 0 {
		if err := json.Unmarshal(row.SecretRefsSince, &had); err != nil {
			return nil, err
		}
	}
	for _, ref := range refs {
		at, timed := had[ref]
		switch {
		case !slices.Contains(row.SecretRefs, ref):
			since[ref] = now
		case timed:
			since[ref] = at
		}
	}
	if len(since) == 0 {
		return nil, nil
	}
	return json.Marshal(since)
}

func setRepository(p *Pipeline, c Change) (string, bool, error) {
	if c.RepositoryID == nil || *c.RepositoryID == p.RepositoryID {
		return "", false, nil
	}
	p.RepositoryID = *c.RepositoryID
	return "repository", true, nil
}

// sameJSON says whether two JSON objects hold the same values, whatever their spacing and order of keys: each is decoded and
// encoded again, and an encoding sorts its keys.
func sameJSON(a, b json.RawMessage) bool {
	ca, errA := canonicalJSON(a)
	cb, errB := canonicalJSON(b)
	return errA == nil && errB == nil && bytes.Equal(ca, cb)
}

func canonicalJSON(raw json.RawMessage) ([]byte, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

// Trash moves a live pipeline of the unit's Organization to the trash, made against version, and records it. Its name is free from
// then on.
func (r *Records) Trash(ctx context.Context, u *work.Unit, id uuid.UUID, version int64) (Pipeline, error) {
	q, org := pipelinesdb.New(u.Tx()), u.Organization()
	row, err := lockLive(ctx, q, org, id, version)
	if err != nil {
		return Pipeline{}, err
	}
	trashed, err := q.TrashPipeline(ctx, pipelinesdb.TrashPipelineParams{OrgID: org, ID: id, Version: version})
	if err != nil {
		return Pipeline{}, err
	}
	if err = r.keep(ctx, u, id, true); err != nil {
		return Pipeline{}, err
	}
	return fromRow(trashed), u.Record(ctx, entry.Entry{Kind: KindTrashed, Target: target(id), Facts: map[string]any{"name": row.Name}})
}

// lockTrashed locks a pipeline of the trash at the version read, so a restore and a purge of it run one after the other.
func lockTrashed(ctx context.Context, q *pipelinesdb.Queries, org, id uuid.UUID, version int64) (pipelinesdb.PipelinesPipeline, error) {
	row, err := q.LockPipeline(ctx, pipelinesdb.LockPipelineParams{OrgID: org, ID: id, State: "trashed"})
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

// Restore makes a pipeline of the trash live again under the name it had, and records it. A name another live pipeline holds is
// refused.
func (r *Records) Restore(ctx context.Context, u *work.Unit, id uuid.UUID, version int64) (Pipeline, error) {
	q, org := pipelinesdb.New(u.Tx()), u.Organization()
	row, err := lockTrashed(ctx, q, org, id, version)
	if err != nil {
		return Pipeline{}, err
	}
	if row.PurgingAt != nil {
		return Pipeline{}, ErrNotFound // it is being removed for good
	}
	if _, err = q.LiveByKey(ctx, pipelinesdb.LiveByKeyParams{OrgID: org, NameKey: row.NameKey}); err == nil {
		return Pipeline{}, refuse(ErrTaken, fmt.Sprintf("another pipeline is named %q: move that one first", row.Name))
	} else if !tenancy.IsNoRows(err) {
		return Pipeline{}, err
	}
	restored, err := q.RestorePipeline(ctx, pipelinesdb.RestorePipelineParams{OrgID: org, ID: id})
	if err != nil {
		return Pipeline{}, err
	}
	if err = r.keep(ctx, u, id, false); err != nil {
		return Pipeline{}, err
	}
	return fromRow(restored), u.Record(ctx, entry.Entry{Kind: KindRestored, Target: target(id), Facts: map[string]any{"name": row.Name}})
}

// Purge removes a pipeline of the trash for good, and records it. The name typed must be the pipeline's name, so a removal is never
// made by accident.
func (r *Records) Purge(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, confirm string) error {
	q, org := pipelinesdb.New(u.Tx()), u.Organization()
	row, err := lockTrashed(ctx, q, org, id, version)
	if err != nil {
		return err
	}
	if confirm != row.Name {
		return ErrConfirm
	}
	// A removal that began and has not ended (its job gave up): it goes on, the job is queued again and does what is left.
	if row.PurgingAt != nil {
		return r.resumePurge(ctx, u, row)
	}
	// A Flight that has not ended keeps its pipeline; the final ones go with it, through the foreign key.
	open, err := q.CountOpenFlights(ctx, pipelinesdb.CountOpenFlightsParams{OrgID: org, PipelineID: id, Most: 1})
	if err != nil {
		return err
	}
	if open > 0 {
		return refuse(ErrOpenFlights, "the pipeline has a Flight that has not ended: cancel it or wait for it, then remove the pipeline")
	}
	// Nothing more is done here: the pipeline is marked, and a job of its own removes what it holds a page at a time.
	return r.startPurge(ctx, u, id, row.Name)
}

// FindTrashed reads a pipeline of the trash of the unit's Organization by its id.
func (*Records) FindTrashed(ctx context.Context, u *work.Unit, id uuid.UUID) (Pipeline, error) {
	row, err := pipelinesdb.New(u.Tx()).LockPipeline(ctx, pipelinesdb.LockPipelineParams{OrgID: u.Organization(), ID: id, State: "trashed"})
	if tenancy.IsNoRows(err) {
		return Pipeline{}, ErrNotFound
	}
	if err != nil {
		return Pipeline{}, err
	}
	return fromRow(row), nil
}

// ListTrash reads a page of the trash in the order of ids, after the id given (nil for the first page), at most size of them.
func (*Records) ListTrash(ctx context.Context, u *work.Unit, after uuid.UUID, size int32) ([]Pipeline, error) {
	rows, err := pipelinesdb.New(u.Tx()).ListTrashed(ctx, pipelinesdb.ListTrashedParams{OrgID: u.Organization(), After: after, PageSize: size})
	out := make([]Pipeline, 0, len(rows))
	for _, row := range rows {
		out = append(out, fromRow(row))
	}
	return out, err
}
