package devices_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/devices"
	"github.com/jk-magic-creations/launchway-kernel/modules/devices/devicesdb"
)

// Every write of the module records its entry in the same transaction: each step below changes something, and the ledger holds
// the kinds that step names, in the order it was written, and no more. The steps of a device first.
func TestEveryWriteOfADeviceRecordsItsEntry(t *testing.T) {
	w := newWorld(t)
	var d devices.Device
	w.recorded(t, w.a, "make a device", func(ctx context.Context, u *work.Unit) (err error) {
		d, err = w.r.CreateDevice(ctx, u, laptop("front-desk", serial("SN1")))
		return err
	}, devices.KindIdentifierAdded, devices.KindDeviceCreated)
	w.recorded(t, w.a, "change a device", func(ctx context.Context, u *work.Unit) (err error) {
		name := "reception"
		d, err = w.r.UpdateDevice(ctx, u, d.ID, d.Version, devices.DeviceChange{Name: &name, AddIdentifiers: []devices.Identifier{{Scheme: "agent", Value: "ag-1"}}})
		return err
	}, devices.KindIdentifierAdded, devices.KindDeviceChanged)
	w.recorded(t, w.a, "report facts", func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.ReportFacts(ctx, u, d.ID, "manual", []devices.FactIn{fact("note.owner", "x", 1)})
		return err
	}, devices.KindFactsReported)
	w.recorded(t, w.a, "change the state", func(ctx context.Context, u *work.Unit) error {
		cur, err := w.r.GetDevice(ctx, u, d.ID)
		if err != nil {
			return err
		}
		_, err = w.r.ChangeState(ctx, u, d.ID, cur.Version, devices.StateChange{To: devices.Retired, Reason: "sold"})
		return err
	}, devices.KindDeviceStateChanged)
	// The reads of the module record nothing.
	before := len(w.rec.Entries())
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		if _, err := w.r.ListDevices(ctx, u, devices.Filter{}, uuid.Nil, 10); err != nil {
			return err
		}
		if _, err := w.r.History(ctx, u, d.ID, uuid.Nil, 10); err != nil {
			return err
		}
		_, err := w.r.ListFacts(ctx, u, d.ID, "", "", 10)
		return err
	}); err != nil || len(w.rec.Entries()) != before {
		t.Errorf("reads recorded %d entries: %v", len(w.rec.Entries())-before, err)
	}
}

// The steps of a profile, its versions, a target and an assignment.
func TestEveryWriteOfAProfileATargetAndAnAssignmentRecordsItsEntry(t *testing.T) {
	w := newWorld(t)
	var p devices.Profile
	var tg devices.Target
	var a devices.Assignment
	w.recorded(t, w.a, "make a profile", func(ctx context.Context, u *work.Unit) (err error) {
		p, err = w.r.CreateProfile(ctx, u, devices.NewProfile{Name: "baseline"})
		return err
	}, devices.KindProfileCreated)
	for _, content := range []string{`{"a":1}`, `{"a":2}`} {
		w.recorded(t, w.a, "make a version", func(ctx context.Context, u *work.Unit) error {
			_, err := w.r.CreateVersion(ctx, u, p.ID, devices.NewVersion{Content: []byte(content)})
			return err
		}, devices.KindVersionCreated)
	}
	w.recorded(t, w.a, "make a target", func(ctx context.Context, u *work.Unit) (err error) {
		tg, err = w.r.CreateTarget(ctx, u, devices.NewTarget{Name: "clinic", Expression: "true"})
		return err
	}, devices.KindTargetCreated)
	w.recorded(t, w.a, "assign", func(ctx context.Context, u *work.Unit) (err error) {
		a, err = w.r.CreateAssignment(ctx, u, devices.NewAssignment{Target: tg.ID, Profile: p.ID, Number: 1})
		return err
	}, devices.KindAssignmentCreated)
	w.recorded(t, w.a, "move the assignment", func(ctx context.Context, u *work.Unit) (err error) {
		a, err = w.r.MoveAssignment(ctx, u, a.ID, a.Version, 2)
		return err
	}, devices.KindAssignmentMoved)
	w.recorded(t, w.a, "change the profile", func(ctx context.Context, u *work.Unit) error {
		cur, err := w.r.GetProfile(ctx, u, p.ID)
		if err != nil {
			return err
		}
		desc := "new"
		_, err = w.r.UpdateProfile(ctx, u, p.ID, cur.Version, devices.ProfileChange{Description: &desc})
		return err
	}, devices.KindProfileChanged)
	w.recorded(t, w.a, "change the target", func(ctx context.Context, u *work.Unit) error {
		name := "clinics"
		_, err := w.r.UpdateTarget(ctx, u, tg.ID, tg.Version, devices.TargetChange{Name: &name})
		return err
	}, devices.KindTargetChanged)
	w.recorded(t, w.a, "end the assignment", func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.RetireAssignment(ctx, u, a.ID, a.Version)
		return err
	}, devices.KindAssignmentRetired)
	w.recorded(t, w.a, "retire a version", func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.RetireVersion(ctx, u, p.ID, 1)
		return err
	}, devices.KindVersionRetired)
	w.recorded(t, w.a, "retire the profile", func(ctx context.Context, u *work.Unit) error {
		cur, err := w.r.GetProfile(ctx, u, p.ID)
		if err != nil {
			return err
		}
		_, err = w.r.RetireProfile(ctx, u, p.ID, cur.Version)
		return err
	}, devices.KindProfileRetired)
	w.recorded(t, w.a, "retire the target", func(ctx context.Context, u *work.Unit) error {
		cur, err := w.r.GetTarget(ctx, u, tg.ID)
		if err != nil {
			return err
		}
		_, err = w.r.RetireTarget(ctx, u, tg.ID, cur.Version)
		return err
	}, devices.KindTargetRetired)
}

