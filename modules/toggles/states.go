package toggles

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles/eval"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles/togglesdb"
)

// environment is what the delivery module says of an environment: its id, its name as it keeps it, and what its tier means.
type environment struct {
	ID             uuid.UUID
	Name           string
	ProductionLike bool
	Archived       bool
}

func environmentFrom(found module.Found) (environment, error) {
	id, err := uuid.Parse(found.Attributes["id"])
	if err != nil {
		return environment{}, fmt.Errorf("toggles: the delivery module gave an environment with no id: %w", err)
	}
	return environment{ID: id, Name: found.Name, ProductionLike: found.Attributes["production_like"] != "false", Archived: found.Attributes["archived"] == "true"}, nil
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
	return environmentFrom(found)
}

// environmentByID asks the delivery module for the environment with the id. ok is false when it is not there any more.
func (r *Records) environmentByID(ctx context.Context, u *work.Unit, id uuid.UUID) (env environment, ok bool, err error) {
	if r.envs == nil {
		return environment{}, false, ErrNoLookup
	}
	found, ok, err := r.envs.Find(ctx, u, LookupEnvironment, id)
	if err != nil || !ok {
		return environment{}, false, err
	}
	env, err = environmentFrom(found)
	return env, err == nil, err
}

// stateOf reads the body of a stored state: the state the evaluator reads.
func stateOf(row togglesdb.TogglesState) (eval.State, error) {
	var s eval.State
	if err := json.Unmarshal(row.Body, &s); err != nil {
		return eval.State{}, err
	}
	return s, nil
}

// GetState reads the state of the toggle of the Project with the key in the environment with the name: the one stored, or the resting
// state when none is.
func (r *Records) GetState(ctx context.Context, u *work.Unit, project uuid.UUID, key, envName string) (State, error) {
	t, err := r.Get(ctx, u, project, key)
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
	out := State{Toggle: t, EnvironmentID: env.ID, Environment: env.Name, ProductionLike: env.ProductionLike, State: restingState(t)}
	row, err := togglesdb.New(u.Tx()).GetState(ctx, togglesdb.GetStateParams{OrgID: u.Organization(), ToggleID: t.ID, EnvironmentID: env.ID})
	if tenancy.IsNoRows(err) {
		return out, nil
	}
	if err != nil {
		return State{}, err
	}
	s, err := stateOf(row)
	if err != nil {
		return State{}, err
	}
	out.State, out.Version, out.Stored, out.UpdatedAt = s, row.Version, true, row.UpdatedAt
	return out, nil
}

// walk is what a walk over the prerequisites of a toggle found: the ruleset of what it read, and, for a walk that was bounded, which of the
// root's own prerequisites lead past a bound.
type walk struct {
	rs *eval.Ruleset
	// deep and wide name the prerequisites of the root whose own prerequisites were not read because the chain is deeper than an
	// evaluation follows, or because an evaluation reads no more toggles than its budget.
	deep, wide map[string]bool
}

// readBudget is how many toggles a bounded walk reads: the root and as many as an evaluation may evaluate as prerequisites.
const readBudget = eval.MaxPrerequisiteEvaluations + 1

// walkFrom reads the toggle of the Project with the root key and every toggle it names as a prerequisite, with their states in the
// environment, as the evaluator's ruleset; override replaces the state of the root. A toggle that is archived or is not there is not in it.
// A walk that is not bounded reads the whole closure, up to the evaluator's own bound on a ruleset, which the check of a state needs to
// see a loop wherever it is. A bounded walk (an evaluation's) stops where the evaluator would: past the depth it follows, and past the
// toggles it may evaluate.
func walkFrom(ctx context.Context, u *work.Unit, project uuid.UUID, envID uuid.UUID, envName, root string, override *eval.State, bounded bool) (walk, error) {
	w := walk{rs: &eval.Ruleset{Schema: eval.SchemaVersion, Environment: envName, Toggles: map[string]eval.Flag{}}, deep: map[string]bool{}, wide: map[string]bool{}}
	pending, asked, parent := []string{root}, map[string]bool{root: true}, map[string]string{}
	top := func(key string) string {
		for parent[key] != root && parent[key] != "" {
			key = parent[key]
		}
		return key
	}
	for depth := 0; len(pending) > 0; depth++ {
		if bounded {
			pending = w.cut(pending, top)
		}
		flags, err := level(ctx, u, project, envID, pending, !bounded)
		if err != nil {
			return walk{}, err
		}
		pending = nil
		for _, f := range flags {
			if f.Key == root && override != nil {
				f.State = *override
			}
			w.rs.Toggles[f.Key] = f
			if bounded && depth >= eval.MaxPrerequisiteDepth+1 {
				if len(f.Prerequisites) > 0 {
					w.deep[top(f.Key)] = true
				}
				continue
			}
			for _, p := range f.Prerequisites {
				if !asked[p.Toggle] {
					asked[p.Toggle] = true
					parent[p.Toggle] = f.Key
					pending = append(pending, p.Toggle)
				}
			}
		}
		if len(w.rs.Toggles) > eval.MaxToggles {
			return walk{}, invalid(fmt.Errorf("a toggle's prerequisites reach more than %d toggles", eval.MaxToggles))
		}
	}
	return w, nil
}

