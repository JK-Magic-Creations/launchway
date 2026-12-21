package delivery

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery/deliverydb"
)

// handlers are the module's handlers of the API: they decode, ask the records, and show what comes back.
type handlers struct {
	*Records
}

// EffectiveBody is what applies to an environment once the defaults of its tier are filled in.
type EffectiveBody struct {
	ProductionLike     bool   `json:"production_like"`
	Change             string `json:"change"`
	ChangeInherited    bool   `json:"change_inherited"`
	Protected          bool   `json:"protected"`
	ProtectedInherited bool   `json:"protected_inherited"`
	SelfApproval       string `json:"self_approval"`
	EmergencyRollback  string `json:"emergency_rollback"`
}

// EnvironmentBody is an environment as the API shows it.
type EnvironmentBody struct {
	ID                string        `json:"id"`
	Name              string        `json:"name"`
	Description       string        `json:"description"`
	Stage             string        `json:"tier"`
	StageGuessed      bool          `json:"tier_guessed"`
	StageAsked        string        `json:"tier_asked,omitempty"`
	Order             int           `json:"order"`
	Change            string        `json:"change"`
	Protection        string        `json:"protection"`
	MinApprovals      int           `json:"min_approvals"`
	SelfApproval      string        `json:"self_approval"`
	EmergencyRollback string        `json:"emergency_rollback"`
	Window            *Window       `json:"window,omitempty"`
	WindowUnreadable  bool          `json:"window_unreadable,omitempty"`
	Effective         EffectiveBody `json:"effective"`
	Archived          bool          `json:"archived"`
	CreatedAt         time.Time     `json:"created_at"`
	UpdatedAt         time.Time     `json:"updated_at"`
}

// EnvironmentPage is a page of environments.
type EnvironmentPage struct {
	Items      []EnvironmentBody `json:"items"`
	NextCursor *string           `json:"next_cursor,omitempty"`
}

// NewEnvironmentBody is the body of deliveryCreateEnvironment.
type NewEnvironmentBody struct {
	Name              string  `json:"name"`
	Description       string  `json:"description,omitempty"`
	Stage             string  `json:"tier,omitempty"`
	Change            string  `json:"change,omitempty"`
	Protection        string  `json:"protection,omitempty"`
	MinApprovals      int     `json:"min_approvals,omitempty"`
	SelfApproval      string  `json:"self_approval,omitempty"`
	EmergencyRollback string  `json:"emergency_rollback,omitempty"`
	Window            *Window `json:"window,omitempty"`
}

// EnsureBody is the body of deliveryEnsureEnvironment.
type EnsureBody struct {
	Name  string `json:"name"`
	Stage string `json:"tier,omitempty"`
}

// ChangeBody is the body of deliveryUpdateEnvironment.
type ChangeBody struct {
	Description *string `json:"description,omitempty"`
}

// ProtectionBody is the body of deliveryProtectEnvironment. RemoveWindow removes the window.
type ProtectionBody struct {
	Stage             *string `json:"tier,omitempty"`
	Change            *string `json:"change,omitempty"`
	Protection        *string `json:"protection,omitempty"`
	MinApprovals      *int    `json:"min_approvals,omitempty"`
	SelfApproval      *string `json:"self_approval,omitempty"`
	EmergencyRollback *string `json:"emergency_rollback,omitempty"`
	Window            *Window `json:"window,omitempty"`
	RemoveWindow      bool    `json:"remove_window,omitempty"`
}

// OrderBody is the body of deliveryOrderEnvironments.
type OrderBody struct {
	Names []string `json:"names"`
}

// EmptyBody is the body of an operation that takes no fields.
type EmptyBody struct{}

// RemoveBody is the body of a removal for good.
type RemoveBody struct {
	Confirm string `json:"confirm"`
}

// OrderBodyOut is the answer to an order.
type OrderBodyOut struct {
	Names []string `json:"names"`
}

// FreezeBody is a freeze as the API shows it.
type FreezeBody struct {
	ID          string     `json:"id"`
	Environment string     `json:"environment,omitempty"`
	Reason      string     `json:"reason"`
	StartsAt    time.Time  `json:"starts_at"`
	EndsAt      time.Time  `json:"ends_at"`
	LiftedAt    *time.Time `json:"lifted_at,omitempty"`
	State       string     `json:"state"`
	CreatedAt   time.Time  `json:"created_at"`
}

// DefaultsBody is what the Organization sets for all its environments, as the API shows it.
type DefaultsBody struct {
	Change            string `json:"change"`
	SelfApproval      string `json:"self_approval"`
	EmergencyRollback string `json:"emergency_rollback"`
}

