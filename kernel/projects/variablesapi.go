package projects

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects/internal/projectsdb"
)

// VariableJSON is a value in an answer.
type VariableJSON struct {
	Name        string `json:"name"`
	Environment string `json:"environment"`
	Type        string `json:"type"`
	Value       string `json:"value"`
	Description string `json:"description"`
	TrustedOnly bool   `json:"trusted_only"`
	Locked      bool   `json:"locked"`
	Version     int64  `json:"version"`
}

// VariableList is the values of one level.
type VariableList struct {
	Items []VariableJSON `json:"items"`
}

// VariableAtJSON is a value with the level it is set at.
type VariableAtJSON struct {
	VariableJSON
	Level string `json:"level"`
}

// EffectiveVariableJSON is a name as a run reads it.
type EffectiveVariableJSON struct {
	VariableAtJSON
	Chain []VariableAtJSON `json:"chain"`
}

// EffectiveVariables are the variables in force in a Project.
type EffectiveVariables struct {
	Items []EffectiveVariableJSON `json:"items"`
}

// VariableValue is the body that sets a value.
type VariableValue struct {
	Type        string `json:"type"`
	Value       string `json:"value"`
	Environment string `json:"environment,omitempty"`
	Description string `json:"description,omitempty"`
	TrustedOnly bool   `json:"trusted_only,omitempty"`
}

// VariableLock is the body that locks or unlocks.
type VariableLock struct {
	Locked      bool   `json:"locked"`
	Environment string `json:"environment,omitempty"`
}

// VariableChangeJSON is one change in a history.
type VariableChangeJSON struct {
	Environment string    `json:"environment"`
	Action      string    `json:"action"`
	Value       string    `json:"value"`
	Locked      bool      `json:"locked"`
	ChangedAt   time.Time `json:"changed_at"`
}

// VariableHistory is the latest changes of a name.
type VariableHistory struct {
	Items []VariableChangeJSON `json:"items"`
}

func (s *Service) registerVariables(r *api.Registry) error {
	return errors.Join(
		api.HandlePart(r, "getOrganizationVariables", s.getOrganizationVariables),
		api.HandlePart(r, "setVariable", s.setVariable),
		api.HandlePart(r, "deleteVariable", s.deleteVariable),
		api.HandlePart(r, "setVariableLock", s.setVariableLock),
		api.HandlePart(r, "getVariableHistory", s.getVariableHistory),
		api.HandlePart(r, "getProjectVariables", s.getProjectVariables),
		api.HandlePart(r, "setProjectVariable", s.setProjectVariable),
		api.HandlePart(r, "deleteProjectVariable", s.deleteProjectVariable),
	)
}

func variableJSON(v Variable) VariableJSON {
	return VariableJSON{Name: v.Name, Environment: v.Environment, Type: v.Type, Value: v.Value, Description: v.Description,
		TrustedOnly: v.TrustedOnly, Locked: v.Locked, Version: v.Version}
}

func variableAtJSON(v Variable) VariableAtJSON {
	at := VariableAtJSON{VariableJSON: variableJSON(v), Level: "organization"}
	if v.Project != uuid.Nil {
		at.Level = "project"
	}
	return at
}

func queryOf(call *api.PartCall, name string) string {
	v, _ := call.Query(name)
	return v
}

func (s *Service) getOrganizationVariables(ctx context.Context, call *api.PartCall, _ api.None) (VariableList, error) {
	rows, err := s.Variables(ctx, call.Tx, call.Scope, uuid.Nil)
	if err != nil {
		return VariableList{}, err
	}
	out := VariableList{Items: make([]VariableJSON, 0, len(rows))}
	for _, v := range rows {
		out.Items = append(out.Items, variableJSON(v))
	}
	return out, nil
}

func (s *Service) getProjectVariables(ctx context.Context, call *api.PartCall, _ api.None) (EffectiveVariables, error) {
	project, err := projectOf(call)
	if err != nil {
		return EffectiveVariables{}, err
	}
	if _, err = s.Get(ctx, call.Tx, call.Scope, project); err != nil {
		return EffectiveVariables{}, answer(err)
	}
	rows, err := s.Variables(ctx, call.Tx, call.Scope, project)
	if err != nil {
		return EffectiveVariables{}, err
	}
	resolved := Resolve(rows, queryOf(call, "environment"))
	out := EffectiveVariables{Items: make([]EffectiveVariableJSON, 0, len(resolved))}
	for _, r := range resolved {
		item := EffectiveVariableJSON{VariableAtJSON: variableAtJSON(r.Variable)}
		for _, v := range r.Chain {
			item.Chain = append(item.Chain, variableAtJSON(v))
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

func (s *Service) setAt(ctx context.Context, call *api.PartCall, project uuid.UUID, in VariableValue) (VariableJSON, error) {
	v, err := s.SetVariable(ctx, call.Tx, call.Scope, Variable{Project: project, Name: call.Path("variable"),
		Environment: in.Environment, Type: in.Type, Value: in.Value, Description: in.Description, TrustedOnly: in.TrustedOnly})
	if err != nil {
		return VariableJSON{}, answer(err)
	}
	return variableJSON(v), nil
}

func (s *Service) setVariable(ctx context.Context, call *api.PartCall, in VariableValue) (VariableJSON, error) {
	return s.setAt(ctx, call, uuid.Nil, in)
}

func (s *Service) setProjectVariable(ctx context.Context, call *api.PartCall, in VariableValue) (VariableJSON, error) {
	project, err := projectOf(call)
	if err != nil {
		return VariableJSON{}, err
	}
	return s.setAt(ctx, call, project, in)
}

func (s *Service) deleteVariable(ctx context.Context, call *api.PartCall, _ api.None) (api.None, error) {
	return api.None{}, answer(s.DeleteVariable(ctx, call.Tx, call.Scope, uuid.Nil, call.Path("variable"), queryOf(call, "environment")))
}

func (s *Service) deleteProjectVariable(ctx context.Context, call *api.PartCall, _ api.None) (api.None, error) {
	project, err := projectOf(call)
	if err != nil {
		return api.None{}, err
	}
	return api.None{}, answer(s.DeleteVariable(ctx, call.Tx, call.Scope, project, call.Path("variable"), queryOf(call, "environment")))
}

func (s *Service) setVariableLock(ctx context.Context, call *api.PartCall, in VariableLock) (VariableJSON, error) {
	v, err := s.LockVariable(ctx, call.Tx, call.Scope, call.Path("variable"), in.Environment, in.Locked)
	if err != nil {
		return VariableJSON{}, answer(err)
	}
	return variableJSON(v), nil
}

func (s *Service) getVariableHistory(ctx context.Context, call *api.PartCall, _ api.None) (VariableHistory, error) {
	project := uuid.Nil
	if p, ok := call.Query("project"); ok {
		id, err := uuid.Parse(p)
		if err != nil {
			return VariableHistory{}, answer(ErrNotFound)
		}
		project = id
	}
	rows, err := projectsdb.New(call.Tx).VariableChanges(ctx, projectsdb.VariableChangesParams{OrgID: call.Scope.Organization().ID(),
		Name: call.Path("variable"), ProjectID: level(project), Before: uuid.Max, RowLimit: 100})
	if err != nil {
		return VariableHistory{}, err
	}
	out := VariableHistory{Items: make([]VariableChangeJSON, 0, len(rows))}
	for _, r := range rows {
		out.Items = append(out.Items, VariableChangeJSON{Environment: r.Environment, Action: r.Action, Value: r.Value,
			Locked: r.IsLocked, ChangedAt: r.ChangedAt})
	}
	return out, nil
}
