package devices

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/devices/devicesdb"
)

// AnyPlatform is the platform of a profile that is for every platform.
const AnyPlatform = "any"

// The origins of a version of a profile.
const (
	// OriginPlatform is a version written in the product.
	OriginPlatform = "platform"
	// OriginRepository is a version read from a file in a repository, so it was reviewed there like code.
	OriginRepository = "repository"
)

// Profile is a configuration profile as the module shows it: a name for a series of immutable versions.
type Profile struct {
	ID          uuid.UUID
	Name        string
	Description string
	Platform    string
	// Live is false once the profile is retired.
	Live bool
	// LatestNumber is the number of the newest version, zero before the first.
	LatestNumber int
	// Version counts the changes of the profile; a change names the version it was made against.
	Version   int64
	RetiredAt *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

func profileOf(r devicesdb.DevicesProfile) Profile {
	return Profile{
		ID: r.ID, Name: r.Name, Description: r.Description, Platform: r.Platform, Live: r.State == "live", LatestNumber: int(r.LatestNumber),
		Version: r.Version, RetiredAt: r.RetiredAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

// NewProfile is what a profile is made with. An empty Platform is AnyPlatform.
type NewProfile struct {
	Name        string
	Description string
	Platform    string
}

func checkPlatform(p string) error {
	if p != AnyPlatform && !wordPattern.MatchString(p) {
		return refuse(ErrInvalid, "the platform is any or a lower-case word")
	}
	return nil
}

// CreateProfile makes a live profile of the unit's Organization with no version, and records it.
func (*Records) CreateProfile(ctx context.Context, u *work.Unit, in NewProfile) (Profile, error) {
	if in.Platform == "" {
		in.Platform = AnyPlatform
	}
	if err := checkName("name", in.Name); err != nil {
		return Profile{}, err
	}
	if err := checkLength("description", in.Description, descriptionBound); err != nil {
		return Profile{}, err
	}
	if err := checkPlatform(in.Platform); err != nil {
		return Profile{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Profile{}, err
	}
	row, err := devicesdb.New(u.Tx()).CreateProfile(ctx, devicesdb.CreateProfileParams{
		OrgID: u.Organization(), ID: id, Name: in.Name, NameKey: nameKey(in.Name), Description: in.Description, Platform: in.Platform,
	})
	if err != nil {
		return Profile{}, taken(err, "another live profile has the name "+in.Name)
	}
	err = u.Record(ctx, entry.Entry{Kind: KindProfileCreated, Target: target(TargetProfile, id), Facts: map[string]any{"name": in.Name, "platform": in.Platform}})
	return profileOf(row), err
}

// GetProfile reads a profile of the unit's Organization, live or retired.
func (*Records) GetProfile(ctx context.Context, u *work.Unit, id uuid.UUID) (Profile, error) {
	row, err := devicesdb.New(u.Tx()).GetProfile(ctx, devicesdb.GetProfileParams{OrgID: u.Organization(), ID: id})
	return profileOf(row), notFound(err)
}

// ListProfiles reads a page of the profiles of the unit's Organization in the order of their ids, after the id after.
func (*Records) ListProfiles(ctx context.Context, u *work.Unit, after uuid.UUID, size int32) ([]Profile, error) {
	rows, err := devicesdb.New(u.Tx()).ListProfiles(ctx, devicesdb.ListProfilesParams{OrgID: u.Organization(), After: after, PageSize: size})
	out := make([]Profile, 0, len(rows))
	for _, r := range rows {
		out = append(out, profileOf(r))
	}
	return out, err
}

// ProfileChange is a change of a profile: each field that is not nil is the new value.
type ProfileChange struct {
	Name        *string
	Description *string
	Platform    *string
}

func lockProfile(ctx context.Context, q *devicesdb.Queries, org, id uuid.UUID) (devicesdb.DevicesProfile, error) {
	row, err := q.LockProfile(ctx, devicesdb.LockProfileParams{OrgID: org, ID: id})
	return row, notFound(err)
}

// lockLiveProfile locks a profile that is live, at the version a change was made against.
func lockLiveProfile(ctx context.Context, q *devicesdb.Queries, org, id uuid.UUID, version int64) (devicesdb.DevicesProfile, error) {
	row, err := lockProfile(ctx, q, org, id)
	if err != nil {
		return row, err
	}
	return row, liveAt(row.State, row.Version, version, "profile")
}

// diffProfile checks a change against a profile and returns the new values of the row and the entry of each change.
func diffProfile(row devicesdb.DevicesProfile, c ProfileChange) (devicesdb.UpdateProfileParams, []entry.Entry, error) {
	next := devicesdb.UpdateProfileParams{
		OrgID: row.OrgID, ID: row.ID, Version: row.Version, Name: row.Name, NameKey: row.NameKey, Description: row.Description, Platform: row.Platform,
	}
	fields := namedFields(row.Name, row.Description, c, func(s string, key []byte) { next.Name, next.NameKey = s, key }, func(s string) { next.Description = s })
	fields = append(fields, field{"platform", row.Platform, c.Platform, checkPlatform, func(s string) { next.Platform = s }})
	entries, err := applyFields(KindProfileChanged, fields)
	return next, entries, err
}

// planProfile plans a change of a profile: what writes it, and the entry of each change.
func planProfile(ctx context.Context, q *devicesdb.Queries, c ProfileChange) func(devicesdb.DevicesProfile) (func() (devicesdb.DevicesProfile, error), []entry.Entry, error) {
	return func(row devicesdb.DevicesProfile) (func() (devicesdb.DevicesProfile, error), []entry.Entry, error) {
		next, entries, err := diffProfile(row, c)
		return bind(ctx, q.UpdateProfile, next), entries, err
	}
}

// UpdateProfile changes a live profile of the unit's Organization, made against version, and records each change as an entry of
// its own. A change to the values the profile has changes nothing and records nothing. What a profile says is in its versions,
// which this never touches.
func (*Records) UpdateProfile(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, c ProfileChange) (Profile, error) {
	q := devicesdb.New(u.Tx())
	return update(ctx, u, TargetProfile, id, locked(ctx, q, u.Organization(), id, version, lockLiveProfile), profileOf, planProfile(ctx, q, c))
}

// unused turns the count of the live records that name a record (up to one) into the refusal to retire it.
func unused(n int64, err error, inUse string) error {
	if err != nil {
		return err
	}
	if n > 0 {
		return refuse(ErrInUse, "%s", inUse)
	}
	return nil
}

// liveAt checks that a record is live and at the version a change was made against.
func liveAt(state string, version, want int64, what string) error {
	switch {
	case state != "live":
		return refuse(ErrRetired, "the %s is retired", what)
	case version != want:
		return ErrVersion
	}
	return nil
}

// profileRetirement is what the retirement of a profile needs.
func profileRetirement(ctx context.Context, q *devicesdb.Queries, org, id uuid.UUID, version int64) retirement[devicesdb.DevicesProfile] {
	return retirement[devicesdb.DevicesProfile]{
		lock:  locked(ctx, q, org, id, version, lockLiveProfile),
		used:  bind(ctx, q.LiveAssignmentOfProfile, devicesdb.LiveAssignmentOfProfileParams{OrgID: org, ProfileID: id}),
		inUse: "the profile is still assigned to a target: end its assignments first",
		write: bind(ctx, q.RetireProfile, devicesdb.RetireProfileParams{OrgID: org, ID: id, Version: version}),
		kind:  KindProfileRetired,
	}
}

// RetireProfile retires a live profile of the unit's Organization, made against version, and records it. A profile with a live
// assignment is not retired (ErrInUse): end the assignment first.
func (*Records) RetireProfile(ctx context.Context, u *work.Unit, id uuid.UUID, version int64) (Profile, error) {
	r := profileRetirement(ctx, devicesdb.New(u.Tx()), u.Organization(), id, version)
	return retire(ctx, u, TargetProfile, id, r, func(row devicesdb.DevicesProfile) string { return row.Name }, profileOf)
}

// ProfileVersion is one immutable version of a profile.
type ProfileVersion struct {
	ID      uuid.UUID
	Profile uuid.UUID
	Number  int
	// Content is the settings, required apps and update rules as a JSON object.
	Content json.RawMessage
	// Checksum is the SHA-256 of the content with its keys in order and no space, in hexadecimal: what a review or an approval
	// binds to.
	Checksum string
	Origin   string
	// OriginRef says where in the repository a version of that origin was read; empty for the platform's.
	OriginRef string
	Note      string
	// RetiredAt is when the version stopped being assignable; nil while it is.
	RetiredAt *time.Time
	CreatedAt time.Time
}

// versionOf shows a row as a version. The database keeps the content as jsonb, which writes it back with spaces and its own order of
// keys, so the content is put in the canonical form again: what is shown is what the checksum is of.
func versionOf(r devicesdb.DevicesProfileVersion) ProfileVersion {
	content := json.RawMessage(r.Content)
	if c, _, err := canonical(content); err == nil {
		content = c
	}
	return ProfileVersion{
		ID: r.ID, Profile: r.ProfileID, Number: int(r.Number), Content: content, Checksum: r.ContentSha256, Origin: r.Origin,
		OriginRef: deref(r.OriginRef), Note: r.Note, RetiredAt: r.RetiredAt, CreatedAt: r.CreatedAt,
	}
}

// NewVersion is what a version of a profile is made with. An empty Origin is OriginPlatform; OriginRepository needs OriginRef.
type NewVersion struct {
	Content   json.RawMessage
	Origin    string
	OriginRef string
	Note      string
}

// canonical is the content with its keys in order and no space, with each number as it was written, and its checksum.
func canonical(content json.RawMessage) ([]byte, string, error) {
	dec := json.NewDecoder(bytes.NewReader(content))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, "", refuse(ErrInvalid, "the content is not JSON")
	}
	if _, err := dec.Token(); err == nil {
		return nil, "", refuse(ErrInvalid, "the content is one JSON object")
	}
	if _, ok := v.(map[string]any); !ok {
		return nil, "", refuse(ErrInvalid, "the content is a JSON object")
	}
	out, err := json.Marshal(v)
	if err != nil {
		return nil, "", err
	}
	if len(out) > contentBound {
		return nil, "", refuse(ErrInvalid, "the content has at most %d bytes", contentBound)
	}
	sum := sha256.Sum256(out)
	return out, hex.EncodeToString(sum[:]), nil
}

// CreateVersion makes the next version of a live profile of the unit's Organization from the content, numbers it, and records
// it. A version is never changed after this.
func (*Records) CreateVersion(ctx context.Context, u *work.Unit, profile uuid.UUID, in NewVersion) (ProfileVersion, error) {
	if in.Origin == "" {
		in.Origin = OriginPlatform
	}
	switch {
	case in.Origin != OriginPlatform && in.Origin != OriginRepository:
		return ProfileVersion{}, refuse(ErrInvalid, "the origin is platform or repository")
	case (in.Origin == OriginRepository) != (in.OriginRef != ""):
		return ProfileVersion{}, refuse(ErrInvalid, "a version read from a repository says where, and one written here does not")
	}
	if err := checkBytes("origin reference", in.OriginRef, originRefBound); err != nil {
		return ProfileVersion{}, err
	}
	if err := checkLength("note", in.Note, descriptionBound); err != nil {
		return ProfileVersion{}, err
	}
	content, sum, err := canonical(in.Content)
	if err != nil {
		return ProfileVersion{}, err
	}
	q, org := devicesdb.New(u.Tx()), u.Organization()
	row, err := lockProfile(ctx, q, org, profile)
	if err != nil {
		return ProfileVersion{}, err
	}
	if row.State != "live" {
		return ProfileVersion{}, refuse(ErrRetired, "a retired profile takes no new version")
	}
	bumped, err := q.NextVersionNumber(ctx, devicesdb.NextVersionNumberParams{OrgID: org, ID: profile})
	if err != nil {
		return ProfileVersion{}, notFound(err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return ProfileVersion{}, err
	}
	p := devicesdb.CreateVersionParams{OrgID: org, ID: id, ProfileID: profile, Number: bumped.LatestNumber, Content: content, ContentSha256: sum, Origin: in.Origin, Note: in.Note}
	if in.OriginRef != "" {
		p.OriginRef = &in.OriginRef
	}
	made, err := q.CreateVersion(ctx, p)
	if err != nil {
		return ProfileVersion{}, err
	}
	err = u.Record(ctx, entry.Entry{Kind: KindVersionCreated, Target: target(TargetProfile, profile), Facts: map[string]any{
		"number": int64(bumped.LatestNumber), "checksum": sum, "origin": in.Origin, "origin_ref": in.OriginRef,
	}})
	return versionOf(made), err
}

// GetVersion reads a version of a profile of the unit's Organization by its number.
func (*Records) GetVersion(ctx context.Context, u *work.Unit, profile uuid.UUID, number int) (ProfileVersion, error) {
	if number < 1 || number > 1<<30 {
		return ProfileVersion{}, ErrNotFound
	}
	row, err := devicesdb.New(u.Tx()).VersionByNumber(ctx, devicesdb.VersionByNumberParams{OrgID: u.Organization(), ProfileID: profile, Number: int32(number)})
	return versionOf(row), notFound(err)
}

// ListVersions reads a page of the versions of a profile of the unit's Organization in the order of their numbers, after the
// number after (zero for the first page).
func (*Records) ListVersions(ctx context.Context, u *work.Unit, profile uuid.UUID, after int, size int32) ([]ProfileVersion, error) {
	q, org := devicesdb.New(u.Tx()), u.Organization()
	if _, err := q.GetProfile(ctx, devicesdb.GetProfileParams{OrgID: org, ID: profile}); err != nil {
		return nil, notFound(err)
	}
	rows, err := q.ListVersions(ctx, devicesdb.ListVersionsParams{OrgID: org, ProfileID: profile, After: int32(min(max(after, 0), 1<<30)), PageSize: size})
	out := make([]ProfileVersion, 0, len(rows))
	for _, r := range rows {
		out = append(out, versionOf(r))
	}
	return out, err
}

// RetireVersion makes a version of a profile of the unit's Organization unassignable, and records it. Its content stays as it was
// and what was assigned of it stays assigned: a version that a live assignment names is not retired (ErrInUse).
func (*Records) RetireVersion(ctx context.Context, u *work.Unit, profile uuid.UUID, number int) (ProfileVersion, error) {
	q, org := devicesdb.New(u.Tx()), u.Organization()
	if _, err := lockProfile(ctx, q, org, profile); err != nil {
		return ProfileVersion{}, err
	}
	if number < 1 || number > 1<<30 {
		return ProfileVersion{}, ErrNotFound
	}
	found, err := q.VersionByNumber(ctx, devicesdb.VersionByNumberParams{OrgID: org, ProfileID: profile, Number: int32(number)})
	if err != nil {
		return ProfileVersion{}, notFound(err)
	}
	cur := versionOf(found)
	if cur.RetiredAt != nil {
		return ProfileVersion{}, refuse(ErrRetired, "the version is already retired")
	}
	n, err := q.LiveAssignmentOfVersion(ctx, devicesdb.LiveAssignmentOfVersionParams{OrgID: org, ProfileVersionID: cur.ID})
	if err != nil {
		return ProfileVersion{}, err
	}
	if n > 0 {
		return ProfileVersion{}, refuse(ErrInUse, "the version is still assigned to a target: move or end its assignments first")
	}
	row, err := q.RetireVersion(ctx, devicesdb.RetireVersionParams{OrgID: org, ProfileID: profile, Number: int32(number)})
	if err != nil {
		return ProfileVersion{}, notFound(err)
	}
	return versionOf(row), u.Record(ctx, entry.Entry{Kind: KindVersionRetired, Target: target(TargetProfile, profile), Facts: map[string]any{"number": int64(number)}})
}
