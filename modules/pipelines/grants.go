package pipelines

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// A secret reference is used by a pipeline only if an administrator granted it: nothing is granted by default. A grant names a secret
// reference (a store and a key, exact or a prefix that ends in a slash and a star, with one field or any) and what it is granted to, a
// hosted repository (which covers the pipelines linked to it) or one pipeline. The server gives a step a secret only when a grant
// covers it for the step's pipeline and the ref rule allows the Flight's ref. A grant holds only the name of a secret, never a value.
const (
	// PermissionGrant is the permission to grant, list and revoke the use of secret references; owners and maintainers hold it.
	PermissionGrant = "secrets.grant"
	// SettingMaxSecretGrants is how many grants an Organization may hold.
	SettingMaxSecretGrants = "max_secret_grants"
	// UseSecret and UseGit are what a grant is for: a secret a step names, or the credential that clones the repository.
	UseSecret = "secret"
	UseGit    = "git"
	// GrantToRepository and GrantToPipeline are what a grant is made to.
	GrantToRepository = "repository"
	GrantToPipeline   = "pipeline"
	// WithheldNoGrant: no grant covers the secret for the pipeline.
	WithheldNoGrant = "no_grant"
	// WithheldLateGrant: the grants that cover the secret were made after what the Flight runs was asked for.
	WithheldLateGrant = "granted_after_start"
)

// The kinds of entry a grant makes. The entry names the secret reference, never a value.
const (
	KindSecretGranted  entry.Kind = "pipelines.secret_granted"
	KindSecretRevoked  entry.Kind = "pipelines.secret_revoked"
	KindSecretWithheld entry.Kind = "pipelines.secret_withheld"
	// KindReadFrom says where a Station was given the definition of a Flight to read from.
	KindReadFrom entry.Kind = "pipelines.definition_source"
)

var (
	// ErrGrantNotFound means there is no such grant in the Organization.
	ErrGrantNotFound = errors.New("pipelines: no such grant")
	// ErrGrantTaken means the grant exists already.
	ErrGrantTaken = errors.New("pipelines: the grant exists already")
	// ErrGrantLimit means the Organization holds its limit of grants.
	ErrGrantLimit = errors.New("pipelines: the Organization holds its limit of grants")
)

// Grant is a grant of a secret reference as the module shows it.
type Grant struct {
	ID uuid.UUID
	// Store and Key are the secret reference; Key ends in "/*" when it grants every key under a prefix. Field is empty for any field.
	Store, Key, Field string
	// Use is UseSecret for a secret a step names and UseGit for the credential that clones the repository.
	Use        string
	TargetKind string
	TargetID   uuid.UUID
	// AnyPipeline says a grant to a repository covers every pipeline linked to it, now and later; otherwise it covers those whose
	// definition path is in DefinitionPaths. A grant to a pipeline has neither.
	AnyPipeline     bool
	DefinitionPaths []string
	GrantedByKind   entry.ActorKind
	GrantedBy       uuid.UUID
	CreatedAt       time.Time
}

// NewGrant is what a grant is made with. An empty Use is UseSecret. A grant to a repository says what it covers: any pipeline, or those in
// DefinitionPaths. One to a pipeline says what the one who grants saw of it, the address it reads from and its file (Seen), and is refused
// when that is not what it reads now: whoever may change a pipeline, an agent among them, does not so choose where a secret goes.
type NewGrant struct {
	Store, Key, Field string
	Use               string
	TargetKind        string
	TargetID          uuid.UUID
	AnyPipeline       bool
	DefinitionPaths   []string
	Seen              PipelineSource
}

// PipelineSource is where a pipeline comes from: the address of its repository and the file in it.
type PipelineSource struct{ RepositoryURL, DefinitionPath string }

// ErrGrantMoved means the pipeline reads from elsewhere than the one who grants saw.
var ErrGrantMoved = errors.New("pipelines: the pipeline reads from another place than the one that was shown")

