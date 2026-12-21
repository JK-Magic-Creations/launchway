package toggles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles/eval"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles/togglesdb"
)

var (
	// ErrNotFound means there is no such toggle in the Organization.
	ErrNotFound = errors.New("toggles: no such toggle")
	// ErrNoEnvironment means the name is not an environment of the Organization.
	ErrNoEnvironment = errors.New("toggles: no such environment")
	// ErrTaken means a toggle has the key already.
	ErrTaken = errors.New("toggles: a toggle has that key already")
	// ErrLimit means the Organization holds its limit of toggles.
	ErrLimit = errors.New("toggles: the Organization holds its limit of toggles")
	// ErrInvalid is the class of a refusal of what was asked: the text names the rule.
	ErrInvalid = errors.New("toggles: the request is not valid")
	// ErrVersion means the toggle or state changed since the version the caller read.
	ErrVersion = errors.New("toggles: the version is not the current one")
	// ErrArchived means the toggle is archived and takes no change of state.
	ErrArchived = errors.New("toggles: the toggle is archived")
	// ErrNotArchived means a toggle that is not archived cannot be removed.
	ErrNotArchived = errors.New("toggles: the toggle is not archived")
	// ErrEnvironmentArchived means the environment is archived and takes no change of state.
	ErrEnvironmentArchived = errors.New("toggles: the environment is archived")
	// ErrProtected means the change is in a production-like environment and was not made by the protected route.
	ErrProtected = errors.New("toggles: a production-like environment is changed by the protected route")
	// ErrSegments means a rule names a segment, which this version of the module does not keep.
	ErrSegments = errors.New("toggles: segments are not kept yet")
	// ErrNoLookup means the module was given no way to ask the delivery module.
	ErrNoLookup = errors.New("toggles: there is no way to ask the delivery module")
)

