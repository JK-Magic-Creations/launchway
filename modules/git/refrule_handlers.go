package git

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/pulls"
)

// ApprovalRuleBody is what a rule of refs asks of an approval of a pull request into a branch it covers.
type ApprovalRuleBody struct {
	// Required is how many approvals that count a merge needs, 0 for none.
	Required int `json:"required"`
	// FreshOnly: an approval counts only for the commit it was given for, so the next push takes it away.
	FreshOnly bool `json:"fresh_only"`
	// NotByAuthor: the approval of the one who opened the pull request does not count, nor of the person an agent opened it for.
	NotByAuthor bool `json:"not_by_author"`
	// NotByPusher: the approval of the one who pushed the latest commit does not count.
	NotByPusher bool `json:"not_by_pusher"`
}

func approvalRuleBody(r pulls.ReviewRule) ApprovalRuleBody {
	return ApprovalRuleBody{Required: r.Required, FreshOnly: r.FreshOnly, NotByAuthor: r.NotByAuthor, NotByPusher: r.NotByPusher}
}

// RefRuleBody is a rule of refs as the API shows it.
type RefRuleBody struct {
	ID           string           `json:"id"`
	Scope        string           `json:"scope"`
	Pattern      string           `json:"pattern"`
	AllowDelete  bool             `json:"allow_delete"`
	AllowForce   bool             `json:"allow_force"`
	AllowDirect  bool             `json:"allow_direct"`
	AllowCreate  bool             `json:"allow_create"`
	Creators     []string         `json:"creators"`
	Bypass       []string         `json:"bypass"`
	BypassReason string           `json:"bypass_reason,omitempty"`
	Approvals    ApprovalRuleBody `json:"approvals"`
	// RequiredChecks are the checks that must have passed for the commit that is merged.
	RequiredChecks []string  `json:"required_checks"`
	Default        bool      `json:"default"`
	CreatedAt      time.Time `json:"created_at"`
	MadeBy         string    `json:"made_by,omitempty"`
	// Warnings is said when a rule is saved: the checks it asks for that no run has reported, and that a direct push goes round them.
	Warnings []string `json:"warnings,omitempty"`
}

// RefRulePage is a page of rules of refs.
type RefRulePage struct {
	Items      []RefRuleBody `json:"items"`
	NextCursor *string       `json:"next_cursor,omitempty"`
}

// RefRuleSettingsBody is the body of the make and of the replacement of a rule of refs: every field but the two that are not available
// yet is given, and one that is missing is refused, never taken as a default.
type RefRuleSettingsBody struct {
	Pattern      string   `json:"pattern"`
	AllowDelete  *bool    `json:"allow_delete"`
	AllowForce   *bool    `json:"allow_force"`
	AllowDirect  *bool    `json:"allow_direct"`
	AllowCreate  *bool    `json:"allow_create"`
	Creators     []string `json:"creators"`
	Bypass       []string `json:"bypass"`
	BypassReason *string  `json:"bypass_reason"`
	// Approvals may be left out of a new rule, which then asks nothing of an approval, and of a change of a rule that asks nothing.
	Approvals *ApprovalRuleBody `json:"approvals,omitempty"`
	// RequiredChecks may be left out in the same way.
	RequiredChecks       *[]string `json:"required_checks,omitempty"`
	RequireLinearHistory bool      `json:"require_linear_history,omitempty"`
	RequireSignedCommits bool      `json:"require_signed_commits,omitempty"`
}

// missingSetting says which field of the body is not given, or nothing when all are.
func (in RefRuleSettingsBody) missingSetting() string {
	switch {
	case in.AllowDelete == nil:
		return "allow_delete"
	case in.AllowForce == nil:
		return "allow_force"
	case in.AllowDirect == nil:
		return "allow_direct"
	case in.AllowCreate == nil:
		return "allow_create"
	case in.Creators == nil:
		return "creators"
	case in.Bypass == nil:
		return "bypass"
	case in.BypassReason == nil:
		return "bypass_reason"
	}
	return ""
}

// RefRuleRemoved is the answer of the removal of a rule.
type RefRuleRemoved struct {
	Removed bool `json:"removed"`
}