func grantOf(r pipelinesdb.PipelinesSecretGrant) Grant {
	return Grant{ID: r.ID, Store: r.Store, Key: r.KeyPattern, Field: r.Field, Use: r.Use, TargetKind: r.TargetKind, TargetID: r.TargetID,
		AnyPipeline: r.AllowAnyPipeline, DefinitionPaths: r.DefinitionPaths, GrantedByKind: entry.ActorKind(r.GrantedByKind), GrantedBy: r.GrantedBy, CreatedAt: r.CreatedAt}
}

// covers says whether a grant covers a secret reference: the same store, the same key (segment by segment: exact, or under the prefix the
// grant names, at any depth), and the same field when the grant names one. A key with an empty, "." or ".." segment is covered by no grant,
// since a Station's store resolves it to another key.
func (g Grant) covers(ref keys.SecretRef) bool {
	if g.Store != ref.Store || g.Field != "" && g.Field != ref.Field || !plainSegments(ref.Key) {
		return false
	}
	prefix, isPrefix := strings.CutSuffix(g.Key, "/*")
	if !isPrefix {
		return g.Key == ref.Key
	}
	have, under := strings.Split(ref.Key, "/"), strings.Split(prefix, "/")
	return len(have) > len(under) && slices.Equal(have[:len(under)], under)
}

