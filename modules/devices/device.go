package devices

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/devices/devicesdb"
)

// Ownership says who a device belongs to.
type Ownership string

// The ownerships.
const (
	OrganizationOwned Ownership = "organization"
	Personal          Ownership = "personal"
	Shared            Ownership = "shared"
)

// ControlLevel says what may be managed and seen on a device.
type ControlLevel string

// The control levels.
const (
	// Agent is a computer with the device agent: everything the agent's local ceiling allows.
	Agent ControlLevel = "agent"
	// Supervised is a device the organization owns, with every setting and action its vendor's protocol offers.
	Supervised ControlLevel = "supervised"
	// WorkProfile is a person's own device, of which only the work part is managed: no erase of the whole device, no list of
	// the apps outside the work part.
	WorkProfile ControlLevel = "work-profile"
	// InventoryOnly is facts only, no action.
	InventoryOnly ControlLevel = "inventory-only"
)

// forms are the forms of device the module knows: the design's four. The table checks only the shape of a form, so another (a
// point-of-sale terminal, a printer) is a change here and no migration.
func forms() []string { return []string{"phone", "tablet", "laptop", "desktop"} }

// Reporting says whether a device has reported within its window.
type Reporting string

// The answers to whether a device has reported. Silent and never are both "unknown" to compliance: a device that has not
// reported is never counted as compliant.
const (
	Reported Reporting = "reporting"
	Silent   Reporting = "silent"
	Never    Reporting = "never"
)

// Identifier is a name the outside world gives a device.
type Identifier struct {
	Scheme string
	Value  string
}