// RefProtectionBody says which rules cover a ref and whether it is protected.
type RefProtectionBody struct {
	Ref       string        `json:"ref"`
	Protected bool          `json:"protected"`
	Rules     []RefRuleBody `json:"rules"`
	// DefaultBranch is given when the ref is the default branch.
	DefaultBranch *DefaultBranchBody `json:"default_branch,omitempty"`
}

func ids(in []uuid.UUID) []string {
	out := make([]string, 0, len(in))
	for _, id := range in {
		out = append(out, id.String())
	}
	return out
}

func ruleBodyOf(r RefRule) RefRuleBody {
	scope := "organization"
	if r.Repository != uuid.Nil {
		scope = "repository"
	}
	return RefRuleBody{ID: r.ID.String(), Scope: scope, Pattern: r.Pattern, AllowDelete: r.AllowDelete, AllowForce: r.AllowForce, AllowDirect: r.AllowDirect,
		AllowCreate: r.AllowCreate, Creators: ids(r.Creators), Bypass: ids(r.Bypass), BypassReason: r.BypassReason, Approvals: approvalRuleBody(r.Approvals), RequiredChecks: append([]string{}, r.Checks...), Default: r.Default, CreatedAt: r.CreatedAt.UTC(), MadeBy: madeBy(r.MadeBy)}
}

func parseIDs(in []string) ([]uuid.UUID, error) {
	out := make([]uuid.UUID, 0, len(in))
	for _, s := range in {
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, refuse(ErrInvalid, "those who may create or bypass are named by id")
		}
		out = append(out, id)
	}
	return out, nil
}

func ruleSettingsOf(in RefRuleSettingsBody) (RefRuleSettings, error) {
	if field := in.missingSetting(); field != "" {
		return RefRuleSettings{}, refuse(ErrInvalid, "a rule says all of what it does: "+field+" is not given, and no field has a default")
	}
	creators, err := parseIDs(in.Creators)
	if err != nil {
		return RefRuleSettings{}, err
	}
	bypass, err := parseIDs(in.Bypass)
	if err != nil {
		return RefRuleSettings{}, err
	}
	var approvals pulls.ReviewRule
	if a := in.Approvals; a != nil {
		approvals = pulls.ReviewRule{Required: a.Required, FreshOnly: a.FreshOnly, NotByAuthor: a.NotByAuthor, NotByPusher: a.NotByPusher}
	}
	var checks []string
	if in.RequiredChecks != nil {
		checks = *in.RequiredChecks
	}
	return RefRuleSettings{Approvals: approvals, Checks: checks, Pattern: in.Pattern, AllowDelete: *in.AllowDelete, AllowForce: *in.AllowForce, AllowDirect: *in.AllowDirect, AllowCreate: *in.AllowCreate,
		Creators: creators, Bypass: bypass, BypassReason: *in.BypassReason, RequireLinearHistory: in.RequireLinearHistory, RequireSignedCommits: in.RequireSignedCommits}, nil
}

func ruleProblem(err error) error {
	switch {
	case errors.Is(err, ErrRefRuleNotFound):
		return api.NewError("not_found", "There is no such rule of refs.")
	case errors.Is(err, ErrRefRuleBound):
		return api.NewError("unprocessable", sentence(err))
	}
	return problem(err)
}

// ruleScope is the place the path names: a repository by name, or the Organization (the zero id) when the operation has no repository.
func (h *Hosting) ruleScope(ctx context.Context, call *api.OrgCall, inRepository, write bool) (uuid.UUID, error) {
	if !inRepository {
		return uuid.Nil, nil
	}
	r, err := h.repositoryOf(ctx, call, write)
	return r.ID, err
}

func ruleID(call *api.OrgCall) (uuid.UUID, error) {
	id, err := uuid.Parse(call.Path("rule"))
	if err != nil {
		return uuid.Nil, ruleProblem(ErrRefRuleNotFound)
	}
	return id, nil
}

