package git

import (
	"context"
	"embed"
	"errors"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
)

//go:embed contract.yaml
var contractYAML []byte

//go:embed migrations/*.sql
var migrations embed.FS

// Name is the module's name: its migration source, its database schema and the prefix of its kinds.
const Name = "git"

// TargetRepository is the kind of target of every entry about a repository, and TargetServer of every entry about a Git server.
const (
	TargetRepository = "git.repository"
	TargetServer     = "git.server"
)

// The kinds of entry the module records.
const (
	KindCreated              entry.Kind = "git.repository_created"
	KindRenamed              entry.Kind = "git.repository_renamed"
	KindVisibilityChanged    entry.Kind = "git.repository_visibility_changed"
	KindDefaultBranchChanged entry.Kind = "git.repository_default_branch_changed"
	KindArchived             entry.Kind = "git.repository_archived"
	KindUnarchived           entry.Kind = "git.repository_unarchived"
	KindTrashed              entry.Kind = "git.repository_trashed"
	KindRestored             entry.Kind = "git.repository_restored"
	KindPurged               entry.Kind = "git.repository_purged"
	KindServerRegistered     entry.Kind = "git.server_registered"
)

// eraseBatch is how many rows of each table one call of the erasure removes.
const eraseBatch = 500

func kinds() []entry.Spec {
	name := entry.Field{Name: "name", Type: entry.FieldString, Max: MaxNameLength}
	from := func(n int) entry.Field { return entry.Field{Name: "from", Type: entry.FieldString, Max: n} }
	to := func(n int) entry.Field { return entry.Field{Name: "to", Type: entry.FieldString, Max: n} }
	return []entry.Spec{
		{Kind: KindCreated, Explain: "A repository was made.", Fields: []entry.Field{
			name, {Name: "visibility", Type: entry.FieldString}, {Name: "default_branch", Type: entry.FieldString, Max: MaxBranchLength},
			{Name: "git_server", Type: entry.FieldUUID},
		}},
		{Kind: KindRenamed, Explain: "A repository was renamed; its old name leads to it until another repository takes it.",
			Fields: []entry.Field{from(MaxNameLength), to(MaxNameLength)}},
		{Kind: KindVisibilityChanged, Explain: "The visibility of a repository was changed.", Fields: []entry.Field{from(0), to(0)}},
		{Kind: KindDefaultBranchChanged, Explain: "The default branch of a repository was changed.",
			Fields: []entry.Field{from(MaxBranchLength), to(MaxBranchLength)}},
		{Kind: KindArchived, Explain: "A repository was archived."},
		{Kind: KindUnarchived, Explain: "A repository was taken out of the archive."},
		{Kind: KindTrashed, Explain: "A repository was moved to the trash.", Fields: []entry.Field{name}},
		{Kind: KindRestored, Explain: "A repository was restored from the trash, under the name given.",
			Fields: []entry.Field{name, from(MaxNameLength)}},
		{Kind: KindPurged, Explain: "A repository of the trash was removed for good.", Fields: []entry.Field{name}},
		{Kind: KindServerRegistered, Explain: "A Git server was registered to hold repositories of the Organization.", Fields: []entry.Field{
			name, {Name: "run_by", Type: entry.FieldString}, {Name: "state", Type: entry.FieldString}, {Name: "default", Type: entry.FieldBool},
		}},
	}
}

// Module is the Git hosting module: hand it to the server's set of modules (module.Load).
type Module struct{}

// Manifest says what the module brings: its tables, its part of the contract, its kinds of entry and its part in the deletion
// of an Organization.
func (Module) Manifest() module.Manifest {
	return module.Manifest{
		Name:        Name,
		Explain:     "Hosts the Git repositories of an Organization: their names, settings, trash and the Git servers that hold them.",
		Migrations:  &module.Migrations{FS: migrations},
		Contract:    contractYAML,
		Records:     kinds(),
		Participant: participant{},
	}
}

// Start binds a handler to every operation of the contract.
func (Module) Start(_ context.Context, kit *module.Kit) error {
	r := kit.API()
	return errors.Join(
		api.HandleOrg(r, "gitListRepositories", listRepositories),
		api.HandleOrg(r, "gitCreateRepository", createRepository),
		api.HandleOrg(r, "gitGetRepository", getRepository),
		api.HandleOrg(r, "gitUpdateRepository", updateRepository),
		api.HandleOrg(r, "gitDeleteRepository", deleteRepository),
		api.HandleOrg(r, "gitListTrash", listTrash),
		api.HandleOrg(r, "gitRestoreRepository", restoreRepository),
		api.HandleOrg(r, "gitPurgeRepository", purgeRepository),
		api.HandleOrg(r, "gitListServers", listServers),
		api.HandleOrg(r, "gitRegisterServer", registerServer),
	)
}

// participant is the module's part in the deletion of an Organization: it never refuses, and erases the repositories and their
// old names.
type participant struct{}

func (participant) Refuse(context.Context, *work.Unit) error { return nil }

func (participant) Erase(ctx context.Context, e *work.Erasure) (done bool, err error) {
	err = e.Do(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		q := gitdb.New(tx)
		aliases, aerr := q.EraseAliases(ctx, gitdb.EraseAliasesParams{OrgID: e.Organization(), Batch: eraseBatch})
		if aerr != nil {
			return aerr
		}
		repos, rerr := q.EraseRepositories(ctx, gitdb.EraseRepositoriesParams{OrgID: e.Organization(), Batch: eraseBatch})
		if rerr != nil || repos == eraseBatch {
			return rerr
		}
		// Every repository is gone, so no row names a Git server any longer.
		servers, serr := q.EraseServers(ctx, gitdb.EraseServersParams{OrgID: e.Organization(), Batch: eraseBatch})
		done = aliases < eraseBatch && servers < eraseBatch
		return serr
	})
	return done, err
}
