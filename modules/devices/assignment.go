package devices

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/devices/devicesdb"
)

// Assignment is a version of a profile assigned to a target.
type Assignment struct {
	ID      uuid.UUID
	Target  uuid.UUID
	Profile uuid.UUID
	// VersionID and VersionNumber name the version of the profile the target is to have.
	VersionID     uuid.UUID
	VersionNumber int
	// Live is false once the assignment is retired; it stays as the record of what was assigned and when.
	Live bool
	// Version counts the changes of the assignment; a change names the version it was made against.
	Version   int64
	RetiredAt *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

func assignmentOf(r devicesdb.DevicesAssignment, number int) Assignment {
	return Assignment{
		ID: r.ID, Target: r.TargetID, Profile: r.ProfileID, VersionID: r.ProfileVersionID, VersionNumber: number, Live: r.State == "live",
		Version: r.Version, RetiredAt: r.RetiredAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

// numbersOf finds the number of the version each assignment names, in one statement.
func numbersOf(ctx context.Context, u *work.Unit, q *devicesdb.Queries, rows []devicesdb.DevicesAssignment) ([]Assignment, error) {
	out := make([]Assignment, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ProfileVersionID)
	}
	found, err := q.VersionNumbers(ctx, devicesdb.VersionNumbersParams{OrgID: u.Organization(), Ids: ids})
	if err != nil {
		return nil, err
	}
	number := map[uuid.UUID]int{}
	for _, f := range found {
		number[f.ID] = int(f.Number)
	}
	for _, r := range rows {
		out = append(out, assignmentOf(r, number[r.ProfileVersionID]))
	}
	return out, nil
}

// NewAssignment is what an assignment is made with: a target and a version of a profile, the version named by its number.
type NewAssignment struct {
	Target  uuid.UUID
	Profile uuid.UUID
	Number  int
}

// assignable finds a version of a live profile that has not been retired, holding the profile against its retirement and the
// retirement of its versions until the unit ends: a retirement takes the same lock for update, so it waits for this change, or
// this change waits for it and then sees the profile or the version retired. A profile or a version that is not the
// Organization's is no such record, the same answer as one that does not exist.
func assignable(ctx context.Context, q *devicesdb.Queries, org, profile uuid.UUID, number int) (devicesdb.DevicesProfileVersion, error) {
	var none devicesdb.DevicesProfileVersion
	p, err := q.ShareProfile(ctx, devicesdb.ShareProfileParams{OrgID: org, ID: profile})
	if err != nil {
		return none, notFound(err)
	}
	if p.State != "live" {
		return none, refuse(ErrRetired, "the profile is retired")
	}
	if number < 1 || number > 1<<30 {
		return none, ErrNotFound
	}
	v, err := q.VersionByNumber(ctx, devicesdb.VersionByNumberParams{OrgID: org, ProfileID: profile, Number: int32(number)})
	if err != nil {
		return none, notFound(err)
	}
	if v.RetiredAt != nil {
		return v, refuse(ErrRetired, "that version of the profile is retired")
	}
	return v, nil
}

// CreateAssignment assigns a version of a live profile to a live target of the unit's Organization, and records it. A target has
// at most one live assignment of a profile: to give it another version, move the assignment. The records it names are locked in
// one order everywhere, the target, then the profile, then the assignment, so a retirement and this change never both pass.
func (*Records) CreateAssignment(ctx context.Context, u *work.Unit, in NewAssignment) (Assignment, error) {
	q, org := devicesdb.New(u.Tx()), u.Organization()
	t, err := q.ShareTarget(ctx, devicesdb.ShareTargetParams{OrgID: org, ID: in.Target})
	if err != nil {
		return Assignment{}, notFound(err)
	}
	if t.State != "live" {
		return Assignment{}, refuse(ErrRetired, "the target is retired")
	}
	v, err := assignable(ctx, q, org, in.Profile, in.Number)
	if err != nil {
		return Assignment{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Assignment{}, err
	}
	row, err := q.CreateAssignment(ctx, devicesdb.CreateAssignmentParams{OrgID: org, ID: id, TargetID: in.Target, ProfileID: in.Profile, ProfileVersionID: v.ID})
	if err != nil {
		return Assignment{}, taken(err, "the target already has this profile assigned: move that assignment to the version")
	}
	err = u.Record(ctx, entry.Entry{Kind: KindAssignmentCreated, Target: target(TargetAssignment, id), Facts: map[string]any{
		"for_target": in.Target.String(), "for_profile": in.Profile.String(), "number": int64(in.Number),
	}})
	return assignmentOf(row, in.Number), err
}

// GetAssignment reads an assignment of the unit's Organization, live or retired.
func (*Records) GetAssignment(ctx context.Context, u *work.Unit, id uuid.UUID) (Assignment, error) {
	q := devicesdb.New(u.Tx())
	row, err := q.GetAssignment(ctx, devicesdb.GetAssignmentParams{OrgID: u.Organization(), ID: id})
	if err != nil {
		return Assignment{}, notFound(err)
	}
	return first(numbersOf(ctx, u, q, []devicesdb.DevicesAssignment{row}))
}

// ListAssignments reads a page of the assignments of the unit's Organization in the order of their ids, after the id after,
// all of them or those of one target.
func (*Records) ListAssignments(ctx context.Context, u *work.Unit, target uuid.UUID, after uuid.UUID, size int32) ([]Assignment, error) {
	q, org := devicesdb.New(u.Tx()), u.Organization()
	var rows []devicesdb.DevicesAssignment
	var err error
	if target != uuid.Nil {
		rows, err = q.ListAssignmentsByTarget(ctx, devicesdb.ListAssignmentsByTargetParams{OrgID: org, TargetID: target, After: after, PageSize: size})
	} else {
		rows, err = q.ListAssignments(ctx, devicesdb.ListAssignmentsParams{OrgID: org, After: after, PageSize: size})
	}
	if err != nil {
		return nil, err
	}
	return numbersOf(ctx, u, q, rows)
}

// MoveAssignment gives a live assignment of the unit's Organization another version of its profile, made against version, and
// records it. The profile is locked before the assignment, as everywhere (see CreateAssignment).
func (*Records) MoveAssignment(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, number int) (Assignment, error) {
	q, org := devicesdb.New(u.Tx()), u.Organization()
	read, err := q.GetAssignment(ctx, devicesdb.GetAssignmentParams{OrgID: org, ID: id})
	if err != nil {
		return Assignment{}, notFound(err)
	}
	v, err := assignable(ctx, q, org, read.ProfileID, number)
	if err != nil {
		return Assignment{}, err
	}
	row, err := q.LockAssignment(ctx, devicesdb.LockAssignmentParams{OrgID: org, ID: id})
	if err != nil {
		return Assignment{}, notFound(err)
	}
	if err = liveAt(row.State, row.Version, version, "assignment"); err != nil {
		return Assignment{}, err
	}
	if v.ID == row.ProfileVersionID {
		return assignmentOf(row, number), nil
	}
	from, err := q.VersionNumbers(ctx, devicesdb.VersionNumbersParams{OrgID: org, Ids: []uuid.UUID{row.ProfileVersionID}})
	if err != nil {
		return Assignment{}, err
	}
	if len(from) != 1 {
		return Assignment{}, fmt.Errorf("devices: the version %s of assignment %s is gone", row.ProfileVersionID, id)
	}
	moved, err := q.MoveAssignment(ctx, devicesdb.MoveAssignmentParams{OrgID: org, ID: id, Version: version, ProfileVersionID: v.ID})
	if err != nil {
		return Assignment{}, notFound(err)
	}
	err = u.Record(ctx, entry.Entry{Kind: KindAssignmentMoved, Target: target(TargetAssignment, id), Facts: map[string]any{
		"from": int64(from[0].Number), "to": int64(number),
	}})
	return assignmentOf(moved, number), err
}

// RetireAssignment ends a live assignment of the unit's Organization, made against version, and records it. The row stays.
func (*Records) RetireAssignment(ctx context.Context, u *work.Unit, id uuid.UUID, version int64) (Assignment, error) {
	q, org := devicesdb.New(u.Tx()), u.Organization()
	row, err := q.LockAssignment(ctx, devicesdb.LockAssignmentParams{OrgID: org, ID: id})
	if err != nil {
		return Assignment{}, notFound(err)
	}
	if err = liveAt(row.State, row.Version, version, "assignment"); err != nil {
		return Assignment{}, err
	}
	retired, err := q.RetireAssignment(ctx, devicesdb.RetireAssignmentParams{OrgID: org, ID: id, Version: version})
	if err != nil {
		return Assignment{}, notFound(err)
	}
	out, err := first(numbersOf(ctx, u, q, []devicesdb.DevicesAssignment{retired}))
	if err != nil {
		return Assignment{}, err
	}
	return out, u.Record(ctx, entry.Entry{Kind: KindAssignmentRetired, Target: target(TargetAssignment, id), Facts: map[string]any{
		"for_target": row.TargetID.String(), "for_profile": row.ProfileID.String(),
	}})
}