// cut keeps of the toggles still to be read as many as the evaluator may evaluate, the first in key order, and notes the ones left out
// as wide, under the prerequisite of the root they were reached through.
func (w walk) cut(pending []string, top func(string) string) []string {
	if len(w.rs.Toggles)+len(pending) <= readBudget {
		return pending
	}
	room := max(readBudget-len(w.rs.Toggles), 0)
	slices.Sort(pending)
	for _, k := range pending[room:] {
		w.wide[top(k)] = true
	}
	return pending[:room]
}

// level reads the live toggles of the Project with the keys and their states in the environment, as the evaluator's flags. With keyShare
// it holds each toggle's row FOR KEY SHARE for the rest of the unit, which the check of a state to be kept needs (an archiving waits for it,
// or finds the state kept); an evaluation holds nothing.
func level(ctx context.Context, u *work.Unit, project, envID uuid.UUID, keys []string, keyShare bool) ([]eval.Flag, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	q := togglesdb.New(u.Tx())
	var rows []togglesdb.TogglesToggle
	var err error
	if keyShare {
		rows, err = q.TogglesByKeysForKeyShare(ctx, togglesdb.TogglesByKeysForKeyShareParams{OrgID: u.Organization(), ProjectID: project, Keys: keys})
	} else {
		rows, err = q.TogglesByKeys(ctx, togglesdb.TogglesByKeysParams{OrgID: u.Organization(), ProjectID: project, Keys: keys})
	}
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	states, err := q.StatesOfToggles(ctx, togglesdb.StatesOfTogglesParams{OrgID: u.Organization(), EnvironmentID: envID, ToggleIds: ids})
	if err != nil {
		return nil, err
	}
	byToggle := make(map[uuid.UUID]togglesdb.TogglesState, len(states))
	for _, s := range states {
		byToggle[s.ToggleID] = s
	}
	out := make([]eval.Flag, 0, len(rows))
	for _, row := range rows {
		t, err := toggleOf(row)
		if err != nil {
			return nil, err
		}
		s := restingState(t)
		if stored, ok := byToggle[t.ID]; ok {
			if s, err = stateOf(stored); err != nil {
				return nil, err
			}
		}
		out = append(out, t.flag(s))
	}
	return out, nil
}

// lockEnvironment takes, for the rest of the unit, the lock that the changes of states in one environment of the Organization wait for
// each other on, so that the check of a state's prerequisites sees every state that was kept before it.
func lockEnvironment(ctx context.Context, u *work.Unit, envID uuid.UUID) error {
	return togglesdb.New(u.Tx()).LockEnvironmentStates(ctx, "toggles.states:"+u.Organization().String()+":"+envID.String())
}

// SetState replaces the state of the toggle of the Project with the key in the environment with the name. The state is checked by the
// evaluator's own rules, together with every toggle it depends on, so a state that the evaluator could not read, a loop of prerequisites
// and a kill switch that would serve the risky value on a failure are refused; changes of states in one environment wait for each other, so
// two that race cannot store a loop between them. The toggle's row is held FOR NO KEY UPDATE and the rows of the prerequisites FOR KEY
// SHARE (lock order in the comment of Create), so that an archiving of a prerequisite at the same moment is either waited for or finds
// the state kept. A change in a production-like environment is for the protected route (protected true),
// except the change that only turns a kill switch to its safe value; the protected route changes only an environment that is
// production-like. check says whether the version the caller read is current (it is given the state as it is stored now). A state that
// equals the stored one writes nothing.
func (r *Records) SetState(ctx context.Context, u *work.Unit, project uuid.UUID, key, envName string, in eval.State, protected bool, check func(State) error) (State, error) {
	if err := r.writable(ctx, u, project); err != nil {
		return State{}, err
	}
	t, err := lockForStateChange(ctx, u, project, key)
	if err != nil {
		return State{}, err
	}
	if t.Archived {
		return State{}, ErrArchived
	}
	env, err := r.changedIn(ctx, u, envName, protected)
	if err != nil {
		return State{}, err
	}
	if err = lockEnvironment(ctx, u, env.ID); err != nil {
		return State{}, err
	}
	cur, err := stored(ctx, u, t, env)
	if err != nil {
		return State{}, err
	}
	if err = check(cur); err != nil {
		return State{}, err
	}
	// What was accepted once never keeps anyone from switching off: a rule written before today's rules (a version that is no longer
	// one) is not checked again for a change that only does that.
	if !onlySwitchesOff(cur.State, in) {
		if err = checkState(ctx, u, t, env, &in); err != nil {
			return State{}, err
		}
	}
	if env.ProductionLike && !protected && !settlesKill(t, cur.State, in) {
		return State{}, ErrProtected
	}
	return save(ctx, u, cur, in, protected)
}

