package git

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/refrule"
)

// judgePush is the judgement of a push before the refs move: an archived repository takes none, and any other holds it to its rules.
func (h *Hosting) judgePush(ctx context.Context, u *work.Unit, repo uuid.UUID, changes []api.RefChange) (api.RefPlan, error) {
	if err := refuseArchived(ctx, u, repo); err != nil {
		return api.RefPlan{}, err
	}
	if err := agentNames(u, repo, changes); err != nil {
		return api.RefPlan{}, err
	}
	return h.judgeRules(ctx, u, repo, changes)
}

// judgeRules holds the refs a push asks to move to the rules of the repository, before Git runs: by name, so that nothing of the push is
// stored when a rule refuses it. A rule that forbids a forced update is Git's to enforce, with the objects of the push, and so the
// plan tells the transport to run Git with the refusal of every update that is not a fast-forward. One refusal for the whole push, with
// a line for each ref that breaks a rule. Rules that cannot be read refuse the push: an error here is never an allowance.
func (h *Hosting) judgeRules(ctx context.Context, u *work.Unit, repo uuid.UUID, changes []api.RefChange) (api.RefPlan, error) {
	all, err := h.refRulesOf(ctx, u, repo)
	if err != nil {
		return api.RefPlan{}, err
	}
	rules := make([]refrule.Rule, 0, len(all))
	for _, r := range all {
		rules = append(rules, r.judged())
	}
	// A rule that is not readable refuses the push, as rules that cannot be read do: it is never one that covers nothing.
	var held map[string]bool
	if rules, err = refrule.Prepare(rules); err == nil {
		held, err = h.secretRefsForAgent(ctx, u, repo, all, rules, changes)
	}
	if err != nil {
		return api.RefPlan{}, err
	}
	who := ruleActor(u.Actor())
	var plan api.RefPlan
	var lines []string
	var first *refusedRef
	for _, c := range changes {
		v := refrule.Judge(rules, who, refrule.Change{Ref: c.Ref, Deleted: isZeroObject(c.New), Created: !isZeroObject(c.New) && isZeroObject(c.Old)})
		if v.Err != nil {
			return api.RefPlan{}, v.Err
		}
		plan.DenyNonFastForward = plan.DenyNonFastForward || v.NeedsFastForward
		for _, use := range v.Bypassed {
			if plan.Bypassed == nil {
				plan.Bypassed = map[string][]api.RefBypass{}
			}
			plan.Bypassed[c.Ref] = append(plan.Bypassed[c.Ref], api.RefBypass{Rule: use.Rule, Kind: use.Kind, Pattern: use.Pattern, Reason: use.Reason})
		}
		if held[c.Ref] {
			v.Refused = append([]refrule.Use{{Scope: refrule.ScopeDefault, Kind: kindSecretRef}}, v.Refused...)
		}
		if len(v.Refused) > 0 {
			lines = append(lines, refusalLine(c.Ref, v.Refused))
			if first == nil {
				first = &refusedRef{ref: c.Ref, use: v.Refused[0]}
			}
		}
	}
	if len(lines) > 0 {
		return api.RefPlan{}, &api.RefusedPush{Message: "The push was refused by the rules of this repository's refs, and nothing was changed:\n" + strings.Join(capLines(lines), "\n"),
			Record: refusalEntry(repo, first, len(lines))}
	}
	return plan, nil
}

// archivedPush is what a push to an archived repository is told.
const archivedPush = "This repository is archived and takes no pushes, so nothing was changed. Take it out of the archive to push to it."

// refuseArchived refuses the push of an archived repository. The door has found that the caller may push, so they are told why.
func refuseArchived(ctx context.Context, u *work.Unit, repo uuid.UUID) error {
	row, err := gitdb.New(u.Tx()).LiveByID(ctx, gitdb.LiveByIDParams{OrgID: u.Organization(), ID: repo})
	switch {
	case tenancy.IsNoRows(err):
		return nil // gone: the rules find that below, and the transport has its own answer
	case err != nil:
		return err
	case row.IsArchived:
		return &api.RefusedPush{Message: archivedPush}
	}
	return nil
}

// kindSecretRef is what a refusal says was forbidden when an agent would write where secrets are given.
const kindSecretRef = "secret_ref"

