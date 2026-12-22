package vault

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
	"github.com/jk-magic-creations/launchway-kernel/modules/vault/vaultdb"
)

//go:embed contract.yaml
var contractYAML []byte

//go:embed migrations/*.sql
var migrations embed.FS

// Name is the module's name: its migration source, its database schema and the prefix of its kinds.
const Name = "vault"

// ResourceEntry is the kind of resource an entry is in the register of Projects.
const ResourceEntry = "entry"

const entryExplain = "A named secret: where its value is kept and what it is for, never the value."

// Permissions of the module's operations.
const (
	// PermissionRead lets a member see the Organization's entries: the places of its secrets, never a value.
	PermissionRead = "vault.read"
	// PermissionAdmin lets a member make, change and remove entries.
	PermissionAdmin = "vault.admin"
)

// SettingMaxEntries is the setting of how many entries an Organization may hold.
const SettingMaxEntries = "max_entries"

// The kinds of entry the module records. Each names an entry and where its value is kept, never a value.
const (
	KindEntryCreated entry.Kind = "vault.entry_created"
	KindEntryChanged entry.Kind = "vault.entry_changed"
	KindEntryRemoved entry.Kind = "vault.entry_removed"
)

// TargetEntry is the kind of the target of an entry of the ledger about an entry of the vault.
const TargetEntry = "vault.entry"

// eraseBatch is how many entries one call of the module's erasure removes: the size of a statement, not a limit of anyone's.
const eraseBatch = 500

// Module is the vault module: hand it to the server's set of modules (module.Load).
type Module struct{}

// Manifest says what the module brings: its table, its part of the contract, its kinds of entry, its kind of resource and its part in
// the deletion of an Organization.
func (Module) Manifest() module.Manifest {
	return module.Manifest{
		Name:       Name,
		Explain:    "Keeps the named secrets of an Organization: where each value is kept and what it is for, never the value.",
		Migrations: &module.Migrations{FS: migrations},
		Contract:   contractYAML,
		Records:    kinds(),
		Resources:  []projects.KindDecl{{Name: ResourceEntry, Explain: entryExplain}},
		// A kind of resource is also a kind of node of the software graph, with the same name.
		Graph: module.GraphDecl{Nodes: []module.GraphNodeKind{{Name: projects.FullKind(Name, ResourceEntry), Explain: entryExplain}}},
		Settings: []module.Setting{{
			Name: SettingMaxEntries, Explain: "How many entries of the vault an Organization may hold.",
			Class: blob.ClassOperational, Type: module.SettingInt, Default: "1000", Min: 1, Max: 100000, Organization: true,
		}},
		Participant: participant{},
	}
}

func kinds() []entry.Spec {
	fields := []entry.Field{
		{Name: "name", Type: entry.FieldString, Max: 63}, {Name: "use", Type: entry.FieldString, Max: 8},
		{Name: "store_kind", Type: entry.FieldString, Max: 16}, {Name: "store_name", Type: entry.FieldString, Max: 63},
		{Name: "key", Type: entry.FieldString, Max: keyBound}, {Name: "field", Type: entry.FieldString, Max: fieldBound},
	}
	changed := append(append([]entry.Field{}, fields...), entry.Field{Name: "changed", Type: entry.FieldString, Max: 128})
	return []entry.Spec{
		{Kind: KindEntryCreated, Explain: "An entry of the vault was made: its name, what it is for and where its value is kept, never the value.", Fields: fields},
		{Kind: KindEntryChanged, Explain: "An entry of the vault was changed: the fields that changed and where its value is kept now, never the value.", Fields: changed},
		{Kind: KindEntryRemoved, Explain: "An entry of the vault was removed: its name and where its value was kept, never the value.", Fields: fields},
	}
}

// Start binds a handler to every operation of the contract.
func (Module) Start(_ context.Context, kit *module.Kit) error {
	h := &handlers{Records: NewRecords(kit.Settings())}
	r := kit.API()
	return errors.Join(
		api.HandleOrg(r, "vaultListEntries", h.listEntries),
		api.HandleOrg(r, "vaultCreateEntry", h.createEntry),
		api.HandleOrg(r, "vaultGetEntry", h.getEntry),
		api.HandleOrg(r, "vaultChangeEntry", h.changeEntry),
		api.HandleOrg(r, "vaultRemoveEntry", h.removeEntry),
	)
}

// participant is the module's part in the deletion of an Organization: it never refuses, and erases the entries a batch at a time.
type participant struct{}

func (participant) Refuse(context.Context, *work.Unit) error { return nil }

func (participant) Erase(ctx context.Context, e *work.Erasure) (done bool, err error) {
	err = e.Do(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		n, eraseErr := vaultdb.New(tx).EraseEntries(ctx, vaultdb.EraseEntriesParams{OrgID: e.Organization(), Batch: eraseBatch})
		done = n < eraseBatch
		return eraseErr
	})
	return done, err
}
