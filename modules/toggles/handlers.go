package toggles

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles/eval"
)

// NewToggleBody is the body of togglesCreateToggle.
type NewToggleBody struct {
	Key         string `json:"key"`
	Description string `json:"description,omitempty"`
	Type        string `json:"type"`
	Kind        string `json:"kind,omitempty"`
	SafeValue   any    `json:"safe_value,omitempty"`
}

// ChangeBody is the body of togglesUpdateToggle.
type ChangeBody struct {
	Description string `json:"description"`
}

// PrincipalBody names who made a toggle.
type PrincipalBody struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// ToggleBody is a toggle as the API shows it.
type ToggleBody struct {
	ID          string        `json:"id"`
	ProjectID   string        `json:"project_id"`
	Key         string        `json:"key"`
	Description string        `json:"description"`
	Type        string        `json:"type"`
	Kind        string        `json:"kind"`
	Salt        string        `json:"salt"`
	SafeValue   any           `json:"safe_value,omitempty"`
	Archived    bool          `json:"archived"`
	CreatedBy   PrincipalBody `json:"created_by"`
	CreatedAt   time.Time     `json:"created_at"`
	UpdatedAt   time.Time     `json:"updated_at"`
}

// TogglePage is a page of toggles.
type TogglePage struct {
	Items      []ToggleBody `json:"items"`
	NextCursor *string      `json:"next_cursor,omitempty"`
}

// StateBody is the state of a toggle in an environment as the API shows it.
type StateBody struct {
	Toggle        string `json:"toggle"`
	Environment   string `json:"environment"`
	EnvironmentID string `json:"environment_id"`
	eval.State
	Stored         bool       `json:"stored"`
	ProductionLike bool       `json:"production_like"`
	UpdatedAt      *time.Time `json:"updated_at,omitempty"`
}

// EvaluationBody is the answer to an evaluation: what the evaluator answers and its reasoning.
type EvaluationBody struct {
	Value        any    `json:"value,omitempty"`
	Reason       string `json:"reason"`
	RuleID       string `json:"rule_id,omitempty"`
	Bucket       *int   `json:"bucket,omitempty"`
	Share        *int   `json:"share,omitempty"`
	Prerequisite string `json:"prerequisite,omitempty"`
	Why          string `json:"why,omitempty"`
}

// AttributeBody is one attribute of the context of an evaluation: a name and a text, or a list of texts.
type AttributeBody struct {
	Name   string   `json:"name"`
	Value  *string  `json:"value,omitempty"`
	Values []string `json:"values,omitempty"`
}

// EvaluateAsk is the body of togglesEvaluate: the key of the toggle and the context, as a list of attributes.
type EvaluateAsk struct {
	Key     string          `json:"key"`
	Context []AttributeBody `json:"context,omitempty"`
}

// contextOf makes the evaluator's context of the attributes of a request: a name appears once, with a text or a list of texts.
func contextOf(attrs []AttributeBody) (eval.Context, error) {
	c := make(eval.Context, len(attrs))
	for _, a := range attrs {
		if _, dup := c[a.Name]; dup || a.Name == "" || (a.Value == nil) == (a.Values == nil) {
			return nil, api.NewError("unprocessable", "Each attribute of the context has a name, once, and either a value or values.")
		}
		if a.Value != nil {
			c[a.Name] = *a.Value
			continue
		}
		list := make([]any, 0, len(a.Values))
		for _, v := range a.Values {
			list = append(list, v)
		}
		c[a.Name] = list
	}
	return c, nil
}

func bodyOf(t Toggle) ToggleBody {
	return ToggleBody{ID: t.ID.String(), ProjectID: t.Project.String(), Key: t.Key, Description: t.Description, Type: string(t.Type), Kind: string(t.Kind), Salt: t.Salt, SafeValue: t.SafeValue, Archived: t.Archived,
		CreatedBy: PrincipalBody{Kind: string(t.CreatedByKind), ID: t.CreatedBy.String()}, CreatedAt: t.CreatedAt.UTC(), UpdatedAt: t.UpdatedAt.UTC()}
}

func stateBody(s State) StateBody {
	out := StateBody{Toggle: s.Toggle.Key, Environment: s.Environment, EnvironmentID: s.EnvironmentID.String(), State: s.State, Stored: s.Stored, ProductionLike: s.ProductionLike}
	if s.Stored {
		at := s.UpdatedAt.UTC()
		out.UpdatedAt = &at
	}
	return out
}

func toggleETag(t Toggle) string {
	return api.ETagOf("toggles-toggle", t.ID.String(), strconv.FormatInt(t.Version, 10))
}

func stateETag(s State) string {
	return api.ETagOf("toggles-state", s.Toggle.ID.String(), s.EnvironmentID.String(), strconv.FormatInt(s.Version, 10))
}

