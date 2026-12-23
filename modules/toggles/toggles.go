package toggles

import (
	"context"
	"embed"
	"errors"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles/eval"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles/togglesdb"
)

//go:embed contract.yaml
var contractYAML []byte

//go:embed migrations/*.sql
var migrations embed.FS

// Name is the module's name: its migration source, its database schema and the prefix of its kinds.
const Name = "toggles"

// DeliveryName is the module that owns environments, which this one needs.
const DeliveryName = "delivery"

// LookupEnvironment is the lookup of the delivery module that says whether a name or an id is an environment of the Organization, and
// what its id and its tier mean.
const LookupEnvironment = "delivery.environment"

// LookupProduction is the lookup of the delivery module that says whether the Organization has a production-like environment.
const LookupProduction = "delivery.production"

// Permissions of the module's operations.
const (
	// PermissionRead lets a member see toggles, their states and what they evaluate to.
	PermissionRead = "toggles.read"
	// PermissionManage lets a member make, change, archive and remove toggles and change their states in environments that are not
	// production-like.
	PermissionManage = "toggles.manage"
	// PermissionProtect lets a member change the state of a toggle in a production-like environment.
	PermissionProtect = "toggles.protect"
)

// ResourceToggle is the kind of resource a toggle is in the register of Projects.
const ResourceToggle = "toggle"

const toggleExplain = "A feature toggle of a Project: its key, its kind and its salt; its state in each environment is the module's own."

// SettingMaxToggles is the setting of how many toggles an Organization may hold, counted across all its Projects.
const SettingMaxToggles = "max_toggles"

// The kinds of entry the module records.
const (
	KindToggleCreated  entry.Kind = "toggles.toggle_created"
	KindToggleChanged  entry.Kind = "toggles.toggle_changed"
	KindToggleArchived entry.Kind = "toggles.toggle_archived"
	KindToggleRemoved  entry.Kind = "toggles.toggle_removed"
	KindStateChanged   entry.Kind = "toggles.state_changed"
)

// TargetToggle is the kind of the target of an entry of the ledger about a toggle.
const TargetToggle = "toggles.toggle"

// eraseBatch is how many toggles one call of the module's erasure removes: the size of a statement, not a limit of anyone's.
const eraseBatch = 200

// Module is the toggles module: hand it to the server's set of modules (module.Load).
type Module struct{}

// Manifest says what the module brings: its tables, its part of the contract, its kinds of entry, its limit and its part in the deletion
// of an Organization. It needs the delivery module, which owns environments.
func (Module) Manifest() module.Manifest {
	return module.Manifest{
		Name:       Name,
		Explain:    "Keeps the feature toggles of an Organization and their state in each environment, and answers what a toggle serves for a context, through the evaluator.",
		Needs:      []string{DeliveryName},
		Migrations: &module.Migrations{FS: migrations},
		Contract:   contractYAML,
		Records:    kinds(),
		Resources:  []projects.KindDecl{{Name: ResourceToggle, Explain: toggleExplain}},
		// A kind of resource is also a kind of node of the software graph, with the same name.
		Graph: module.GraphDecl{Nodes: []module.GraphNodeKind{{Name: projects.FullKind(Name, ResourceToggle), Explain: toggleExplain}}},
		Settings: []module.Setting{{
			Name: SettingMaxToggles, Explain: "How many toggles an Organization may hold across all its Projects, archived ones included.",
			Class: blob.ClassOperational, Type: module.SettingInt, Default: "1000", Min: 1, Max: eval.MaxToggles, Organization: true,
		}},
		Participant: participant{},
	}
}

