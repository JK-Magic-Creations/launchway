package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// VariableStore keeps variables and the audit of their changes (schema 29). It checks what a variable is (names, types,
// values) and what the store alone can know (a name has one type everywhere in an Organization); who may change what,
// and what a lock forbids, are decided above it, by the Service. Every method takes the Scope of the Organization it is
// for: the rows are written in internal/store and cannot be reached without one.
type VariableStore struct {
	rows *store.Variables
	eng  *engine.Engine
	db   *engine.Database // run_variables, which belongs to the run engine and moves with it (stage S2)
	now  func() time.Time
}

// NewVariableStore returns the store of an engine's database.
func NewVariableStore(eng *engine.Engine) *VariableStore {
	return &VariableStore{rows: eng.VariableRows(), eng: eng, db: eng.Database(), now: time.Now}
}

func toVariable(r store.VariableRow) Variable {
	v := Variable{Level: Level(r.Level), Scope: r.Scope, Name: r.Name, Environment: r.Environment, Type: VarType(r.Type), Of: r.Of,
		Value: json.RawMessage(r.Value), Description: r.Description, Version: int(r.Version), CreatedAt: r.CreatedAt, CreatedBy: r.CreatedBy,
		UpdatedAt: r.UpdatedAt, UpdatedBy: r.UpdatedBy}
	if r.Locked {
		v.Lock = &Lock{Reason: r.LockReason, By: r.LockedBy, At: r.LockedAt}
	}
	return v
}

func rowKey(k VarKey) store.VariableKeyRow {
	return store.VariableKeyRow{Level: string(k.Level), Scope: k.Scope, Name: k.Name, Environment: k.Environment}
}

func notFoundVariable(err error, k VarKey) error {
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("%w: variable %s", engine.ErrNotFound, k)
	}
	return err
}

// All returns every variable of the Organization, widest level first, for resolving and for the views.
func (s *VariableStore) All(_ context.Context, sc store.Scope) ([]Variable, error) {
	rows, err := s.rows.All(sc)
	if err != nil {
		return nil, err
	}
	out := make([]Variable, 0, len(rows))
	for _, r := range rows {
		out = append(out, toVariable(r))
	}
	return out, nil
}

// At returns the variables set at one level and scope.
func (s *VariableStore) At(ctx context.Context, sc store.Scope, level Level, scope string) ([]Variable, error) {
	all, err := s.All(ctx, sc)
	if err != nil {
		return nil, err
	}
	out := []Variable{}
	for _, v := range all {
		if v.Level == level && v.Scope == scope {
			out = append(out, v)
		}
	}
	return out, nil
}

// Get returns one variable, or engine.ErrNotFound.
func (s *VariableStore) Get(_ context.Context, sc store.Scope, k VarKey) (*Variable, error) {
	r, err := s.rows.Get(sc, rowKey(k))
	if err != nil {
		return nil, notFoundVariable(err, k)
	}
	v := toVariable(*r)
	return &v, nil
}

// SetInput is what a caller gives to set a variable.
type SetInput struct {
	VarKey
	Type        VarType
	Of          string
	Value       json.RawMessage
	Description string
}

// Set creates the variable or changes its value, type of connection and
// description. A lock it already has stays. The change is audited in the
// same transaction. It reports whether anything changed.
func (s *VariableStore) Set(ctx context.Context, sc store.Scope, actor string, in SetInput) (*Variable, bool, error) {
	if err := CheckKey(in.VarKey); err != nil {
		return nil, false, err
	}
	if len(in.Description) > MaxVariableDescLen || containsLine(in.Description) {
		return nil, false, variableProblem("a description is one line of at most %d characters", MaxVariableDescLen)
	}
	val, err := CheckValue(in.Type, in.Of, in.Value)
	if err != nil {
		return nil, false, err
	}
	in.Value = val
	changed := false
	err = s.rows.Do(sc, func(tx *store.VariableTx) error {
		if err := checkTypeAgrees(tx, in); err != nil {
			return err
		}
		now := s.now().UnixMilli()
		row := store.VariableRow{Level: string(in.Level), Scope: in.Scope, Name: in.Name, Environment: in.Environment, Type: string(in.Type), Of: in.Of,
			Value: string(in.Value), Description: in.Description}
		oldRow, err := tx.Get(rowKey(in.VarKey))
		switch {
		case errors.Is(err, store.ErrNotFound):
			if err := tx.Insert(row, now, actor); err != nil {
				return err
			}
			changed = true
			return s.audit(tx, actor, in.VarKey, "set", "", DisplayValue(in.Type, in.Value), in.Description, now)
		case err != nil:
			return err
		}
		old := toVariable(*oldRow)
		if old.Type == in.Type && old.Of == in.Of && string(old.Value) == string(in.Value) && old.Description == in.Description {
			return nil
		}
		if err := tx.UpdateValue(row, now, actor); err != nil {
			return err
		}
		changed = true
		return s.audit(tx, actor, in.VarKey, "set", DisplayValue(old.Type, old.Value), DisplayValue(in.Type, in.Value), in.Description, now)
	})
	if err != nil {
		return nil, false, err
	}
	v, err := s.Get(ctx, sc, in.VarKey)
	return v, changed, err
}