func problem(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return api.NewError("not_found", "There is no such toggle.")
	case errors.Is(err, ErrNoProject):
		return api.NewError("not_found", "There is no such Project.")
	case errors.Is(err, ErrProjectFrozen):
		return api.NewError("conflict", "The Project is archived and takes no change of its toggles.")
	case errors.Is(err, ErrNoEnvironment):
		return api.NewError("not_found", "There is no such environment. Make it with the delivery operations first.")
	case errors.Is(err, ErrTaken):
		return api.NewError("already_exists", "A toggle has that key already.")
	case errors.Is(err, ErrLimit):
		return api.NewError("unprocessable", "The Organization holds its limit of toggles.")
	case errors.Is(err, ErrVersion):
		return api.NewError("precondition_failed", "The version you changed is not the current one. Read the object again.")
	case errors.Is(err, ErrNotArchived):
		return api.NewError("conflict", "Archive the toggle before it is removed.")
	}
	return stateProblem(err)
}

// stateProblem is the answer to a refusal of a change of state or of an archiving.
func stateProblem(err error) error {
	switch {
	case errors.Is(err, ErrArchived):
		return api.NewError("conflict", "The toggle is archived and takes no change of state.")
	case errors.Is(err, ErrEnvironmentArchived):
		return api.NewError("conflict", "The environment is archived and takes no change of state.")
	case errors.Is(err, ErrProtected):
		return api.NewError("unprocessable", "This environment is production-like: change the state through the protected route, which asks for a passkey of the last five minutes and for toggles.protect.")
	case errors.Is(err, ErrNotProtected):
		return api.NewError("unprocessable", "This environment is not production-like: change the state through the ordinary route, which does not ask for toggles.protect.")
	case errors.Is(err, ErrArchiveOn):
		return api.NewError("unprocessable", "The toggle is on, or is a prerequisite, in a production-like environment: turn it off through the protected route first, which asks for a passkey of the last five minutes and for toggles.protect. "+detailOf(err)).WithCause(err)
	case errors.Is(err, ErrSegments):
		return api.NewError("unprocessable", "Segments are not kept yet: a rule cannot test membership of one.")
	case errors.Is(err, ErrInvalid):
		return api.NewError("unprocessable", describe(err)).WithCause(err)
	}
	return err
}

// describe is the sentence of a refusal: the evaluator's messages say what to change.
func describe(err error) string { return detailOf(err) }

type handlers struct{ *Records }

// projectOf is the id of the Project of the route; the contract holds it to the form of a uuid.
func projectOf(call *api.OrgCall) (uuid.UUID, error) {
	id, err := uuid.Parse(call.Path("project"))
	if err != nil {
		return uuid.Nil, problem(ErrNoProject)
	}
	return id, nil
}

func (h *handlers) createToggle(ctx context.Context, call *api.OrgCall, in NewToggleBody) (ToggleBody, error) {
	project, err := projectOf(call)
	if err != nil {
		return ToggleBody{}, err
	}
	kind := eval.Kind(in.Kind)
	if in.Kind == "" {
		kind = eval.KindRelease
	}
	t, err := h.Create(ctx, call.Unit, project, NewToggle{Key: in.Key, Description: in.Description, Type: eval.ValueType(in.Type), Kind: kind, SafeValue: eval.Normalize(in.SafeValue)}, stepOf(call))
	if err != nil {
		return ToggleBody{}, problem(err)
	}
	call.SetStatus(201)
	call.SetETag(toggleETag(t))
	call.SetLocation("/v1/organizations/" + call.Unit.Slug() + "/toggles/projects/" + project.String() + "/toggles/" + t.Key)
	return bodyOf(t), nil
}

func (h *handlers) getToggle(ctx context.Context, call *api.OrgCall, _ api.None) (ToggleBody, error) {
	project, err := projectOf(call)
	if err != nil {
		return ToggleBody{}, err
	}
	t, err := h.Get(ctx, call.Unit, project, call.Path("toggle"))
	if err != nil {
		return ToggleBody{}, problem(err)
	}
	call.SetETag(toggleETag(t))
	return bodyOf(t), nil
}

func pageOf(rows []Toggle, next *string, err error) (TogglePage, error) {
	out := make([]ToggleBody, 0, len(rows))
	for _, t := range rows {
		out = append(out, bodyOf(t))
	}
	return TogglePage{Items: out, NextCursor: next}, err
}

// archivedAsked reads the archived filter of a list.
func archivedAsked(call *api.OrgCall) bool {
	text, _ := call.Query("archived")
	return text == "true"
}

func (h *handlers) listProjectToggles(ctx context.Context, call *api.OrgCall, _ api.None) (TogglePage, error) {
	project, err := projectOf(call)
	if err != nil {
		return TogglePage{}, err
	}
	page, err := call.Page()
	if err != nil {
		return TogglePage{}, err
	}
	after := ""
	if page.After != nil {
		if len(page.After) != 1 {
			return TogglePage{}, api.NewError("invalid_cursor", "The cursor is not one this list gave.")
		}
		after = page.After[0]
	}
	rows, err := h.List(ctx, call.Unit, project, after, archivedAsked(call), page.Fetch())
	if err != nil {
		return TogglePage{}, problem(err)
	}
	rows, next, err := api.Paginate(page, rows, func(t Toggle) []string { return []string{t.Key} })
	return pageOf(rows, next, err)
}

