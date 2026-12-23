package git

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/pulls"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/refrule"
)

// The rules of the refs of a repository, and of the Organization's repositories: what may be done to the refs a pattern names (deleted,
// forced, pushed to directly, created), and who may bypass each rule, recorded with who and why. A rule of a repository only adds to the
// Organization's: a ref is held to the strictest of every rule that covers it (see refrule). They are judged where a push is: before Git runs
// (names), and by Git itself for the update that is not a fast-forward.

// TargetRefRule is the kind of target of an entry about a rule of refs.
const TargetRefRule = "git.ref_rule"

// The kinds of entry of the rules of refs.
const (
	KindRefRuleCreated    entry.Kind = "git.ref_rule_created"
	KindRefRuleChanged    entry.Kind = "git.ref_rule_changed"
	KindRefRuleDeleted    entry.Kind = "git.ref_rule_deleted"
	KindRefRuleOverridden entry.Kind = "git.ref_rule_bypassed"
	// KindPushRefused is a push the rules of refs refused whole: nothing of it was stored.
	KindPushRefused entry.Kind = "git.push_refused"
)

// What a refusal of a pattern, and of a ref asked about, says: fixed words, not the text of an error.
const (
	patternWords = "A pattern of refs is a full name that starts with refs/ and is at most 200 bytes, with no space, control character or any of \\ ? [ ] ~ ^ : { }, no part that is empty, starts with a dot or ends in .lock, no .. or @{, and ** only as a whole part."
	refWords     = "A ref is a full name as Git writes it, starting with refs/, with no star and none of the characters or forms a ref name cannot have."
)

// ErrRefRuleNotFound is a rule that is not there.
var ErrRefRuleNotFound = errors.New("git: no such rule of refs")

// errTooManyRules is a repository whose rules, with the Organization's, are more than the bounds allow: what judges a push refuses it.
var errTooManyRules = errors.New("git: more rules of refs than the places may hold")

// ErrRefRuleBound is a place that holds as many rules as it may.
var ErrRefRuleBound = errors.New("git: the place holds as many rules of refs as it may")

// RefRule is a rule of refs as the module keeps it. Repository is the zero id for a rule of the Organization.
type RefRule struct {
	ID, Repository uuid.UUID
	Pattern        string
	// AllowDelete, AllowForce, AllowDirect and AllowCreate say what may be done to the refs the pattern covers (false forbids it).
	AllowDelete, AllowForce, AllowDirect, AllowCreate bool
	Creators, Bypass                                  []uuid.UUID
	BypassReason                                      string
	// Approvals is what the rule asks of an approval of a pull request into a branch it covers.
	Approvals pulls.ReviewRule
	// Checks are the checks that must have passed for the commit before a pull request is merged into a branch it covers.
	Checks []string
	// Default says the rule was made with the repository, for its default branch, and not by a person.
	Default   bool
	CreatedAt time.Time
	// MadeBy is who made the rule, by the id of the person, service account or token that acted; all zeros for a rule the system made.
	MadeBy uuid.UUID
}

// RefRuleSettings are what a person gives a rule.
type RefRuleSettings struct {
	Pattern                                           string
	AllowDelete, AllowForce, AllowDirect, AllowCreate bool
	Creators, Bypass                                  []uuid.UUID
	BypassReason                                      string
	Approvals                                         pulls.ReviewRule
	Checks                                            []string
	// RequireLinearHistory and RequireSignedCommits are choices the module cannot hold a push to yet: the objects of a push are not read
	// before its refs move, and no signature is verified. A rule that asks for either is refused, never taken and then not kept.
	RequireLinearHistory, RequireSignedCommits bool
}

// MaxRefRules is the most rules one repository holds, and the most the Organization holds.
const MaxRefRules = refrule.MaxRules

