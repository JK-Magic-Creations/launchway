package inventory

import (
	"context"
	"embed"
	"errors"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory/inventorydb"
)

//go:embed contract.yaml
var contractYAML []byte

//go:embed migrations/*.sql
var migrations embed.FS

// Name is the module's name: its migration source, its database schema and the prefix of its kinds.
const Name = "inventory"

// eraseBatch is how many rows of each table one call of the module's erasure removes: the size of a statement, not a limit of anyone's.
const eraseBatch = 500

// ComponentKind is the kind of resource the module declares for the components a person adds by hand to a Project (a service or a
// database the Project depends on that no module hosts). The module declares it so that it is given the register of Projects, which
// it reads to list them; nothing is placed under it yet.
const ComponentKind = "component"

// Module is the inventory module: hand it to the server's set of modules (module.Load).
type Module struct{}

// Manifest says what the module brings: its tables, its part of the contract, its kinds of entry, its settings and its part in the
// deletion of an Organization.
func (Module) Manifest() module.Manifest {
	limit := func(name, explain, def string, most int) module.Setting {
		return module.Setting{Name: name, Explain: explain, Class: blob.ClassOperational, Type: module.SettingInt, Default: def, Min: 1, Max: int64(most), Organization: true}
	}
	return module.Manifest{
		Name:       Name,
		Explain:    "Keeps the upper record of what an Organization runs: its Products, the facts of each Project, the stars of its members and the searchable list of Projects.",
		Migrations: &module.Migrations{FS: migrations},
		Contract:   contractYAML,
		Records:    kinds(),
		Resources: []projects.KindDecl{{Name: ComponentKind,
			Explain: "A component a person adds by hand to a Project: a service or a database the Project depends on that no module hosts."}},
		// A kind of resource is also a kind of node of the software graph, with the same name: the register of Projects names a
		// resource by what its module wrote there.
		Graph: graph.Decl{Nodes: []graph.NodeKind{{Name: projects.FullKind(Name, ComponentKind),
			Explain: "A component a person adds by hand to a Project: a service or a database the Project depends on that no module hosts."}}},
		Settings: []module.Setting{
			limit(SettingMaxProducts, "How many Products an Organization may hold, archived ones included.", "1000", 100000),
			limit(SettingMaxStars, "How many Projects one member may star.", "500", 10000),
			limit(SettingMaxTags, "How many tags a Project may have.", "20", 100),
			limit(SettingMaxLinks, "How many links a Project may have.", "10", 100),
			limit(SettingMaxSchemes, "How many identifier schemes an Organization may define, retired ones included.", "50", 1000),
			limit(SettingMaxIdentifiers, "How many identifiers one Product or Project may carry.", "20", 100),
			limit(SettingMaxFields, "How many custom fields an Organization may define, retired ones included.", "100", 1000),
			limit(SettingMaxScan, "How many entries of an index one call of a list of Projects looks at, whatever they match (at least ten for each row asked for): a list whose filters share few Projects ends its page short and says where to go on.", "2000", 50000),
		},
		Bookkeeping: []work.Bookkeeping{{Table: "inventory.stars",
			Reason: "a star is a person's own bookmark, so it records nothing: a ledger of stars would be a browsable list of who starred what"}},
		Jobs: []module.JobKind{
			{Kind: KindProductWords, Explain: "Rewrites, in batches of 50 Projects, the words of a renamed Product's name in its Projects, and clears the Product's words_pending when it is done."},
			{Kind: KindProductWordsSweep, Explain: "While any Product's words are pending, looks every few minutes for a words job that stopped making progress and queues it again."},
		},
		Participant: participant{},
	}
}

