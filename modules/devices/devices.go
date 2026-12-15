package devices

import (
	"context"
	"embed"
	"errors"
	"slices"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/devices/devicesdb"
)

//go:embed contract.yaml
var contractYAML []byte

//go:embed migrations/*.sql
var migrations embed.FS

// Name is the module's name: its migration source, its database schema and the prefix of its kinds.
const Name = "devices"

// The kinds of target of the entries of the module.
const (
	TargetDevice     = "devices.device"
	TargetProfile    = "devices.profile"
	TargetTarget     = "devices.target"
	TargetAssignment = "devices.assignment"
)

// The settings of the module.
const (
	// SettingReportWindow is how many hours a device may go without a report before it is shown as silent.
	SettingReportWindow = "report_window_hours"
	// SettingMaxFacts is the most facts a device holds, from every source together.
	SettingMaxFacts = "max_facts_per_device"
)

// The kinds of entry the module records.
const (
	KindDeviceCreated      entry.Kind = "devices.device_created"
	KindDeviceChanged      entry.Kind = "devices.device_changed"
	KindDeviceStateChanged entry.Kind = "devices.device_state_changed"
	KindIdentifierAdded    entry.Kind = "devices.identifier_added"
	KindFactsReported      entry.Kind = "devices.facts_reported"
	KindProfileCreated     entry.Kind = "devices.profile_created"
	KindProfileChanged     entry.Kind = "devices.profile_changed"
	KindProfileRetired     entry.Kind = "devices.profile_retired"
	KindVersionCreated     entry.Kind = "devices.profile_version_created"
	KindVersionRetired     entry.Kind = "devices.profile_version_retired"
	KindTargetCreated      entry.Kind = "devices.target_created"
	KindTargetChanged      entry.Kind = "devices.target_changed"
	KindTargetRetired      entry.Kind = "devices.target_retired"
	KindAssignmentCreated  entry.Kind = "devices.assignment_created"
	KindAssignmentMoved    entry.Kind = "devices.assignment_moved"
	KindAssignmentRetired  entry.Kind = "devices.assignment_retired"
)

func kinds() []entry.Spec {
	str := func(name string, most int) entry.Field {
		return entry.Field{Name: name, Type: entry.FieldString, Max: most}
	}
	num := func(name string) entry.Field { return entry.Field{Name: name, Type: entry.FieldInt} }
	change := []entry.Field{str("field", 40), str("from", nameBound), str("to", nameBound)}
	// A change of a long text holds the checksums of the text before and after, not the text.
	longChange := append(slices.Clone(change), str("from_checksum", 64), str("to_checksum", 64))
	return []entry.Spec{
		{Kind: KindDeviceCreated, Explain: "A device was made, invited to enroll.", Fields: []entry.Field{
			str("name", nameBound), str("platform", 40), str("form", 40), str("ownership", 40), str("control_level", 40),
		}},
		{Kind: KindDeviceChanged, Explain: "The name, site or holder of a device was changed.", Fields: change},
		{Kind: KindDeviceStateChanged, Explain: "The enrollment state of a device changed.", Fields: []entry.Field{
			str("from", 40), str("to", 40), str("channel", 40), str("reason", reasonBound),
		}},
		{Kind: KindIdentifierAdded, Explain: "An identifier was added to a device.", Fields: []entry.Field{str("scheme", 40), str("value", identifierBound)}},
		{Kind: KindFactsReported, Explain: "Facts about a device were reported; the values are not in the entry.", Fields: []entry.Field{
			str("source", 40), num("stored"), num("stale"),
		}},
		{Kind: KindProfileCreated, Explain: "A configuration profile was made.", Fields: []entry.Field{str("name", nameBound), str("platform", 40)}},
		{Kind: KindProfileChanged, Explain: "The name or platform of a configuration profile was changed, or its description, of which the entry holds the checksums.", Fields: longChange},
		{Kind: KindProfileRetired, Explain: "A configuration profile was retired.", Fields: []entry.Field{str("name", nameBound)}},
		{Kind: KindVersionCreated, Explain: "A version of a configuration profile was made; it never changes.", Fields: []entry.Field{
			num("number"), str("checksum", 64), str("origin", 40), str("origin_ref", originRefBound),
		}},
		{Kind: KindVersionRetired, Explain: "A version of a configuration profile was made unassignable.", Fields: []entry.Field{num("number")}},
		{Kind: KindTargetCreated, Explain: "A target was made.", Fields: []entry.Field{str("name", nameBound), str("expression_checksum", 64)}},
		{Kind: KindTargetChanged, Explain: "The name of a target was changed, or its description or rule, of which the entry holds the checksums.", Fields: longChange},
		{Kind: KindTargetRetired, Explain: "A target was retired.", Fields: []entry.Field{str("name", nameBound)}},
		{Kind: KindAssignmentCreated, Explain: "A version of a profile was assigned to a target.", Fields: []entry.Field{
			str("for_target", 36), str("for_profile", 36), num("number"),
		}},
		{Kind: KindAssignmentMoved, Explain: "An assignment was given another version of its profile.", Fields: []entry.Field{num("from"), num("to")}},
		{Kind: KindAssignmentRetired, Explain: "An assignment was ended.", Fields: []entry.Field{str("for_target", 36), str("for_profile", 36)}},
	}
}

// Module is the device management module: hand it to the server's set of modules (module.Load).
type Module struct{}

