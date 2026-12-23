package git

import (
	"context"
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

// judgePush holds the refs a push asks to move to the rules of the repository, before Git runs: by name, so that nothing of the push is
// stored when a rule refuses it. A rule that forbids a forced update is Git's to enforce, with the objects of the push, and so the
// plan tells the transport to run Git with the refusal of every update that is not a fast-forward. One refusal for the whole push, with
// a line for each ref that breaks a rule. The default branch and the refs that secrets reach ask for more besides (heldFrom). Rules that
// cannot be read refuse the push: an error here is never an allowance.
func (h *Hosting) judgePush(ctx context.Context, u *work.Unit, repo uuid.UUID, changes []api.RefChange) (api.RefPlan, error) {
	return h.judgeMoves(ctx, u, repo, changes, serverMove{})
}

// serverMove is the ref the server moves itself, by a merge it was asked for, and whether somebody who may move the default branch agreed to
// this very move: then one who may not has it made. The zero value is a push, in which there is none.
type serverMove struct {
	ref    string
	agreed bool
}

// judgeMoves is judgePush for a push, or for the move of a merge. An archived repository takes neither.
func (h *Hosting) judgeMoves(ctx context.Context, u *work.Unit, repo uuid.UUID, changes []api.RefChange, merge serverMove) (api.RefPlan, error) {
	rules, err := h.rulesFor(ctx, u, repo, changes)
	if err != nil {
		return api.RefPlan{}, err
	}
	held, err := h.heldFrom(ctx, u, repo, rules, changes, merge)
	if err != nil {
		return api.RefPlan{}, err // who may move the default branch, or what the secrets reach, could not be told, which is no allowance
	}
	who := ruleActor(u.Actor())
	var plan api.RefPlan
	var lines []string
	var first *refusedRef
	for _, c := range changes {
		v := refrule.Judge(rules, who, refrule.Change{Ref: c.Ref, Deleted: isZeroObject(c.New), Created: !isZeroObject(c.New) && isZeroObject(c.Old), ServerMove: merge.ref != "" && c.Ref == merge.ref})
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
		if it, ok := held[c.Ref]; ok { // a bypass of a rule is of that rule alone: it does not give the default branch
			v.Refused = append([]refrule.Use{{Kind: it.kind}}, v.Refused...)
		}
		if len(v.Refused) > 0 {
			lines = append(lines, refusalLine(c.Ref, held[c.Ref], v.Refused))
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

// rulesFor are the rules to judge a push with, or the refusal of one that is not judged by them: the repository is archived, or an agent asks
// for a name that is none of an agent's.
func (h *Hosting) rulesFor(ctx context.Context, u *work.Unit, repo uuid.UUID, changes []api.RefChange) ([]refrule.Rule, error) {
	if err := refuseArchived(ctx, u, repo); err != nil {
		return nil, err
	}
	if err := agentNames(u, repo, changes); err != nil {
		return nil, err
	}
	return h.judgedRules(ctx, u, repo)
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

// judgedRules are the rules of the repository, ready to judge with. A rule that is not readable is an error, as rules that cannot be read
// are: it is never one that covers nothing.
func (h *Hosting) judgedRules(ctx context.Context, u *work.Unit, repo uuid.UUID) ([]refrule.Rule, error) {
	all, err := h.refRulesOf(ctx, u, repo)
	if err != nil {
		return nil, err
	}
	rules := make([]refrule.Rule, 0, len(all))
	for _, r := range all {
		rules = append(rules, r.judged())
	}
	return refrule.Prepare(rules)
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

// refusalLine is what is said of one ref: what holds it that is no rule (none for the zero held), then the rules it broke.
func refusalLine(ref string, held heldRef, uses []refrule.Use) string {
	parts := make([]string, 0, len(uses))
	more := 0
	for i, use := range uses {
		if i >= MaxRulesNamed {
			more = len(uses) - MaxRulesNamed
			break
		}
		if held.kind != "" && use.Kind == held.kind {
			parts = append(parts, held.words)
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