func (h *Hosting) listRules(ctx context.Context, call *api.OrgCall, inRepository bool) (RefRulePage, error) {
	scope, err := h.ruleScope(ctx, call, inRepository, false)
	if err != nil {
		return RefRulePage{}, err
	}
	items, next, err := byID(call, func(after uuid.UUID, size int32) ([]RefRule, error) {
		return h.RefRules(ctx, call.Unit, scope, after, size)
	}, func(r RefRule) uuid.UUID { return r.ID }, ruleBodyOf)
	return RefRulePage{Items: items, NextCursor: next}, err
}

func (h *Hosting) createRule(ctx context.Context, call *api.OrgCall, in RefRuleSettingsBody, inRepository bool) (RefRuleBody, error) {
	scope, err := h.ruleScope(ctx, call, inRepository, true)
	if err != nil {
		return RefRuleBody{}, err
	}
	s, err := ruleSettingsOf(in)
	if err != nil {
		return RefRuleBody{}, problem(err)
	}
	if err = api.FreshPasskey(call.Call, stepUpWithin); err != nil {
		return RefRuleBody{}, err
	}
	r, err := h.CreateRefRule(ctx, call.Unit, scope, s)
	if err != nil {
		return RefRuleBody{}, ruleProblem(err)
	}
	return h.savedRule(ctx, call.Unit, scope, r)
}

func (h *Hosting) getRule(ctx context.Context, call *api.OrgCall, inRepository bool) (RefRuleBody, error) {
	scope, err := h.ruleScope(ctx, call, inRepository, false)
	if err != nil {
		return RefRuleBody{}, err
	}
	id, err := ruleID(call)
	if err != nil {
		return RefRuleBody{}, err
	}
	r, err := h.RefRule(ctx, call.Unit, scope, id)
	if err != nil {
		return RefRuleBody{}, ruleProblem(err)
	}
	return ruleBodyOf(r), nil
}

func (h *Hosting) updateRule(ctx context.Context, call *api.OrgCall, in RefRuleSettingsBody, inRepository bool) (RefRuleBody, error) {
	scope, err := h.ruleScope(ctx, call, inRepository, true)
	if err != nil {
		return RefRuleBody{}, err
	}
	id, err := ruleID(call)
	if err != nil {
		return RefRuleBody{}, err
	}
	s, err := ruleSettingsOf(in)
	if err != nil {
		return RefRuleBody{}, problem(err)
	}
	if in.Approvals == nil || in.RequiredChecks == nil {
		old, oerr := h.RefRule(ctx, call.Unit, scope, id)
		if oerr != nil {
			return RefRuleBody{}, ruleProblem(oerr)
		}
		if in.RequiredChecks == nil && len(old.Checks) > 0 {
			return RefRuleBody{}, problem(refuse(ErrInvalid, "the rule asks for checks, and a change replaces all of a rule: give required_checks too, as they are or as you want them"))
		}
		if in.Approvals == nil && old.Approvals != (pulls.ReviewRule{}) {
			return RefRuleBody{}, problem(refuse(ErrInvalid, "the rule says what an approval must be, and a change replaces all of a rule: give approvals too, as it is or as you want it"))
		}
	}
	if err = api.FreshPasskey(call.Call, stepUpWithin); err != nil {
		return RefRuleBody{}, err
	}
	r, err := h.UpdateRefRule(ctx, call.Unit, scope, id, s)
	if err != nil {
		return RefRuleBody{}, ruleProblem(err)
	}
	return h.savedRule(ctx, call.Unit, scope, r)
}

func (h *Hosting) deleteRule(ctx context.Context, call *api.OrgCall, inRepository bool) (RefRuleRemoved, error) {
	scope, err := h.ruleScope(ctx, call, inRepository, true)
	if err != nil {
		return RefRuleRemoved{}, err
	}
	id, err := ruleID(call)
	if err != nil {
		return RefRuleRemoved{}, err
	}
	if err = api.FreshPasskey(call.Call, stepUpWithin); err != nil {
		return RefRuleRemoved{}, err
	}
	if err = h.DeleteRefRule(ctx, call.Unit, scope, id); err != nil {
		return RefRuleRemoved{}, ruleProblem(err)
	}
	return RefRuleRemoved{Removed: true}, nil
}