func ruleOf(r gitdb.GitRefRule) RefRule {
	approvals := pulls.RuleOf(r.ApprovalAsks)
	approvals.Required = int(r.RequiredApprovals.Int32) // 0 when the column is empty
	out := RefRule{ID: r.ID, Pattern: r.Pattern, AllowDelete: r.AllowDelete, AllowForce: r.AllowForce, AllowDirect: r.AllowDirect, AllowCreate: r.AllowCreate,
		Creators: r.CreatorIds, Bypass: r.BypassIds, BypassReason: r.BypassReason, Default: r.IsDefault, CreatedAt: r.CreatedAt, MadeBy: r.MadeBy,
		Approvals: approvals, Checks: r.RequiredChecks}
	if r.RepositoryID != nil {
		out.Repository = *r.RepositoryID
	}
	return out
}

// scope is the place of a rule: a repository, or the Organization when the id is zero.
func scopeOf(repo uuid.UUID) *uuid.UUID {
	if repo == uuid.Nil {
		return nil
	}
	return &repo
}

func (r RefRule) judged() refrule.Rule {
	scope := refrule.ScopeRepository
	if r.Repository == uuid.Nil {
		scope = refrule.ScopeOrganization
	}
	return refrule.Rule{ID: r.ID, Scope: scope, Pattern: r.Pattern, AllowDelete: r.AllowDelete, AllowForce: r.AllowForce, AllowDirect: r.AllowDirect,
		AllowCreate: r.AllowCreate, Creators: r.Creators, Bypass: r.Bypass, BypassReason: r.BypassReason, Default: r.Default}
}

func validRefRule(in RefRuleSettings) (RefRuleSettings, error) {
	if refrule.ValidPattern(in.Pattern) != nil {
		return in, refuse(ErrInvalid, patternWords)
	}
	if in.RequireLinearHistory || in.RequireSignedCommits {
		return in, refuse(ErrNotAvailable, "a rule cannot require a linear history or signed commits yet: this server does not read the objects of a push before its refs move, and it verifies no signature, so it will not say it holds a push to what it cannot check")
	}
	in.Checks = uniqueNames(in.Checks)
	if err := validAsks(in); err != nil {
		return in, err
	}
	if len(in.Creators) > refrule.MaxPeople || len(in.Bypass) > refrule.MaxPeople {
		return in, refuse(ErrInvalid, fmt.Sprintf("a rule names at most %d who may create and %d who may bypass", refrule.MaxPeople, refrule.MaxPeople))
	}
	if reason := utf8.RuneCountInString(in.BypassReason); len(in.Bypass) > 0 && (reason == 0 || reason > refrule.MaxReasons) {
		return in, refuse(ErrInvalid, fmt.Sprintf("those who may bypass a rule need a reason of 1 to %d characters, which is recorded with every use", refrule.MaxReasons))
	}
	if len(in.Bypass) == 0 && in.BypassReason != "" {
		return in, refuse(ErrInvalid, "a reason for a bypass is given only with those who may bypass")
	}
	if slices.Contains(in.Creators, uuid.Nil) || slices.Contains(in.Bypass, uuid.Nil) {
		return in, refuse(ErrInvalid, "those who may create or bypass are named by id")
	}
	in.Creators, in.Bypass = uniqueIDs(in.Creators), uniqueIDs(in.Bypass)
	return in, nil
}

// validAsks refuses what a rule cannot ask of a pull request: approvals and checks.
func validAsks(in RefRuleSettings) error {
	if in.Approvals.Required < 0 || in.Approvals.Required > pulls.MaxRequired {
		return refuse(ErrInvalid, fmt.Sprintf("a rule asks for 0 to %d approvals", pulls.MaxRequired))
	}
	if len(in.Checks) > pulls.MaxRequiredChecks || slices.ContainsFunc(in.Checks, func(n string) bool { return !pulls.ValidCheckName(n) }) {
		return refuse(ErrInvalid, fmt.Sprintf("a rule asks for at most %d checks, each the name of a pipeline, or of a pipeline and one of its steps with a slash between (build, build/test), of at most %d bytes", pulls.MaxRequiredChecks, pulls.MaxCheckName))
	}
	return nil
}

