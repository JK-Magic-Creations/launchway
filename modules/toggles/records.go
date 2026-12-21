package toggles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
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
	// ErrNoProject means the id is not a Project of the Organization.
	ErrNoProject = errors.New("toggles: no such Project")
	// ErrProjectFrozen means the Project, or one above it, is archived and takes no new toggle.
	ErrProjectFrozen = errors.New("toggles: the Project is archived")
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
	// ErrNotProtected means the protected route was asked for an environment that is not production-like: the ordinary route changes it.
	ErrNotProtected = errors.New("toggles: the environment is not production-like")
	// ErrArchiveOn means the toggle is on in a production-like environment, or is named as a prerequisite there by a live toggle, and is
	// not archived until a decision turns it off.
	ErrArchiveOn = errors.New("toggles: the toggle is on, or is a prerequisite, in a production-like environment")
	// ErrSegments means a rule names a segment, which this version of the module does not keep.
	ErrSegments = errors.New("toggles: segments are not kept yet")
	// ErrNoLookup means the module was given no way to ask the delivery module.
	ErrNoLookup = errors.New("toggles: there is no way to ask the delivery module")
)

// Toggle is a toggle as the module shows it.
type Toggle struct {
	ID            uuid.UUID
	Project       uuid.UUID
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
	Toggle        Toggle
	EnvironmentID uuid.UUID
	Environment   string
	eval.State
	Version        int64
	Stored         bool
	UpdatedAt      time.Time
	ProductionLike bool
	rowID          uuid.UUID // the id of the stored row, which the sealed body is bound to; zero for a state that is not stored
}

// finder is how the module asks the delivery module about an environment (module.Lookups), by name and by id.
type finder interface {
	FindByKey(ctx context.Context, u *work.Unit, kind, key string) (module.Found, bool, error)
	Find(ctx context.Context, u *work.Unit, kind string, id uuid.UUID) (module.Found, bool, error)
}

// Records are the module's reads and writes.
type Records struct {
	settings *module.Settings
	places   *projects.Units
	sealer   sealing
	envs     finder
}

// NewRecords makes the records over the module's settings, the register of Projects and the key service for the sealed state.
func NewRecords(settings *module.Settings, places *projects.Units, seal sealing) *Records {
	return &Records{settings: settings, places: places, sealer: seal}
}

// WithEnvironments gives the records the way to ask the delivery module about an environment.
func (r *Records) WithEnvironments(f finder) *Records {
	r.envs = f
	return r
}

// sealing is what the records use of the key service (Kit.Sealer): to seal the body of a state into its column and open it again.
type sealing interface {
	SealIn(ctx context.Context, u *work.Unit, table, column string, row uuid.UUID, plaintext []byte) ([]byte, error)
	OpenIn(ctx context.Context, u *work.Unit, table, column string, row uuid.UUID, stored []byte) ([]byte, error)
}

// Refusal is a refusal with its class (the error the callers test with errors.Is) and the sentence a person reads.
type Refusal struct {
	Reason error
	Detail string
	cause  error
}

func (r *Refusal) Error() string { return r.Reason.Error() + ": " + r.Detail }

// Unwrap gives the class, and the error that caused the refusal when there is one.
func (r *Refusal) Unwrap() []error {
	if r.cause == nil {
		return []error{r.Reason}
	}
	return []error{r.Reason, r.cause}
}

func refuse(reason error, detail string) error { return &Refusal{Reason: reason, Detail: detail} }

// detailOf is the sentence a refusal carries, or none for an error that carries none.
func detailOf(err error) string {
	if r := (*Refusal)(nil); errors.As(err, &r) {
		return r.Detail
	}
	return ""
}

// invalid is the refusal of a definition the evaluator's rules or a bound refuse; the evaluator's own message is the sentence.
func invalid(err error) error { return &Refusal{Reason: ErrInvalid, Detail: err.Error(), cause: err} }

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
	return Toggle{ID: row.ID, Project: row.ProjectID, Key: row.Key, Description: row.Description, Type: eval.ValueType(row.ValueType), Kind: eval.Kind(row.Kind), Salt: row.Salt,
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

// quotaKind is the kind of the lock row the creations of toggles take.
const quotaKind = "toggles"

// lockQuota makes the lock row of the limit of toggles when it is missing and locks it until the transaction ends, so that creations
// that race count one after the other.
func lockQuota(ctx context.Context, q *togglesdb.Queries, org uuid.UUID) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if _, err = q.EnsureQuotaLock(ctx, togglesdb.EnsureQuotaLockParams{OrgID: org, ID: id, Kind: quotaKind}); err != nil {
		return err
	}
	_, err = q.LockQuota(ctx, togglesdb.LockQuotaParams{OrgID: org, Kind: quotaKind})
	return err
}

// project holds the Project to be one of the Organization that takes a new toggle.
func (r *Records) project(ctx context.Context, u *work.Unit, id uuid.UUID) error {
	p, err := r.places.ProjectIn(ctx, u, id)
	switch {
	case errors.Is(err, projects.ErrNotFound):
		return ErrNoProject
	case err != nil:
		return err
	case p.Frozen:
		return ErrProjectFrozen
	}
	return nil
}