// plainSegments says whether every "/"-separated segment of a key is not empty, "." or "..": the keys a grant can name and a step can ask for.
func plainSegments(key string) bool {
	for seg := range strings.SplitSeq(key, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return key != ""
}

// validGrant holds a new grant to the rules of a secret reference, and a key that is exact or ends in "/*" with plain segments before it and
// no other star.
func validGrant(in NewGrant) error {
	exact := strings.TrimSuffix(in.Key, "/*")
	if strings.Contains(exact, "*") || !plainSegments(exact) {
		return refuse(ErrInvalid, "a key is exact, or ends in /* to grant every key under a prefix, with plain segments (none empty, . or ..) and no other star")
	}
	if err := validCredential(keys.SecretRef{Store: in.Store, Key: exact, Field: in.Field}); err != nil {
		return err
	}
	if in.Use != UseSecret && in.Use != UseGit {
		return refuse(ErrInvalid, "a grant is for a secret (use secret) or for the credential that clones the repository (use git)")
	}
	return validGrantTarget(in)
}

// validGrantTarget holds what a grant is made to, and what it covers there, to the rules.
func validGrantTarget(in NewGrant) error {
	switch {
	case in.TargetID != uuid.Nil && in.TargetKind == GrantToPipeline:
		return validPipelineGrant(in)
	case in.TargetID != uuid.Nil && in.TargetKind == GrantToRepository:
		return validRepositoryGrant(in)
	}
	return refuse(ErrInvalid, "a grant is made to a repository or a pipeline, by its id (a Project can be granted to once pipelines are placed in Projects)")
}

func validPipelineGrant(in NewGrant) error {
	if in.AnyPipeline || len(in.DefinitionPaths) > 0 {
		return refuse(ErrInvalid, "a grant to a pipeline covers that pipeline; the definition paths and any_pipeline are for a grant to a repository")
	}
	if in.Seen.RepositoryURL == "" || in.Seen.DefinitionPath == "" {
		return refuse(ErrInvalid, "a grant to a pipeline names the repository_url and the definition_path the pipeline has now, as you were shown them")
	}
	return nil
}

func validRepositoryGrant(in NewGrant) error {
	switch {
	case in.Seen != (PipelineSource{}):
		return refuse(ErrInvalid, "repository_url and definition_path are for a grant to a pipeline; a grant to a repository names its definition_paths, or any_pipeline")
	case !in.AnyPipeline && len(in.DefinitionPaths) == 0:
		return refuse(ErrInvalid, "a grant to a repository names the definition_paths of the pipelines it covers, or any_pipeline")
	case in.AnyPipeline && len(in.DefinitionPaths) > 0:
		return refuse(ErrInvalid, "a grant covers any pipeline of the repository, or the definition paths it names, not both")
	}
	for _, p := range in.DefinitionPaths {
		if err := validPath(p); err != nil {
			return err
		}
	}
	return nil
}

// CreateGrant grants a secret reference to a repository or a pipeline of the unit's Organization and records it. The target must exist; a
// repository the Git module does not know, or a pipeline that is not live (one in the trash keeps its grants and is not granted to), is
// not found, and a pipeline that is not what the one who grants saw is refused. A grant to a repository covers the pipelines whose
// definition paths it names, or any pipeline of it when the one who grants says so, which the entry shows. The
// Organization holds a limited number of grants, counted on a row that is held while the grant is made. The one who grants is the unit's
// actor; the route that calls this holds secrets.grant. A grant is never changed: a wider one is another grant, with a time of its own.
func (r *Records) CreateGrant(ctx context.Context, u *work.Unit, in NewGrant) (Grant, error) {
	if in.Use == "" {
		in.Use = UseSecret
	}
	if err := validGrant(in); err != nil {
		return Grant{}, err
	}
	if err := r.grantTargetExists(ctx, u, in); err != nil {
		return Grant{}, err
	}
	q := pipelinesdb.New(u.Tx())
	most, err := r.settings.Int(ctx, u, SettingMaxSecretGrants)
	if err != nil {
		return Grant{}, err
	}
	slot, err := uuid.NewV7()
	if err != nil {
		return Grant{}, err
	}
	if _, err = q.ReserveGrantSlot(ctx, pipelinesdb.ReserveGrantSlotParams{OrgID: u.Organization(), ID: slot, Most: most}); tenancy.IsNoRows(err) {
		return Grant{}, refuse(ErrGrantLimit, fmt.Sprintf("this Organization holds its limit of %d grants", most))
	} else if err != nil {
		return Grant{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Grant{}, err
	}
	by := u.Actor()
	row, err := q.InsertGrant(ctx, pipelinesdb.InsertGrantParams{
		OrgID: u.Organization(), ID: id, Store: in.Store, KeyPattern: in.Key, Field: in.Field, Use: in.Use, TargetKind: in.TargetKind, TargetID: in.TargetID,
		AllowAnyPipeline: in.AnyPipeline, DefinitionPaths: nonNilPaths(in.DefinitionPaths), GrantedByKind: string(by.Kind), GrantedBy: by.Ref,
	})
	if tenancy.IsDuplicate(err) {
		return Grant{}, ErrGrantTaken
	}
	if err != nil {
		return Grant{}, err
	}
	return grantOf(row), u.Record(ctx, entry.Entry{Kind: KindSecretGranted, Target: grantTarget(id), Facts: grantFacts(grantOf(row))})
}

func nonNilPaths(p []string) []string {
	if p == nil {
		return []string{}
	}
	return p
}

func grantTarget(id uuid.UUID) entry.Ref { return entry.Ref{Kind: TargetGrant, ID: id} }

// TargetGrant is the kind of target of the entries of a grant.
const TargetGrant = "pipelines.secret_grant"

func grantFacts(g Grant) map[string]any {
	return map[string]any{"store": g.Store, "key": g.Key, "field": g.Field, "use": g.Use, "to_kind": g.TargetKind, "to": g.TargetID,
		"any_pipeline": g.AnyPipeline, "paths": truncate(strings.Join(g.DefinitionPaths, ","), 256)}
}

// grantTargetExists says the repository or the pipeline a grant is made to is one of the unit's Organization. A pipeline is held as it was
// seen until the grant stands, so no change of it comes in between.
func (r *Records) grantTargetExists(ctx context.Context, u *work.Unit, in NewGrant) error {
	if in.TargetKind == GrantToPipeline {
		row, err := pipelinesdb.New(u.Tx()).LockPipelineForGrant(ctx, pipelinesdb.LockPipelineForGrantParams{OrgID: u.Organization(), ID: in.TargetID})
		switch {
		case tenancy.IsNoRows(err):
			return ErrNotFound
		case err != nil:
			return err
		case in.Seen != PipelineSource{RepositoryURL: row.RepositoryUrl, DefinitionPath: row.DefinitionPath}:
			return ErrGrantMoved
		}
		return nil
	}
	if r.lookups == nil {
		return fmt.Errorf("%w: there is no way to ask the Git module", ErrNoRepository)
	}
	_, ok, err := r.lookups.Find(ctx, u, LookupRepository, in.TargetID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNoRepository
	}
	return nil
}

// ListGrants reads a page of the grants of the unit's Organization in the order of their ids, after the id after.
func (*Records) ListGrants(ctx context.Context, u *work.Unit, after uuid.UUID, size int32) ([]Grant, error) {
	rows, err := pipelinesdb.New(u.Tx()).ListGrants(ctx, pipelinesdb.ListGrantsParams{OrgID: u.Organization(), After: after, PageSize: size})
	out := make([]Grant, 0, len(rows))
	for _, r := range rows {
		out = append(out, grantOf(r))
	}
	return out, err
}

// RevokeGrant takes a grant away and records it. Flights that read a step after this have no secret the grant covered.
func (*Records) RevokeGrant(ctx context.Context, u *work.Unit, id uuid.UUID, may ...func(Grant) error) error {
	q := pipelinesdb.New(u.Tx())
	row, err := q.DeleteGrant(ctx, pipelinesdb.DeleteGrantParams{OrgID: u.Organization(), ID: id})
	if tenancy.IsNoRows(err) {
		return ErrGrantNotFound
	}
	if err != nil {
		return err
	}
	// Refusing puts the grant back: nothing of a unit that fails is kept.
	for _, check := range may {
		if err = check(grantOf(row)); err != nil {
			return err
		}
	}
	if _, err = q.ReleaseGrantSlots(ctx, pipelinesdb.ReleaseGrantSlotsParams{OrgID: u.Organization(), Taken: 1}); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindSecretRevoked, Target: grantTarget(id), Facts: grantFacts(grantOf(row))})
}