// Manifest says what the module brings: its tables, its part of the contract, its kinds of entry, its settings and its part in
// the deletion of an Organization.
func (Module) Manifest() module.Manifest {
	return module.Manifest{
		Name:       Name,
		Explain:    "Keeps the records of an Organization's devices: their identifiers, facts and enrollment history, the configuration profiles and their versions, targets and assignments.",
		Migrations: &module.Migrations{FS: migrations},
		Contract:   contractYAML,
		Records:    kinds(),
		Settings: []module.Setting{
			{
				Name: SettingReportWindow, Explain: "How many hours a device may go without reporting a fact before it is shown as silent; a silent device is unknown, never compliant.",
				Class: blob.ClassOperational, Type: module.SettingInt, Default: "24", Min: 1, Max: 720, Organization: true,
			},
			{
				Name: SettingMaxFacts, Explain: "The most facts one device holds, from every source together; a report that would pass it is refused.",
				Class: blob.ClassOperational, Type: module.SettingInt, Default: "500", Min: 10, Max: 2000, Organization: true,
			},
		},
		Participant: participant{batch: eraseBatch},
	}
}

// eraseBatch is how many rows of each table one call of the erasure of an Organization removes: the size of a statement, not a
// limit of anyone's.
const eraseBatch = 500

// Start binds a handler to every operation of the contract.
func (Module) Start(_ context.Context, kit *module.Kit) error {
	h := &handlers{Records: New(kit.Settings())}
	r := kit.API()
	return errors.Join(
		api.HandleOrg(r, "devicesListDevices", h.listDevices),
		api.HandleOrg(r, "devicesCreateDevice", h.createDevice),
		api.HandleOrg(r, "devicesGetDevice", h.getDevice),
		api.HandleOrg(r, "devicesUpdateDevice", h.updateDevice),
		api.HandleOrg(r, "devicesRetireDevice", h.retireDevice),
		api.HandleOrg(r, "devicesListHistory", h.listHistory),
		api.HandleOrg(r, "devicesListFacts", h.listFacts),
		api.HandleOrg(r, "devicesReportFacts", h.reportFacts),
		api.HandleOrg(r, "devicesListProfiles", h.listProfiles),
		api.HandleOrg(r, "devicesCreateProfile", h.createProfile),
		api.HandleOrg(r, "devicesGetProfile", h.getProfile),
		api.HandleOrg(r, "devicesUpdateProfile", h.updateProfile),
		api.HandleOrg(r, "devicesRetireProfile", h.retireProfile),
		api.HandleOrg(r, "devicesListProfileVersions", h.listVersions),
		api.HandleOrg(r, "devicesCreateProfileVersion", h.createVersion),
		api.HandleOrg(r, "devicesGetProfileVersion", h.getVersion),
		api.HandleOrg(r, "devicesRetireProfileVersion", h.retireVersion),
		api.HandleOrg(r, "devicesListTargets", h.listTargets),
		api.HandleOrg(r, "devicesCreateTarget", h.createTarget),
		api.HandleOrg(r, "devicesGetTarget", h.getTarget),
		api.HandleOrg(r, "devicesUpdateTarget", h.updateTarget),
		api.HandleOrg(r, "devicesRetireTarget", h.retireTarget),
		api.HandleOrg(r, "devicesListAssignments", h.listAssignments),
		api.HandleOrg(r, "devicesCreateAssignment", h.createAssignment),
		api.HandleOrg(r, "devicesGetAssignment", h.getAssignment),
		api.HandleOrg(r, "devicesUpdateAssignment", h.updateAssignment),
		api.HandleOrg(r, "devicesRetireAssignment", h.retireAssignment),
	)
}

// participant is the module's part in the deletion of an Organization: it never refuses, and erases every table's rows a batch at
// a time, the tables that name another before the table they name.
type participant struct {
	batch int32
}

func (participant) Refuse(context.Context, *work.Unit) error { return nil }

func (p participant) Erase(ctx context.Context, e *work.Erasure) (done bool, err error) {
	err = e.Do(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		q, org := devicesdb.New(tx), e.Organization()
		steps := []func() (int64, error){
			func() (int64, error) {
				return q.EraseAssignments(ctx, devicesdb.EraseAssignmentsParams{OrgID: org, Batch: p.batch})
			},
			func() (int64, error) {
				return q.EraseVersions(ctx, devicesdb.EraseVersionsParams{OrgID: org, Batch: p.batch})
			},
			func() (int64, error) {
				return q.EraseProfiles(ctx, devicesdb.EraseProfilesParams{OrgID: org, Batch: p.batch})
			},
			func() (int64, error) {
				return q.EraseTargets(ctx, devicesdb.EraseTargetsParams{OrgID: org, Batch: p.batch})
			},
			func() (int64, error) {
				return q.EraseHistory(ctx, devicesdb.EraseHistoryParams{OrgID: org, Batch: p.batch})
			},
			func() (int64, error) {
				return q.EraseFacts(ctx, devicesdb.EraseFactsParams{OrgID: org, Batch: p.batch})
			},
			func() (int64, error) {
				return q.EraseIdentifiers(ctx, devicesdb.EraseIdentifiersParams{OrgID: org, Batch: p.batch})
			},
			func() (int64, error) {
				return q.EraseDevices(ctx, devicesdb.EraseDevicesParams{OrgID: org, Batch: p.batch})
			},
		}
		for _, step := range steps {
			n, serr := step()
			if serr != nil {
				return serr
			}
			if n == int64(p.batch) {
				return nil // there may be more of this table, and the next must wait for it to be empty
			}
		}
		done = true
		return nil
	})
	return done, err
}