// changedIn is the environment a state is changed in, when a change of that kind may be made there.
func (r *Records) changedIn(ctx context.Context, u *work.Unit, name string, protected bool) (environment, error) {
	env, err := r.environmentOf(ctx, u, name)
	switch {
	case err != nil:
		return env, err
	case env.Archived:
		return env, ErrEnvironmentArchived
	case protected && !env.ProductionLike:
		return env, ErrNotProtected
	}
	return env, nil
}

// save keeps the state, a first one or the next of the stored one, and records it. A state that equals the stored one is returned
// as it is.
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
	keys := make([]string, 0, len(in.Prerequisites))
	for _, p := range in.Prerequisites {
		keys = append(keys, p.Toggle)
	}
	var row togglesdb.TogglesState
	if cur.Stored {
		row, err = q.UpdateState(ctx, togglesdb.UpdateStateParams{OrgID: u.Organization(), ToggleID: t.ID, EnvironmentID: cur.EnvironmentID, Version: cur.Version,
			Body: body, IsEnabled: in.On, PrerequisiteKeys: keys, Environment: cur.Environment, ChangedByKind: string(by.Kind), ChangedBy: by.Ref, Now: u.Now()})
		if tenancy.IsNoRows(err) {
			return State{}, ErrVersion
		}
	} else {
		var id uuid.UUID
		if id, err = uuid.NewV7(); err != nil {
			return State{}, err
		}
		row, err = q.InsertState(ctx, togglesdb.InsertStateParams{OrgID: u.Organization(), ID: id, ToggleID: t.ID, EnvironmentID: cur.EnvironmentID, Environment: cur.Environment,
			Body: body, IsEnabled: in.On, PrerequisiteKeys: keys, ChangedByKind: string(by.Kind), ChangedBy: by.Ref, Now: u.Now()})
	}
	if err != nil {
		return State{}, err
	}
	out := State{Toggle: t, EnvironmentID: cur.EnvironmentID, Environment: cur.Environment, State: in, Version: row.Version, Stored: true, UpdatedAt: row.UpdatedAt, ProductionLike: cur.ProductionLike}
	return out, u.Record(ctx, entry.Entry{Kind: KindStateChanged, Target: target(t.ID), Facts: map[string]any{"key": t.Key, "project": t.Project.String(), "environment": cur.Environment,
		"environment_id": cur.EnvironmentID.String(), "on": in.On, "rules": int64(len(in.Rules)), "prerequisites": int64(len(in.Prerequisites)), "protected": protected,
		"production_like": cur.ProductionLike, "version": row.Version}})
}

// checkState holds a state to the evaluator's rules: alone, and with the toggles it depends on, which must be there and must not loop.
func checkState(ctx context.Context, u *work.Unit, t Toggle, env environment, in *eval.State) error {
	if err := eval.CheckState(t.Type, in); err != nil {
		return invalid(err)
	}
	for _, rule := range in.Rules {
		if slices.ContainsFunc(rule.Clauses, func(c eval.Clause) bool { return c.Op == eval.OpInSegment }) {
			return invalid(ErrSegments)
		}
	}
	w, err := walkFrom(ctx, u, t.Project, env.ID, env.Name, t.Key, in, false)
	if err != nil {
		return err
	}
	if err = eval.CheckRuleset(w.rs); err != nil {
		return invalid(err)
	}
	return nil
}