func uniqueIDs(ids []uuid.UUID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func ruleFacts(r RefRule) map[string]any {
	facts := map[string]any{"pattern": r.Pattern, "scope": "organization", "allow_delete": r.AllowDelete, "allow_force": r.AllowForce, "allow_direct": r.AllowDirect,
		"allow_create": r.AllowCreate, "creators": int64(len(r.Creators)), "bypassers": int64(len(r.Bypass)), "default": r.Default,
		"approvals_required": int64(r.Approvals.Required), "approvals_fresh_only": r.Approvals.FreshOnly, "approvals_not_by_author": r.Approvals.NotByAuthor, "approvals_not_by_pusher": r.Approvals.NotByPusher,
		"checks_required": int64(len(r.Checks)), "checks": namesFact(r.Checks)}
	if r.Repository != uuid.Nil {
		facts["scope"], facts["repository"] = "repository", r.Repository
	}
	return facts
}

// RefRules is a page of the rules of a repository (or of the Organization, for the zero id), in the order of their ids, after a cursor.
func (*Hosting) RefRules(ctx context.Context, u *work.Unit, repo, after uuid.UUID, size int32) ([]RefRule, error) {
	rows, err := listRules(ctx, gitdb.New(u.Tx()), u.Organization(), repo, after, size)
	out := make([]RefRule, 0, len(rows))
	for _, r := range rows {
		out = append(out, ruleOf(r))
	}
	return out, err
}

// listRules reads a page of the rules of a place, by the statement of that place.
func listRules(ctx context.Context, q *gitdb.Queries, org, repo, after uuid.UUID, size int32) ([]gitdb.GitRefRule, error) {
	if repo == uuid.Nil {
		return q.ListOrgRefRules(ctx, gitdb.ListOrgRefRulesParams{OrgID: org, After: after, Size: size})
	}
	return q.ListRefRules(ctx, gitdb.ListRefRulesParams{OrgID: org, RepositoryID: repo, After: after, Size: size})
}

// countRules is how many rules a place has, by the statement of that place.
func countRules(ctx context.Context, q *gitdb.Queries, org, repo uuid.UUID) (int64, error) {
	if repo == uuid.Nil {
		return q.CountOrgRefRules(ctx, org)
	}
	return q.CountRefRules(ctx, gitdb.CountRefRulesParams{OrgID: org, RepositoryID: repo})
}

// RefRule is one rule of a repository (or of the Organization).
func (*Hosting) RefRule(ctx context.Context, u *work.Unit, repo, id uuid.UUID) (RefRule, error) {
	r, err := gitdb.New(u.Tx()).RefRuleByID(ctx, gitdb.RefRuleByIDParams{OrgID: u.Organization(), ID: id, RepositoryID: scopeOf(repo)})
	if tenancy.IsNoRows(err) {
		return RefRule{}, ErrRefRuleNotFound
	}
	return ruleOf(r), err
}

// CreateRefRule makes a rule of a live repository, or of the Organization for the zero id. It is the record of who made it and what it says.
func (h *Hosting) CreateRefRule(ctx context.Context, u *work.Unit, repo uuid.UUID, in RefRuleSettings) (RefRule, error) {
	in, err := validRefRule(in)
	if err != nil {
		return RefRule{}, err
	}
	q := gitdb.New(u.Tx())
	if repo != uuid.Nil {
		if _, err = q.LockLive(ctx, gitdb.LockLiveParams{OrgID: u.Organization(), ID: repo}); err != nil {
			if tenancy.IsNoRows(err) {
				return RefRule{}, ErrNotFound
			}
			return RefRule{}, err
		}
	}
	if repo == uuid.Nil {
		if err = q.LockOrgRefRules(ctx, "git.ref_rules/"+u.Organization().String()); err != nil {
			return RefRule{}, err
		}
	}
	n, err := countRules(ctx, q, u.Organization(), repo)
	if err != nil {
		return RefRule{}, err
	}
	if n >= int64(MaxRefRules) {
		return RefRule{}, refuse(ErrRefRuleBound, fmt.Sprintf("a repository, and the Organization, holds at most %d rules of refs", MaxRefRules))
	}
	return h.insertRefRule(ctx, u, q, repo, in, false)
}

func (*Hosting) insertRefRule(ctx context.Context, u *work.Unit, q *gitdb.Queries, repo uuid.UUID, in RefRuleSettings, isDefault bool) (RefRule, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return RefRule{}, err
	}
	in.Creators, in.Bypass = nonNil(in.Creators), nonNil(in.Bypass)
	row, err := q.CreateRefRule(ctx, gitdb.CreateRefRuleParams{OrgID: u.Organization(), ID: id, RepositoryID: scopeOf(repo), Pattern: in.Pattern, AllowDelete: in.AllowDelete,
		AllowForce: in.AllowForce, AllowDirect: in.AllowDirect, AllowCreate: in.AllowCreate, CreatorIds: in.Creators, BypassIds: in.Bypass, BypassReason: in.BypassReason,
		IsDefault: isDefault, Now: u.Now(), MadeBy: u.Actor().Ref,
		ApprovalAsks: in.Approvals.Asks(), RequiredApprovals: int32Of(in.Approvals.Required), RequiredChecks: noneAsNull(in.Checks)})
	if err != nil {
		return RefRule{}, taken(err, "a rule of this place already covers that pattern")
	}
	r := ruleOf(row)
	return r, u.Record(ctx, entry.Entry{Kind: KindRefRuleCreated, Target: entry.Ref{Kind: TargetRefRule, ID: r.ID}, Facts: ruleFacts(r)})
}

