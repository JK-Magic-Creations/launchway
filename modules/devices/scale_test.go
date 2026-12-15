package devices_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/devices"
)

// kept is what the test remembers of the records of an Organization it fills.
type kept struct {
	busy, target, profile, version, holder uuid.UUID
}

// fillDevices makes 300 devices with an identifier and a holder each, every fifth enrolling, and facts on every tenth, so the
// statistics say how few of an Organization's facts one device holds. The device made seventh is the busy one.
func (w *world) fillDevices(ctx context.Context, u *work.Unit, tag string, holders []uuid.UUID, k *kept) error {
	for i := range 300 {
		in := laptop(fmt.Sprintf("%s-%03d", tag, i), serial(fmt.Sprintf("%s-SER-%03d", tag, i)))
		in.Holder = holders[i%3]
		d, err := w.r.CreateDevice(ctx, u, in)
		if err == nil && i%5 == 0 {
			_, err = w.r.ChangeState(ctx, u, d.ID, d.Version, devices.StateChange{To: devices.Enrolling})
		}
		if err == nil && i%10 == 3 {
			var few []devices.FactIn
			for f := range 5 {
				few = append(few, fact(fmt.Sprintf("os.f%d", f), "x", 1))
			}
			_, err = w.r.ReportFacts(ctx, u, d.ID, "agent", few)
		}
		if err == nil && i == 7 {
			k.busy = d.ID
			err = w.busy(ctx, u, d)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// busy gives a device thirty changes of state and facts from two sources.
func (w *world) busy(ctx context.Context, u *work.Unit, d devices.Device) error {
	for _, to := range append([]devices.State{devices.Enrolling, devices.Enrolled}, slices.Repeat([]devices.State{devices.Lost, devices.Enrolled}, 15)...) {
		var err error
		if d, err = w.r.ChangeState(ctx, u, d.ID, d.Version, devices.StateChange{To: to, Reason: "r"}); err != nil {
			return err
		}
	}
	var facts []devices.FactIn
	for f := range 100 {
		facts = append(facts, fact(fmt.Sprintf("n.f%03d", f), "x", 1))
	}
	if _, err := w.r.ReportFacts(ctx, u, d.ID, "agent", facts); err != nil {
		return err
	}
	_, err := w.r.ReportFacts(ctx, u, d.ID, "manual", facts[:50])
	return err
}

// fillProfiles makes a profile with sixty versions and a hundred targets, each assigned the newest version.
func (w *world) fillProfiles(ctx context.Context, u *work.Unit, tag string, k *kept) error {
	p, err := w.r.CreateProfile(ctx, u, devices.NewProfile{Name: tag + "-profile"})
	if err != nil {
		return err
	}
	var last devices.ProfileVersion
	for v := range 60 {
		if last, err = w.r.CreateVersion(ctx, u, p.ID, devices.NewVersion{Content: fmt.Appendf(nil, `{"v":%d}`, v)}); err != nil {
			return err
		}
	}
	for i := range 100 {
		tg, err := w.r.CreateTarget(ctx, u, devices.NewTarget{Name: fmt.Sprintf("%s-target-%03d", tag, i), Expression: "true"})
		if err == nil {
			_, err = w.r.CreateAssignment(ctx, u, devices.NewAssignment{Target: tg.ID, Profile: p.ID, Number: last.Number})
		}
		if err != nil {
			return err
		}
		if i == 0 {
			k.target, k.profile, k.version = tg.ID, p.ID, last.ID
		}
	}
	return nil
}

// fillOrganization fills one Organization with devices, facts, history, profiles, targets and assignments.
func (w *world) fillOrganization(t *testing.T, a bool, tag string, holders []uuid.UUID) kept {
	t.Helper()
	scope, k := w.b, kept{holder: holders[0]}
	if a {
		scope = w.a
	}
	err := w.service(t, scope, func(ctx context.Context, u *work.Unit) error {
		if err := w.fillDevices(ctx, u, tag, holders, &k); err != nil {
			return err
		}
		return w.fillProfiles(ctx, u, tag, &k)
	})
	if err != nil {
		t.Fatalf("fill %s: %v", tag, err)
	}
	return k
}

// indexCase is a statement of the module and the index its plan is to walk.
type indexCase struct {
	query string
	// index is the index the plan reads, or any of several the planner may choose between for the same condition.
	index []string
	args  []string
}

func lit(s string) string      { return "'" + s + "'" }
func ident(u uuid.UUID) string { return lit(u.String()) + "::uuid" }
func idList(u uuid.UUID) string {
	return lit("{"+u.String()+"}") + "::uuid[]"
}

// indexCases lists the statements the module's reads and its lookups send, with literal values for their placeholders.
func indexCases(org uuid.UUID, k kept) []indexCase {
	o, nilID := ident(org), ident(uuid.Nil)
	return []indexCase{
		{"listDevices", []string{"devices_pkey"}, []string{o, nilID, "50"}},
		{"listDevicesByState", []string{"devices_org_id_state_id_idx"}, []string{o, lit("enrolling"), nilID, "50"}},
		{"listDevicesByHolder", []string{"devices_org_id_holder_id_id_idx"}, []string{o, ident(k.holder), nilID, "50"}},
		{"getDevice", []string{"devices_pkey"}, []string{o, ident(k.busy)}},
		{"listHistory", []string{"enrollment_history_org_id_device_id_id_idx"}, []string{o, ident(k.busy), nilID, "20"}},
		{"identifiersOf", []string{"device_identifiers_org_id_device_id_id_idx"}, []string{o, idList(k.busy)}},
		{"identifierOwner", []string{"device_identifiers_org_id_scheme_value_key"}, []string{o, lit("serial"), lit("A-SER-007")}},
		{"listFacts", []string{"device_facts_org_id_device_id_name_source_key"}, []string{o, ident(k.busy), lit(""), lit(""), "50"}},
		{"countFacts", []string{"device_facts_org_id_device_id_name_source_key"}, []string{o, ident(k.busy)}},
		{"listProfiles", []string{"profiles_pkey"}, []string{o, nilID, "50"}},
		{"listVersions", []string{"profile_versions_org_id_profile_id_number_key"}, []string{o, ident(k.profile), "10", "20"}},
		{"versionByNumber", []string{"profile_versions_org_id_profile_id_number_key"}, []string{o, ident(k.profile), "30"}},
		{"versionNumbers", []string{"profile_versions_pkey"}, []string{o, idList(k.version)}},
		{"listTargets", []string{"targets_pkey"}, []string{o, nilID, "50"}},
		{"listAssignments", []string{"assignments_pkey"}, []string{o, nilID, "50"}},
		{"listAssignmentsByTarget", []string{"assignments_org_id_target_id_id_idx"}, []string{o, ident(k.target), nilID, "50"}},
		{"liveAssignmentOfTarget", []string{"assignments_org_id_target_id_id_idx", "assignments_org_id_target_id_profile_id_key"}, []string{o, ident(k.target)}},
		{"liveAssignmentOfProfile", []string{"assignments_org_id_profile_id_idx"}, []string{o, ident(k.profile)}},
		{"liveAssignmentOfVersion", []string{"assignments_org_id_profile_version_id_idx"}, []string{o, ident(k.version)}},
	}
}

// An Organization with many devices, profiles, targets and assignments, beside another with as many: every list reads one range
// of one index bound to the Organization and throws little away.
func TestTheListsAndLookupsReadOneIndexRangeAmongManyRecords(t *testing.T) {
	w := newWorld(t)
	holders := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	a := w.fillOrganization(t, true, "a", holders)
	w.fillOrganization(t, false, "b", holders)
	for _, table := range []string{"devices", "device_identifiers", "device_facts", "enrollment_history", "profiles", "profile_versions", "targets", "assignments"} {
		testlib.Analyze(t, w.url, "devices."+table)
	}
	// The reads of the module are held to walks of indexes, as the kernel's reads of its trails are: a statement for which an index
	// holds every predicate and the order walks it, whatever the statistics of a small table say, so the test proves the index
	// exists and is the one meant.
	hold := testlib.GeneratedQuery(t, "kernel/data", "holdToIndexes")
	org := w.a.Organization().ID()
	for _, c := range indexCases(org, a) {
		p := testlib.ExplainBound(t, w.url, org.String(), testlib.Generic, hold, "modules/devices/devicesdb", c.query, c.args...)
		if len(p.SeqScans) != 0 || len(p.Indexes) != 1 || !slices.Contains(c.index, p.Indexes[0]) {
			t.Errorf("%s reads %v from beginning to end and the indexes %v, want only one of %v", c.query, p.SeqScans, p.Indexes, c.index)
		}
		if p.Returned == 0 || p.Discarded > p.Returned {
			t.Errorf("%s returned %d rows and threw %d away", c.query, p.Returned, p.Discarded)
		}
		if p.Sorted != 0 && c.query != "identifiersOf" {
			t.Errorf("%s sorted %d rows: the index is not in the order asked", c.query, p.Sorted)
		}
	}
}

// Paging walks every device once, in the order of the ids, whatever the size of the page, and a holder's devices are all there.
func TestPagingWalksEveryDeviceOnceInOrder(t *testing.T) {
	w := newWorld(t)
	holders := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	w.fillOrganization(t, true, "a", holders)
	for _, size := range []int32{1, 7, 50, 299, 300, 301} {
		var seen []string
		after := uuid.Nil
		for {
			page, err := w.listed(t, devices.Filter{}, after, size)
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range page {
				seen = append(seen, d.ID.String())
			}
			if len(page) < int(size) {
				break
			}
			after = page[len(page)-1].ID
		}
		if len(seen) != 300 || !slices.IsSorted(seen) {
			t.Errorf("pages of %d walk %d devices (sorted %v)", size, len(seen), slices.IsSorted(seen))
		}
	}
	held, err := w.listed(t, devices.Filter{Holder: holders[0]}, uuid.Nil, 500)
	if err != nil || len(held) != 100 {
		t.Errorf("devices of a holder: %d, %v", len(held), err)
	}
}