// A write to a table of the module that records no entry does not commit: a raw query on the unit's transaction that changes a row
// and leaves no entry is refused at the unit's end, for each of the eight tables, the refusal names that table, and nothing of it
// is kept.
func TestAWriteOfAnyTableWithNoEntryDoesNotCommit(t *testing.T) {
	w := newWorld(t)
	d := w.mustCreate(t, w.a, laptop("front-desk"))
	p := w.profile(t, w.a, "baseline")
	v := w.mustVersion(t, w.a, p, `{"a":1}`)
	tg := w.target(t, w.a, "clinic")
	before := len(w.rec.Entries())
	writes := map[string]func(ctx context.Context, q *devicesdb.Queries, org uuid.UUID) error{
		"devices": func(ctx context.Context, q *devicesdb.Queries, org uuid.UUID) error {
			_, err := q.UpdateDevice(ctx, devicesdb.UpdateDeviceParams{OrgID: org, ID: d.ID, Version: d.Version, Name: "sneaky"})
			return err
		},
		"device_identifiers": func(ctx context.Context, q *devicesdb.Queries, org uuid.UUID) error {
			_, err := q.AddIdentifier(ctx, devicesdb.AddIdentifierParams{OrgID: org, ID: uuid.New(), DeviceID: d.ID, Scheme: "serial", Value: "SNEAKY"})
			return err
		},
		"device_facts": func(ctx context.Context, q *devicesdb.Queries, org uuid.UUID) error {
			_, err := q.UpsertFact(ctx, devicesdb.UpsertFactParams{OrgID: org, ID: uuid.New(), DeviceID: d.ID, Name: "os.version", Source: "agent", Value: []byte(`"1"`), SeenAt: at(1)})
			return err
		},
		"enrollment_history": func(ctx context.Context, q *devicesdb.Queries, org uuid.UUID) error {
			return q.AddHistory(ctx, devicesdb.AddHistoryParams{OrgID: org, ID: uuid.New(), DeviceID: d.ID, ToState: "invited", ActorKind: "person"})
		},
		"profiles": func(ctx context.Context, q *devicesdb.Queries, org uuid.UUID) error {
			_, err := q.CreateProfile(ctx, devicesdb.CreateProfileParams{OrgID: org, ID: uuid.New(), Name: "x", NameKey: []byte("x"), Platform: "any"})
			return err
		},
		"profile_versions": func(ctx context.Context, q *devicesdb.Queries, org uuid.UUID) error {
			_, err := q.CreateVersion(ctx, devicesdb.CreateVersionParams{OrgID: org, ID: uuid.New(), ProfileID: p.ID, Number: 99, Content: `{}`, ContentSha256: sha, Origin: "platform"})
			return err
		},
		"targets": func(ctx context.Context, q *devicesdb.Queries, org uuid.UUID) error {
			_, err := q.CreateTarget(ctx, devicesdb.CreateTargetParams{OrgID: org, ID: uuid.New(), Name: "x", NameKey: []byte("x"), Expression: "true"})
			return err
		},
		"assignments": func(ctx context.Context, q *devicesdb.Queries, org uuid.UUID) error {
			_, err := q.CreateAssignment(ctx, devicesdb.CreateAssignmentParams{OrgID: org, ID: uuid.New(), TargetID: tg.ID, ProfileID: p.ID, ProfileVersionID: v.ID})
			return err
		},
	}
	if len(writes) != 8 {
		t.Fatalf("the test writes %d tables, the module has eight", len(writes))
	}
	for table, write := range writes {
		err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
			return write(ctx, devicesdb.New(u.Tx()), u.Organization())
		})
		var unrecorded *work.UnrecordedError
		if !errors.Is(err, work.ErrUnrecorded) || !errors.As(err, &unrecorded) || !slices.Equal(unrecorded.Tables, []string{"devices." + table}) {
			t.Errorf("an unrecorded write to %s: %v", table, err)
		}
	}
	if got := w.mustGet(t, w.a, d.ID); got.Name != "front-desk" || len(got.Identifiers) != 0 || len(w.rec.Entries()) != before {
		t.Errorf("an unrecorded write was kept: %+v", got)
	}
}

