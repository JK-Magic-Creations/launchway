package registry

import (
	"context"
	"embed"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry/registrydb"
)

//go:embed contract.yaml
var contractYAML []byte

//go:embed migrations/*.sql
var migrations embed.FS

// Name is the module's name: its migration source, its database schema and the prefix of its kinds.
const Name = "registry"

// repositoryExplain says what a repository is, in the register of Projects and in the software graph.
const repositoryExplain = "An image repository: its manifests, tags and blobs."

// ResourceRepository is the kind of resource a repository is in the register of Projects.
const ResourceRepository = "repository"

// Permissions of the module's routes.
const (
	PermissionRead   = "registry.read"
	PermissionPush   = "registry.push"
	PermissionDelete = "registry.delete"
	// PermissionUploads is to see and end the uploads of others.
	PermissionUploads = "registry.uploads"
)

// The kinds of object the module keeps in blob storage.
const (
	KindBlob     = "registry-blob"
	KindManifest = "registry-manifest"
)

// The kinds of entry the module records.
const (
	KindRepositoryCreated entry.Kind = "registry.repository_created"
	KindRepositoryDeleted entry.Kind = "registry.repository_deleted"
	KindRepositoryPurged  entry.Kind = "registry.repository_purged"
	KindManifestPushed    entry.Kind = "registry.manifest_pushed"
	KindManifestDeleted   entry.Kind = "registry.manifest_deleted"
	KindTagMoved          entry.Kind = "registry.tag_moved"
	KindTagDeleted        entry.Kind = "registry.tag_deleted"
	KindUploadEnded       entry.Kind = "registry.upload_ended"
)

// collectSlack puts the collection after the time it waits for, not at it.
const collectSlack = time.Hour

// keepUnreferenced is how long what nothing refers to is left alone: an upload nobody writes, a content nothing holds, a blob no
// manifest names before it stops being shown, and a blob that has stopped being shown before it is removed. A client asks whether
// a blob is there before it sends the manifest that names it, so the last must be longer than the longest push.
const keepUnreferenced = 24 * time.Hour

// JobCollect is the job that lets go of what nothing in an Organization refers to.
const JobCollect = "registry.collect"

// JobPurge is the job that removes the rows of the repositories that were deleted, a batch at a time.
const JobPurge = "registry.purge"

// The module's settings.
const (
	SettingMaxBlobBytes     = "max_blob_bytes"
	SettingMaxManifestBytes = "max_manifest_bytes"
	SettingMaxDescriptors   = "max_manifest_descriptors"
	SettingMaxTags          = "max_tags"
	SettingMaxRepositories  = "max_repositories"
)

// eraseBatch is how many rows one call of the module's erasure removes: the size of a statement, not a limit of anyone's.
const eraseBatch = 500

// undoSeconds is how long a deleted object can be taken back.
const undoSeconds = 7 * 24 * 60 * 60

// Module is the registry module: hand it to the server's set of modules (module.Load).
type Module struct{}

// Manifest says what the module brings.
func (Module) Manifest() module.Manifest {
	return module.Manifest{
		Name:       Name,
		Explain:    "Stores the container images of an Organization and serves them by the OCI distribution protocol.",
		Migrations: &module.Migrations{FS: migrations},
		Contract:   contractYAML,
		Records:    kinds(),
		Resources:  []projects.KindDecl{{Name: ResourceRepository, Explain: repositoryExplain}},
		Graph:      module.GraphDecl{Nodes: []module.GraphNodeKind{{Name: projects.FullKind(Name, ResourceRepository), Explain: repositoryExplain}}},
		Jobs: []module.JobKind{
			{Kind: JobCollect, Explain: "Lets go of the blobs and manifests of an Organization that nothing refers to, after a grace."},
			{Kind: JobPurge, Explain: "Removes what the deleted repositories of an Organization held, a batch at a time."},
		},
		Blobs: []blob.KindDecl{
			{Kind: KindBlob, Class: blob.ClassCustomerContent, Encrypted: true, LifetimeFrom: blob.LifetimeFromCreated, UndoSeconds: undoSeconds},
			{Kind: KindManifest, Class: blob.ClassCustomerContent, Encrypted: true, LifetimeFrom: blob.LifetimeFromCreated, UndoSeconds: undoSeconds},
		},
		Sealed: []module.SealedColumn{
			{Table: "registry.links", Column: "digest_sealed"},
			{Table: "registry.manifests", Column: "digest_sealed"},
		},
		Blind: []module.BlindColumn{
			{Table: "registry.links", Column: "digest_bidx"},
			{Table: "registry.manifests", Column: "digest_bidx"},
		},
		Settings: settings(),
		Bookkeeping: []work.Bookkeeping{
			{Table: "registry.contents", Reason: "An upload under way and what holds an object: blob storage records what happens to the object."},
			{Table: "registry.links", Reason: "Which blobs a repository holds: sending a blob changes nothing a pull sees until a manifest, which is recorded, names it."},
		},
		Participant: participant{},
	}
}

func settings() []module.Setting {
	number := func(name, explain, def string, minimum, maximum int64) module.Setting {
		return module.Setting{Name: name, Explain: explain, Class: blob.ClassOperational, Type: module.SettingInt, Default: def, Min: minimum, Max: maximum, Organization: true}
	}
	return []module.Setting{
		number(SettingMaxBlobBytes, "The most one blob holds, in bytes.", "10737418240", 1<<20, 80<<30),
		number(SettingMaxManifestBytes, "The most one manifest holds, in bytes.", "4194304", 1<<10, 4<<20),
		number(SettingMaxDescriptors, "The most blobs and manifests one manifest names.", "1000", 1, 3000),
		number(SettingMaxTags, "The most tags one repository holds.", "10000", 1, 100000),
		number(SettingMaxRepositories, "The most repositories an Organization holds.", "100000", 1, 1000000),
	}
}