// Device is a device as the module shows it.
type Device struct {
	ID           uuid.UUID
	Name         string
	Platform     string
	Form         string
	Ownership    Ownership
	ControlLevel ControlLevel
	// Holder is the member who holds the device; the zero uuid when none does.
	Holder uuid.UUID
	Site   string
	State  State
	// StateChangedAt is when the device came to its state.
	StateChangedAt time.Time
	// LastReportedAt is the latest time a fact of the device was seen, from any source; nil before the first.
	LastReportedAt *time.Time
	Identifiers    []Identifier
	// Version counts the changes of the device; a change names the version it was made against. A report of facts is a change.
	Version   int64
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ReportingAt says whether the device has reported within the window, as of a time.
func (d Device) ReportingAt(now time.Time, window time.Duration) Reporting {
	switch {
	case d.LastReportedAt == nil:
		return Never
	case now.Sub(*d.LastReportedAt) > window:
		return Silent
	}
	return Reported
}

func deviceOf(r devicesdb.DevicesDevice) Device {
	d := Device{
		ID: r.ID, Name: r.Name, Platform: r.Platform, Form: r.Form, Ownership: Ownership(r.Ownership), ControlLevel: ControlLevel(r.ControlLevel),
		State: State(r.State), StateChangedAt: r.StateChangedAt, LastReportedAt: r.LastReportedAt, Version: r.Version, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.HolderID != nil {
		d.Holder = *r.HolderID
	}
	if r.Site != nil {
		d.Site = *r.Site
	}
	return d
}

// NewDevice is what a device is made with. An empty Ownership is OrganizationOwned and an empty ControlLevel is InventoryOnly, so a
// device can be recorded with a name, a platform and a form and nothing else. The device starts invited. Identifiers may be empty: an invited device whose serial
// number is not known yet gets them when it enrolls.
type NewDevice struct {
	Name         string
	Platform     string
	Form         string
	Ownership    Ownership
	ControlLevel ControlLevel
	Holder       uuid.UUID
	Site         string
	Identifiers  []Identifier
}

// Records is the module's work on devices, profiles, targets and assignments, held to the module's settings.
type Records struct {
	settings *module.Settings
}

// New makes the module's work with its settings, which the module's Start has from the kernel.
func New(settings *module.Settings) *Records { return &Records{settings: settings} }

const maxIdentifiers = 16

func checkDevice(in NewDevice) error {
	if err := checkName("name", in.Name); err != nil {
		return err
	}
	if !wordPattern.MatchString(in.Platform) {
		return refuse(ErrInvalid, "the platform is a lower-case word, such as the one the device's driver names")
	}
	if !slices.Contains(forms(), in.Form) {
		return refuse(ErrInvalid, "the form is one of %s", strings.Join(forms(), ", "))
	}
	switch in.Ownership {
	case OrganizationOwned, Personal, Shared:
	default:
		return refuse(ErrInvalid, "the ownership is organization, personal or shared")
	}
	switch in.ControlLevel {
	case Agent, Supervised, WorkProfile, InventoryOnly:
	default:
		return refuse(ErrInvalid, "the control level is agent, supervised, work-profile or inventory-only")
	}
	if in.ControlLevel != InventoryOnly && (in.ControlLevel == WorkProfile) != (in.Ownership == Personal) {
		if in.ControlLevel == WorkProfile {
			return refuse(ErrInvalid, "a work profile is the control level of a personal device only")
		}
		return refuse(ErrInvalid, "a personal device is managed at the work-profile level or only inventoried, not at the %s level", in.ControlLevel)
	}
	if in.Site != "" {
		if err := checkName("site", in.Site); err != nil {
			return err
		}
	}
	if len(in.Identifiers) > maxIdentifiers {
		return refuse(ErrInvalid, "a device has at most %d identifiers", maxIdentifiers)
	}
	return nil
}

func target(kind string, id uuid.UUID) entry.Ref { return entry.Ref{Kind: kind, ID: id} }

// history writes the row of the history of a device that records a change of its state, in the name of the unit's actor.
func history(ctx context.Context, u *work.Unit, q *devicesdb.Queries, device uuid.UUID, from *State, to State, channel, reason string) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	a := u.Actor()
	p := devicesdb.AddHistoryParams{OrgID: u.Organization(), ID: id, DeviceID: device, ToState: string(to), ActorKind: string(a.Kind), ActorID: ref(a.Ref)}
	if from != nil {
		s := string(*from)
		p.FromState = &s
	}
	if channel != "" {
		p.Channel = &channel
	}
	if reason != "" {
		p.Reason = &reason
	}
	return q.AddHistory(ctx, p)
}

func (*Records) addIdentifier(ctx context.Context, u *work.Unit, q *devicesdb.Queries, device uuid.UUID, in Identifier) (Identifier, error) {
	scheme, value, err := normalizeIdentifier(in.Scheme, in.Value)
	if err != nil {
		return Identifier{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Identifier{}, err
	}
	if _, err = q.AddIdentifier(ctx, devicesdb.AddIdentifierParams{OrgID: u.Organization(), ID: id, DeviceID: device, Scheme: scheme, Value: value}); err != nil {
		return Identifier{}, err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindIdentifierAdded, Target: target(TargetDevice, device), Facts: map[string]any{"scheme": scheme, "value": value}}); err != nil {
		return Identifier{}, err
	}
	return Identifier{Scheme: scheme, Value: value}, nil
}

// heldBy refuses an identifier another device of the Organization holds, naming that device: a device that enrolls again, or is
// seen by the agent and by a protocol, is one asset, so a second asset is never made for it.
func heldBy(ctx context.Context, u *work.Unit, q *devicesdb.Queries, in Identifier) error {
	scheme, value, err := normalizeIdentifier(in.Scheme, in.Value)
	if err != nil {
		return err
	}
	owner, err := q.IdentifierOwner(ctx, devicesdb.IdentifierOwnerParams{OrgID: u.Organization(), Scheme: scheme, Value: value})
	if errors.Is(notFound(err), ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return &Held{Refusal: Refusal{Reason: ErrTaken, Detail: "the " + scheme + " " + value + " already belongs to a device of the Organization"}, Device: owner}
}

// Held is the refusal of an identifier a device already holds; Device is that device, so the caller can use it instead of making
// another.
type Held struct {
	Refusal
	Device uuid.UUID
}

// CreateDevice makes a device of the unit's Organization in the state invited, with its identifiers, and records it. An
// identifier another device holds refuses the whole creation with *Held, and nothing is made.
func (r *Records) CreateDevice(ctx context.Context, u *work.Unit, in NewDevice) (Device, error) {
	if in.Ownership == "" {
		in.Ownership = OrganizationOwned
	}
	if in.ControlLevel == "" {
		in.ControlLevel = InventoryOnly
	}
	if err := checkDevice(in); err != nil {
		return Device{}, err
	}
	q := devicesdb.New(u.Tx())
	for _, i := range in.Identifiers {
		if err := heldBy(ctx, u, q, i); err != nil {
			return Device{}, err
		}
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Device{}, err
	}
	p := devicesdb.CreateDeviceParams{
		OrgID: u.Organization(), ID: id, Name: in.Name, Platform: in.Platform, Form: in.Form, Ownership: string(in.Ownership),
		ControlLevel: string(in.ControlLevel), HolderID: ref(in.Holder),
	}
	if in.Site != "" {
		p.Site = &in.Site
	}
	row, err := q.CreateDevice(ctx, p)
	if err != nil {
		return Device{}, err
	}
	d := deviceOf(row)
	for _, i := range in.Identifiers {
		got, ierr := r.addIdentifier(ctx, u, q, id, i)
		if ierr != nil {
			return Device{}, taken(ierr, "an identifier is given twice or another device holds it")
		}
		d.Identifiers = append(d.Identifiers, got)
	}
	if err = history(ctx, u, q, id, nil, Invited, "", ""); err != nil {
		return Device{}, err
	}
	err = u.Record(ctx, entry.Entry{Kind: KindDeviceCreated, Target: target(TargetDevice, id), Facts: map[string]any{
		"name": in.Name, "platform": in.Platform, "form": in.Form, "ownership": string(in.Ownership), "control_level": string(in.ControlLevel),
	}})
	return d, err
}

// GetDevice reads a device of the unit's Organization with its identifiers.
func (*Records) GetDevice(ctx context.Context, u *work.Unit, id uuid.UUID) (Device, error) {
	q := devicesdb.New(u.Tx())
	row, err := q.GetDevice(ctx, devicesdb.GetDeviceParams{OrgID: u.Organization(), ID: id})
	if err != nil {
		return Device{}, notFound(err)
	}
	return first(withIdentifiers(ctx, u, q, []devicesdb.DevicesDevice{row}))
}

// first is the one element a read of one record returned, with the error of the read.
func first[T any](rows []T, err error) (T, error) {
	var zero T
	if err != nil || len(rows) == 0 {
		return zero, err
	}
	return rows[0], nil
}

func withIdentifiers(ctx context.Context, u *work.Unit, q *devicesdb.Queries, rows []devicesdb.DevicesDevice) ([]Device, error) {
	out := make([]Device, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	found, err := q.IdentifiersOf(ctx, devicesdb.IdentifiersOfParams{OrgID: u.Organization(), DeviceIds: ids})
	if err != nil {
		return nil, err
	}
	by := map[uuid.UUID][]Identifier{}
	for _, i := range found {
		by[i.DeviceID] = append(by[i.DeviceID], Identifier{Scheme: i.Scheme, Value: i.Value})
	}
	for _, r := range rows {
		d := deviceOf(r)
		d.Identifiers = by[r.ID]
		out = append(out, d)
	}
	return out, nil
}

// Filter narrows a list of devices; at most one of its fields is set.
type Filter struct {
	State  State
	Holder uuid.UUID
}

// ListDevices reads a page of the devices of the unit's Organization in the order of their ids, after the id after (the zero uuid
// for the first page), narrowed by the filter.
func (*Records) ListDevices(ctx context.Context, u *work.Unit, f Filter, after uuid.UUID, size int32) ([]Device, error) {
	q, org := devicesdb.New(u.Tx()), u.Organization()
	var rows []devicesdb.DevicesDevice
	var err error
	switch {
	case f.State != "" && f.Holder != uuid.Nil:
		return nil, refuse(ErrInvalid, "a list is narrowed by a state or by a holder, not both")
	case f.State != "":
		if !f.State.valid() {
			return nil, refuse(ErrInvalid, "no such state %q", f.State)
		}
		rows, err = q.ListDevicesByState(ctx, devicesdb.ListDevicesByStateParams{OrgID: org, State: string(f.State), After: after, PageSize: size})
	case f.Holder != uuid.Nil:
		rows, err = q.ListDevicesByHolder(ctx, devicesdb.ListDevicesByHolderParams{OrgID: org, HolderID: &f.Holder, After: after, PageSize: size})
	default:
		rows, err = q.ListDevices(ctx, devicesdb.ListDevicesParams{OrgID: org, After: after, PageSize: size})
	}
	if err != nil {
		return nil, err
	}
	return withIdentifiers(ctx, u, q, rows)
}

// DeviceChange is a change of a device's label, site and holder: each field that is not nil is the new value. An empty site or
// the zero holder takes the value away.
type DeviceChange struct {
	Name   *string
	Site   *string
	Holder *uuid.UUID
	// AddIdentifiers are identifiers the device gains; an identifier another device holds refuses the change with *Held.
	AddIdentifiers []Identifier
}

// diffDevice checks a change against a device and returns the new values of the row and the entry of each change.
func diffDevice(row devicesdb.DevicesDevice, c DeviceChange) (devicesdb.UpdateDeviceParams, []entry.Entry, error) {
	next := devicesdb.UpdateDeviceParams{OrgID: row.OrgID, ID: row.ID, Version: row.Version, Name: row.Name, Site: row.Site, HolderID: row.HolderID}
	var entries []entry.Entry
	if c.Name != nil && *c.Name != row.Name {
		if err := checkName("name", *c.Name); err != nil {
			return next, nil, err
		}
		next.Name = *c.Name
		entries = append(entries, changed("name", row.Name, *c.Name))
	}
	if c.Site != nil && *c.Site != deref(row.Site) {
		next.Site = nil
		if *c.Site != "" {
			if err := checkName("site", *c.Site); err != nil {
				return next, nil, err
			}
			next.Site = c.Site
		}
		entries = append(entries, changed("site", deref(row.Site), *c.Site))
	}
	if c.Holder != nil && *c.Holder != derefID(row.HolderID) {
		next.HolderID = ref(*c.Holder)
		entries = append(entries, changed("holder", derefID(row.HolderID).String(), c.Holder.String()))
	}
	return next, entries, nil
}

// UpdateDevice changes a device of the unit's Organization, made against version, and records each change as an entry of its
// own. A change to the values the device has changes nothing and records nothing. A retired device cannot be changed.
func (r *Records) UpdateDevice(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, c DeviceChange) (Device, error) {
	q, org := devicesdb.New(u.Tx()), u.Organization()
	row, err := lockDevice(ctx, q, org, id, version)
	if err != nil {
		return Device{}, err
	}
	if State(row.State) == Retired {
		return Device{}, refuse(ErrRetired, "a retired device cannot be changed")
	}
	next, entries, err := diffDevice(row, c)
	if err != nil {
		return Device{}, err
	}
	if len(entries) == 0 && len(c.AddIdentifiers) == 0 {
		return r.GetDevice(ctx, u, id)
	}
	if err = r.gainIdentifiers(ctx, u, q, id, c.AddIdentifiers); err != nil {
		return Device{}, err
	}
	if _, err = q.UpdateDevice(ctx, next); err != nil {
		return Device{}, notFound(err)
	}
	for _, e := range entries {
		e.Target = target(TargetDevice, id)
		if err = u.Record(ctx, e); err != nil {
			return Device{}, err
		}
	}
	return r.GetDevice(ctx, u, id)
}

// gainIdentifiers adds identifiers to a device, refusing one another device holds and a device that would hold too many.
func (r *Records) gainIdentifiers(ctx context.Context, u *work.Unit, q *devicesdb.Queries, device uuid.UUID, add []Identifier) error {
	for _, i := range add {
		if err := heldBy(ctx, u, q, i); err != nil {
			return err
		}
	}
	have, err := q.IdentifiersOf(ctx, devicesdb.IdentifiersOfParams{OrgID: u.Organization(), DeviceIds: []uuid.UUID{device}})
	if err != nil {
		return err
	}
	if len(have)+len(add) > maxIdentifiers {
		return refuse(ErrInvalid, "a device has at most %d identifiers", maxIdentifiers)
	}
	for _, i := range add {
		if _, err = r.addIdentifier(ctx, u, q, device, i); err != nil {
			return taken(err, "an identifier is given twice or another device holds it")
		}
	}
	return nil
}

func changed(field, from, to string) entry.Entry {
	return entry.Entry{Kind: KindDeviceChanged, Facts: map[string]any{"field": field, "from": from, "to": to}}
}

// changeFacts is the facts of an entry about a change of one field. A description or a rule is a long text, and an entry holds at
// most 256 bytes of a text, so for those the entry holds the SHA-256 of the text before and after; the record shows it as it is now.
func changeFacts(field, from, to string) map[string]any {
	if field == "description" || field == "expression" {
		return map[string]any{"field": field, "from_checksum": checksum(from), "to_checksum": checksum(to)}
	}
	return map[string]any{"field": field, "from": from, "to": to}
}

func checksum(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func derefID(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.Nil
	}
	return *id
}

// lockDevice locks a device at the version a change was made against.
func lockDevice(ctx context.Context, q *devicesdb.Queries, org, id uuid.UUID, version int64) (devicesdb.DevicesDevice, error) {
	row, err := q.LockDevice(ctx, devicesdb.LockDeviceParams{OrgID: org, ID: id})
	switch {
	case err != nil:
		return row, notFound(err)
	case row.Version != version:
		return row, ErrVersion
	}
	return row, nil
}

// StateChange is a change of the enrollment state of a device.
type StateChange struct {
	To State
	// Channel says how the device was reached when the change was made: the agent or a protocol, where there is one.
	Channel string
	// Reason says why; a loss and a retirement need one.
	Reason string
}

// ChangeState moves a device of the unit's Organization to another state, made against version, when the state machine has that
// step, and writes the history row and the entry in the same unit. Which callers may take which step is the caller's rule: the
// API lets a person report a device lost or found and retire it, and leaves the other steps to the device server.
func (*Records) ChangeState(ctx context.Context, u *work.Unit, id uuid.UUID, version int64, c StateChange) (Device, error) {
	q, org := devicesdb.New(u.Tx()), u.Organization()
	row, err := lockDevice(ctx, q, org, id, version)
	if err != nil {
		return Device{}, err
	}
	from := State(row.State)
	if !c.To.valid() || !CanChange(from, c.To) {
		return Device{}, refuse(ErrTransition, "a device that is %s cannot become %s", from, c.To)
	}
	if needsReason(c.To) && strings.TrimSpace(c.Reason) == "" {
		return Device{}, refuse(ErrInvalid, "say why the device is %s", c.To)
	}
	if err = checkBytes("reason", c.Reason, reasonBound); err != nil {
		return Device{}, err
	}
	if c.Channel != "" && !wordPattern.MatchString(c.Channel) {
		return Device{}, refuse(ErrInvalid, "the channel is a lower-case word")
	}
	moved, err := q.SetDeviceState(ctx, devicesdb.SetDeviceStateParams{OrgID: org, ID: id, Version: version, State: string(c.To)})
	if err != nil {
		return Device{}, notFound(err)
	}
	if err = history(ctx, u, q, id, &from, c.To, c.Channel, c.Reason); err != nil {
		return Device{}, err
	}
	err = u.Record(ctx, entry.Entry{Kind: KindDeviceStateChanged, Target: target(TargetDevice, id), Facts: map[string]any{
		"from": string(from), "to": string(c.To), "channel": c.Channel, "reason": c.Reason,
	}})
	if err != nil {
		return Device{}, err
	}
	d := deviceOf(moved)
	ids, err := q.IdentifiersOf(ctx, devicesdb.IdentifiersOfParams{OrgID: org, DeviceIds: []uuid.UUID{id}})
	for _, i := range ids {
		d.Identifiers = append(d.Identifiers, Identifier{Scheme: i.Scheme, Value: i.Value})
	}
	return d, err
}

// HistoryRow is one change of the enrollment state of a device.
type HistoryRow struct {
	ID        uuid.UUID
	From      State
	To        State
	Channel   string
	Reason    string
	ActorKind string
	Actor     uuid.UUID
	At        time.Time
}

// History reads a page of the history of a device of the unit's Organization, oldest first, after the id after.
func (*Records) History(ctx context.Context, u *work.Unit, device, after uuid.UUID, size int32) ([]HistoryRow, error) {
	q, org := devicesdb.New(u.Tx()), u.Organization()
	if _, err := q.GetDevice(ctx, devicesdb.GetDeviceParams{OrgID: org, ID: device}); err != nil {
		return nil, notFound(err)
	}
	rows, err := q.ListHistory(ctx, devicesdb.ListHistoryParams{OrgID: org, DeviceID: device, After: after, PageSize: size})
	out := make([]HistoryRow, 0, len(rows))
	for _, r := range rows {
		h := HistoryRow{ID: r.ID, To: State(r.ToState), ActorKind: r.ActorKind, Actor: derefID(r.ActorID), At: r.CreatedAt, Channel: deref(r.Channel), Reason: deref(r.Reason)}
		if r.FromState != nil {
			h.From = State(*r.FromState)
		}
		out = append(out, h)
	}
	return out, err
}

// normalizeIdentifier gives an identifier the form the tables compare: one value for one identifier whatever its case or
// separators, for the schemes the module knows. A scheme it does not know keeps its value as given, after the checks every
// value passes.
func normalizeIdentifier(scheme, value string) (string, string, error) {
	if !wordPattern.MatchString(scheme) {
		return "", "", refuse(ErrInvalid, "the identifier scheme is a lower-case word")
	}
	value = strings.TrimSpace(value)
	if value == "" || len(value) > identifierBound {
		return "", "", refuse(ErrInvalid, "an identifier has between 1 and %d characters", identifierBound)
	}
	for _, r := range value {
		if r <= 0x20 || r >= 0x7f {
			return "", "", refuse(ErrInvalid, "an identifier is printable ASCII with no space")
		}
	}
	switch scheme {
	case "serial", "hardware-uuid", "imei", "meid":
		value = strings.ToUpper(value)
	case "machine-id":
		value = strings.ToLower(value)
	case "mac":
		value = strings.ToLower(strings.NewReplacer(":", "", "-", "", ".", "").Replace(value))
		if len(value) != 12 || strings.Trim(value, "0123456789abcdef") != "" {
			return "", "", refuse(ErrInvalid, "a mac address is twelve hexadecimal digits")
		}
	}
	return scheme, value, nil
}

// field is a field of a record a change may set: its name, its value now, the new value when the change gives one, the check the
// new value passes, and what sets it in the row to write.
type field struct {
	name  string
	cur   string
	to    *string
	check func(string) error
	set   func(string)
}

// applyFields checks each field a change gives a new value, sets it, and returns the entry of each change, of the kind given. A
// field left out, or given the value it has, changes nothing.
func applyFields(kind entry.Kind, fields []field) ([]entry.Entry, error) {
	var entries []entry.Entry
	for _, f := range fields {
		if f.to == nil || *f.to == f.cur {
			continue
		}
		if err := f.check(*f.to); err != nil {
			return nil, err
		}
		f.set(*f.to)
		entries = append(entries, entry.Entry{Kind: kind, Facts: changeFacts(f.name, f.cur, *f.to)})
	}
	return entries, nil
}

// recordAll records the entries of a change, each about the record named.
func recordAll(ctx context.Context, u *work.Unit, kind string, id uuid.UUID, entries []entry.Entry) error {
	for _, e := range entries {
		e.Target = target(kind, id)
		if err := u.Record(ctx, e); err != nil {
			return err
		}
	}
	return nil
}

func nameCheck(s string) error        { return checkName("name", s) }
func descriptionCheck(s string) error { return checkLength("description", s, descriptionBound) }

// update runs the steps every change of a record of a profile or a target shares: lock it live at the version read, plan the change
// against the row (what writes it and the entry of each change), and when there is a change write it and record it. A change that
// changes nothing returns the row as it is.
func update[Row, Rec any](ctx context.Context, u *work.Unit, kind string, id uuid.UUID, lock func() (Row, error), show func(Row) Rec,
	plan func(Row) (func() (Row, error), []entry.Entry, error)) (Rec, error) {
	var zero Rec
	row, err := lock()
	if err != nil {
		return zero, err
	}
	write, entries, err := plan(row)
	if err != nil {
		return zero, err
	}
	if len(entries) == 0 {
		return show(row), nil
	}
	written, err := write()
	if err != nil {
		return zero, taken(notFound(err), "another live record has that name")
	}
	return show(written), recordAll(ctx, u, kind, id, entries)
}

// retirement is what a retirement of a profile or a target needs: how to lock it live at the version read, how to count the live
// records that name it (up to one), what to say when one does, how to write the retirement, and the kind of the entry.
type retirement[Row any] struct {
	lock  func() (Row, error)
	used  func() (int64, error)
	inUse string
	write func() (Row, error)
	kind  entry.Kind
}

// retire runs the steps every retirement of a profile or a target shares: lock it live at the version read, refuse it while a live
// record names it, write the retirement and record it with the name the record had.
func retire[Row, Rec any](ctx context.Context, u *work.Unit, kind string, id uuid.UUID, r retirement[Row], name func(Row) string, show func(Row) Rec) (Rec, error) {
	var zero Rec
	row, err := r.lock()
	if err != nil {
		return zero, err
	}
	n, err := r.used()
	if err = unused(n, err, r.inUse); err != nil {
		return zero, err
	}
	done, err := r.write()
	if err != nil {
		return zero, notFound(err)
	}
	e := entry.Entry{Kind: r.kind, Target: target(kind, id), Facts: map[string]any{"name": name(row)}}
	return show(done), u.Record(ctx, e)
}

// bind is a call of a query with its values, ready to be made.
func bind[P, R any](ctx context.Context, query func(context.Context, P) (R, error), p P) func() (R, error) {
	return func() (R, error) { return query(ctx, p) }
}

// locked is the lock of a live record at the version a change was made against, ready to be taken.
func locked[Row any](ctx context.Context, q *devicesdb.Queries, org, id uuid.UUID, version int64,
	lock func(context.Context, *devicesdb.Queries, uuid.UUID, uuid.UUID, int64) (Row, error)) func() (Row, error) {
	return func() (Row, error) { return lock(ctx, q, org, id, version) }
}

// namedFields are the fields a profile and a target share: their name, which sets the key it is unique by, and their description.
func namedFields(name, description string, c ProfileChange, setName func(name string, key []byte), setDescription func(string)) []field {
	return []field{
		{"name", name, c.Name, nameCheck, func(s string) { setName(s, nameKey(s)) }},
		{"description", description, c.Description, descriptionCheck, setDescription},
	}
}