func containsLine(s string) bool {
	for _, r := range s {
		if r == '\n' || r == '\r' {
			return true
		}
	}
	return false
}

// checkTypeAgrees refuses a type or connection kind that differs from what
// the same name has anywhere else in the Organization: the first level to
// set a name fixes its type.
func checkTypeAgrees(tx *store.VariableTx, in SetInput) error {
	rows, err := tx.SameName(in.Name)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if Level(r.Level) == in.Level && r.Scope == in.Scope && r.Environment == in.Environment {
			continue // the variable itself may change its own type
		}
		if VarType(r.Type) != in.Type || r.Of != in.Of {
			where := r.Level
			if r.Scope != "" && Level(r.Level) != LevelOrganization {
				where += " " + r.Scope
			}
			was := r.Type
			if r.Of != "" {
				was += " of " + r.Of
			}
			return variableProblem("%s is %s (set at %s); a variable keeps one type everywhere", in.Name, was, where)
		}
	}
	return nil
}

// Delete removes a variable, audited. It does not check who uses it: the
// Service lists the projects that would be affected first.
func (s *VariableStore) Delete(_ context.Context, sc store.Scope, actor string, k VarKey) error {
	return s.rows.Do(sc, func(tx *store.VariableTx) error {
		r, err := tx.Get(rowKey(k))
		if err != nil {
			return notFoundVariable(err, k)
		}
		old := toVariable(*r)
		if err := tx.Delete(rowKey(k)); err != nil {
			return err
		}
		return s.audit(tx, actor, k, "delete", DisplayValue(old.Type, old.Value), "", "", s.now().UnixMilli())
	})
}

// SetLock locks the variable: nobody below its level may change what it
// stands for. A reason is required, because it is shown wherever the lock
// bites.
func (s *VariableStore) SetLock(ctx context.Context, sc store.Scope, actor string, k VarKey, reason string) (*Variable, error) {
	if reason == "" || len(reason) > MaxLockReasonLen || containsLine(reason) {
		return nil, variableProblem("a lock needs a reason of one line, at most %d characters: it is shown to everyone it stops", MaxLockReasonLen)
	}
	return s.lock(ctx, sc, actor, k, true, reason)
}

// ClearLock removes the lock.
func (s *VariableStore) ClearLock(ctx context.Context, sc store.Scope, actor string, k VarKey) (*Variable, error) {
	return s.lock(ctx, sc, actor, k, false, "")
}

func (s *VariableStore) lock(ctx context.Context, sc store.Scope, actor string, k VarKey, on bool, reason string) (*Variable, error) {
	err := s.rows.Do(sc, func(tx *store.VariableTx) error {
		r, err := tx.Get(rowKey(k))
		if err != nil {
			return notFoundVariable(err, k)
		}
		old := toVariable(*r)
		now := s.now().UnixMilli()
		action, who, at := "unlock", "", int64(0)
		if on {
			action, who, at = "lock", actor, now
		}
		if (old.Lock != nil) == on && (!on || old.Lock.Reason == reason) {
			return nil // nothing to change
		}
		if err := tx.SetLockState(rowKey(k), on, reason, who, at, now, actor); err != nil {
			return err
		}
		return s.audit(tx, actor, k, action, "", "", reason, now)
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, sc, k)
}

// audit records a change. Values are recorded as people read them: a secret
// variable as its reference. The secret it points at is never read.
func (s *VariableStore) audit(tx *store.VariableTx, actor string, k VarKey, action, old, nu, detail string, at int64) error {
	return tx.Audit(store.VariableChangeRow{At: at, Actor: actor, Level: string(k.Level), Scope: k.Scope, Name: k.Name, Environment: k.Environment,
		Action: action, Old: clip(old, 500), New: clip(nu, 500), Detail: clip(detail, 300)})
}

// Changes returns the audit of variables, newest first; a name narrows it.
func (s *VariableStore) Changes(_ context.Context, sc store.Scope, name string, limit int) ([]VariableChange, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.rows.Changes(sc, name, limit)
	if err != nil {
		return nil, err
	}
	out := make([]VariableChange, 0, len(rows))
	for _, c := range rows {
		out = append(out, VariableChange{ID: c.ID, At: c.At, Actor: c.Actor, Level: Level(c.Level), Scope: c.Scope, Name: c.Name,
			Environment: c.Environment, Action: c.Action, Old: c.Old, New: c.New, Detail: c.Detail})
	}
	return out, nil
}
