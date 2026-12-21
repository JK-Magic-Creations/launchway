package delivery_test

import (
	"context"
	"time"

	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/modulecalls/delivery/deliverydbcalls"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery/deliverydb"
)

func TestTheWallSuitePassesTheDeliveryModule(t *testing.T) {
	man := delivery.Module{}.Manifest()
	wall.Run(t, wall.Module[deliverydb.Queries]{
		Name:       man.Name,
		Migrations: wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir},
		New:        func(tx tenancy.Tx) *deliverydb.Queries { return deliverydb.New(tx) },
		Calls:      deliverydbcalls.Calls(),
		Seed: func(ctx context.Context, q *deliverydb.Queries, org uuid.UUID, tag string) error {
			if _, err := q.CreateStage(ctx, deliverydb.CreateStageParams{OrgID: org, ID: uuid.New(), Key: tag + "-tier", Label: "Tier"}); err != nil {
				return err
			}
			env, err := q.CreateEnvironment(ctx, deliverydb.CreateEnvironmentParams{
				OrgID: org, ID: uuid.New(), Name: tag + "-env", NameKey: []byte(tag + "-env"), Stage: "dev", Protection: "tier", MinApprovals: 1, SelfApproval: "inherit", EmergencyRollback: "inherit",
			})
			if err != nil {
				return err
			}
			now := time.Now()
			if _, err = q.CreateFreeze(ctx, deliverydb.CreateFreezeParams{OrgID: org, ID: uuid.New(), EnvironmentID: &env.ID, Reason: "seed", StartsAt: now, EndsAt: now.Add(time.Hour)}); err != nil {
				return err
			}
			if _, err = q.SetDefaults(ctx, deliverydb.SetDefaultsParams{OrgID: org, ID: uuid.New(), ChangeMode: "record", SelfApproval: "deny", EmergencyRollback: "allow"}); err != nil {
				return err
			}
			_, err = q.EnsureQuotaLock(ctx, deliverydb.EnsureQuotaLockParams{OrgID: org, ID: uuid.New(), Kind: "environments"})
			return err
		},
		Tune: func(_ string, params any) {
			// The values the tables' checks hold a row to; the suite's own values are not ones the module can have.
			switch p := params.(type) {
			case *deliverydb.CreateEnvironmentParams:
				p.Name, p.NameKey, p.Description, p.Stage, p.Place = "tuned", []byte("tuned"), "", "dev", 0
				p.ChangeMode, p.Protection, p.MinApprovals, p.SelfApproval, p.EmergencyRollback, p.WindowSpec = nil, "tier", 1, "inherit", "inherit", nil
			case *deliverydb.EnsureEnvironmentParams:
				p.Name, p.NameKey, p.Description, p.Stage, p.Place = "tuned-ensure", []byte("tuned-ensure"), "", "dev", 0
				p.ChangeMode, p.Protection, p.MinApprovals, p.SelfApproval, p.EmergencyRollback, p.WindowSpec = nil, "tier", 1, "inherit", "inherit", nil
			case *deliverydb.SetDefaultsParams:
				p.ChangeMode, p.SelfApproval, p.EmergencyRollback = "required", "deny", "allow"
			case *deliverydb.UpdateEnvironmentParams:
				p.Description, p.Stage, p.ChangeMode, p.Protection, p.MinApprovals = "", "dev", nil, "tier", 1
				p.SelfApproval, p.EmergencyRollback, p.WindowSpec = "inherit", "inherit", nil
			case *deliverydb.SetPlaceParams:
				p.Place = 0
			case *deliverydb.CreateStageParams:
				p.Key, p.Label = "tuned", "Tuned"
			case *deliverydb.UpdateStageParams:
				p.Label = "Tuned"
			case *deliverydb.CreateFreezeParams:
				p.EnvironmentID, p.Reason, p.StartsAt, p.EndsAt = nil, "tuned", time.Now(), time.Now().Add(time.Hour)
			case *deliverydb.LockQuotaParams:
				p.Kind = "environments"
			case *deliverydb.EnsureQuotaLockParams:
				p.Kind = "stages"
			}
		},
	})
}
