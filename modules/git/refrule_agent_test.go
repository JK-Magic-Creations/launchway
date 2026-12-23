package git_test

import (
	"context"
	"errors"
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

// Where runs are given secrets an agent writes nothing, unless a person made a rule for the ref: whichever way it is known to be an agent, and
// for the default branch in spite of the rule every repository is made with. What it cannot be told is refused, and a deletion gives nobody
// anything.
func TestAnAgentWritesNothingWhereSecretsAreGivenUnlessARuleSaysSo(t *testing.T) {
	w := newJudgeWorld(t)
	var asked []string
	var failed error
	w.h.SetSecretsReachForTest(func(_ context.Context, _ *work.Unit, repository uuid.UUID, defaultBranch string, refs []string) (map[string]bool, error) {
		if repository != w.repo || defaultBranch != "trunk" {
			t.Errorf("asked of %s with the default branch %s", repository, defaultBranch)
		}
		asked = refs
		return map[string]bool{"refs/heads/trunk": true, "refs/tags/v1": true}, failed
	})
	judge := func(kind entry.ActorKind, via string, change ...api.RefChange) error {
		t.Helper()
		var err error
		if e := w.units.Do(actortest.As(t.Context(), entry.Actor{Kind: kind, Ref: uuid.New(), Via: via, TokenRef: uuid.New()}, uuid.New()), w.scope, true, func(ctx context.Context, u *work.Unit) error {
			_, err = w.h.JudgePush(ctx, u, w.repo, change)
			return nil
		}); e != nil {
			t.Fatal(e)
		}
		return err
	}
	agents := map[entry.ActorKind]string{entry.ActorPerson: entry.ViaMCP, entry.ActorService: entry.ViaMCP, entry.ActorAgent: entry.ViaToken}
	for kind, via := range agents {
		for _, change := range []api.RefChange{update("refs/heads/trunk"), make1("refs/heads/trunk"), make1("refs/tags/v1")} {
			said := refused(t, judge(kind, via, change))
			if !strings.Contains(said, change.Ref) || !strings.Contains(said, "push another branch and open a pull request") {
				t.Errorf("%s by %s to %s: %s", kind, via, change.Ref, said)
			}
		}
		if err := judge(kind, via, update("refs/heads/topic")); err != nil {
			t.Errorf("%s by %s, to a branch whose runs get none: %v", kind, via, err)
		}
	}
	asked = nil
	if err := judge(entry.ActorPerson, entry.ViaToken, update("refs/heads/trunk")); err != nil || asked != nil {
		t.Errorf("a person's token: %v, asked of %v", err, asked)
	}
	failed = errors.New("no answer")
	if err := judge(entry.ActorPerson, entry.ViaMCP, update("refs/heads/topic")); !errors.Is(err, failed) {
		t.Errorf("no answer: %v", err)
	}
	failed = nil
	w.rule(t, true, git.RefRuleSettings{Pattern: "refs/**", AllowDelete: true, AllowForce: true, AllowDirect: true, AllowCreate: true})
	if said := refused(t, judge(entry.ActorPerson, entry.ViaMCP, update("refs/heads/trunk"))); !strings.Contains(said, "no rule of this repository") {
		t.Errorf("a rule of the Organization that lets everyone push: %s", said)
	}
	failed = errors.New("no answer")
	w.rule(t, false, git.RefRuleSettings{Pattern: "refs/heads/tr*", AllowDelete: true, AllowForce: true, AllowDirect: true, AllowCreate: true})
	if err := judge(entry.ActorPerson, entry.ViaMCP, update("refs/heads/trunk")); err != nil {
		t.Errorf("a ref a person made a rule for: %v", err)
	}
	w.h.SetSecretsReachForTest(nil)
	if err := judge(entry.ActorPerson, entry.ViaMCP, update("refs/heads/topic")); err == nil {
		t.Error("a server that cannot ask let it pass")
	}
}

// An agent writes branches, tags and notes only, whatever secrets reach; a person writes the other names.
func TestAnAgentWritesNoOtherName(t *testing.T) {
	w := newJudgeWorld(t)
	judge := func(kind entry.ActorKind) error {
		t.Helper()
		var err error
		if e := w.units.Do(actortest.As(t.Context(), entry.Actor{Kind: kind, Ref: uuid.New(), Via: entry.ViaToken, TokenRef: uuid.New()}, uuid.New()), w.scope, true, func(ctx context.Context, u *work.Unit) error {
			_, err = w.h.JudgePush(ctx, u, w.repo, []api.RefChange{make1("refs/pull/1/head")})
			return nil
		}); e != nil {
			t.Fatal(e)
		}
		return err
	}
	if said := refused(t, judge(entry.ActorAgent)); !strings.Contains(said, "branches, tags and notes only") {
		t.Errorf("an agent: %s", said)
	}
	if err := judge(entry.ActorPerson); err != nil {
		t.Errorf("a person: %v", err)
	}
}
