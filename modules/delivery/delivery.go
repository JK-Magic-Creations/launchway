package delivery

import (
	"context"
	"embed"
	"errors"
	"strconv"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery/deliverydb"
)

//go:embed contract.yaml
var contractYAML []byte

//go:embed migrations/*.sql
var migrations embed.FS

// Name is the module's name: its migration source, its database schema and the prefix of its kinds.
const Name = "delivery"

// eraseBatch is how many rows one call of the module's erasure removes: the size of a statement, not a limit of anyone's.
const eraseBatch = 500

// Module is the delivery records module: hand it to the server's set of modules (module.Load).
type Module struct{}

// Manifest says what the module brings: its tables, its part of the contract, its kinds of entry, its signal, its settings and its part
// in the deletion of an Organization.
func (Module) Manifest() module.Manifest {
	return module.Manifest{
		Name:       Name,
		Explain:    "Keeps the tiers an Organization names, its environments in promotion order with their change setting, approval policy and window, and the freezes on them.",
		Migrations: &module.Migrations{FS: migrations},
		Contract:   contractYAML,
		Decisions:  []string{PermissionProtect},
		Asks:       []string{PermissionProtect},
		Records:    kinds(),
		Signals: []module.SignalKind{{
			Kind:    SignalEnvironmentChanged,
			Explain: "An environment was made, changed, archived or removed, its tier changed meaning, or the order or the Organization's defaults were set: the payload carries the environment's id, name and tier, whether the tier was only guessed, and what happened.",
		}},
		Lookups: []module.LookupKind{{Kind: LookupEnvironment, Explain: "Whether an id names an environment of the Organization, with its id (the attribute id), name, tier, whether the tier is production-like or was only guessed, and whether it is archived."},
			{Kind: LookupProduction, Explain: "Whether the Organization of the id has a production-like environment that is not archived."}},
		Settings: []module.Setting{
			{Name: SettingMaxEnvironments, Explain: "How many environments an Organization may hold, the archived ones included.", Class: blob.ClassOperational,
				Type: module.SettingInt, Default: "500", Min: 1, Max: 5000, Organization: true},
			{Name: SettingMaxStages, Explain: "How many tiers an Organization may define.", Class: blob.ClassOperational,
				Type: module.SettingInt, Default: "50", Min: 1, Max: 500, Organization: true},
			{Name: SettingMaxFreezes, Explain: "How many freezes that have not ended or been lifted an Organization may hold.", Class: blob.ClassOperational,
				Type: module.SettingInt, Default: "200", Min: 1, Max: 5000, Organization: true},
		},
		Participant: participant{},
	}
}

// Start binds a handler to every operation of the contract.
func (Module) Start(_ context.Context, kit *module.Kit) error {
	h := &handlers{Records: New(kit.Settings(), kit.Signals()).WithAuthorizer(kit)}
	r := kit.API()
	return errors.Join(
		kit.Lookup(LookupEnvironment, h.LookupEnvironment),
		kit.LookupByKey(LookupEnvironment, h.LookupEnvironmentByName),
		kit.Lookup(LookupProduction, h.LookupProduction),
		api.HandleOrg(r, "deliverySetEnvironmentTier", h.setEnvironmentStage),
		api.HandleOrg(r, "deliveryGetDefaults", h.getDefaults),
		api.HandleOrg(r, "deliverySetDefaults", h.setDefaults),
		api.HandleOrg(r, "deliveryListEnvironments", h.listEnvironments),
		api.HandleOrg(r, "deliveryCreateEnvironment", h.createEnvironment),
		api.HandleOrg(r, "deliveryEnsureEnvironment", h.ensureEnvironment),
		api.HandleOrg(r, "deliveryGetEnvironment", h.getEnvironment),
		api.HandleOrg(r, "deliveryUpdateEnvironment", h.updateEnvironment),
		api.HandleOrg(r, "deliveryProtectEnvironment", h.protectEnvironment),
		api.HandleOrg(r, "deliveryArchiveEnvironment", h.archiveEnvironment),
		api.HandleOrg(r, "deliveryUnarchiveEnvironment", h.unarchiveEnvironment),
		api.HandleOrg(r, "deliveryDeleteEnvironment", h.deleteEnvironment),
		api.HandleOrg(r, "deliveryOrderEnvironments", h.orderEnvironments),
		api.HandleOrg(r, "deliveryCheckEnvironment", h.checkEnvironment),
		api.HandleOrg(r, "deliveryListTiers", h.listStages),
		api.HandleOrg(r, "deliveryCreateTier", h.createStage),
		api.HandleOrg(r, "deliveryUpdateTier", h.updateStage),
		api.HandleOrg(r, "deliveryDeleteTier", h.deleteStage),
		api.HandleOrg(r, "deliveryListFreezes", h.listFreezes),
		api.HandleOrg(r, "deliveryCreateFreeze", h.createFreeze),
		api.HandleOrg(r, "deliveryLiftFreeze", h.liftFreeze),
	)
}