// Create makes a toggle in a Project of the unit's Organization and records it. The Organization holds a limited number of toggles, in
// all its Projects together, counted under a lock so that creations that race cannot pass it.
func (r *Records) Create(ctx context.Context, u *work.Unit, project uuid.UUID, in NewToggle) (Toggle, error) {
	if err := checkNew(in); err != nil {
		return Toggle{}, invalid(err)
	}
	if err := r.project(ctx, u, project); err != nil {
		return Toggle{}, err
	}
	q := togglesdb.New(u.Tx())
	most, err := r.settings.Int(ctx, u, SettingMaxToggles)
	if err != nil {
		return Toggle{}, err
	}
	if err = lockQuota(ctx, q, u.Organization()); err != nil {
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
	row, err := q.InsertToggle(ctx, togglesdb.InsertToggleParams{OrgID: u.Organization(), ID: id, ProjectID: project, Key: in.Key, Description: in.Description, ValueType: string(in.Type),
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
	return t, u.Record(ctx, entry.Entry{Kind: KindToggleCreated, Target: target(id), Facts: map[string]any{"key": t.Key, "project": t.Project.String(), "type": string(t.Type), "toggle_kind": string(t.Kind)}})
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

// Get reads the toggle of the Project with the key.
func (*Records) Get(ctx context.Context, u *work.Unit, project uuid.UUID, key string) (Toggle, error) {
	row, err := togglesdb.New(u.Tx()).GetToggleByKey(ctx, togglesdb.GetToggleByKeyParams{OrgID: u.Organization(), ProjectID: project, Key: key})
	if tenancy.IsNoRows(err) {
		return Toggle{}, ErrNotFound
	}
	if err != nil {
		return Toggle{}, err
	}
	return toggleOf(row)
}

// List reads a page of the toggles of one Project in the order of their keys, after the key after, with the archived ones when asked.
func (*Records) List(ctx context.Context, u *work.Unit, project uuid.UUID, after string, withArchived bool, size int32) ([]Toggle, error) {
	rows, err := togglesdb.New(u.Tx()).ListProjectToggles(ctx, togglesdb.ListProjectTogglesParams{OrgID: u.Organization(), ProjectID: project, After: after,
		WithArchived: withArchived, PageSize: size})
	if err != nil {
		return nil, err
	}
	return togglesOf(rows)
}

// ListAll reads a page of the toggles of the Organization across its Projects, in the order of their keys and then of their Projects,
// after the place given, with the archived ones when asked.
func (*Records) ListAll(ctx context.Context, u *work.Unit, afterKey string, afterProject uuid.UUID, withArchived bool, size int32) ([]Toggle, error) {
	rows, err := togglesdb.New(u.Tx()).ListToggles(ctx, togglesdb.ListTogglesParams{OrgID: u.Organization(), AfterKey: afterKey, AfterProject: afterProject,
		WithArchived: withArchived, PageSize: size})
	if err != nil {
		return nil, err
	}
	return togglesOf(rows)
}

func togglesOf(rows []togglesdb.TogglesToggle) ([]Toggle, error) {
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

// lock reads the toggle of the Project with the key and holds it for the rest of the unit; check says whether the version the caller read
// is current.
func lock(ctx context.Context, u *work.Unit, project uuid.UUID, key string, check func(Toggle) error) (Toggle, error) {
	row, err := togglesdb.New(u.Tx()).LockToggleByKey(ctx, togglesdb.LockToggleByKeyParams{OrgID: u.Organization(), ProjectID: project, Key: key})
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
func (*Records) Describe(ctx context.Context, u *work.Unit, project uuid.UUID, key, description string, check func(Toggle) error) (Toggle, error) {
	cur, err := lock(ctx, u, project, key, check)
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

// Archive archives the toggle with the key: it is no longer served (a kill switch answers its safe value) and takes no change of state.
// Archiving an archived toggle is not an error and writes nothing. A toggle that is on in a production-like environment, or that a live
// toggle names as a prerequisite in one, is not archived: archiving would change what production serves with no decision, so the
// person turns it off by the protected route first (a kill switch is turned off by the ordinary one).
func (r *Records) Archive(ctx context.Context, u *work.Unit, project uuid.UUID, key string, check func(Toggle) error) (Toggle, error) {
	cur, err := lock(ctx, u, project, key, check)
	if err != nil {
		return Toggle{}, err
	}
	if cur.Archived {
		return cur, nil
	}
	if err = r.archivable(ctx, u, cur); err != nil {
		return Toggle{}, err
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
	return t, u.Record(ctx, entry.Entry{Kind: kind, Target: target(t.ID), Facts: map[string]any{"key": t.Key, "project": t.Project.String()}})
}

// Remove takes an archived toggle away for good, with its states, and records it.
func (*Records) Remove(ctx context.Context, u *work.Unit, project uuid.UUID, key string, check func(Toggle) error) error {
	cur, err := lock(ctx, u, project, key, check)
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
	return u.Record(ctx, entry.Entry{Kind: KindToggleRemoved, Target: target(cur.ID), Facts: map[string]any{"key": cur.Key, "project": cur.Project.String()}})
}
