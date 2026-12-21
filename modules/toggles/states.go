package toggles

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles/eval"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles/togglesdb"
)

// environment is what the delivery module says of an environment: its name as it keeps it, and what its tier means.
type environment struct {
	Name           string
	ProductionLike bool
	Archived       bool
}

// environmentOf asks the delivery module for the environment with the name, in the unit of the caller.
func (r *Records) environmentOf(ctx context.Context, u *work.Unit, name string) (environment, error) {
	if r.envs == nil {
		return environment{}, ErrNoLookup
	}
	found, ok, err := r.envs.FindByKey(ctx, u, LookupEnvironment, name)
	if err != nil {
		return environment{}, err
	}
	if !ok {
		return environment{}, ErrNoEnvironment
	}
	return environment{Name: found.Name, ProductionLike: found.Attributes["production_like"] != "false", Archived: found.Attributes["archived"] == "true"}, nil
}

func stateOf(body []byte) (eval.State, error) {
	var s eval.State
	if err := json.Unmarshal(body, &s); err != nil {
		return eval.State{}, err
	}
	return s, nil
}

// GetState reads the state of the toggle with the key in the environment with the name: the one stored, or the resting state when none is.
func (r *Records) GetState(ctx context.Context, u *work.Unit, key, envName string) (State, error) {
	t, err := r.Get(ctx, u, key)
	if err != nil {
		return State{}, err
	}
	env, err := r.environmentOf(ctx, u, envName)
	if err != nil {
		return State{}, err
	}
	return stored(ctx, u, t, env)
}

func stored(ctx context.Context, u *work.Unit, t Toggle, env environment) (State, error) {
	out := State{Toggle: t, Environment: env.Name, ProductionLike: env.ProductionLike, State: restingState(t)}
	row, err := togglesdb.New(u.Tx()).GetState(ctx, togglesdb.GetStateParams{OrgID: u.Organization(), ToggleID: t.ID, Environment: env.Name})
	if tenancy.IsNoRows(err) {
		return out, nil
	}
	if err != nil {
		return State{}, err
	}
	s, err := stateOf(row.Body)
	if err != nil {
		return State{}, err
	}
	out.State, out.Version, out.Stored, out.UpdatedAt = s, row.Version, true, row.UpdatedAt
	return out, nil
}

// ruleset reads the toggle with the root key and every toggle it names as a prerequisite, with their states in the environment, as the
// evaluator's ruleset; override replaces the state of the root. A toggle that is archived or is not there is not in it. The walk is bounded
// by the evaluator's own bounds.
func ruleset(ctx context.Context, u *work.Unit, env string, root string, override *eval.State) (*eval.Ruleset, error) {
	rs := &eval.Ruleset{Schema: eval.SchemaVersion, Environment: env, Toggles: map[string]eval.Flag{}}
	pending, asked := []string{root}, map[string]bool{root: true}
	for depth := 0; len(pending) > 0 && depth <= eval.MaxPrereqs+1; depth++ {
		flags, err := level(ctx, u, env, pending)
		if err != nil {
			return nil, err
		}
		pending = nil
		for _, f := range flags {
			if f.Key == root && override != nil {
				f.State = *override
			}
			rs.Toggles[f.Key] = f
			for _, p := range f.Prerequisites {
				if !asked[p.Toggle] {
					asked[p.Toggle] = true
					pending = append(pending, p.Toggle)
				}
			}
		}
		if len(rs.Toggles) > eval.MaxToggles {
			return nil, invalid(fmt.Errorf("a toggle's prerequisites reach more than %d toggles", eval.MaxToggles))
		}
	}
	return rs, nil
}

// level reads the live toggles with the keys and their states in the environment, as the evaluator's flags.
func level(ctx context.Context, u *work.Unit, env string, keys []string) ([]eval.Flag, error) {
	q := togglesdb.New(u.Tx())
	rows, err := q.TogglesByKeys(ctx, togglesdb.TogglesByKeysParams{OrgID: u.Organization(), Keys: keys})
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	states, err := q.StatesOfToggles(ctx, togglesdb.StatesOfTogglesParams{OrgID: u.Organization(), Environment: env, ToggleIds: ids})
	if err != nil {
		return nil, err
	}
	byToggle := make(map[uuid.UUID][]byte, len(states))
	for _, s := range states {
		byToggle[s.ToggleID] = s.Body
	}
	out := make([]eval.Flag, 0, len(rows))
	for _, row := range rows {
		t, err := toggleOf(row)
		if err != nil {
			return nil, err
		}
		s := restingState(t)
		if body, ok := byToggle[t.ID]; ok {
			if s, err = stateOf(body); err != nil {
				return nil, err
			}
		}
		out = append(out, t.flag(s))
	}
	return out, nil
}

