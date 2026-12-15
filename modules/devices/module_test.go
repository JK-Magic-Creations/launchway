package devices_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/modulecalls/devices/devicesdbcalls"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/devices"
	"github.com/jk-magic-creations/launchway-kernel/modules/devices/devicesdb"
)

// The wall suite runs every query of the module, which is every table's access, as one Organization and then the other, and
// finds nothing of the one in the answers or the writes of the other.
func TestTheWallSuitePassesTheDevicesModule(t *testing.T) {
	man := devices.Module{}.Manifest()
	wall.Run(t, wall.Module[devicesdb.Queries]{
		Name:       man.Name,
		Migrations: wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir},
		New:        func(tx tenancy.Tx) *devicesdb.Queries { return devicesdb.New(tx) },
		Calls:      devicesdbcalls.Calls(),
		Seed:       seed,
		Tune: func(_ string, params any) {
			// The values the tables' checks hold a row to; the suite's own values are not ones a row can have.
			switch p := params.(type) {
			case *devicesdb.CreateDeviceParams:
				p.Name, p.Platform, p.Form, p.Ownership, p.ControlLevel = "tuned", "desktop-os", "laptop", "organization", "agent"
			case *devicesdb.UpdateDeviceParams:
				p.Name = "tuned"
			case *devicesdb.SetDeviceStateParams:
				p.State = "enrolled"
			case *devicesdb.ListDevicesByStateParams:
				p.State = "enrolled"
			case *devicesdb.AddHistoryParams:
				p.ToState, p.ActorKind = "invited", "person"
			case *devicesdb.AddIdentifierParams:
				p.Scheme, p.Value = "serial", "TUNED"
			case *devicesdb.IdentifierOwnerParams:
				p.Scheme, p.Value = "serial", "TUNED"
			case *devicesdb.UpsertFactParams:
				p.Name, p.Source, p.Value = "os.version", "agent", []byte(`"15"`)
			case *devicesdb.CreateProfileParams:
				p.Name, p.NameKey, p.Platform = "tuned", []byte("tuned"), "any"
			case *devicesdb.UpdateProfileParams:
				p.Name, p.NameKey, p.Platform = "tuned", []byte("tuned"), "any"
			case *devicesdb.CreateVersionParams:
				p.Number, p.Content, p.ContentSha256, p.Origin, p.OriginRef = 1, []byte(`{}`), sha, "platform", nil
			case *devicesdb.CreateTargetParams:
				p.Name, p.NameKey, p.Expression = "tuned", []byte("tuned"), "true"
			case *devicesdb.UpdateTargetParams:
				p.Name, p.NameKey, p.Expression = "tuned", []byte("tuned"), "true"
			}
		},
	})
}

// sha is a checksum of the form the table holds a version to.
const sha = "0000000000000000000000000000000000000000000000000000000000000000"

// seed writes a few rows into every table of the module for one Organization, through the module's own queries.
func seed(ctx context.Context, q *devicesdb.Queries, org uuid.UUID, tag string) error {
	device, err := q.CreateDevice(ctx, devicesdb.CreateDeviceParams{
		OrgID: org, ID: uuid.New(), Name: tag + "-laptop", Platform: "desktop-os", Form: "laptop", Ownership: "organization", ControlLevel: "agent",
	})
	if err != nil {
		return err
	}
	if _, err = q.AddIdentifier(ctx, devicesdb.AddIdentifierParams{OrgID: org, ID: uuid.New(), DeviceID: device.ID, Scheme: "serial", Value: "SERIAL-" + tag}); err != nil {
		return err
	}
	if _, err = q.UpsertFact(ctx, devicesdb.UpsertFactParams{
		OrgID: org, ID: uuid.New(), DeviceID: device.ID, Name: "os.version", Source: "agent", Value: []byte(`"` + tag + `"`), SeenAt: at(0),
	}); err != nil {
		return err
	}
	if err = q.AddHistory(ctx, devicesdb.AddHistoryParams{OrgID: org, ID: uuid.New(), DeviceID: device.ID, ToState: "invited", ActorKind: "person"}); err != nil {
		return err
	}
	profile, err := q.CreateProfile(ctx, devicesdb.CreateProfileParams{
		OrgID: org, ID: uuid.New(), Name: tag + "-profile", NameKey: []byte(tag + "-profile"), Platform: "any",
	})
	if err != nil {
		return err
	}
	version, err := q.CreateVersion(ctx, devicesdb.CreateVersionParams{
		OrgID: org, ID: uuid.New(), ProfileID: profile.ID, Number: 1, Content: []byte(`{"tag":"` + tag + `"}`), ContentSha256: sha, Origin: "platform",
	})
	if err != nil {
		return err
	}
	target, err := q.CreateTarget(ctx, devicesdb.CreateTargetParams{OrgID: org, ID: uuid.New(), Name: tag + "-target", NameKey: []byte(tag + "-target"), Expression: "true"})
	if err != nil {
		return err
	}
	_, err = q.CreateAssignment(ctx, devicesdb.CreateAssignmentParams{OrgID: org, ID: uuid.New(), TargetID: target.ID, ProfileID: profile.ID, ProfileVersionID: version.ID})
	return err
}