// UpdateRefRule replaces the settings of a rule, all of them; a rule a person changes is no longer the default one. A rule of a
// repository that is no longer live is not changed.
func (*Hosting) UpdateRefRule(ctx context.Context, u *work.Unit, repo, id uuid.UUID, in RefRuleSettings) (RefRule, error) {
	in, err := validRefRule(in)
	if err != nil {
		return RefRule{}, err
	}
	if repo != uuid.Nil {
		if _, err = gitdb.New(u.Tx()).LockLive(ctx, gitdb.LockLiveParams{OrgID: u.Organization(), ID: repo}); err != nil {
			if tenancy.IsNoRows(err) {
				return RefRule{}, ErrNotFound
			}
			return RefRule{}, err
		}
	}
	in.Creators, in.Bypass = nonNil(in.Creators), nonNil(in.Bypass)
	row, err := gitdb.New(u.Tx()).UpdateRefRule(ctx, gitdb.UpdateRefRuleParams{OrgID: u.Organization(), ID: id, RepositoryID: scopeOf(repo), Pattern: in.Pattern,
		AllowDelete: in.AllowDelete, AllowForce: in.AllowForce, AllowDirect: in.AllowDirect, AllowCreate: in.AllowCreate, CreatorIds: in.Creators, BypassIds: in.Bypass,
		BypassReason: in.BypassReason, ApprovalAsks: in.Approvals.Asks(), RequiredApprovals: int32Of(in.Approvals.Required), RequiredChecks: noneAsNull(in.Checks)})
	if tenancy.IsNoRows(err) {
		return RefRule{}, ErrRefRuleNotFound
	}
	if err != nil {
		return RefRule{}, taken(err, "a rule of this place already covers that pattern")
	}
	r := ruleOf(row)
	return r, u.Record(ctx, entry.Entry{Kind: KindRefRuleChanged, Target: entry.Ref{Kind: TargetRefRule, ID: r.ID}, Facts: ruleFacts(r)})
}

// DeleteRefRule removes a rule.
func (*Hosting) DeleteRefRule(ctx context.Context, u *work.Unit, repo, id uuid.UUID) error {
	old, err := gitdb.New(u.Tx()).RefRuleByID(ctx, gitdb.RefRuleByIDParams{OrgID: u.Organization(), ID: id, RepositoryID: scopeOf(repo)})
	if tenancy.IsNoRows(err) {
		return ErrRefRuleNotFound
	}
	if err != nil {
		return err
	}
	if _, err = gitdb.New(u.Tx()).DeleteRefRule(ctx, gitdb.DeleteRefRuleParams{OrgID: u.Organization(), ID: id, RepositoryID: scopeOf(repo)}); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindRefRuleDeleted, Target: entry.Ref{Kind: TargetRefRule, ID: id}, Facts: ruleFacts(ruleOf(old))})
}