// SetState replaces the state of the toggle with the key in the environment with the name. The state is checked by the evaluator's own
// rules, together with every toggle it depends on, so a state that the evaluator could not read, a loop of prerequisites and a kill switch
// that would serve the risky value on a failure are refused. A change in a production-like environment is for the protected route
// (protected true), except the change that only turns a kill switch to its safe value. check says whether the version the caller read is
// current (it is given the state as it is stored now). A state that equals the stored one writes nothing.
func (r *Records) SetState(ctx context.Context, u *work.Unit, key, envName string, in eval.State, protected bool, check func(State) error) (State, error) {
	t, err := lock(ctx, u, key, func(Toggle) error { return nil })
	if err != nil {
		return State{}, err
	}
	if t.Archived {
		return State{}, ErrArchived
	}
	env, err := r.environmentOf(ctx, u, envName)
	if err != nil {
		return State{}, err
	}
	if env.Archived {
		return State{}, ErrEnvironmentArchived
	}
	cur, err := stored(ctx, u, t, env)
	if err != nil {
		return State{}, err
	}
	if err = check(cur); err != nil {
		return State{}, err
	}
	if err = checkState(ctx, u, t, env.Name, &in); err != nil {
		return State{}, err
	}
	if env.ProductionLike && !protected && !settlesKill(t, cur.State, in) {
		return State{}, ErrProtected
	}
	return save(ctx, u, cur, in, protected)
}

// save keeps the state, a first one or the next of the stored one, and records it. A state that equals the stored one is returned as it is.
func save(ctx context.Context, u *work.Unit, cur State, in eval.State, protected bool) (State, error) {
	body, err := json.Marshal(in)
	if err != nil {
		return State{}, err
	}
	if cur.Stored {
		before, merr := json.Marshal(cur.State)
		if merr != nil {
			return State{}, merr
		}
		if bytes.Equal(before, body) {
			return cur, nil
		}
	}
	by, q, t := u.Actor(), togglesdb.New(u.Tx()), cur.Toggle
	var row togglesdb.TogglesState
	if cur.Stored {
		row, err = q.UpdateState(ctx, togglesdb.UpdateStateParams{OrgID: u.Organization(), ToggleID: t.ID, Environment: cur.Environment, Version: cur.Version,
			Body: body, ChangedByKind: string(by.Kind), ChangedBy: by.Ref, Now: u.Now()})
		if tenancy.IsNoRows(err) {
			return State{}, ErrVersion
		}
	} else {
		var id uuid.UUID
		if id, err = uuid.NewV7(); err != nil {
			return State{}, err
		}
		row, err = q.InsertState(ctx, togglesdb.InsertStateParams{OrgID: u.Organization(), ID: id, ToggleID: t.ID, Environment: cur.Environment, Body: body,
			ChangedByKind: string(by.Kind), ChangedBy: by.Ref, Now: u.Now()})
	}
	if err != nil {
		return State{}, err
	}
	out := State{Toggle: t, Environment: cur.Environment, State: in, Version: row.Version, Stored: true, UpdatedAt: row.UpdatedAt, ProductionLike: cur.ProductionLike}
	return out, u.Record(ctx, entry.Entry{Kind: KindStateChanged, Target: target(t.ID), Facts: map[string]any{"key": t.Key, "environment": cur.Environment, "on": in.On,
		"rules": int64(len(in.Rules)), "prerequisites": int64(len(in.Prerequisites)), "protected": protected, "production_like": cur.ProductionLike, "version": row.Version}})
}

// checkState holds a state to the evaluator's rules: alone, and with the toggles it depends on, which must be there and must not loop.
func checkState(ctx context.Context, u *work.Unit, t Toggle, env string, in *eval.State) error {
	if err := eval.CheckState(t.Type, in); err != nil {
		return invalid(err)
	}
	for _, rule := range in.Rules {
		if slices.ContainsFunc(rule.Clauses, func(c eval.Clause) bool { return c.Op == eval.OpInSegment }) {
			return invalid(ErrSegments)
		}
	}
	rs, err := ruleset(ctx, u, env, t.Key, in)
	if err != nil {
		return err
	}
	if err = eval.CheckRuleset(rs); err != nil {
		return invalid(err)
	}
	return nil
}

// settlesKill says whether the change only turns a kill switch to its safe value: the toggle is a kill switch, the new state is off, and
// the state is what it was but for being off.
func settlesKill(t Toggle, cur, next eval.State) bool {
	if t.Kind != eval.KindKill || next.On {
		return false
	}
	cur.On = false
	a, errA := json.Marshal(cur)
	b, errB := json.Marshal(next)
	return errA == nil && errB == nil && bytes.Equal(a, b)
}

// Evaluate answers what the toggle with the key serves in the environment with the name for the context, by the evaluator. A toggle that
// is archived or is not there is answered with the reason not_found, as the evaluator answers it, and the application's own default
// applies.
func (r *Records) Evaluate(ctx context.Context, u *work.Unit, key, envName string, c eval.Context) (eval.Detail, error) {
	env, err := r.environmentOf(ctx, u, envName)
	if err != nil {
		return eval.Detail{}, err
	}
	if err = eval.CheckKey(key); err != nil {
		return eval.Detail{}, invalid(err)
	}
	if err = eval.CheckContext(c); err != nil {
		return eval.Detail{}, invalid(err)
	}
	rs, err := ruleset(ctx, u, env.Name, key, nil)
	if err != nil {
		return eval.Detail{}, err
	}
	return eval.Explain(rs, key, c), nil
}