func kinds() []entry.Spec {
	key := entry.Field{Name: "key", Type: entry.FieldString, Max: eval.MaxKeyBytes}
	project := entry.Field{Name: "project", Type: entry.FieldString, Max: 36}
	protected := entry.Field{Name: "protected", Type: entry.FieldBool}
	return []entry.Spec{
		{Kind: KindToggleCreated, Explain: "A toggle was made in a Project: its key, type and kind, and whether it was a protected change.", Fields: []entry.Field{key, project, protected,
			{Name: "type", Type: entry.FieldString, Max: 16}, {Name: "toggle_kind", Type: entry.FieldString, Max: 16}}},
		{Kind: KindToggleChanged, Explain: "A toggle's description was changed.", Fields: []entry.Field{key, project}},
		{Kind: KindToggleArchived, Explain: "A toggle was archived: it is no longer served. It says whether it was a protected change.", Fields: []entry.Field{key, project, protected}},
		{Kind: KindToggleRemoved, Explain: "An archived toggle was removed for good with its states. It says whether it was a protected change.", Fields: []entry.Field{key, project, protected}},
		{Kind: KindStateChanged, Explain: "A toggle's state in an environment was changed: whether it is on, how many rules and prerequisites it has, whether the change was made by the protected route, and the version it has now.", Fields: []entry.Field{key, project,
			{Name: "environment", Type: entry.FieldString, Max: 64}, {Name: "environment_id", Type: entry.FieldString, Max: 36}, {Name: "on", Type: entry.FieldBool},
			{Name: "rules", Type: entry.FieldInt}, {Name: "prerequisites", Type: entry.FieldInt},
			{Name: "protected", Type: entry.FieldBool}, {Name: "production_like", Type: entry.FieldBool}, {Name: "version", Type: entry.FieldInt}}},
	}
}

// Start binds a handler to every operation of the contract.
func (Module) Start(_ context.Context, kit *module.Kit) error {
	if kit.Projects() == nil {
		return errors.New("toggles: the kernel gave no register of Projects")
	}
	h := &handlers{Records: NewRecords(kit.Settings(), kit.Projects()).WithEnvironments(kit.Lookups())}
	r := kit.API()
	bound := errors.Join(
		api.HandleOrg(r, "togglesListToggles", h.listToggles),
		api.HandleOrg(r, "togglesListProjectToggles", h.listProjectToggles),
		api.HandleOrg(r, "togglesCreateToggle", h.createToggle),
		api.HandleOrg(r, "togglesGetToggle", h.getToggle),
		api.HandleOrg(r, "togglesUpdateToggle", h.updateToggle),
		api.HandleOrg(r, "togglesArchiveToggle", h.archiveToggle),
		api.HandleOrg(r, "togglesRemoveToggle", h.removeToggle),
		api.HandleOrg(r, "togglesGetState", h.getState),
		api.HandleOrg(r, "togglesSetState", h.setState),
		api.HandleOrg(r, "togglesSetProtectedState", h.setProtectedState),
		api.HandleOrg(r, "togglesEvaluate", h.evaluate),
	)
	if bound != nil {
		return bound
	}
	// Making, archiving and removing ask, before their unit opens, whether the caller could make a protected change (protect.go).
	return errors.Join(
		api.AlsoAsks(r, "togglesCreateToggle", protectedRoute),
		api.AlsoAsks(r, "togglesArchiveToggle", protectedRoute),
		api.AlsoAsks(r, "togglesRemoveToggle", protectedRoute),
	)
}

// participant is the module's part in the deletion of an Organization: it never refuses, and erases the states, then the toggles, then the removed keys,
// a batch at a time.
type participant struct{}

func (participant) Refuse(context.Context, *work.Unit) error { return nil }

func (participant) Erase(ctx context.Context, e *work.Erasure) (done bool, err error) {
	err = e.Do(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		q := togglesdb.New(tx)
		states, eraseErr := q.EraseStates(ctx, togglesdb.EraseStatesParams{OrgID: e.Organization(), Batch: eraseBatch})
		if eraseErr != nil || states > 0 {
			return eraseErr
		}
		n, eraseErr := q.EraseToggles(ctx, togglesdb.EraseTogglesParams{OrgID: e.Organization(), Batch: eraseBatch})
		if eraseErr != nil || n > 0 {
			return eraseErr
		}
		n, eraseErr = q.EraseRemovedKeys(ctx, togglesdb.EraseRemovedKeysParams{OrgID: e.Organization(), Batch: eraseBatch})
		if eraseErr != nil || n > 0 {
			return eraseErr
		}
		_, eraseErr = q.EraseQuotaLocks(ctx, e.Organization())
		done = eraseErr == nil
		return eraseErr
	})
	return done, err
}