// refRulesOf are the rules that can cover a ref of the repository: the Organization's and its own. A repository whose rules cannot be
// read has no answer, and what asks (the gate of a push) refuses.
func (*Hosting) refRulesOf(ctx context.Context, u *work.Unit, repo uuid.UUID) ([]RefRule, error) {
	rows, err := gitdb.New(u.Tx()).RefRulesOf(ctx, gitdb.RefRulesOfParams{OrgID: u.Organization(), RepositoryID: repo, Cap: int32(2*MaxRefRules + 1)})
	if err == nil && len(rows) > 2*MaxRefRules {
		return nil, errTooManyRules // more rules than the two places may hold: the rules cannot be trusted to be all of them
	}
	out := make([]RefRule, 0, len(rows))
	for _, r := range rows {
		out = append(out, ruleOf(r))
	}
	return out, err
}

// RefRuleView is what applies to one ref and why: the rules that cover it, whichever place they are of, and what they come to.
type RefRuleView struct {
	Ref   string
	Rules []RefRule
	// Protected says a rule that covers the ref forbids a direct push, a deletion or a forced update of it.
	Protected bool
}

// EffectiveRefRules says which rules cover the ref of a repository, and whether it is protected.
func (h *Hosting) EffectiveRefRules(ctx context.Context, u *work.Unit, repo uuid.UUID, ref string) (RefRuleView, error) {
	if refrule.ValidRef(ref) != nil {
		return RefRuleView{}, refuse(ErrInvalid, refWords)
	}
	all, err := h.refRulesOf(ctx, u, repo)
	if err != nil {
		return RefRuleView{}, err
	}
	view := RefRuleView{Ref: ref, Rules: []RefRule{}}
	judged := make([]refrule.Rule, 0, len(all))
	for _, r := range all {
		judged = append(judged, r.judged())
	}
	judged, err = refrule.Prepare(judged) // a rule that is not readable is an error here, never a rule that covers nothing
	if err != nil {
		return RefRuleView{}, err
	}
	for i, r := range all {
		var covered []refrule.Rule
		covered, err = refrule.Covering(judged[i:i+1], ref)
		if err != nil {
			return RefRuleView{}, err
		}
		if len(covered) == 1 {
			view.Rules = append(view.Rules, r)
		}
	}
	if view.Protected, err = refrule.Protected(judged, ref); err != nil {
		return RefRuleView{}, err
	}
	return view, nil
}

// defaultRefRule makes the rule of the default branch of a new repository: no deletion and no forced update, which an administrator can
// change or remove. A branch whose name is not a plain one gets none, and the storage's own floor still holds for it.
func (h *Hosting) defaultRefRule(ctx context.Context, u *work.Unit, q *gitdb.Queries, repo uuid.UUID, branch string) error {
	pattern := "refs/heads/" + branch
	if !isPlainPattern(pattern, branch) {
		return nil
	}
	_, err := h.insertRefRule(ctx, u, q, repo, RefRuleSettings{Pattern: pattern, AllowDelete: false, AllowForce: false, AllowDirect: true, AllowCreate: true}, true)
	return err
}

// isPlainPattern says whether the pattern made of a default branch's name is one that covers that branch alone.
func isPlainPattern(pattern, branch string) bool {
	return refrule.ValidPattern(pattern) == nil && !containsPatternSyntax(branch)
}

func containsPatternSyntax(s string) bool {
	for _, r := range s {
		if r == '*' {
			return true
		}
	}
	return false
}

// maxChecksFact is the most bytes of the names of checks an entry holds. checks_required says how many there are.
const maxChecksFact = 256

// namesFact is the names with a comma between, as many whole ones as fit.
func namesFact(names []string) string {
	out := ""
	for i, n := range names {
		if i > 0 {
			n = ", " + n
		}
		if len(out)+len(n) > maxChecksFact {
			break
		}
		out += n
	}
	return out
}

