package devices

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// handlers are the module's handlers of the API: they decode, ask the records, and show what comes back.
type handlers struct {
	*Records
}

// IdentifierBody is an identifier as the API shows it.
type IdentifierBody struct {
	Scheme string `json:"scheme"`
	Value  string `json:"value"`
}

// DeviceBody is a device as the API shows it.
type DeviceBody struct {
	ID             string           `json:"id"`
	Name           string           `json:"name"`
	Platform       string           `json:"platform"`
	Form           string           `json:"form"`
	Ownership      string           `json:"ownership"`
	ControlLevel   string           `json:"control_level"`
	Holder         string           `json:"holder,omitempty"`
	Site           string           `json:"site,omitempty"`
	State          string           `json:"state"`
	StateChangedAt time.Time        `json:"state_changed_at"`
	LastReportedAt *time.Time       `json:"last_reported_at,omitempty"`
	Reporting      string           `json:"reporting"`
	Identifiers    []IdentifierBody `json:"identifiers"`
	CreatedAt      time.Time        `json:"created_at"`
	UpdatedAt      time.Time        `json:"updated_at"`
}

// DevicePage is a page of devices.
type DevicePage struct {
	Items      []DeviceBody `json:"items"`
	NextCursor *string      `json:"next_cursor,omitempty"`
}

// NewDeviceBody is the body of devicesCreateDevice.
type NewDeviceBody struct {
	Name         string           `json:"name"`
	Platform     string           `json:"platform"`
	Form         string           `json:"form"`
	Ownership    string           `json:"ownership"`
	ControlLevel string           `json:"control_level"`
	Holder       string           `json:"holder,omitempty"`
	Site         string           `json:"site,omitempty"`
	Identifiers  []IdentifierBody `json:"identifiers,omitempty"`
}

// DeviceChangeBody is the body of devicesUpdateDevice.
type DeviceChangeBody struct {
	Name          *string          `json:"name,omitempty"`
	Site          *string          `json:"site,omitempty"`
	Holder        *string          `json:"holder,omitempty"`
	AddIdentifier []IdentifierBody `json:"add_identifiers,omitempty"`
	State         *string          `json:"state,omitempty"`
	Reason        *string          `json:"reason,omitempty"`
}

// RetireBody is the body of devicesRetireDevice.
type RetireBody struct {
	Reason string `json:"reason"`
}

// HistoryBody is one row of the history of a device as the API shows it.
type HistoryBody struct {
	ID        string    `json:"id"`
	FromState string    `json:"from_state,omitempty"`
	ToState   string    `json:"to_state"`
	Channel   string    `json:"channel,omitempty"`
	Reason    string    `json:"reason,omitempty"`
	ActorKind string    `json:"actor_kind"`
	ActorID   string    `json:"actor_id,omitempty"`
	At        time.Time `json:"at"`
}

// HistoryPage is a page of the history of a device.
type HistoryPage struct {
	Items      []HistoryBody `json:"items"`
	NextCursor *string       `json:"next_cursor,omitempty"`
}

// FactBody is a fact as the API shows it.
type FactBody struct {
	Name       string    `json:"name"`
	Source     string    `json:"source"`
	Value      string    `json:"value"`
	SeenAt     time.Time `json:"seen_at"`
	RecordedAt time.Time `json:"recorded_at"`
}

// FactPage is a page of facts.
type FactPage struct {
	Items      []FactBody `json:"items"`
	NextCursor *string    `json:"next_cursor,omitempty"`
}

// FactInBody is a fact in a report.
type FactInBody struct {
	Name   string    `json:"name"`
	Value  string    `json:"value"`
	SeenAt time.Time `json:"seen_at"`
}

// FactReportBody is the body of devicesReportFacts.
type FactReportBody struct {
	Source string       `json:"source,omitempty"`
	Facts  []FactInBody `json:"facts"`
}

// FactReportResult is the answer of devicesReportFacts.
type FactReportResult struct {
	Stored int `json:"stored"`
	Stale  int `json:"stale"`
}