// kindAgentName is what a refusal says was forbidden when an agent would write a ref that is no branch, tag or note.
const kindAgentName = "agent_ref_name"

// agentNames refuses an agent that writes a ref that is no branch, tag or note: other names are what moving a repository brings, and
// nothing an agent makes.
func agentNames(u *work.Unit, repo uuid.UUID, changes []api.RefChange) error {
	if !u.Actor().DrivenByAgent() {
		return nil
	}
	for _, c := range changes {
		if !strings.HasPrefix(c.Ref, "refs/heads/") && !strings.HasPrefix(c.Ref, "refs/tags/") && !strings.HasPrefix(c.Ref, "refs/notes/") {
			return &api.RefusedPush{Message: "The push was refused and nothing was changed: an agent writes branches, tags and notes only, and " + sanitize(c.Ref) + " is none of them.",
				Record: refusalEntry(repo, &refusedRef{ref: c.Ref, use: refrule.Use{Scope: refrule.ScopeDefault, Kind: kindAgentName}}, 1)}
		}
	}
	return nil
}

// canReachSecrets says whether a change writes a ref whose runs could be given a secret: nothing is written by a deletion, and nothing
// runs for a note.
func canReachSecrets(c api.RefChange) bool {
	return !isZeroObject(c.New) && !strings.HasPrefix(c.Ref, "refs/notes/")
}

// writtenByAgent is what an agent is told then: what to do instead.
const writtenByAgent = "runs of it are given secrets and no rule of this repository that a person set covers it (the one a repository is made with counts once a person has changed it, and one of the Organization when it forbids direct pushes), so an agent does not write to it: push another branch and open a pull request, or ask a person to set the rule of this ref"

// SecretsReach says which of the full refs of a repository have runs that a granted secret can reach, in the unit given and with the default
// branch the repository has.
type SecretsReach func(ctx context.Context, u *work.Unit, repository uuid.UUID, defaultBranch string, refs []string) (map[string]bool, error)

// secretRefsForAgent are the refs of a push that an agent may not make or move: their runs can reach a granted secret, and no rule that a
// person made for this repository, or that forbids direct pushes, covers them. A rule of the Organization that lets everyone push says nothing
// about this ref, and the rule every repository is made with for its default branch is nobody's decision until a person changes it. Whoever asks for a deletion writes nothing there. When it cannot be told, the push is refused.
func (h *Hosting) secretRefsForAgent(ctx context.Context, u *work.Unit, repo uuid.UUID, all []RefRule, rules []refrule.Rule, changes []api.RefChange) (map[string]bool, error) {
	if !u.Actor().DrivenByAgent() {
		return nil, nil
	}
	made := make([]refrule.Rule, 0, len(rules))
	for i, r := range all {
		if !r.Default && (r.Repository != uuid.Nil || !r.AllowDirect) {
			made = append(made, rules[i])
		}
	}
	var refs []string
	for _, c := range changes {
		covering, err := refrule.Covering(made, c.Ref)
		if err != nil {
			return nil, err
		}
		if len(covering) == 0 && canReachSecrets(c) {
			refs = append(refs, c.Ref)
		}
	}
	if len(refs) == 0 {
		return nil, nil
	}
	row, err := gitdb.New(u.Tx()).LiveByID(ctx, gitdb.LiveByIDParams{OrgID: u.Organization(), ID: repo})
	if tenancy.IsNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if h.secretsReach == nil {
		err = errors.New("git: an agent writes to a ref, and the server gave the module no way to ask whether its runs are given secrets")
	} else {
		var reached map[string]bool
		if reached, err = h.secretsReach(ctx, u, repo, row.DefaultBranch, refs); err == nil {
			return reached, nil
		}
	}
	return nil, api.NewError("unavailable", "It could not be told whether the runs of this ref are given secrets, so nothing was changed. Try again in a moment.").WithCause(err).WithRetryAfter(5)
}

// ruleActor is who the rules judge a push by. A rule names people who may create a ref or bypass the rule, and they decide it themselves: an
// agent, and whoever comes in through the tools endpoint, is judged as nobody the rule names, whatever id the credential acts as.
func ruleActor(by entry.Actor) refrule.Actor {
	if by.DrivenByAgent() {
		return refrule.Actor{}
	}
	return refrule.Actor{ID: by.Ref}
}