func (h *handlers) listToggles(ctx context.Context, call *api.OrgCall, _ api.None) (TogglePage, error) {
	page, err := call.Page()
	if err != nil {
		return TogglePage{}, err
	}
	afterKey, afterProject := "", uuid.Nil
	if page.After != nil {
		if len(page.After) != 2 {
			return TogglePage{}, api.NewError("invalid_cursor", "The cursor is not one this list gave.")
		}
		afterKey = page.After[0]
		if afterProject, err = uuid.Parse(page.After[1]); err != nil {
			return TogglePage{}, api.NewError("invalid_cursor", "The cursor is not one this list gave.")
		}
	}
	rows, err := h.ListAll(ctx, call.Unit, afterKey, afterProject, archivedAsked(call), page.Fetch())
	if err != nil {
		return TogglePage{}, problem(err)
	}
	rows, next, err := api.Paginate(page, rows, func(t Toggle) []string { return []string{t.Key, t.Project.String()} })
	return pageOf(rows, next, err)
}

// versionCheck is the check of If-Match against a toggle's ETag.
func versionCheck(call *api.OrgCall) func(Toggle) error {
	return func(t Toggle) error { return call.CheckIfMatch(toggleETag(t)) }
}

func (h *handlers) updateToggle(ctx context.Context, call *api.OrgCall, in ChangeBody) (ToggleBody, error) {
	project, err := projectOf(call)
	if err != nil {
		return ToggleBody{}, err
	}
	t, err := h.Describe(ctx, call.Unit, project, call.Path("toggle"), in.Description, versionCheck(call))
	if err != nil {
		return ToggleBody{}, problem(err)
	}
	call.SetETag(toggleETag(t))
	return bodyOf(t), nil
}

func (h *handlers) archiveToggle(ctx context.Context, call *api.OrgCall, _ api.None) (ToggleBody, error) {
	project, err := projectOf(call)
	if err != nil {
		return ToggleBody{}, err
	}
	t, err := h.Archive(ctx, call.Unit, project, call.Path("toggle"), versionCheck(call), stepOf(call))
	if err != nil {
		return ToggleBody{}, problem(err)
	}
	call.SetETag(toggleETag(t))
	return bodyOf(t), nil
}

func (h *handlers) removeToggle(ctx context.Context, call *api.OrgCall, _ api.None) (api.None, error) {
	project, err := projectOf(call)
	if err != nil {
		return api.None{}, err
	}
	if err = h.Remove(ctx, call.Unit, project, call.Path("toggle"), versionCheck(call), stepOf(call)); err != nil {
		return api.None{}, problem(err)
	}
	call.SetStatus(204)
	return api.None{}, nil
}

func (h *handlers) getState(ctx context.Context, call *api.OrgCall, _ api.None) (StateBody, error) {
	project, err := projectOf(call)
	if err != nil {
		return StateBody{}, err
	}
	s, err := h.GetState(ctx, call.Unit, project, call.Path("toggle"), call.Path("environment"))
	if err != nil {
		return StateBody{}, problem(err)
	}
	call.SetETag(stateETag(s))
	return stateBody(s), nil
}

func (h *handlers) change(ctx context.Context, call *api.OrgCall, in eval.State, protected bool) (StateBody, error) {
	project, err := projectOf(call)
	if err != nil {
		return StateBody{}, err
	}
	s, err := h.SetState(ctx, call.Unit, project, call.Path("toggle"), call.Path("environment"), in, protected, func(cur State) error { return call.CheckIfMatch(stateETag(cur)) })
	if err != nil {
		return StateBody{}, problem(err)
	}
	call.SetETag(stateETag(s))
	return stateBody(s), nil
}

func (h *handlers) setState(ctx context.Context, call *api.OrgCall, in eval.State) (StateBody, error) {
	return h.change(ctx, call, in, false)
}

func (h *handlers) setProtectedState(ctx context.Context, call *api.OrgCall, in eval.State) (StateBody, error) {
	return h.change(ctx, call, in, true)
}

func (h *handlers) evaluate(ctx context.Context, call *api.OrgCall, in EvaluateAsk) (EvaluationBody, error) {
	if _, has := call.Header("Idempotency-Key"); has {
		return EvaluationBody{}, api.NewError("unprocessable", "An evaluation takes no Idempotency-Key: it changes nothing, and a stored answer would be replayed after the toggle changed.")
	}
	project, err := projectOf(call)
	if err != nil {
		return EvaluationBody{}, err
	}
	c, err := contextOf(in.Context)
	if err != nil {
		return EvaluationBody{}, err
	}
	d, err := h.Evaluate(ctx, call.Unit, project, call.Path("environment"), in.Key, c)
	if err != nil {
		return EvaluationBody{}, problem(err)
	}
	out := EvaluationBody{Value: d.Value, Reason: d.Reason, RuleID: d.RuleID, Prerequisite: d.Prerequisite, Why: d.Why}
	if d.Bucket >= 0 {
		out.Bucket, out.Share = &d.Bucket, &d.Share
	}
	return out, nil
}