// ProfileBody is a configuration profile as the API shows it.
type ProfileBody struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Description   string     `json:"description"`
	Platform      string     `json:"platform"`
	State         string     `json:"state"`
	LatestVersion int        `json:"latest_version"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	RetiredAt     *time.Time `json:"retired_at,omitempty"`
}

// ProfilePage is a page of profiles.
type ProfilePage struct {
	Items      []ProfileBody `json:"items"`
	NextCursor *string       `json:"next_cursor,omitempty"`
}

// NewProfileBody is the body of devicesCreateProfile.
type NewProfileBody struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Platform    string `json:"platform,omitempty"`
}

// ProfileChangeBody is the body of devicesUpdateProfile.
type ProfileChangeBody struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	Platform    *string `json:"platform,omitempty"`
}

// VersionBody is a version of a profile as the API shows it.
type VersionBody struct {
	ID        string     `json:"id"`
	Profile   string     `json:"profile"`
	Number    int        `json:"number"`
	Content   string     `json:"content"`
	Checksum  string     `json:"checksum"`
	Origin    string     `json:"origin"`
	OriginRef string     `json:"origin_ref,omitempty"`
	Note      string     `json:"note"`
	RetiredAt *time.Time `json:"retired_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

// VersionPage is a page of versions of a profile.
type VersionPage struct {
	Items      []VersionBody `json:"items"`
	NextCursor *string       `json:"next_cursor,omitempty"`
}

// NewVersionBody is the body of devicesCreateProfileVersion.
type NewVersionBody struct {
	Content   string `json:"content"`
	Origin    string `json:"origin,omitempty"`
	OriginRef string `json:"origin_ref,omitempty"`
	Note      string `json:"note,omitempty"`
}

// TargetBody is a target as the API shows it.
type TargetBody struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Expression  string     `json:"expression"`
	State       string     `json:"state"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	RetiredAt   *time.Time `json:"retired_at,omitempty"`
}

// TargetPage is a page of targets.
type TargetPage struct {
	Items      []TargetBody `json:"items"`
	NextCursor *string      `json:"next_cursor,omitempty"`
}

// NewTargetBody is the body of devicesCreateTarget.
type NewTargetBody struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Expression  string `json:"expression"`
}

// TargetChangeBody is the body of devicesUpdateTarget.
type TargetChangeBody struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	Expression  *string `json:"expression,omitempty"`
}

// AssignmentBody is an assignment as the API shows it.
type AssignmentBody struct {
	ID               string     `json:"id"`
	Target           string     `json:"target"`
	Profile          string     `json:"profile"`
	ProfileVersion   int        `json:"profile_version"`
	ProfileVersionID string     `json:"profile_version_id"`
	State            string     `json:"state"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	RetiredAt        *time.Time `json:"retired_at,omitempty"`
}

// AssignmentPage is a page of assignments.
type AssignmentPage struct {
	Items      []AssignmentBody `json:"items"`
	NextCursor *string          `json:"next_cursor,omitempty"`
}

// NewAssignmentBody is the body of devicesCreateAssignment.
type NewAssignmentBody struct {
	Target         string `json:"target"`
	Profile        string `json:"profile"`
	ProfileVersion int    `json:"profile_version"`
}

// AssignmentChangeBody is the body of devicesUpdateAssignment.
type AssignmentChangeBody struct {
	ProfileVersion int `json:"profile_version"`
}

func profileVersion(p Profile) (uuid.UUID, int64)       { return p.ID, p.Version }
func targetVersion(t Target) (uuid.UUID, int64)         { return t.ID, t.Version }
func assignmentVersion(a Assignment) (uuid.UUID, int64) { return a.ID, a.Version }

func profileID(p Profile) uuid.UUID                        { return p.ID }
func targetID(t Target) uuid.UUID                          { return t.ID }
func assignmentID(a Assignment) uuid.UUID                  { return a.ID }
func profileShown(p Profile) (ProfileBody, error)          { return profileBodyOf(p), nil }
func targetShown(t Target) (TargetBody, error)             { return targetBodyOf(t), nil }
func assignmentShown(a Assignment) (AssignmentBody, error) { return assignmentBodyOf(a), nil }