// Start binds a handler to every operation of the contract. The module needs the register of Projects, which the kernel gives a
// module that declares a kind of resource.
func (Module) Start(_ context.Context, kit *module.Kit) error {
	if kit.Projects() == nil {
		return errors.New("inventory: the kernel gave no register of Projects")
	}
	h := &handlers{Records: New(kit.Settings(), kit.Projects())}
	if jq := kit.Jobs(); jq != nil {
		h.jobs = jq
	}
	r := kit.API()
	return errors.Join(
		kit.Job(KindProductWords, h.RewriteWords, jobs.KindOptions{}),
		kit.Job(KindProductWordsSweep, h.SweepWords, jobs.KindOptions{}),
		api.HandleOrg(r, "inventoryListProducts", h.listProducts),
		api.HandleOrg(r, "inventoryCreateProduct", h.createProduct),
		api.HandleOrg(r, "inventoryGetProduct", h.getProduct),
		api.HandleOrg(r, "inventoryUpdateProduct", h.updateProduct),
		api.HandleOrg(r, "inventoryArchiveProduct", h.archiveProduct),
		api.HandleOrg(r, "inventoryUnarchiveProduct", h.unarchiveProduct),
		api.HandleOrg(r, "inventoryListProjects", h.listProjects),
		api.HandleOrg(r, "inventoryGetProject", h.getProject),
		api.HandleOrg(r, "inventoryUpdateProject", h.updateProject),
		api.HandleOrg(r, "inventoryStarProject", h.starProject),
		api.HandleOrg(r, "inventoryUnstarProject", h.unstarProject),
		api.HandleOrg(r, "inventoryClearProductOwner", h.clearProductOwner),
		api.HandleOrg(r, "inventoryTakeProductOwnership", h.takeProductOwnership),
		api.HandleOrg(r, "inventoryClearProjectOwner", h.clearProjectOwner),
		api.HandleOrg(r, "inventoryTakeProjectOwnership", h.takeProjectOwnership),
		api.HandleOrg(r, "inventoryGetLevelNames", h.getLevelNames),
		api.HandleOrg(r, "inventorySetLevelNames", h.setLevelNames),
		api.HandleOrg(r, "inventoryListIdentifierSchemes", h.listSchemes),
		api.HandleOrg(r, "inventoryDefineIdentifierScheme", h.defineScheme),
		api.HandleOrg(r, "inventoryRetireIdentifierScheme", h.retireScheme),
		api.HandleOrg(r, "inventoryListFieldDefinitions", h.listFields),
		api.HandleOrg(r, "inventoryDefineFieldDefinition", h.defineField),
		api.HandleOrg(r, "inventoryRetireFieldDefinition", h.retireField),
	)
}

// participant is the module's part in the deletion of an Organization: it never refuses, and erases every table's rows a batch at
// a time, the tables that name another before the table they name.
type participant struct{}

func (participant) Refuse(context.Context, *work.Unit) error { return nil }

func (participant) Erase(ctx context.Context, e *work.Erasure) (done bool, err error) {
	err = e.Do(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		q, org := inventorydb.New(tx), e.Organization()
		// The tables that name another go first: values before the fields they are of, identifiers before their schemes, facts before
		// the Products they name; the rest in any order. Every table of the module is here, and a test holds the list to the catalog.
		b := int32(eraseBatch)
		for _, erase := range []func() (int64, error){
			func() (int64, error) {
				return q.EraseFieldValues(ctx, inventorydb.EraseFieldValuesParams{OrgID: org, Batch: b})
			},
			func() (int64, error) {
				return q.EraseFieldDefinitions(ctx, inventorydb.EraseFieldDefinitionsParams{OrgID: org, Batch: b})
			},
			func() (int64, error) {
				return q.EraseIdentifiers(ctx, inventorydb.EraseIdentifiersParams{OrgID: org, Batch: b})
			},
			func() (int64, error) {
				return q.EraseSchemes(ctx, inventorydb.EraseSchemesParams{OrgID: org, Batch: b})
			},
			func() (int64, error) {
				return q.EraseLevelNames(ctx, inventorydb.EraseLevelNamesParams{OrgID: org, Batch: b})
			},
			func() (int64, error) { return q.EraseTerms(ctx, inventorydb.EraseTermsParams{OrgID: org, Batch: b}) },
			func() (int64, error) { return q.EraseStars(ctx, inventorydb.EraseStarsParams{OrgID: org, Batch: b}) },
			func() (int64, error) { return q.EraseTags(ctx, inventorydb.EraseTagsParams{OrgID: org, Batch: b}) },
			func() (int64, error) { return q.EraseFacts(ctx, inventorydb.EraseFactsParams{OrgID: org, Batch: b}) },
			func() (int64, error) {
				return q.EraseProducts(ctx, inventorydb.EraseProductsParams{OrgID: org, Batch: b})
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
