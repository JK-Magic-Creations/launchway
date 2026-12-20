package delivery

import (
	"context"
	"embed"
	"errors"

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
		Records:    kinds(),
		Signals: []module.SignalKind{{
			Kind:    SignalEnvironmentChanged,
			Explain: "An environment was made, changed, archived or removed, or the order of the environments was set: the payload names the environment and what happened.",
		}},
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
	h := &handlers{Records: New(kit.Settings(), kit.Signals())}
	r := kit.API()
	return errors.Join(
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

// participant is the module's part in the deletion of an Organization: it never refuses, and erases the environments (with their freezes),
// then the tiers, then the lock rows, a batch at a time.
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