func stateWord(live bool) string {
	if live {
		return "live"
	}
	return "retired"
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func (h *handlers) deviceBody(ctx context.Context, call *api.OrgCall, d Device) (DeviceBody, error) {
	window, err := h.window(ctx, call.Unit)
	if err != nil {
		return DeviceBody{}, err
	}
	return deviceBodyOf(d, call.Unit.Now(), window), nil
}

// deviceETag is the version of a device as the API names it: its version and whether it is reporting, which the clock decides, so
// a representation that says "reporting" is never taken for the same one after the window ended.
func deviceETag(d Device, reporting string) string {
	return api.ETagOf(d.ID.String(), strconv.FormatInt(d.Version, 10), reporting)
}

// shownDevice shows a device, with the ETag of what it shows.
func (h *handlers) shownDevice(ctx context.Context, call *api.OrgCall, d Device) (DeviceBody, error) {
	b, err := h.deviceBody(ctx, call, d)
	if err == nil {
		call.SetETag(deviceETag(d, b.Reporting))
	}
	return b, err
}

func deviceBodyOf(d Device, now time.Time, window time.Duration) DeviceBody {
	b := DeviceBody{
		ID: d.ID.String(), Name: d.Name, Platform: d.Platform, Form: d.Form, Ownership: string(d.Ownership), ControlLevel: string(d.ControlLevel),
		Site: d.Site, State: string(d.State), StateChangedAt: d.StateChangedAt.UTC(), LastReportedAt: utc(d.LastReportedAt),
		Reporting: string(d.ReportingAt(now, window)), Identifiers: make([]IdentifierBody, 0, len(d.Identifiers)), CreatedAt: d.CreatedAt.UTC(), UpdatedAt: d.UpdatedAt.UTC(),
	}
	if d.Holder != uuid.Nil {
		b.Holder = d.Holder.String()
	}
	for _, i := range d.Identifiers {
		b.Identifiers = append(b.Identifiers, IdentifierBody(i))
	}
	return b
}

func profileBodyOf(p Profile) ProfileBody {
	return ProfileBody{
		ID: p.ID.String(), Name: p.Name, Description: p.Description, Platform: p.Platform, State: stateWord(p.Live), LatestVersion: p.LatestNumber,
		CreatedAt: p.CreatedAt.UTC(), UpdatedAt: p.UpdatedAt.UTC(), RetiredAt: utc(p.RetiredAt),
	}
}

func versionBodyOf(v ProfileVersion) VersionBody {
	return VersionBody{
		ID: v.ID.String(), Profile: v.Profile.String(), Number: v.Number, Content: string(v.Content), Checksum: v.Checksum, Origin: v.Origin,
		OriginRef: v.OriginRef, Note: v.Note, RetiredAt: utc(v.RetiredAt), CreatedAt: v.CreatedAt.UTC(),
	}
}

func targetBodyOf(t Target) TargetBody {
	return TargetBody{
		ID: t.ID.String(), Name: t.Name, Description: t.Description, Expression: t.Expression, State: stateWord(t.Live),
		CreatedAt: t.CreatedAt.UTC(), UpdatedAt: t.UpdatedAt.UTC(), RetiredAt: utc(t.RetiredAt),
	}
}

func assignmentBodyOf(a Assignment) AssignmentBody {
	return AssignmentBody{
		ID: a.ID.String(), Target: a.Target.String(), Profile: a.Profile.String(), ProfileVersion: a.VersionNumber, ProfileVersionID: a.VersionID.String(),
		State: stateWord(a.Live), CreatedAt: a.CreatedAt.UTC(), UpdatedAt: a.UpdatedAt.UTC(), RetiredAt: utc(a.RetiredAt),
	}
}

// etagOf is the version of a record as the API names it.
func etagOf(id uuid.UUID, version int64) string {
	return api.ETagOf(id.String(), strconv.FormatInt(version, 10))
}

// problem turns the module's errors into the API's; any other error is the framework's to map.
func problem(err error) error {
	var held *Held
	switch {
	case err == nil:
		return nil
	case errors.As(err, &held):
		return api.NewError("already_exists", held.Detail+": device "+held.Device.String()+".")
	case errors.Is(err, ErrNotFound):
		return api.NewError("not_found", "There is no such record.")
	case errors.Is(err, ErrTaken):
		return api.NewError("already_exists", sentence(err))
	case errors.Is(err, ErrInvalid), errors.Is(err, ErrSource):
		return api.NewError("unprocessable", sentence(err))
	case errors.Is(err, ErrTransition), errors.Is(err, ErrInUse), errors.Is(err, ErrRetired):
		return api.NewError("conflict", sentence(err))
	case errors.Is(err, ErrVersion):
		return api.NewError("precondition_failed", "The record changed since it was read. Read it again.")
	}
	return err
}

// sentence is the detail of a refusal of the module, which says what is wrong in words.
func sentence(err error) string {
	if r := (*Refusal)(nil); errors.As(err, &r) {
		return capital(r.Detail) + "."
	}
	return "The request is not valid."
}

func capital(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	return string(unicode.ToUpper(r[0])) + string(r[1:])
}

// idOf reads the id of a path parameter; the contract holds it to the form of a uuid, so another form is no record.
func idOf(call *api.OrgCall, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(call.Path(name))
	if err != nil {
		return uuid.Nil, problem(ErrNotFound)
	}
	return id, nil
}

// byID reads a page of a list in the order of ids: the cursor holds the last id seen, read is the module's read of a page after an
// id, and body is what the API shows of each.
func byID[T, B any](call *api.OrgCall, read func(after uuid.UUID, size int32) ([]T, error), id func(T) uuid.UUID, body func(T) (B, error)) ([]B, *string, error) {
	page, err := call.Page()
	if err != nil {
		return nil, nil, err
	}
	after := uuid.Nil
	if len(page.After) > 0 {
		if after, err = uuid.Parse(page.After[0]); err != nil {
			return nil, nil, api.ErrCursor
		}
	}
	rows, err := read(after, page.Fetch())
	if err != nil {
		return nil, nil, problem(err)
	}
	rows, next, err := api.Paginate(page, rows, func(v T) []string { return []string{id(v).String()} })
	out := make([]B, 0, len(rows))
	for _, v := range rows {
		b, berr := body(v)
		if berr != nil {
			return nil, nil, berr
		}
		out = append(out, b)
	}
	return out, next, err
}

// found reads the record the route names by the id in its path.
func found[R any](call *api.OrgCall, name string, get func(uuid.UUID) (R, error)) (R, error) {
	var zero R
	id, err := idOf(call, name)
	if err != nil {
		return zero, err
	}
	r, err := get(id)
	if err != nil {
		return zero, problem(err)
	}
	return r, nil
}

// shown reads the record the route names and shows it, with its version as the ETag.
func shown[R, B any](call *api.OrgCall, name string, get func(uuid.UUID) (R, error), version func(R) (uuid.UUID, int64), body func(R) B) (B, error) {
	r, err := found(call, name, get)
	if err != nil {
		var zero B
		return zero, err
	}
	call.SetETag(etagOf(version(r)))
	return body(r), nil
}

// current reads the record the route names and checks If-Match against its version.
func current[R any](call *api.OrgCall, name string, get func(uuid.UUID) (R, error), version func(R) (uuid.UUID, int64)) (R, error) {
	r, err := found(call, name, get)
	if err != nil {
		return r, err
	}
	return r, call.CheckIfMatch(etagOf(version(r)))
}

// made finishes a creation: the problem it met, or the record shown with status 201, its version as the ETag and its address.
func made[R, B any](call *api.OrgCall, r R, err error, path string, version func(R) (uuid.UUID, int64), body func(R) B) (B, error) {
	if err != nil {
		var zero B
		return zero, problem(err)
	}
	id, v := version(r)
	call.SetStatus(201)
	call.SetETag(etagOf(id, v))
	call.SetLocation("/v1/organizations/" + call.Unit.Slug() + path + id.String())
	return body(r), nil
}

// updated finishes a change: the problem it met, or the record shown with its new version as the ETag.
func updated[R, B any](call *api.OrgCall, r R, err error, version func(R) (uuid.UUID, int64), body func(R) B) (B, error) {
	if err != nil {
		var zero B
		return zero, problem(err)
	}
	call.SetETag(etagOf(version(r)))
	return body(r), nil
}

func parseOptionalID(s, what string) (uuid.UUID, error) {
	if s == "" {
		return uuid.Nil, nil
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil, refuse(ErrInvalid, "%s is the id of a member", what)
	}
	return id, nil
}

func identifiersOf(in []IdentifierBody) []Identifier {
	out := make([]Identifier, 0, len(in))
	for _, i := range in {
		out = append(out, Identifier(i))
	}
	return out
}

func (h *handlers) listDevices(ctx context.Context, call *api.OrgCall, _ api.None) (DevicePage, error) {
	var f Filter
	if s, ok := call.Query("state"); ok {
		f.State = State(s)
	}
	if s, ok := call.Query("holder"); ok {
		id, err := parseOptionalID(s, "the holder")
		if err != nil {
			return DevicePage{}, problem(err)
		}
		f.Holder = id
	}
	items, next, err := byID(call, func(after uuid.UUID, size int32) ([]Device, error) {
		return h.ListDevices(ctx, call.Unit, f, after, size)
	}, func(d Device) uuid.UUID { return d.ID }, func(d Device) (DeviceBody, error) { return h.deviceBody(ctx, call, d) })
	return DevicePage{Items: items, NextCursor: next}, err
}

func (h *handlers) createDevice(ctx context.Context, call *api.OrgCall, in NewDeviceBody) (DeviceBody, error) {
	holder, err := parseOptionalID(in.Holder, "the holder")
	if err != nil {
		return DeviceBody{}, problem(err)
	}
	d, err := h.CreateDevice(ctx, call.Unit, NewDevice{
		Name: in.Name, Platform: in.Platform, Form: in.Form, Ownership: Ownership(in.Ownership), ControlLevel: ControlLevel(in.ControlLevel),
		Holder: holder, Site: in.Site, Identifiers: identifiersOf(in.Identifiers),
	})
	if err != nil {
		return DeviceBody{}, problem(err)
	}
	call.SetStatus(201)
	call.SetLocation("/v1/organizations/" + call.Unit.Slug() + "/devices/" + d.ID.String())
	return h.shownDevice(ctx, call, d)
}

func (h *handlers) getDevice(ctx context.Context, call *api.OrgCall, _ api.None) (DeviceBody, error) {
	id, err := idOf(call, "device")
	if err != nil {
		return DeviceBody{}, err
	}
	d, err := h.GetDevice(ctx, call.Unit, id)
	if err != nil {
		return DeviceBody{}, problem(err)
	}
	return h.shownDevice(ctx, call, d)
}

// currentDevice finds the device of the route and checks If-Match against its version.
func (h *handlers) currentDevice(ctx context.Context, call *api.OrgCall) (Device, error) {
	id, err := idOf(call, "device")
	if err != nil {
		return Device{}, err
	}
	d, err := h.GetDevice(ctx, call.Unit, id)
	if err != nil {
		return Device{}, problem(err)
	}
	b, err := h.deviceBody(ctx, call, d)
	if err != nil {
		return d, err
	}
	return d, call.CheckIfMatch(deviceETag(d, b.Reporting))
}

func (h *handlers) updateDevice(ctx context.Context, call *api.OrgCall, in DeviceChangeBody) (DeviceBody, error) {
	d, err := h.currentDevice(ctx, call)
	if err != nil {
		return DeviceBody{}, err
	}
	to := State("")
	if in.State != nil {
		to = State(*in.State)
		if !byHand(d.State, to) || to == Retired {
			return DeviceBody{}, problem(refuse(ErrTransition, "a person reports a device lost or found: a device that is %s cannot become %s here", d.State, to))
		}
	}
	c := DeviceChange{Name: in.Name, Site: in.Site, AddIdentifiers: identifiersOf(in.AddIdentifier)}
	if in.Holder != nil {
		holder, herr := parseOptionalID(*in.Holder, "the holder")
		if herr != nil {
			return DeviceBody{}, problem(herr)
		}
		c.Holder = &holder
	}
	if c.Name != nil || c.Site != nil || c.Holder != nil || c.AddIdentifiers != nil {
		if d, err = h.UpdateDevice(ctx, call.Unit, d.ID, d.Version, c); err != nil {
			return DeviceBody{}, problem(err)
		}
	}
	if to != "" {
		reason := ""
		if in.Reason != nil {
			reason = *in.Reason
		}
		if d, err = h.ChangeState(ctx, call.Unit, d.ID, d.Version, StateChange{To: to, Reason: reason}); err != nil {
			return DeviceBody{}, problem(err)
		}
	}
	return h.shownDevice(ctx, call, d)
}

func (h *handlers) retireDevice(ctx context.Context, call *api.OrgCall, in RetireBody) (DeviceBody, error) {
	d, err := h.currentDevice(ctx, call)
	if err != nil {
		return DeviceBody{}, err
	}
	d, err = h.ChangeState(ctx, call.Unit, d.ID, d.Version, StateChange{To: Retired, Reason: in.Reason})
	if err != nil {
		return DeviceBody{}, problem(err)
	}
	return h.shownDevice(ctx, call, d)
}

func (h *handlers) listHistory(ctx context.Context, call *api.OrgCall, _ api.None) (HistoryPage, error) {
	device, err := idOf(call, "device")
	if err != nil {
		return HistoryPage{}, err
	}
	items, next, err := byID(call, func(after uuid.UUID, size int32) ([]HistoryRow, error) {
		return h.History(ctx, call.Unit, device, after, size)
	}, func(r HistoryRow) uuid.UUID { return r.ID }, func(r HistoryRow) (HistoryBody, error) {
		b := HistoryBody{ID: r.ID.String(), FromState: string(r.From), ToState: string(r.To), Channel: r.Channel, Reason: r.Reason, ActorKind: r.ActorKind, At: r.At.UTC()}
		if r.Actor != uuid.Nil {
			b.ActorID = r.Actor.String()
		}
		return b, nil
	})
	return HistoryPage{Items: items, NextCursor: next}, err
}

func (h *handlers) listFacts(ctx context.Context, call *api.OrgCall, _ api.None) (FactPage, error) {
	device, err := idOf(call, "device")
	if err != nil {
		return FactPage{}, err
	}
	page, err := call.Page()
	if err != nil {
		return FactPage{}, err
	}
	var afterName, afterSource string
	if len(page.After) > 0 {
		if len(page.After) != 2 {
			return FactPage{}, api.ErrCursor
		}
		afterName, afterSource = page.After[0], page.After[1]
	}
	rows, err := h.ListFacts(ctx, call.Unit, device, afterName, afterSource, page.Fetch())
	if err != nil {
		return FactPage{}, problem(err)
	}
	rows, next, err := api.Paginate(page, rows, func(f Fact) []string { return []string{f.Name, f.Source} })
	out := FactPage{Items: make([]FactBody, 0, len(rows)), NextCursor: next}
	for _, f := range rows {
		out.Items = append(out.Items, FactBody{Name: f.Name, Source: f.Source, Value: textOf(f.Value), SeenAt: f.SeenAt.UTC(), RecordedAt: f.RecordedAt.UTC()})
	}
	return out, err
}

// textOf shows a fact's value as text: a text as it is, any other JSON value as its JSON.
func textOf(v json.RawMessage) string {
	var s string
	if err := json.Unmarshal(v, &s); err == nil {
		return s
	}
	return string(v)
}

func (h *handlers) reportFacts(ctx context.Context, call *api.OrgCall, in FactReportBody) (FactReportResult, error) {
	device, err := idOf(call, "device")
	if err != nil {
		return FactReportResult{}, err
	}
	source := in.Source
	if source == "" {
		source = SourceManual
	}
	facts := make([]FactIn, 0, len(in.Facts))
	for _, f := range in.Facts {
		value, merr := json.Marshal(f.Value)
		if merr != nil {
			return FactReportResult{}, merr
		}
		facts = append(facts, FactIn{Name: f.Name, Value: value, SeenAt: f.SeenAt})
	}
	r, err := h.ReportFacts(ctx, call.Unit, device, source, facts)
	if err != nil {
		return FactReportResult{}, problem(err)
	}
	return FactReportResult(r), nil
}

func (h *handlers) listProfiles(ctx context.Context, call *api.OrgCall, _ api.None) (ProfilePage, error) {
	items, next, err := byID(call, func(after uuid.UUID, size int32) ([]Profile, error) {
		return h.ListProfiles(ctx, call.Unit, after, size)
	}, profileID, profileShown)
	return ProfilePage{Items: items, NextCursor: next}, err
}

func (h *handlers) createProfile(ctx context.Context, call *api.OrgCall, in NewProfileBody) (ProfileBody, error) {
	p, err := h.CreateProfile(ctx, call.Unit, NewProfile(in))
	return made(call, p, err, "/device-profiles/", profileVersion, profileBodyOf)
}

func (h *handlers) getProfile(ctx context.Context, call *api.OrgCall, _ api.None) (ProfileBody, error) {
	return shown(call, "profile", func(id uuid.UUID) (Profile, error) { return h.GetProfile(ctx, call.Unit, id) },
		profileVersion, profileBodyOf)
}

func (h *handlers) currentProfile(ctx context.Context, call *api.OrgCall) (Profile, error) {
	return current(call, "profile", func(id uuid.UUID) (Profile, error) { return h.GetProfile(ctx, call.Unit, id) },
		profileVersion)
}

func (h *handlers) updateProfile(ctx context.Context, call *api.OrgCall, in ProfileChangeBody) (ProfileBody, error) {
	p, err := h.currentProfile(ctx, call)
	if err != nil {
		return ProfileBody{}, err
	}
	p, err = h.UpdateProfile(ctx, call.Unit, p.ID, p.Version, ProfileChange(in))
	return updated(call, p, err, profileVersion, profileBodyOf)
}

func (h *handlers) retireProfile(ctx context.Context, call *api.OrgCall, _ api.None) (ProfileBody, error) {
	p, err := h.currentProfile(ctx, call)
	if err != nil {
		return ProfileBody{}, err
	}
	p, err = h.RetireProfile(ctx, call.Unit, p.ID, p.Version)
	return updated(call, p, err, profileVersion, profileBodyOf)
}

// numberOf reads the number of the version of the route, which the contract holds to digits.
func numberOf(call *api.OrgCall) (int, error) {
	n, err := strconv.Atoi(call.Path("number"))
	if err != nil {
		return 0, problem(ErrNotFound)
	}
	return n, nil
}

func (h *handlers) listVersions(ctx context.Context, call *api.OrgCall, _ api.None) (VersionPage, error) {
	profile, err := idOf(call, "profile")
	if err != nil {
		return VersionPage{}, err
	}
	page, err := call.Page()
	if err != nil {
		return VersionPage{}, err
	}
	after := 0
	if len(page.After) > 0 {
		if after, err = strconv.Atoi(page.After[0]); err != nil {
			return VersionPage{}, api.ErrCursor
		}
	}
	rows, err := h.ListVersions(ctx, call.Unit, profile, after, page.Fetch())
	if err != nil {
		return VersionPage{}, problem(err)
	}
	rows, next, err := api.Paginate(page, rows, func(v ProfileVersion) []string { return []string{strconv.Itoa(v.Number)} })
	out := VersionPage{Items: make([]VersionBody, 0, len(rows)), NextCursor: next}
	for _, v := range rows {
		out.Items = append(out.Items, versionBodyOf(v))
	}
	return out, err
}

func (h *handlers) createVersion(ctx context.Context, call *api.OrgCall, in NewVersionBody) (VersionBody, error) {
	profile, err := idOf(call, "profile")
	if err != nil {
		return VersionBody{}, err
	}
	v, err := h.CreateVersion(ctx, call.Unit, profile, NewVersion{Content: json.RawMessage(in.Content), Origin: in.Origin, OriginRef: in.OriginRef, Note: in.Note})
	if err != nil {
		return VersionBody{}, problem(err)
	}
	call.SetStatus(201)
	call.SetLocation("/v1/organizations/" + call.Unit.Slug() + "/device-profiles/" + profile.String() + "/versions/" + strconv.Itoa(v.Number))
	return versionBodyOf(v), nil
}

func (h *handlers) getVersion(ctx context.Context, call *api.OrgCall, _ api.None) (VersionBody, error) {
	profile, err := idOf(call, "profile")
	if err != nil {
		return VersionBody{}, err
	}
	n, err := numberOf(call)
	if err != nil {
		return VersionBody{}, err
	}
	v, err := h.GetVersion(ctx, call.Unit, profile, n)
	if err != nil {
		return VersionBody{}, problem(err)
	}
	return versionBodyOf(v), nil
}

func (h *handlers) retireVersion(ctx context.Context, call *api.OrgCall, _ api.None) (VersionBody, error) {
	profile, err := idOf(call, "profile")
	if err != nil {
		return VersionBody{}, err
	}
	n, err := numberOf(call)
	if err != nil {
		return VersionBody{}, err
	}
	v, err := h.RetireVersion(ctx, call.Unit, profile, n)
	if err != nil {
		return VersionBody{}, problem(err)
	}
	return versionBodyOf(v), nil
}

func (h *handlers) listTargets(ctx context.Context, call *api.OrgCall, _ api.None) (TargetPage, error) {
	items, next, err := byID(call, func(after uuid.UUID, size int32) ([]Target, error) {
		return h.ListTargets(ctx, call.Unit, after, size)
	}, targetID, targetShown)
	return TargetPage{Items: items, NextCursor: next}, err
}

func (h *handlers) createTarget(ctx context.Context, call *api.OrgCall, in NewTargetBody) (TargetBody, error) {
	t, err := h.CreateTarget(ctx, call.Unit, NewTarget(in))
	return made(call, t, err, "/device-targets/", targetVersion, targetBodyOf)
}

func (h *handlers) getTarget(ctx context.Context, call *api.OrgCall, _ api.None) (TargetBody, error) {
	return shown(call, "target", func(id uuid.UUID) (Target, error) { return h.GetTarget(ctx, call.Unit, id) },
		targetVersion, targetBodyOf)
}

func (h *handlers) currentTarget(ctx context.Context, call *api.OrgCall) (Target, error) {
	return current(call, "target", func(id uuid.UUID) (Target, error) { return h.GetTarget(ctx, call.Unit, id) },
		targetVersion)
}

func (h *handlers) updateTarget(ctx context.Context, call *api.OrgCall, in TargetChangeBody) (TargetBody, error) {
	t, err := h.currentTarget(ctx, call)
	if err != nil {
		return TargetBody{}, err
	}
	t, err = h.UpdateTarget(ctx, call.Unit, t.ID, t.Version, TargetChange(in))
	return updated(call, t, err, targetVersion, targetBodyOf)
}

func (h *handlers) retireTarget(ctx context.Context, call *api.OrgCall, _ api.None) (TargetBody, error) {
	t, err := h.currentTarget(ctx, call)
	if err != nil {
		return TargetBody{}, err
	}
	t, err = h.RetireTarget(ctx, call.Unit, t.ID, t.Version)
	return updated(call, t, err, targetVersion, targetBodyOf)
}

func (h *handlers) listAssignments(ctx context.Context, call *api.OrgCall, _ api.None) (AssignmentPage, error) {
	target := uuid.Nil
	if s, ok := call.Query("target"); ok {
		var err error
		if target, err = parseOptionalID(s, "the target"); err != nil {
			return AssignmentPage{}, problem(err)
		}
	}
	items, next, err := byID(call, func(after uuid.UUID, size int32) ([]Assignment, error) {
		return h.ListAssignments(ctx, call.Unit, target, after, size)
	}, assignmentID, assignmentShown)
	return AssignmentPage{Items: items, NextCursor: next}, err
}

func (h *handlers) createAssignment(ctx context.Context, call *api.OrgCall, in NewAssignmentBody) (AssignmentBody, error) {
	target, err := uuid.Parse(in.Target)
	if err != nil {
		return AssignmentBody{}, problem(refuse(ErrInvalid, "the target is named by its id"))
	}
	profile, err := uuid.Parse(in.Profile)
	if err != nil {
		return AssignmentBody{}, problem(refuse(ErrInvalid, "the profile is named by its id"))
	}
	a, err := h.CreateAssignment(ctx, call.Unit, NewAssignment{Target: target, Profile: profile, Number: in.ProfileVersion})
	return made(call, a, err, "/device-assignments/", assignmentVersion, assignmentBodyOf)
}

func (h *handlers) getAssignment(ctx context.Context, call *api.OrgCall, _ api.None) (AssignmentBody, error) {
	return shown(call, "assignment", func(id uuid.UUID) (Assignment, error) { return h.GetAssignment(ctx, call.Unit, id) },
		assignmentVersion, assignmentBodyOf)
}

func (h *handlers) currentAssignment(ctx context.Context, call *api.OrgCall) (Assignment, error) {
	return current(call, "assignment", func(id uuid.UUID) (Assignment, error) { return h.GetAssignment(ctx, call.Unit, id) },
		assignmentVersion)
}

func (h *handlers) updateAssignment(ctx context.Context, call *api.OrgCall, in AssignmentChangeBody) (AssignmentBody, error) {
	a, err := h.currentAssignment(ctx, call)
	if err != nil {
		return AssignmentBody{}, err
	}
	a, err = h.MoveAssignment(ctx, call.Unit, a.ID, a.Version, in.ProfileVersion)
	return updated(call, a, err, assignmentVersion, assignmentBodyOf)
}

func (h *handlers) retireAssignment(ctx context.Context, call *api.OrgCall, _ api.None) (AssignmentBody, error) {
	a, err := h.currentAssignment(ctx, call)
	if err != nil {
		return AssignmentBody{}, err
	}
	a, err = h.RetireAssignment(ctx, call.Unit, a.ID, a.Version)
	return updated(call, a, err, assignmentVersion, assignmentBodyOf)
}