// grantsFor reads the grants that can cover a pipeline: those to it, and those to the repository it is linked to that cover its definition
// path (any pipeline of the repository, or this definition path among the grant's).
func grantsFor(ctx context.Context, u *work.Unit, pr pipelinesdb.PipelinesPipeline) ([]Grant, error) {
	rows, err := pipelinesdb.New(u.Tx()).GrantsFor(ctx, pipelinesdb.GrantsForParams{OrgID: u.Organization(), PipelineID: pr.ID, RepositoryID: deref2(pr.RepositoryID)})
	out := make([]Grant, 0, len(rows))
	for _, r := range rows {
		g := grantOf(r)
		if g.reaches(pr) {
			out = append(out, g)
		}
	}
	return out, err
}

// reaches says whether a grant that was made to a pipeline, or to the repository it is linked to, is for that pipeline.
func (g Grant) reaches(pr pipelinesdb.PipelinesPipeline) bool {
	if g.TargetKind == GrantToPipeline {
		return g.TargetID == pr.ID
	}
	return pr.RepositoryID != nil && g.TargetID == *pr.RepositoryID && (g.AnyPipeline || slices.Contains(g.DefinitionPaths, pr.DefinitionPath))
}

// grantedBefore keeps the grants that were made before a time, both by the clock of the database.
func grantedBefore(grants []Grant, at time.Time) []Grant {
	return slices.DeleteFunc(slices.Clone(grants), func(g Grant) bool { return !g.CreatedAt.Before(at) })
}