// StageSetBody is the body of deliverySetEnvironmentTier: the tier the environment is in, which confirms it when it is the one it has.
type StageSetBody struct {
	Stage string `json:"tier"`
}

// FreezePage is a page of freezes.
type FreezePage struct {
	Items      []FreezeBody `json:"items"`
	NextCursor *string      `json:"next_cursor,omitempty"`
}

// NewFreezeBody is the body of deliveryCreateFreeze. An empty environment freezes every environment.
type NewFreezeBody struct {
	Environment string    `json:"environment,omitempty"`
	Reason      string    `json:"reason"`
	StartsAt    time.Time `json:"starts_at"`
	EndsAt      time.Time `json:"ends_at"`
}

// StageBody is a tier as the API shows it.
type StageBody struct {
	Key            string    `json:"key"`
	Label          string    `json:"label"`
	ProductionLike bool      `json:"production_like"`
	BuiltIn        bool      `json:"built_in"`
	CreatedAt      time.Time `json:"created_at,omitzero"`
	UpdatedAt      time.Time `json:"updated_at,omitzero"`
}

// StagePage is a page of the tiers the Organization defined, with the built-in tiers it has not replaced.
type StagePage struct {
	Items      []StageBody `json:"items"`
	BuiltIn    []StageBody `json:"built_in"`
	NextCursor *string     `json:"next_cursor,omitempty"`
}

// NewStageBody is the body of deliveryCreateTier.
type NewStageBody struct {
	Key            string `json:"key"`
	Label          string `json:"label"`
	ProductionLike bool   `json:"production_like"`
}

// StageChangeBody is the body of deliveryUpdateTier.
type StageChangeBody struct {
	Label          *string `json:"label,omitempty"`
	ProductionLike *bool   `json:"production_like,omitempty"`
}

// AdmissionBody is the answer to a check of whether a launch may go.
type AdmissionBody struct {
	Environment EnvironmentBody `json:"environment"`
	At          time.Time       `json:"at"`
	Purpose     string          `json:"purpose"`
	Basis       string          `json:"basis"`
	State       string          `json:"state"`
	Reason      string          `json:"reason,omitempty"`
	Detail      string          `json:"detail"`
	NextOpen    *time.Time      `json:"next_open,omitempty"`
	Freeze      *FreezeBody     `json:"freeze,omitempty"`
	Exempt      bool            `json:"exempt"`
}

func etagOf(e Environment) string { return api.ETagOf(e.ID.String(), strconv.FormatInt(e.Version, 10)) }

func stageETag(t Stage) string { return api.ETagOf(t.ID.String(), strconv.FormatInt(t.Version, 10)) }

func bodyOf(e Environment, eff Effective) EnvironmentBody {
	return EnvironmentBody{
		ID: e.ID.String(), Name: e.Name, Description: e.Description, Stage: e.Stage, StageGuessed: e.StageGuessed, StageAsked: e.StageAsked, WindowUnreadable: e.WindowUnreadable, Order: e.Place, Change: orStage(e.ChangeMode),
		Protection: protectionText(e.Protected), MinApprovals: e.MinApprovals, SelfApproval: e.SelfApproval, EmergencyRollback: e.EmergencyRollback,
		Window: e.Window, Archived: e.Archived, CreatedAt: e.CreatedAt.UTC(), UpdatedAt: e.UpdatedAt.UTC(),
		Effective: EffectiveBody{ProductionLike: eff.ProductionLike, Change: eff.ChangeMode, ChangeInherited: eff.ChangeInherited,
			Protected: eff.Protected, ProtectedInherited: eff.ProtectedInherited, SelfApproval: eff.SelfApproval, EmergencyRollback: eff.EmergencyRollback},
	}
}

// view is an environment with its effective settings.
func (h *handlers) view(ctx context.Context, call *api.OrgCall, e Environment) (EnvironmentBody, error) {
	pl, err := h.Meaning(ctx, call.Unit, e)
	if err != nil {
		return EnvironmentBody{}, err
	}
	orgChange, err := h.orgDefaults(ctx, deliverydb.New(call.Unit.Tx()), call.Unit.Organization())
	if err != nil {
		return EnvironmentBody{}, err
	}
	return bodyOf(e, EffectiveOf(e, pl, orgChange)), nil
}

func freezeBodyOf(f Freeze, now time.Time) FreezeBody {
	state := "active"
	switch {
	case f.EnvironmentDeletedAt != nil:
		state = "environment_removed"
	case f.LiftedAt != nil:
		state = "lifted"
	case !f.EndsAt.After(now):
		state = "ended"
	case f.StartsAt.After(now):
		state = "scheduled"
	}
	out := FreezeBody{ID: f.ID.String(), Environment: f.Environment, Reason: f.Reason, StartsAt: f.StartsAt.UTC(), EndsAt: f.EndsAt.UTC(), State: state, CreatedAt: f.CreatedAt.UTC()}
	if f.LiftedAt != nil {
		t := f.LiftedAt.UTC()
		out.LiftedAt = &t
	}
	return out
}

