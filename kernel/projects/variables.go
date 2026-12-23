package projects

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/credshape"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects/internal/projectsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The limits of variables: how long a value is, and how many one level holds.
const (
	MaxVariableValue = 4096
	MaxVariables     = 200
	// maxVariableDescription is how long a description is, and maxVariableHistory how many changes of a name are kept.
	maxVariableDescription = 500
	maxVariableHistory     = 100
)

// ErrVariable is a variable the part refuses; its text says why in a sentence the caller may show.
var ErrVariable = errors.New("projects: a variable is refused")

// refusedVariable is ErrVariable with why, in a sentence the caller may show.
type refusedVariable struct{ why string }

func (r *refusedVariable) Error() string { return ErrVariable.Error() + ": " + r.why }

// Is makes a refusal an ErrVariable.
func (*refusedVariable) Is(target error) bool { return target == ErrVariable }

func refusedf(format string, args ...any) error {
	return &refusedVariable{why: fmt.Sprintf(format, args...)}
}

// ErrVariableLocked is a change of a name the Organization locked.
var ErrVariableLocked = errors.New("projects: the Organization locked the variable")

var (
	variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,63}$`)
	environment  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
)

// LooksLikeCredential says whether a text has the shape of a credential.
func LooksLikeCredential(text string) bool { return credshape.Looks(text) }

// Variable is a value set at one level. Project is the zero id at the Organization.
type Variable struct {
	ID          uuid.UUID
	Project     uuid.UUID
	Name        string
	Environment string
	Type        string
	Value       string
	Description string
	TrustedOnly bool
	Locked      bool
	Version     int64
}

// Resolved is a name as a run of a Project reads it: the value in force, and every value set for it, the widest first.
type Resolved struct {
	Variable
	Chain []Variable
}

// Resolve picks the value of each name for a run in env ("" for none) from the rows of the Organization and of one Project.
// The nearest wins: the Project over the Organization, and at each level the environment's own over the one for every
// environment. A lock of the Organization wins over everything below it. The result is in the order of the names.
func Resolve(rows []Variable, env string) []Resolved {
	byName := map[string][]Variable{}
	for _, v := range rows {
		if v.Environment == "" || v.Environment == env {
			byName[v.Name] = append(byName[v.Name], v)
		}
	}
	rank := func(v Variable) int {
		r := 0
		if v.Project != uuid.Nil {
			r += 2
		}
		if v.Environment != "" {
			r++
		}
		return r
	}
	out := make([]Resolved, 0, len(byName))
	for _, chain := range byName {
		slices.SortFunc(chain, func(a, b Variable) int { return rank(a) - rank(b) })
		winner := chain[len(chain)-1]
		for _, v := range chain {
			if v.Locked {
				winner = v
			}
		}
		out = append(out, Resolved{Variable: winner, Chain: chain})
	}
	slices.SortFunc(out, func(a, b Resolved) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// check refuses what no level may hold, and returns the value as it is kept.
func check(v Variable) (string, error) {
	refuse := func(format string, args ...any) (string, error) {
		return "", refusedf(format, args...)
	}
	switch {
	case !variableName.MatchString(v.Name):
		return refuse("a name starts with a letter or _ and holds at most 64 letters, digits, _ . and -")
	case strings.HasPrefix(strings.ToUpper(v.Name), "LAUNCHWAY_"):
		return refuse("names that begin LAUNCHWAY_ are Launchway's own")
	case v.Environment != "" && !environment.MatchString(v.Environment):
		return refuse("an environment is named in lower-case letters, digits and dashes")
	}
	if err := checkTexts(v); err != nil {
		return "", err
	}
	switch v.Type {
	case "string":
		return v.Value, nil
	case "number":
		f, err := strconv.ParseFloat(v.Value, 64)
		if err != nil || f-f != 0 {
			return refuse("the value is not a number")
		}
		return v.Value, nil
	case "boolean":
		if v.Value != "true" && v.Value != "false" {
			return refuse("a boolean is true or false")
		}
		return v.Value, nil
	}
	return refuse("a type is string, number or boolean")
}

// checkTexts refuses a value or a description that is too long, cannot be kept, or looks like a credential.
func checkTexts(v Variable) error {
	switch {
	case len(v.Value) > MaxVariableValue:
		return refusedf("a value holds at most %d bytes", MaxVariableValue)
	case len(v.Description) > maxVariableDescription:
		return refusedf("a description holds at most %d bytes", maxVariableDescription)
	case strings.ContainsRune(v.Value, 0) || strings.ContainsRune(v.Description, 0):
		return refusedf("a value and a description hold no NUL byte")
	case credshape.Looks(v.Value) || credshape.Looks(v.Description):
		return refusedf("the value or the description looks like a credential, and every member can read a variable: keep it in a secret, which a pipeline names under secrets")
	}
	return nil
}

// Variables reads the rows of the names (all of them when none is named) at the Organization and at project, or at the
// Organization alone when project is the zero id.
func (*Service) Variables(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, project uuid.UUID, names ...string) ([]Variable, error) {
	if names == nil {
		names = []string{}
	}
	rows, err := projectsdb.New(tx).VariablesNamed(ctx, projectsdb.VariablesNamedParams{
		OrgID: scope.Organization().ID(), ProjectID: level(project), Names: names, RowLimit: 4 * MaxVariables,
	})
	if err != nil {
		return nil, err
	}
	out := make([]Variable, 0, len(rows))
	for _, r := range rows {
		out = append(out, variableOf(projectsdb.LockVariableNameRow(r)))
	}
	return out, nil
}

// variableOf is a row as the part gives it.
func variableOf(r projectsdb.LockVariableNameRow) Variable {
	v := Variable{ID: r.ID, Name: r.Name, Environment: r.Environment, Type: r.TypeName, Value: r.Value,
		Description: r.Description, TrustedOnly: r.IsTrustedOnly, Locked: r.IsLocked, Version: r.Version}
	if r.ProjectID != nil {
		v.Project = *r.ProjectID
	}
	return v
}

// lockVariables reads the rows of a name at the Organization and at project (the Organization alone for the zero id) and holds
// them until the transaction ends. Every change of a variable reads them here before it writes: this is the one locking order.
func lockVariables(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, project uuid.UUID, name string) ([]Variable, error) {
	rows, err := projectsdb.New(tx).LockVariableName(ctx, projectsdb.LockVariableNameParams{
		OrgID: scope.Organization().ID(), ProjectID: level(project), Name: name, RowLimit: 4 * MaxVariables,
	})
	out := make([]Variable, 0, len(rows))
	for _, r := range rows {
		out = append(out, variableOf(r))
	}
	return out, err
}

// level is a Project as a row keeps it: none for the Organization.
func level(project uuid.UUID) *uuid.UUID {
	if project == uuid.Nil {
		return nil
	}
	return &project
}

// held is the value of those read that v replaces, nil when there is none, and refuses one the Organization does not let a
// Project replace.
func held(rows []Variable, v Variable) (*Variable, error) {
	var had *Variable
	for i, r := range rows {
		if r.Project == v.Project && r.Environment == v.Environment {
			had = &rows[i]
		}
		if r.Project != uuid.Nil || v.Project == uuid.Nil {
			continue
		}
		if r.Locked && (r.Environment == "" || r.Environment == v.Environment) {
			return nil, ErrVariableLocked
		}
		if r.Type != v.Type {
			return nil, refusedf("the Organization's %s is a %s", v.Name, r.Type)
		}
	}
	return had, nil
}

// addVariable keeps a first value of a name at its level and environment. added is false, and nothing is written, when another
// first value was written meanwhile.
func addVariable(ctx context.Context, q *projectsdb.Queries, org uuid.UUID, v Variable, now time.Time) (out Variable, added bool, err error) {
	n, err := q.VariableCount(ctx, projectsdb.VariableCountParams{OrgID: org, ProjectID: level(v.Project)})
	if err != nil {
		return Variable{}, false, err
	}
	if n >= MaxVariables {
		return Variable{}, false, refusedf("a level holds at most %d variables", MaxVariables)
	}
	if v.ID, err = uuid.NewV7(); err != nil {
		return Variable{}, false, err
	}
	v.Version, v.Locked = 1, false
	written, err := q.InsertVariable(ctx, projectsdb.InsertVariableParams{OrgID: org, ID: v.ID, ProjectID: level(v.Project), Name: v.Name,
		Environment: v.Environment, TypeName: v.Type, Value: v.Value, Description: v.Description, IsTrustedOnly: v.TrustedOnly, UpdatedAt: now})
	return v, written == 1, err
}

// writeVariable writes v over the value at its level and environment, or as the first there, and says what was there before (nil
// for none). A first value that another was written beside is written over that one.
func writeVariable(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, v Variable, now time.Time) (Variable, *Variable, error) {
	q, org := projectsdb.New(tx), scope.Organization().ID()
	had, err := heldNow(ctx, tx, scope, v)
	if err != nil {
		return Variable{}, nil, err
	}
	if had == nil {
		out, added, aerr := addVariable(ctx, q, org, v, now)
		if aerr != nil || added {
			return out, nil, aerr
		}
		if had, err = heldNow(ctx, tx, scope, v); err != nil {
			return Variable{}, nil, err
		}
		if had == nil {
			return Variable{}, nil, ErrVersion
		}
	}
	v.ID, v.Version, v.Locked = had.ID, had.Version+1, had.Locked
	err = q.UpdateVariable(ctx, projectsdb.UpdateVariableParams{OrgID: org, ID: v.ID, TypeName: v.Type, Value: v.Value,
		Description: v.Description, IsTrustedOnly: v.TrustedOnly, UpdatedAt: now})
	return v, had, err
}

// heldNow locks the rows v is judged by and returns the one it replaces.
func heldNow(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, v Variable) (*Variable, error) {
	rows, err := lockVariables(ctx, tx, scope, v.Project, v.Name)
	if err != nil {
		return nil, err
	}
	return held(rows, v)
}

// SetVariable sets the value of a name at its level and environment. A Project's value may not replace one the Organization
// locked, and has the type the Organization gave the name. A lock stays as it is.
func (s *Service) SetVariable(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, v Variable) (Variable, error) {
	value, err := check(v)
	if err != nil {
		return Variable{}, err
	}
	v.Value = value
	if v.Project != uuid.Nil {
		if _, err = s.Get(ctx, tx, scope, v.Project); err != nil {
			return Variable{}, err
		}
	}
	v, had, err := writeVariable(ctx, tx, scope, v, s.clock.Now())
	if err != nil {
		return Variable{}, err
	}
	// The history is of values: a set that leaves the value as it was adds nothing to it.
	if had != nil && had.Value == v.Value && had.Type == v.Type {
		return v, s.recordVariable(ctx, tx, scope, KindVariableSet, v)
	}
	return v, s.changedVariable(ctx, tx, scope, KindVariableSet, "set", v)
}

// DeleteVariable removes the value of a name at a level and environment. A locked one is unlocked first.
func (s *Service) DeleteVariable(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, project uuid.UUID, name, env string) error {
	v, err := s.variableAt(ctx, tx, scope, project, name, env)
	if err != nil {
		return err
	}
	if v.Locked {
		return ErrVariableLocked
	}
	if err = projectsdb.New(tx).DeleteVariable(ctx, projectsdb.DeleteVariableParams{OrgID: scope.Organization().ID(), ID: v.ID}); err != nil {
		return err
	}
	v.Version++
	return s.changedVariable(ctx, tx, scope, KindVariableDeleted, "deleted", v)
}

// LockVariable locks or unlocks a value of the Organization: locked, no Project replaces it and no run is given another.
func (s *Service) LockVariable(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, name, env string, locked bool) (Variable, error) {
	v, err := s.variableAt(ctx, tx, scope, uuid.Nil, name, env)
	if err != nil || v.Locked == locked {
		return v, err
	}
	v.Locked, v.Version = locked, v.Version+1
	if err = projectsdb.New(tx).SetVariableLock(ctx, projectsdb.SetVariableLockParams{OrgID: scope.Organization().ID(), ID: v.ID,
		IsLocked: locked, UpdatedAt: s.clock.Now()}); err != nil {
		return Variable{}, err
	}
	if locked {
		return v, s.changedVariable(ctx, tx, scope, KindVariableLocked, "locked", v)
	}
	return v, s.changedVariable(ctx, tx, scope, KindVariableUnlocked, "unlocked", v)
}

// variableAt is the row of a name at exactly one level and environment, held for a change.
func (*Service) variableAt(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, project uuid.UUID, name, env string) (Variable, error) {
	rows, err := lockVariables(ctx, tx, scope, project, name)
	if err != nil {
		return Variable{}, err
	}
	for _, r := range rows {
		if r.Project == project && r.Environment == env && r.Name == name {
			return r, nil
		}
	}
	return Variable{}, ErrNotFound
}

// changedVariable keeps the value in the variable's history and writes the entry of the change.
func (s *Service) changedVariable(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind entry.Kind, action string, v Variable) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if err = projectsdb.New(tx).InsertVariableChange(ctx, projectsdb.InsertVariableChangeParams{OrgID: scope.Organization().ID(), ID: id,
		ProjectID: level(v.Project), Name: v.Name, Environment: v.Environment, Action: action, Value: v.Value, IsLocked: v.Locked,
		ChangedAt: s.clock.Now()}); err != nil {
		return err
	}
	if err = projectsdb.New(tx).TrimVariableChanges(ctx, projectsdb.TrimVariableChangesParams{OrgID: scope.Organization().ID(),
		ProjectID: level(v.Project), Name: v.Name, Keep: maxVariableHistory}); err != nil {
		return err
	}
	return s.recordVariable(ctx, tx, scope, kind, v)
}

// recordVariable writes the entry of a change of a variable.
func (s *Service) recordVariable(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind entry.Kind, v Variable) error {
	facts := map[string]any{"name": v.Name, "environment": v.Environment, "version": v.Version}
	if v.Project != uuid.Nil {
		facts["project_id"] = v.Project
	}
	return s.record(ctx, tx, scope, kind, entry.Ref{Kind: "variable", ID: v.ID}, facts)
}