// A refused operation leaves no entry and no row: the entry and the change commit together or neither does.
func TestARefusedOperationLeavesNeitherARowNorAnEntry(t *testing.T) {
	w := newWorld(t)
	d := w.mustCreate(t, w.a, laptop("front-desk", serial("S1")))
	before := len(w.rec.Entries())
	// The fact is written, then the report is refused for the one after it: the first is rolled back with the rest.
	err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.ReportFacts(ctx, u, d.ID, "manual", []devices.FactIn{fact("a.b", "1", 1), {Name: "c.d", Value: text("x")}})
		return err
	})
	if !errors.Is(err, devices.ErrInvalid) || len(w.rec.Entries()) != before {
		t.Errorf("the refused report: %v, %d entries more", err, len(w.rec.Entries())-before)
	}
	if got := w.facts(t, w.a, d); len(got) != 0 {
		t.Errorf("facts: %v", got)
	}
	// An error after the change rolls the change back with its entry.
	boom := errors.New("boom")
	err = w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		if _, cerr := w.r.CreateProfile(ctx, u, devices.NewProfile{Name: "baseline"}); cerr != nil {
			return cerr
		}
		return boom
	})
	if !errors.Is(err, boom) || len(w.rec.Entries()) != before {
		t.Errorf("the failed unit: %v, %d entries more", err, len(w.rec.Entries())-before)
	}
	if err = w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		page, lerr := w.r.ListProfiles(ctx, u, uuid.Nil, 10)
		if lerr == nil && len(page) != 0 {
			lerr = fmt.Errorf("the profile of a failed unit is there: %v", page)
		}
		return lerr
	}); err != nil {
		t.Error(err)
	}
}

// Organizations cannot see each other's records through the module's operations: a read, a change or a report that names another
// Organization's record gets the answer "no such record", the same as for a record that does not exist.
func TestAnotherOrganizationsRecordIsNotFoundLikeOneThatDoesNotExist(t *testing.T) {
	w := newWorld(t)
	d := w.mustCreate(t, w.a, laptop("front-desk", serial("S1")))
	p := w.profile(t, w.a, "baseline")
	w.mustVersion(t, w.a, p, `{}`)
	tg := w.target(t, w.a, "clinic")
	a, err := w.assign(t, w.a, tg, p, 1)
	if err != nil {
		t.Fatal(err)
	}
	missing := uuid.New()
	attempt := func(scope tenancy.Scope, id, profile, target, assignment uuid.UUID) []string {
		var got []string
		note := func(name string, err error) {
			if !errors.Is(err, devices.ErrNotFound) {
				got = append(got, name)
			}
		}
		rollBack := errors.New("roll back")
		err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) error {
			_, err := w.r.GetDevice(ctx, u, id)
			note("get device", err)
			name := "x"
			_, err = w.r.UpdateDevice(ctx, u, id, 1, devices.DeviceChange{Name: &name})
			note("update device", err)
			_, err = w.r.ChangeState(ctx, u, id, 1, devices.StateChange{To: devices.Retired, Reason: "r"})
			note("change state", err)
			_, err = w.r.ReportFacts(ctx, u, id, "manual", []devices.FactIn{fact("a.b", "1", 1)})
			note("report", err)
			_, err = w.r.History(ctx, u, id, uuid.Nil, 10)
			note("history", err)
			_, err = w.r.ListFacts(ctx, u, id, "", "", 10)
			note("facts", err)
			_, err = w.r.GetProfile(ctx, u, profile)
			note("get profile", err)
			_, err = w.r.ListVersions(ctx, u, profile, 0, 10)
			note("list versions", err)
			_, err = w.r.GetVersion(ctx, u, profile, 1)
			note("get version", err)
			_, err = w.r.RetireVersion(ctx, u, profile, 1)
			note("retire version", err)
			_, err = w.r.CreateVersion(ctx, u, profile, devices.NewVersion{Content: []byte(`{}`)})
			note("create version", err)
			_, err = w.r.GetTarget(ctx, u, target)
			note("get target", err)
			_, err = w.r.RetireTarget(ctx, u, target, 1)
			note("retire target", err)
			_, err = w.r.GetAssignment(ctx, u, assignment)
			note("get assignment", err)
			_, err = w.r.RetireAssignment(ctx, u, assignment, 1)
			note("retire assignment", err)
			_, err = w.r.MoveAssignment(ctx, u, assignment, 1, 1)
			note("move assignment", err)
			return rollBack
		})
		if !errors.Is(err, rollBack) {
			got = append(got, "the unit did not roll back")
		}
		return got
	}
	if got := attempt(w.b, d.ID, p.ID, tg.ID, a.ID); len(got) != 0 {
		t.Errorf("another Organization's records are not 'no such record': %v", got)
	}
	if got := attempt(w.a, missing, missing, missing, missing); len(got) != 0 {
		t.Errorf("records that do not exist are not 'no such record': %v", got)
	}
}