// problem turns the module's errors into the API's; any other error is the framework's to map.
func problem(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return api.NewError("not_found", "There is no such environment, tier or freeze.")
	case errors.Is(err, ErrTaken):
		return api.NewError("already_exists", sentence(err))
	case errors.Is(err, ErrInUse), errors.Is(err, ErrOver):
		return api.NewError("conflict", sentence(err))
	case errors.Is(err, ErrForbidden):
		return api.NewError("forbidden", sentence(err))
	case errors.Is(err, ErrInvalid), errors.Is(err, ErrConfirm), errors.Is(err, ErrLimit):
		return api.NewError("unprocessable", sentence(err))
	case errors.Is(err, ErrVersion):
		return api.NewError("precondition_failed", "It changed since it was read. Read it again.")
	}
	return err
}

// sentence is the detail of a refusal of the module, which says what is wrong in words.
func sentence(err error) string {
	if errors.Is(err, ErrConfirm) {
		return "Type the name of the environment to remove it for good."
	}
	d := detailOf(err)
	if strings.HasSuffix(d, ".") {
		return d
	}
	return d + "."
}

func (h *handlers) listEnvironments(ctx context.Context, call *api.OrgCall, _ api.None) (EnvironmentPage, error) {
	page, err := call.Page()
	if err != nil {
		return EnvironmentPage{}, err
	}
	afterPlace, afterKey := int32(-1), []byte{}
	if len(page.After) == 2 {
		n, perr := strconv.ParseInt(page.After[0], 10, 32)
		if perr != nil {
			return EnvironmentPage{}, api.ErrCursor
		}
		afterPlace, afterKey = int32(n), []byte(page.After[1])
	}
	rows, err := h.List(ctx, call.Unit, afterPlace, afterKey, page.Fetch())
	if err != nil {
		return EnvironmentPage{}, problem(err)
	}
	rows, next, err := api.Paginate(page, rows, func(e Environment) []string { return []string{strconv.Itoa(e.Place), strings.ToLower(e.Name)} })
	out := EnvironmentPage{Items: make([]EnvironmentBody, 0, len(rows)), NextCursor: next}
	for _, e := range rows {
		b, verr := h.view(ctx, call, e)
		if verr != nil {
			return EnvironmentPage{}, problem(verr)
		}
		out.Items = append(out.Items, b)
	}
	return out, err
}

func (h *handlers) createEnvironment(ctx context.Context, call *api.OrgCall, in NewEnvironmentBody) (EnvironmentBody, error) {
	n := NewEnvironment{Name: in.Name, Description: in.Description, Stage: in.Stage, ChangeMode: in.Change, MinApprovals: in.MinApprovals,
		SelfApproval: in.SelfApproval, EmergencyRollback: in.EmergencyRollback, Window: in.Window}
	if in.Change == FollowStage {
		n.ChangeMode = ""
	}
	if in.Protection != "" {
		p, perr := protectionOf(in.Protection)
		if perr != nil {
			return EnvironmentBody{}, problem(perr)
		}
		n.Protected = p
	}
	e, err := h.Create(ctx, call.Unit, n)
	if err != nil {
		return EnvironmentBody{}, problem(err)
	}
	call.SetStatus(201)
	call.SetETag(etagOf(e))
	call.SetLocation("/v1/organizations/" + call.Unit.Slug() + "/delivery/environments/" + e.Name)
	return h.view(ctx, call, e)
}

func (h *handlers) ensureEnvironment(ctx context.Context, call *api.OrgCall, in EnsureBody) (EnvironmentBody, error) {
	e, created, err := h.Ensure(ctx, call.Unit, in.Name, in.Stage)
	if err != nil {
		return EnvironmentBody{}, problem(err)
	}
	if created {
		call.SetStatus(201)
		call.SetLocation("/v1/organizations/" + call.Unit.Slug() + "/delivery/environments/" + e.Name)
	}
	call.SetETag(etagOf(e))
	return h.view(ctx, call, e)
}

func (h *handlers) getEnvironment(ctx context.Context, call *api.OrgCall, _ api.None) (EnvironmentBody, error) {
	e, err := h.Find(ctx, call.Unit, call.Path("environment"))
	if err != nil {
		return EnvironmentBody{}, problem(err)
	}
	call.SetETag(etagOf(e))
	return h.view(ctx, call, e)
}