// settlesKill says whether the change only turns a kill switch to its safe value: the toggle is a kill switch, the new state is off, and
// the state is what it was but for being off.
func settlesKill(t Toggle, cur, next eval.State) bool {
	return t.Kind == eval.KindKill && onlySwitchesOff(cur, next)
}

// onlySwitchesOff says whether the new state is off, and the state is what it was but for being off.
func onlySwitchesOff(cur, next eval.State) bool {
	if next.On {
		return false
	}
	cur.On = false
	a, errA := json.Marshal(cur)
	b, errB := json.Marshal(next)
	return errA == nil && errB == nil && bytes.Equal(a, b)
}

// archivable refuses the archiving of a toggle that would change what a production-like environment serves: one that is on there, and one
// a live toggle names as a prerequisite there. The environments are asked of the delivery module by id, in its own unit, each once for the
// check however many states name it. An environment that is archived is skipped: it serves nothing.
func (r *Records) archivable(ctx context.Context, u *work.Unit, t Toggle) error {
	q := togglesdb.New(u.Tx())
	on, err := q.EnvironmentsWhereToggleIsOn(ctx, togglesdb.EnvironmentsWhereToggleIsOnParams{OrgID: u.Organization(), ToggleID: t.ID})
	if err != nil {
		return err
	}
	named, err := q.EnvironmentsNamingPrerequisite(ctx, togglesdb.EnvironmentsNamingPrerequisiteParams{OrgID: u.Organization(), ProjectID: t.Project, Key: t.Key})
	if err != nil {
		return err
	}
	served := map[uuid.UUID]bool{}
	names := map[uuid.UUID]string{}
	asked := func(id uuid.UUID) (bool, error) {
		if live, seen := served[id]; seen {
			return live, nil
		}
		env, ok, lookup := r.environmentByID(ctx, u, id)
		if lookup != nil {
			return false, lookup
		}
		served[id] = ok && env.ProductionLike && !env.Archived
		names[id] = env.Name
		return served[id], nil
	}
	for _, row := range on {
		live, lookup := asked(row.EnvironmentID)
		if lookup != nil {
			return lookup
		}
		if live {
			return refuse(ErrArchiveOn, "it is on in "+names[row.EnvironmentID])
		}
	}
	for _, row := range named {
		live, lookup := asked(row.EnvironmentID)
		if lookup != nil {
			return lookup
		}
		if live {
			return refuse(ErrArchiveOn, "the toggle "+row.Key+" names it as a prerequisite in "+names[row.EnvironmentID])
		}
	}
	return nil
}

// Evaluate answers what the toggle of the Project with the key serves in the environment with the name for the context, by the
// evaluator, reading no more than the evaluator would follow. A toggle that is not there, or that is archived (but a kill switch), is
// answered with the reason not_found, as the evaluator answers it, and the application's own default applies. An archived kill switch
// answers its safe value, as it did when it was off: the reason is off, and the explanation says it is archived. A prerequisite whose
// chain is deeper than an evaluation follows says so in the explanation, as one that would need more toggles than an evaluation's budget
// answers the error the evaluator gives for it.
func (r *Records) Evaluate(ctx context.Context, u *work.Unit, project uuid.UUID, envName, key string, c eval.Context) (eval.Detail, error) {
	if _, err := r.readable(ctx, u, project); err != nil {
		return eval.Detail{}, err
	}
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
	root, err := get(ctx, u, project, key)
	switch {
	case errors.Is(err, ErrNotFound):
		return eval.Detail{Result: eval.Result{Reason: eval.ReasonNotFound}, Bucket: -1, Share: -1}, nil
	case err != nil:
		return eval.Detail{}, err
	case root.Archived && root.Kind == eval.KindKill:
		return eval.Detail{Result: eval.Result{Value: root.SafeValue, Reason: eval.ReasonOff}, Bucket: -1, Share: -1, Why: eval.WhyArchived}, nil
	case root.Archived:
		return eval.Detail{Result: eval.Result{Reason: eval.ReasonNotFound}, Bucket: -1, Share: -1}, nil
	}
	w, err := walkFrom(ctx, u, project, env.ID, env.Name, key, nil, true)
	if err != nil {
		return eval.Detail{}, err
	}
	d := eval.Explain(w.rs, key, c)
	if d.Reason == eval.ReasonPrerequisite && d.Why == "" {
		switch {
		case w.deep[d.Prerequisite]:
			d.Why = eval.WhyLoop
		case w.wide[d.Prerequisite]:
			d.Reason, d.Why, d.Prerequisite = eval.ReasonError, eval.WhyBudget, ""
		}
	}
	return d, nil
}