func kinds() []entry.Spec {
	repository := entry.Field{Name: "repository", Type: entry.FieldString, Max: 255}
	digest := entry.Field{Name: "digest", Type: entry.FieldString, Max: 80}
	tag := entry.Field{Name: "tag", Type: entry.FieldString, Max: 128}
	return []entry.Spec{
		{Kind: KindRepositoryCreated, Explain: "An image repository was made: its name.", Fields: []entry.Field{repository}},
		{Kind: KindRepositoryDeleted, Explain: "An image repository was deleted with all it held: its name and how many manifests it held.",
			Fields: []entry.Field{repository, {Name: "manifests", Type: entry.FieldInt}}},
		{Kind: KindRepositoryPurged, Explain: "Some of what a deleted repository held was removed: its name and how many records, none when the repository itself was.",
			Fields: []entry.Field{repository, {Name: "rows", Type: entry.FieldInt}}},
		{Kind: KindManifestPushed, Explain: "A manifest was pushed: its repository, digest, media type and the size of what it names.",
			Fields: []entry.Field{repository, digest, {Name: "media_type", Type: entry.FieldString, Max: 80}, {Name: "total_size", Type: entry.FieldInt}}},
		{Kind: KindManifestDeleted, Explain: "A manifest was deleted: its repository and digest.", Fields: []entry.Field{repository, digest}},
		{Kind: KindTagMoved, Explain: "A tag was set on a manifest: the digest it names now and the one it named before, empty for a new tag.",
			Fields: []entry.Field{repository, tag, digest, {Name: "previous", Type: entry.FieldString, Max: 80}}},
		{Kind: KindUploadEnded, Explain: "An upload under way was ended by an Owner: its repository.", Fields: []entry.Field{repository}},
		{Kind: KindTagDeleted, Explain: "A tag was deleted: its repository and the digest it named.", Fields: []entry.Field{repository, tag, digest}},
	}
}

// Start binds the module's door, its operations and its jobs.
func (Module) Start(_ context.Context, kit *module.Kit) error {
	h := &registry{blobs: kit.Blobs(), sealer: kit.Sealer(), settings: kit.Settings(), places: kit.Projects(), jobs: kit.Jobs(), log: kit.Logger(), manifests: newRoom()}
	if g := kit.Graph(); g != nil {
		h.graph = g
	}
	return errors.Join(
		kit.Protocol(h.decl()),
		kit.Job(JobCollect, h.collect, jobs.KindOptions{}),
		kit.Job(JobPurge, h.purge, jobs.KindOptions{}),
		h.operations(kit.API()),
	)
}

// graphWriter is where the nodes of the repositories in the software graph are kept.
type graphWriter interface {
	WriteIn(ctx context.Context, u *work.Unit, b module.GraphBatch) (module.GraphResult, error)
}

// registry is the module as it runs: the parts of the kernel it stands on. Between requests it keeps only the count of the
// memory that manifests being pushed have taken.
type registry struct {
	manifests *room
	graph     graphWriter
	blobs     *module.Blobs
	sealer    sealed
	settings  *module.Settings
	places    *projects.Units
	jobs      *module.Jobs
	log       *slog.Logger
}

// participant is the module's part in the deletion of an Organization.
type participant struct{}

func (participant) Refuse(context.Context, *work.Unit) error { return nil }

// Erase removes what the module keeps of the Organization, a batch of one table at a time, what names another first. The bytes go by
// the blob part's own erasure.
func (participant) Erase(ctx context.Context, e *work.Erasure) (done bool, err error) {
	err = e.Do(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		q, org := registrydb.New(tx), e.Organization()
		for _, erase := range []func() (int64, error){
			func() (int64, error) {
				return q.EraseTags(ctx, registrydb.EraseTagsParams{OrgID: org, Batch: eraseBatch})
			},
			func() (int64, error) {
				return q.EraseNeeds(ctx, registrydb.EraseNeedsParams{OrgID: org, Batch: eraseBatch})
			},
			func() (int64, error) {
				return q.EraseManifests(ctx, registrydb.EraseManifestsParams{OrgID: org, Batch: eraseBatch})
			},
			func() (int64, error) {
				return q.EraseLinks(ctx, registrydb.EraseLinksParams{OrgID: org, Batch: eraseBatch})
			},
			func() (int64, error) {
				return q.EraseContents(ctx, registrydb.EraseContentsParams{OrgID: org, Batch: eraseBatch})
			},
			func() (int64, error) {
				return q.EraseRepositories(ctx, registrydb.EraseRepositoriesParams{OrgID: org, Batch: eraseBatch})
			},
		} {
			n, eraseErr := erase()
			if eraseErr != nil || n > 0 {
				return eraseErr
			}
		}
		done = true
		return nil
	})
	return done, err
}

// sealed is what the registry asks of the module's sealed columns (Kit.Sealer).
type sealed interface {
	BlindIn(ctx context.Context, u *work.Unit, table, column string, value []byte) ([]byte, error)
	BlindCandidatesIn(ctx context.Context, u *work.Unit, table, column string, value []byte) ([][]byte, error)
	SealIn(ctx context.Context, u *work.Unit, table, column string, row uuid.UUID, value []byte) ([]byte, error)
	OpenIn(ctx context.Context, u *work.Unit, table, column string, row uuid.UUID, value []byte) ([]byte, error)
}