// Toggle is a toggle as the module shows it.
type Toggle struct {
	ID            uuid.UUID
	Key           string
	Description   string
	Type          eval.ValueType
	Kind          eval.Kind
	Salt          string
	SafeValue     any
	Archived      bool
	Version       int64
	CreatedByKind entry.ActorKind
	CreatedBy     uuid.UUID
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// NewToggle is what a toggle is made with.
type NewToggle struct {
	Key         string
	Description string
	Type        eval.ValueType
	Kind        eval.Kind
	SafeValue   any
}

// State is the state of a toggle in an environment. A toggle with no stored state in an environment is off, with Stored false and Version 0.
type State struct {
	Toggle      Toggle
	Environment string
	eval.State
	Version        int64
	Stored         bool
	UpdatedAt      time.Time
	ProductionLike bool
}

// finder is how the module asks the delivery module about an environment (module.Lookups).
type finder interface {
	FindByKey(ctx context.Context, u *work.Unit, kind, key string) (module.Found, bool, error)
}

// Records are the module's reads and writes.
type Records struct {
	settings *module.Settings
	envs     finder
}

// NewRecords makes the records over the module's settings.
func NewRecords(settings *module.Settings) *Records { return &Records{settings: settings} }

// WithEnvironments gives the records the way to ask the delivery module about an environment.
func (r *Records) WithEnvironments(f finder) *Records {
	r.envs = f
	return r
}

func invalid(err error) error { return fmt.Errorf("%w: %w", ErrInvalid, err) }

func decode(raw []byte) (any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return v, nil
}

func toggleOf(row togglesdb.TogglesToggle) (Toggle, error) {
	safe, err := decode(row.SafeValue)
	if err != nil {
		return Toggle{}, err
	}
	return Toggle{ID: row.ID, Key: row.Key, Description: row.Description, Type: eval.ValueType(row.ValueType), Kind: eval.Kind(row.Kind), Salt: row.Salt,
		SafeValue: safe, Archived: row.IsArchived, Version: row.Version, CreatedByKind: entry.ActorKind(row.CreatedByKind), CreatedBy: row.CreatedBy,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}, nil
}

// restingState is the state of a toggle in an environment before anyone has set it: off, serving the safe value of a kill switch and
// otherwise false.
func restingState(t Toggle) eval.State {
	var v any = false
	if t.Kind == eval.KindKill {
		v = t.SafeValue
	}
	return eval.State{OffValue: v, Fallthrough: eval.Serve{Value: v}}
}

func (t Toggle) flag(s eval.State) eval.Flag {
	return eval.Flag{Key: t.Key, Type: t.Type, Kind: t.Kind, Salt: t.Salt, SafeValue: t.SafeValue, State: s}
}

func target(id uuid.UUID) entry.Ref { return entry.Ref{Kind: TargetToggle, ID: id} }

// Create makes a toggle in the unit's Organization and records it. The Organization holds a limited number of toggles.
func (r *Records) Create(ctx context.Context, u *work.Unit, in NewToggle) (Toggle, error) {
	if err := checkNew(in); err != nil {
		return Toggle{}, invalid(err)
	}
	q := togglesdb.New(u.Tx())
	most, err := r.settings.Int(ctx, u, SettingMaxToggles)
	if err != nil {
		return Toggle{}, err
	}
	n, err := q.CountToggles(ctx, u.Organization())
	if err != nil {
		return Toggle{}, err
	}
	if n >= most {
		return Toggle{}, fmt.Errorf("%w: this Organization holds its limit of %d toggles", ErrLimit, most)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Toggle{}, err
	}
	salt, err := uuid.NewRandom()
	if err != nil {
		return Toggle{}, err
	}
	var safe []byte
	if in.Kind == eval.KindKill {
		if safe, err = json.Marshal(in.SafeValue); err != nil {
			return Toggle{}, invalid(err)
		}
	}
	by := u.Actor()
	row, err := q.InsertToggle(ctx, togglesdb.InsertToggleParams{OrgID: u.Organization(), ID: id, Key: in.Key, Description: in.Description, ValueType: string(in.Type),
		Kind: string(in.Kind), Salt: salt.String(), SafeValue: safe, CreatedByKind: string(by.Kind), CreatedBy: by.Ref, Now: u.Now()})
	if tenancy.IsDuplicate(err) {
		return Toggle{}, ErrTaken
	}
	if err != nil {
		return Toggle{}, err
	}
	t, err := toggleOf(row)
	if err != nil {
		return Toggle{}, err
	}
	return t, u.Record(ctx, entry.Entry{Kind: KindToggleCreated, Target: target(id), Facts: map[string]any{"key": t.Key, "type": string(t.Type), "toggle_kind": string(t.Kind)}})
}

// checkNew holds a new toggle to the evaluator's rules: its key, its type and kind, its description and, for a kill switch, its safe value.
func checkNew(in NewToggle) error {
	if err := eval.CheckKey(in.Key); err != nil {
		return err
	}
	if in.Type != eval.Boolean {
		return errors.New("type is boolean: the contract has no way yet to say a value of another type")
	}
	if !in.Kind.Valid() {
		return errors.New("kind is release, kill, experiment, operational or permission")
	}
	if len(in.Description) > eval.MaxDescriptionBytes {
		return fmt.Errorf("a description is at most %d bytes", eval.MaxDescriptionBytes)
	}
	t := Toggle{Key: in.Key, Type: in.Type, Kind: in.Kind, Salt: "x", SafeValue: in.SafeValue}
	if in.Kind != eval.KindKill && in.SafeValue != nil {
		return errors.New("only a kill switch has a safe value")
	}
	f := t.flag(restingState(t))
	return eval.CheckFlag(&f)
}

// Get reads the toggle with the key.
func (*Records) Get(ctx context.Context, u *work.Unit, key string) (Toggle, error) {
	row, err := togglesdb.New(u.Tx()).GetToggleByKey(ctx, togglesdb.GetToggleByKeyParams{OrgID: u.Organization(), Key: key})
	if tenancy.IsNoRows(err) {
		return Toggle{}, ErrNotFound
	}
	if err != nil {
		return Toggle{}, err
	}
	return toggleOf(row)
}

// List reads a page of the toggles in the order of their keys, after the key after, with the archived ones when asked.
func (*Records) List(ctx context.Context, u *work.Unit, after string, withArchived bool, size int32) ([]Toggle, error) {
	rows, err := togglesdb.New(u.Tx()).ListToggles(ctx, togglesdb.ListTogglesParams{OrgID: u.Organization(), After: after, WithArchived: withArchived, PageSize: size})
	if err != nil {
		return nil, err
	}
	out := make([]Toggle, 0, len(rows))
	for _, row := range rows {
		t, err := toggleOf(row)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// lock reads the toggle with the key and holds it for the rest of the unit; check says whether the version the caller read is current.
func lock(ctx context.Context, u *work.Unit, key string, check func(Toggle) error) (Toggle, error) {
	row, err := togglesdb.New(u.Tx()).LockToggleByKey(ctx, togglesdb.LockToggleByKeyParams{OrgID: u.Organization(), Key: key})
	if tenancy.IsNoRows(err) {
		return Toggle{}, ErrNotFound
	}
	if err != nil {
		return Toggle{}, err
	}
	t, err := toggleOf(row)
	if err != nil {
		return Toggle{}, err
	}
	return t, check(t)
}

// Describe changes the description of the toggle with the key and records it. A change that changes nothing writes nothing.
func (*Records) Describe(ctx context.Context, u *work.Unit, key, description string, check func(Toggle) error) (Toggle, error) {
	cur, err := lock(ctx, u, key, check)
	if err != nil {
		return Toggle{}, err
	}
	if len(description) > eval.MaxDescriptionBytes {
		return Toggle{}, invalid(fmt.Errorf("a description is at most %d bytes", eval.MaxDescriptionBytes))
	}
	if description == cur.Description {
		return cur, nil
	}
	return write(ctx, u, cur, description, cur.Archived, KindToggleChanged)
}

// Archive archives the toggle with the key: it is no longer served and takes no change of state. Archiving an archived toggle is not an
// error and writes nothing.
func (*Records) Archive(ctx context.Context, u *work.Unit, key string, check func(Toggle) error) (Toggle, error) {
	cur, err := lock(ctx, u, key, check)
	if err != nil {
		return Toggle{}, err
	}
	if cur.Archived {
		return cur, nil
	}
	return write(ctx, u, cur, cur.Description, true, KindToggleArchived)
}

func write(ctx context.Context, u *work.Unit, cur Toggle, description string, archived bool, kind entry.Kind) (Toggle, error) {
	row, err := togglesdb.New(u.Tx()).UpdateToggle(ctx, togglesdb.UpdateToggleParams{OrgID: u.Organization(), ID: cur.ID, Version: cur.Version,
		Description: description, IsArchived: archived, Now: u.Now()})
	if tenancy.IsNoRows(err) {
		return Toggle{}, ErrVersion
	}
	if err != nil {
		return Toggle{}, err
	}
	t, err := toggleOf(row)
	if err != nil {
		return Toggle{}, err
	}
	return t, u.Record(ctx, entry.Entry{Kind: kind, Target: target(t.ID), Facts: map[string]any{"key": t.Key}})
}

// Remove takes an archived toggle away for good, with its states, and records it.
func (*Records) Remove(ctx context.Context, u *work.Unit, key string, check func(Toggle) error) error {
	cur, err := lock(ctx, u, key, check)
	if err != nil {
		return err
	}
	if !cur.Archived {
		return ErrNotArchived
	}
	q := togglesdb.New(u.Tx())
	if _, err = q.DeleteStatesOfToggle(ctx, togglesdb.DeleteStatesOfToggleParams{OrgID: u.Organization(), ToggleID: cur.ID}); err != nil {
		return err
	}
	if _, err = q.DeleteToggle(ctx, togglesdb.DeleteToggleParams{OrgID: u.Organization(), ID: cur.ID}); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindToggleRemoved, Target: target(cur.ID), Facts: map[string]any{"key": cur.Key}})
}