func (h *Hosting) getRefProtection(ctx context.Context, call *api.OrgCall, _ api.None) (RefProtectionBody, error) {
	r, err := h.repositoryOf(ctx, call, false)
	if err != nil {
		return RefProtectionBody{}, err
	}
	ref, _ := call.Query("ref")
	v, err := h.EffectiveRefRules(ctx, call.Unit, r.ID, ref)
	if err != nil {
		return RefProtectionBody{}, ruleProblem(err)
	}
	out := RefProtectionBody{Ref: v.Ref, Protected: v.Protected, Rules: make([]RefRuleBody, 0, len(v.Rules))}
	for _, rule := range v.Rules {
		out.Rules = append(out.Rules, ruleBodyOf(rule))
	}
	if ref == branchRefPrefix+r.DefaultBranch {
		out.DefaultBranch = &DefaultBranchBody{Push: string(r.DefaultPush), Consequence: r.DefaultPush.consequence()}
	}
	return out, nil
}

// The operations of the two places: a repository's rules (named in the path) and the Organization's.
func (h *Hosting) listRepoRules(ctx context.Context, c *api.OrgCall, _ api.None) (RefRulePage, error) {
	return h.listRules(ctx, c, true)
}
func (h *Hosting) listOrgRules(ctx context.Context, c *api.OrgCall, _ api.None) (RefRulePage, error) {
	return h.listRules(ctx, c, false)
}
func (h *Hosting) createRepoRule(ctx context.Context, c *api.OrgCall, in RefRuleSettingsBody) (RefRuleBody, error) {
	return h.createRule(ctx, c, in, true)
}
func (h *Hosting) createOrgRule(ctx context.Context, c *api.OrgCall, in RefRuleSettingsBody) (RefRuleBody, error) {
	return h.createRule(ctx, c, in, false)
}
func (h *Hosting) getRepoRule(ctx context.Context, c *api.OrgCall, _ api.None) (RefRuleBody, error) {
	return h.getRule(ctx, c, true)
}
func (h *Hosting) getOrgRule(ctx context.Context, c *api.OrgCall, _ api.None) (RefRuleBody, error) {
	return h.getRule(ctx, c, false)
}
func (h *Hosting) updateRepoRule(ctx context.Context, c *api.OrgCall, in RefRuleSettingsBody) (RefRuleBody, error) {
	return h.updateRule(ctx, c, in, true)
}
func (h *Hosting) updateOrgRule(ctx context.Context, c *api.OrgCall, in RefRuleSettingsBody) (RefRuleBody, error) {
	return h.updateRule(ctx, c, in, false)
}
func (h *Hosting) deleteRepoRule(ctx context.Context, c *api.OrgCall, _ api.None) (RefRuleRemoved, error) {
	return h.deleteRule(ctx, c, true)
}
func (h *Hosting) deleteOrgRule(ctx context.Context, c *api.OrgCall, _ api.None) (RefRuleRemoved, error) {
	return h.deleteRule(ctx, c, false)
}

// madeBy is the id of who made a rule as the API says it, or nothing for a rule the system made.
func madeBy(id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}
	return id.String()
}

// directPushWarning says that the checks of a rule hold merges only.
const directPushWarning = "The rule asks for checks and allows a direct push, so whoever may push to these refs goes round the checks: set allow_direct to false to have every change come by a pull request."

// savedRule is the answer to a rule that was saved: with a warning when it asks for a check nobody has seen, which would hold every merge back,
// and when it asks for checks that a direct push goes round.
func (*Hosting) savedRule(ctx context.Context, u *work.Unit, scope uuid.UUID, r RefRule) (RefRuleBody, error) {
	out := ruleBodyOf(r)
	unseen, err := unseenChecks(ctx, u, scope, r.Checks)
	if err != nil {
		return RefRuleBody{}, err
	}
	if len(unseen) > 0 {
		out.Warnings = []string{pulls.UnseenChecks(unseen) + "."}
	}
	if len(r.Checks) > 0 && r.AllowDirect {
		out.Warnings = append(out.Warnings, directPushWarning)
	}
	return out, nil
}