// askedAt is when what a Flight runs was asked for, which the grants must be older than: a person who grants a secret has seen what was there,
// and not what ran before. It is the start of the Flight, the push for one that a push started, and the first of the family for a repeat, unless
// a person who is signed in started the repeat, which is a decision to run it with what is granted now. A Flight of a
// build that did not keep the time counts from its own start.
func askedAt(fl pipelinesdb.PipelinesFlight) time.Time {
	switch {
	case fl.RepeatedInPersonAt != nil:
		return *fl.RepeatedInPersonAt
	case fl.AskedAt != nil:
		return *fl.AskedAt
	}
	return fl.CreatedAt
}

// covered says whether some grant for a use covers the secret reference.
func covered(grants []Grant, use string, ref keys.SecretRef) bool {
	for _, g := range grants {
		if g.Use == use && g.covers(ref) {
			return true
		}
	}
	return false
}

// removeGrantsOf takes away the grants made to a repository or a pipeline that is removed for good, with an entry for each that says
// why, and gives their places back.
func removeGrantsOf(ctx context.Context, u *work.Unit, kind string, id uuid.UUID) error {
	q := pipelinesdb.New(u.Tx())
	rows, err := q.DeleteGrantsOfTarget(ctx, pipelinesdb.DeleteGrantsOfTargetParams{OrgID: u.Organization(), TargetKind: kind, TargetID: id})
	if err != nil || len(rows) == 0 {
		return err
	}
	if _, err = q.ReleaseGrantSlots(ctx, pipelinesdb.ReleaseGrantSlotsParams{OrgID: u.Organization(), Taken: int64(len(rows))}); err != nil {
		return err
	}
	for _, r := range rows {
		if err = u.Record(ctx, entry.Entry{Kind: KindSecretRevoked, Target: grantTarget(r.ID), Facts: grantFacts(grantOf(r))}); err != nil {
			return err
		}
	}
	return nil
}

func grantKinds() []entry.Spec {
	fields := []entry.Field{
		{Name: "store", Type: entry.FieldString, Max: storeBound}, {Name: "key", Type: entry.FieldString, Max: keyBound},
		{Name: "field", Type: entry.FieldString, Max: fieldBound}, {Name: "use", Type: entry.FieldString, Max: 8}, {Name: "to_kind", Type: entry.FieldString, Max: 16},
		{Name: "to", Type: entry.FieldUUID}, {Name: "any_pipeline", Type: entry.FieldBool}, {Name: "paths", Type: entry.FieldString, Max: 256},
	}
	return []entry.Spec{
		{Kind: KindSecretGranted, Explain: "The use of a secret reference was granted to a repository or a pipeline; the entry names the reference, never a value.", Fields: fields},
		{Kind: KindSecretRevoked, Explain: "A grant of the use of a secret reference was taken away; the entry names the reference, never a value.", Fields: fields},
		{Kind: KindReadFrom, Explain: "A Station was given where to read the definition of a Flight from: the address, the file and the default branch, which a pool that takes only what it lists goes by.",
			Fields: []entry.Field{{Name: "flight", Type: entry.FieldUUID}, {Name: "address", Type: entry.FieldString, Max: 256}, {Name: "file", Type: entry.FieldString, Max: 256}, {Name: "branch", Type: entry.FieldString, Max: 256}}},
		{Kind: KindSecretWithheld, Explain: "A step was read and given none of the secrets it names, or only some: the reason and the first reference that was withheld.",
			Fields: []entry.Field{{Name: "flight", Type: entry.FieldUUID}, {Name: "step", Type: entry.FieldString, Max: 64}, {Name: "reason", Type: entry.FieldString, Max: 32},
				{Name: "withheld", Type: entry.FieldInt}, {Name: "first", Type: entry.FieldString, Max: 256}}},
	}
}

func grantSettings() []module.Setting {
	return []module.Setting{{
		Name: SettingMaxSecretGrants, Explain: "How many grants of the use of secret references an Organization may hold.",
		Class: blob.ClassOperational, Type: module.SettingInt, Default: "500", Min: 1, Max: 100000, Organization: true,
	}}
}