// current finds the environment of the route and checks If-Match against its version.
func (h *handlers) current(ctx context.Context, call *api.OrgCall) (Environment, error) {
	e, err := h.Find(ctx, call.Unit, call.Path("environment"))
	if err != nil {
		return Environment{}, problem(err)
	}
	return e, call.CheckIfMatch(etagOf(e))
}

func (h *handlers) change(ctx context.Context, call *api.OrgCall, c Change) (EnvironmentBody, error) {
	e, err := h.current(ctx, call)
	if err != nil {
		return EnvironmentBody{}, err
	}
	e, err = h.Update(ctx, call.Unit, e.ID, e.Version, c)
	if err != nil {
		return EnvironmentBody{}, problem(err)
	}
	call.SetETag(etagOf(e))
	return h.view(ctx, call, e)
}

func (h *handlers) updateEnvironment(ctx context.Context, call *api.OrgCall, in ChangeBody) (EnvironmentBody, error) {
	return h.change(ctx, call, Change{Description: in.Description})
}

func (h *handlers) archiveEnvironment(ctx context.Context, call *api.OrgCall, _ EmptyBody) (EnvironmentBody, error) {
	archived := true
	return h.change(ctx, call, Change{Archived: &archived})
}

func (h *handlers) unarchiveEnvironment(ctx context.Context, call *api.OrgCall, _ EmptyBody) (EnvironmentBody, error) {
	archived := false
	return h.change(ctx, call, Change{Archived: &archived})
}

func (h *handlers) protectEnvironment(ctx context.Context, call *api.OrgCall, in ProtectionBody) (EnvironmentBody, error) {
	e, err := h.current(ctx, call)
	if err != nil {
		return EnvironmentBody{}, err
	}
	c := ProtectionChange{Stage: in.Stage, ChangeMode: in.Change, Protection: in.Protection, MinApprovals: in.MinApprovals,
		SelfApproval: in.SelfApproval, EmergencyRollback: in.EmergencyRollback}
	switch {
	case in.RemoveWindow && in.Window != nil:
		return EnvironmentBody{}, problem(refuse(ErrInvalid, "give a window or remove it, not both"))
	case in.RemoveWindow:
		none := (*Window)(nil)
		c.Window = &none
	case in.Window != nil:
		c.Window = &in.Window
	}
	e, err = h.Protect(ctx, call.Unit, e.ID, e.Version, c)
	if err != nil {
		return EnvironmentBody{}, problem(err)
	}
	call.SetETag(etagOf(e))
	return h.view(ctx, call, e)
}

func (h *handlers) deleteEnvironment(ctx context.Context, call *api.OrgCall, in RemoveBody) (api.None, error) {
	e, err := h.current(ctx, call)
	if err != nil {
		return api.None{}, err
	}
	if err = h.Delete(ctx, call.Unit, e.ID, e.Version, in.Confirm); err != nil {
		return api.None{}, problem(err)
	}
	call.SetStatus(204)
	return api.None{}, nil
}

func (h *handlers) orderEnvironments(ctx context.Context, call *api.OrgCall, in OrderBody) (OrderBodyOut, error) {
	if err := h.Order(ctx, call.Unit, in.Names); err != nil {
		return OrderBodyOut{}, problem(err)
	}
	return OrderBodyOut(in), nil
}

func (h *handlers) checkEnvironment(ctx context.Context, call *api.OrgCall, _ api.None) (AdmissionBody, error) {
	at := time.Time{}
	if s, ok := call.Query("at"); ok && s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return AdmissionBody{}, problem(refuse(ErrInvalid, "at is a time such as 2026-01-02T03:04:05Z"))
		}
		at = t
	}
	word, _ := call.Query("purpose")
	purpose, ok := previewPurpose(word)
	if !ok {
		return AdmissionBody{}, problem(refuse(ErrInvalid, "purpose is launch or rollback"))
	}
	e, eff, adm, err := h.Check(ctx, call.Unit, call.Path("environment"), at, purpose)
	if err != nil {
		return AdmissionBody{}, problem(err)
	}
	if at.IsZero() {
		at = call.Unit.Now()
	}
	out := AdmissionBody{Environment: bodyOf(e, eff), At: at.UTC(), Purpose: purpose.String(), Basis: "preview", State: adm.State, Reason: adm.Reason, Detail: adm.Detail, Exempt: adm.Exempt}
	if !adm.NextOpen.IsZero() {
		t := adm.NextOpen.UTC()
		out.NextOpen = &t
	}
	if adm.Freeze != nil {
		f := freezeBodyOf(*adm.Freeze, at)
		out.Freeze = &f
	}
	return out, nil
}