// refRuleFields are the facts every entry of a rule of refs holds.
func refRuleFields() []entry.Field {
	return []entry.Field{{Name: "pattern", Type: entry.FieldString, Max: 200}, {Name: "scope", Type: entry.FieldString, Max: 16}, {Name: "repository", Type: entry.FieldUUID},
		{Name: "allow_delete", Type: entry.FieldBool}, {Name: "allow_force", Type: entry.FieldBool}, {Name: "allow_direct", Type: entry.FieldBool}, {Name: "allow_create", Type: entry.FieldBool},
		{Name: "creators", Type: entry.FieldInt}, {Name: "bypassers", Type: entry.FieldInt}, {Name: "default", Type: entry.FieldBool},
		{Name: "approvals_required", Type: entry.FieldInt}, {Name: "approvals_fresh_only", Type: entry.FieldBool}, {Name: "approvals_not_by_author", Type: entry.FieldBool}, {Name: "approvals_not_by_pusher", Type: entry.FieldBool},
		{Name: "checks_required", Type: entry.FieldInt}, {Name: "checks", Type: entry.FieldString, Max: maxChecksFact}}
}

// noneAsNull is the value of a column that is empty for none.
func noneAsNull(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	return names
}

// nonNil is the list, or an empty one for none: the columns hold no null.
func nonNil(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}

// maxForbade is the longest word an entry may say for what was forbidden: those of refrule and of the default branch are shorter.
const maxForbade = 32

// refRuleKinds are the kinds of entry of the rules of refs and of the pushes they refuse.
func refRuleKinds() []entry.Spec {
	return []entry.Spec{
		{Kind: KindRefRuleCreated, Explain: "A rule of refs was made, for a repository or for the Organization: the pattern, what it forbids and how many may bypass it.", Fields: refRuleFields()},
		{Kind: KindRefRuleChanged, Explain: "A rule of refs was changed.", Fields: refRuleFields()},
		{Kind: KindRefRuleDeleted, Explain: "A rule of refs was removed.", Fields: refRuleFields()},
		{Kind: KindRefRuleOverridden, Explain: "A push used the bypass of a rule: who (by_kind, by when a job recorded it), which ref, which rule and why they may. A branch update under a no-force rule reads force_maybe, because only Git knows if it was forced.",
			Fields: append(refNameFields(), entry.Field{Name: "rule", Type: entry.FieldUUID}, entry.Field{Name: "forbade", Type: entry.FieldString, Max: maxForbade},
				entry.Field{Name: "reason", Type: entry.FieldString, Max: refrule.MaxReasons}, entry.Field{Name: "repository", Type: entry.FieldUUID},
				entry.Field{Name: "by_kind", Type: entry.FieldString, Max: 32}, entry.Field{Name: "by", Type: entry.FieldUUID})},
		{Kind: KindPushRefused, Explain: "A push was refused by the rules of refs, and nothing of it was stored: who pushed, how many of its refs broke a rule, and the first of them with the rule and what it forbade.",
			Fields: append(refNameFields(), entry.Field{Name: "rule", Type: entry.FieldUUID}, entry.Field{Name: "forbade", Type: entry.FieldString, Max: maxForbade},
				entry.Field{Name: "refs", Type: entry.FieldInt}, entry.Field{Name: "repository", Type: entry.FieldUUID})},
	}
}

// refRuleRoutes serves the operations of the rules of refs.
func (h *Hosting) refRuleRoutes(r *api.Registry) error {
	return errors.Join(
		api.HandleOrg(r, "gitListRefRules", h.listRepoRules),
		api.HandleOrg(r, "gitCreateRefRule", h.createRepoRule),
		api.HandleOrg(r, "gitGetRefRule", h.getRepoRule),
		api.HandleOrg(r, "gitUpdateRefRule", h.updateRepoRule),
		api.HandleOrg(r, "gitDeleteRefRule", h.deleteRepoRule),
		api.HandleOrg(r, "gitGetRefProtection", h.getRefProtection),
		api.HandleOrg(r, "gitListOrgRefRules", h.listOrgRules),
		api.HandleOrg(r, "gitCreateOrgRefRule", h.createOrgRule),
		api.HandleOrg(r, "gitGetOrgRefRule", h.getOrgRule),
		api.HandleOrg(r, "gitUpdateOrgRefRule", h.updateOrgRule),
		api.HandleOrg(r, "gitDeleteOrgRefRule", h.deleteOrgRule),
	)
}