// participant is the module's part in the deletion of an Organization: it never refuses, and erases the freezes, the environments, the
// tiers, the defaults, then the lock rows, a batch at a time.
type participant struct{}

func (participant) Refuse(context.Context, *work.Unit) error { return nil }

func (participant) Erase(ctx context.Context, e *work.Erasure) (done bool, err error) {
	err = e.Do(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		q, org := deliverydb.New(tx), e.Organization()
		for _, erase := range []func() (int64, error){
			func() (int64, error) {
				return q.EraseFreezes(ctx, deliverydb.EraseFreezesParams{OrgID: org, Batch: eraseBatch})
			},
			func() (int64, error) {
				return q.EraseEnvironments(ctx, deliverydb.EraseEnvironmentsParams{OrgID: org, Batch: eraseBatch})
			},
			func() (int64, error) {
				return q.EraseStages(ctx, deliverydb.EraseStagesParams{OrgID: org, Batch: eraseBatch})
			},
			func() (int64, error) { return q.EraseDefaults(ctx, org) },
		} {
			n, eraseErr := erase()
			if eraseErr != nil || n > 0 {
				// A batch was removed (or failed): the call ends, and the next one carries on with what is left.
				return eraseErr
			}
		}
		_, eraseErr := q.EraseQuotaLocks(ctx, org)
		done = eraseErr == nil
		return eraseErr
	})
	return done, err
}

// LookupEnvironment is the lookup of an environment by id, and by name (the key), for the modules that keep state per environment (the toggles). It answers
// whether the id names an environment of the Organization of the unit, whether archived or not, and says in Attributes its id, its tier, whether
// the tier is production-like (true or false), whether the tier was only guessed from the name, and whether it is archived. The unit is the
// asker's, so the answer is read in the asker's own transaction.
const LookupEnvironment = "delivery.environment"

// LookupProduction is the lookup, by the Organization's own id, of whether it has a production-like environment, for a module that
// holds a change to more care when production could be affected (the toggles). It finds the Organization when one of its environments
// that is not archived is in a tier that is production-like, as Meaning says it, and nothing otherwise.
const LookupProduction = "delivery.production"

// LookupProduction answers for the Organization of the unit; another id is none.
func (r *Records) LookupProduction(ctx context.Context, u *work.Unit, id uuid.UUID) (module.Found, bool, error) {
	if id != u.Organization() {
		return module.Found{}, false, nil
	}
	stages, err := deliverydb.New(u.Tx()).StagesOfLiveEnvironments(ctx, u.Organization())
	if err != nil {
		return module.Found{}, false, err
	}
	for _, stage := range stages {
		pl, err := r.Meaning(ctx, u, Environment{Stage: stage})
		if err != nil || pl {
			return module.Found{Name: stage}, pl, err
		}
	}
	return module.Found{}, false, nil
}

// LookupEnvironment finds an environment by id in the Organization of the unit.
func (r *Records) LookupEnvironment(ctx context.Context, u *work.Unit, id uuid.UUID) (module.Found, bool, error) {
	row, err := deliverydb.New(u.Tx()).EnvironmentByID(ctx, deliverydb.EnvironmentByIDParams{OrgID: u.Organization(), ID: id})
	if tenancy.IsNoRows(err) {
		return module.Found{}, false, nil
	}
	if err != nil {
		return module.Found{}, false, err
	}
	return r.foundOf(ctx, u, fromRow(row))
}

// LookupEnvironmentByName finds an environment by its name in the Organization of the unit: the name is read as the module reads every
// name, with its case and its accents folded, and answers what LookupEnvironment does.
func (r *Records) LookupEnvironmentByName(ctx context.Context, u *work.Unit, name string) (module.Found, bool, error) {
	e, err := r.Find(ctx, u, name)
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvalid) {
		return module.Found{}, false, nil
	}
	if err != nil {
		return module.Found{}, false, err
	}
	return r.foundOf(ctx, u, e)
}

func (r *Records) foundOf(ctx context.Context, u *work.Unit, e Environment) (module.Found, bool, error) {
	pl, err := r.Meaning(ctx, u, e)
	if err != nil {
		return module.Found{}, false, err
	}
	return module.Found{Name: e.Name, Attributes: map[string]string{
		"id": e.ID.String(), "tier": e.Stage, "production_like": strconv.FormatBool(pl), "tier_guessed": strconv.FormatBool(e.StageGuessed), "archived": strconv.FormatBool(e.Archived),
	}}, true, nil
}
