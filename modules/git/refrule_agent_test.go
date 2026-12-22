package git_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// Those a rule names, to bypass it or to make its refs, may do it themselves. An agent may not: not one that is named itself, and not one
// that acts through the tools endpoint with the token of a person or a service account that is named.
func TestAnAgentIsNobodyARuleNames(t *testing.T) {
	w := newJudgeWorld(t)
	named := uuid.New()
	w.rule(t, false, git.RefRuleSettings{Pattern: "refs/heads/frozen", AllowDelete: true, AllowForce: true, AllowCreate: true, Bypass: []uuid.UUID{named}, BypassReason: "the release manager"})
	w.rule(t, false, git.RefRuleSettings{Pattern: "refs/tags/v*", AllowDelete: true, AllowForce: true, AllowDirect: true, Creators: []uuid.UUID{named}})
	for name, c := range map[string]struct {
		kind entry.ActorKind
		via  string
		may  bool
	}{
		"a person's session":                     {entry.ActorPerson, entry.ViaSession, true},
		"a person's token":                       {entry.ActorPerson, entry.ViaToken, true},
		"a service account's token":              {entry.ActorService, entry.ViaToken, true},
		"a person's token through the tools":     {entry.ActorPerson, entry.ViaMCP, false},
		"a service account's token through them": {entry.ActorService, entry.ViaMCP, false},
		"an agent's own token":                   {entry.ActorAgent, entry.ViaToken, false},
		"an agent's own token through the tools": {entry.ActorAgent, entry.ViaMCP, false},
	} {
		for what, change := range map[string]api.RefChange{"bypass": update("refs/heads/frozen"), "create": make1("refs/tags/v1")} {
			var plan api.RefPlan
			var err error
			if e := w.units.Do(actortest.As(t.Context(), entry.Actor{Kind: c.kind, Ref: named, Via: c.via, TokenRef: uuid.New()}, uuid.New()), w.scope, true, func(ctx context.Context, u *work.Unit) error {
				plan, err = w.h.JudgePush(ctx, u, w.repo, []api.RefChange{change})
				return nil
			}); e != nil {
				t.Fatal(e)
			}
			switch {
			case c.may && err != nil:
				t.Errorf("%s, %s: %v", name, what, err)
			case !c.may && !strings.Contains(refused(t, err), change.Ref):
				t.Errorf("%s, %s: the refusal names another ref: %v", name, what, err)
			case !c.may && len(plan.Bypassed) != 0:
				t.Errorf("%s, %s: a refused push is said to bypass %v", name, what, plan.Bypassed)
			}
		}
	}
}