// MaxRulesNamed is the most rules one line of a refusal names; the rest are counted.
const MaxRulesNamed = 3

// MaxRefusalLines is the most refs a refusal names; the rest are counted.
const MaxRefusalLines = 50

// capLines keeps a refusal to a screen: the first lines, and the number of the others.
func capLines(lines []string) []string {
	if len(lines) <= MaxRefusalLines {
		return lines
	}
	return append(lines[:MaxRefusalLines:MaxRefusalLines], fmt.Sprintf("  and %d more", len(lines)-MaxRefusalLines))
}

func isZeroObject(id string) bool { return id != "" && strings.Trim(id, "0") == "" }

// refusedWords is what a refusal says of a kind of change, in plain words.
func refusedWords(kind string) string {
	switch kind {
	case refrule.KindDelete:
		return "it may not be deleted"
	case refrule.KindForce, refrule.KindMaybeForce:
		return "it may not be forced"
	case refrule.KindDirect:
		return "it may not be pushed to directly"
	default:
		return "it may not be made"
	}
}

func refusalLine(ref string, uses []refrule.Use) string {
	parts := make([]string, 0, len(uses))
	more := 0
	for i, use := range uses {
		if i >= MaxRulesNamed {
			more = len(uses) - MaxRulesNamed
			break
		}
		if use.Kind == kindSecretRef {
			parts = append(parts, writtenByAgent)
			continue
		}
		if use.Scope == refrule.ScopeDefault {
			parts = append(parts, fmt.Sprintf("%s (no rule covers this tag, and a tag is not moved or removed unless a rule says it may be)", refusedWords(use.Kind)))
			continue
		}
		place := "this repository"
		if use.Scope == refrule.ScopeOrganization {
			place = "the Organization"
		}
		parts = append(parts, fmt.Sprintf("%s (the rule %q of %s)", refusedWords(use.Kind), use.Pattern, place))
	}
	if more > 0 {
		parts = append(parts, fmt.Sprintf("and %d more rules", more))
	}
	return fmt.Sprintf("  %s: %s", sanitize(ref), strings.Join(parts, "; "))
}

// sanitize keeps a ref name that is not plain text from reaching the pusher's terminal.
func sanitize(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == 0xfffd {
			return '?'
		}
		return r
	}, s)
}

// recordBypasses writes one entry for each rule a push bypassed to move a ref Git acknowledged, in the unit that records the push.
func (*Hosting) recordBypasses(ctx context.Context, u *work.Unit, repo uuid.UUID, name string, ids api.RefUpdate, by pusher) error {
	for _, b := range ids.Bypassed {
		facts := map[string]any{"rule": b.Rule, "forbade": b.Kind, "reason": b.Reason, "repository": repo}
		if _, settled := by.facts["by"]; settled { // the unit is a job's, so the entry names who bypassed the rule
			facts["by_kind"], facts["by"] = by.kind, by.id
		}
		putRefName(facts, name)
		if err := u.Record(ctx, entry.Entry{Kind: KindRefRuleOverridden, Target: entry.Ref{Kind: TargetRefRule, ID: b.Rule}, Facts: facts}); err != nil {
			return err
		}
	}
	return nil
}

// refusedRef is the first ref of a push a rule refused, and the first rule that did.
type refusedRef struct {
	ref string
	use refrule.Use
}

// refusalEntry is the entry of a refused push: the repository, how many refs broke a rule, and the first of them with the rule and what
// it forbade (the pusher is the entry's actor). One entry for a push, whatever the number of its refs.
func refusalEntry(repo uuid.UUID, first *refusedRef, refs int) *entry.Entry {
	facts := map[string]any{"repository": repo, "refs": int64(refs), "forbade": first.use.Kind}
	if first.use.Rule != uuid.Nil { // a ref no rule covers is held by the default, which has no rule to name
		facts["rule"] = first.use.Rule
	}
	putRefName(facts, first.ref)
	return &entry.Entry{Kind: KindPushRefused, Target: target(repo), Outcome: entry.Denied, Facts: facts}
}
