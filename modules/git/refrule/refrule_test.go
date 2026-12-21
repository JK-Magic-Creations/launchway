package refrule_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/refrule"
)

var (
	ann = uuid.MustParse("00000000-0000-0000-0000-00000000000a")
	bob = uuid.MustParse("00000000-0000-0000-0000-00000000000b")
	bot = uuid.MustParse("00000000-0000-0000-0000-0000000000c0")
)

func allow() refrule.Rule {
	return refrule.Rule{ID: uuid.New(), Scope: refrule.ScopeRepository, AllowDelete: true, AllowForce: true, AllowDirect: true, AllowCreate: true}
}

func with(pattern string, edit func(*refrule.Rule)) refrule.Rule {
	r := allow()
	r.Pattern = pattern
	edit(&r)
	return r
}

func TestEachKindOfRuleRefusesWhatItForbidsAndNothingElse(t *testing.T) {
	update := refrule.Change{Ref: "refs/heads/main"}
	del := refrule.Change{Ref: "refs/heads/main", Deleted: true}
	create := refrule.Change{Ref: "refs/heads/main", Created: true}
	for _, c := range []struct {
		name        string
		rule        refrule.Rule
		change      refrule.Change
		refused     []string
		needsFF     bool
		nothingElse []refrule.Change
	}{
		{"no deletion", with("refs/heads/main", func(r *refrule.Rule) { r.AllowDelete = false }), del, []string{refrule.KindDelete}, false, []refrule.Change{update, create}},
		{"no force", with("refs/heads/main", func(r *refrule.Rule) { r.AllowForce = false }), update, nil, true, []refrule.Change{del, create}},
		{"no direct push", with("refs/heads/main", func(r *refrule.Rule) { r.AllowDirect = false }), update, []string{refrule.KindDirect}, false, nil},
		{"no creation", with("refs/heads/main", func(r *refrule.Rule) { r.AllowCreate = false }), create, []string{refrule.KindCreate}, false, []refrule.Change{update, del}},
	} {
		v := refrule.Judge([]refrule.Rule{c.rule}, refrule.Actor{ID: ann}, c.change)
		if got := kinds(v.Refused); strings.Join(got, ",") != strings.Join(c.refused, ",") || v.NeedsFastForward != c.needsFF {
			t.Errorf("%s: refused %v, needs fast-forward %v; want %v, %v", c.name, got, v.NeedsFastForward, c.refused, c.needsFF)
		}
		for _, other := range c.nothingElse {
			if v := refrule.Judge([]refrule.Rule{c.rule}, refrule.Actor{ID: ann}, other); !v.Allowed() || v.NeedsFastForward {
				t.Errorf("%s: %+v is refused too: %+v", c.name, other, v)
			}
		}
	}
}

func kinds(us []refrule.Use) []string {
	var out []string
	for _, u := range us {
		out = append(out, u.Kind)
	}
	return out
}

func TestADirectPushRuleLetsTheServersOwnMoveThrough(t *testing.T) {
	r := with("refs/heads/main", func(r *refrule.Rule) { r.AllowDirect = false })
	if v := refrule.Judge([]refrule.Rule{r}, refrule.Actor{ID: ann}, refrule.Change{Ref: "refs/heads/main", ServerMove: true}); !v.Allowed() {
		t.Errorf("a merge the server made: %+v", v)
	}
	r.AllowDelete = false
	if v := refrule.Judge([]refrule.Rule{r}, refrule.Actor{ID: ann}, refrule.Change{Ref: "refs/heads/main", Deleted: true, ServerMove: true}); v.Allowed() {
		t.Error("the server's own move deleted a ref no rule lets be deleted")
	}
}

func TestOnlyTheCreatorsMayMakeARefThatNoOneMayCreate(t *testing.T) {
	r := with("refs/tags/v*", func(r *refrule.Rule) { r.AllowCreate = false; r.Creators = []uuid.UUID{bot} })
	create := refrule.Change{Ref: "refs/tags/v1", Created: true}
	if v := refrule.Judge([]refrule.Rule{r}, refrule.Actor{ID: ann}, create); v.Allowed() {
		t.Error("a tag in the protected namespace was squatted")
	}
	if v := refrule.Judge([]refrule.Rule{r}, refrule.Actor{ID: bot}, create); !v.Allowed() || len(v.Bypassed) != 0 {
		t.Errorf("the creator: %+v", v)
	}
	if v := refrule.Judge([]refrule.Rule{r}, refrule.Actor{ID: ann}, refrule.Change{Ref: "refs/heads/v1", Created: true}); !v.Allowed() {
		t.Errorf("a branch named like a protected tag is held to the tag rule: %+v", v)
	}
}

func TestARuleOfARepositoryNeverLoosensARuleOfTheOrganization(t *testing.T) {
	org := with("refs/heads/main", func(r *refrule.Rule) {
		r.Scope = refrule.ScopeOrganization
		r.AllowDelete = false
		r.AllowForce = false
	})
	repo := with("refs/heads/main", func(*refrule.Rule) {}) // allows everything
	for _, rules := range [][]refrule.Rule{{org, repo}, {repo, org}} {
		if v := refrule.Judge(rules, refrule.Actor{ID: ann}, refrule.Change{Ref: "refs/heads/main", Deleted: true}); v.Allowed() {
			t.Error("the repository's rule made a deletion the Organization forbids")
		}
		if v := refrule.Judge(rules, refrule.Actor{ID: ann}, refrule.Change{Ref: "refs/heads/main"}); !v.NeedsFastForward {
			t.Error("the repository's rule made a forced update the Organization forbids")
		}
	}
	stricter := with("refs/heads/*", func(r *refrule.Rule) { r.AllowDirect = false })
	if v := refrule.Judge([]refrule.Rule{org, stricter}, refrule.Actor{ID: ann}, refrule.Change{Ref: "refs/heads/main"}); v.Allowed() {
		t.Error("a stricter rule of the repository did not add to the Organization's")
	}
}

func TestABypassBelongsToTheRuleThatNamesItAndIsRecordedWithWhoAndWhy(t *testing.T) {
	org := with("refs/heads/main", func(r *refrule.Rule) { r.Scope = refrule.ScopeOrganization; r.AllowDelete = false })
	repo := with("refs/heads/main", func(r *refrule.Rule) {
		r.AllowDelete = false
		r.Bypass, r.BypassReason = []uuid.UUID{bob}, "release manager"
	})
	del := refrule.Change{Ref: "refs/heads/main", Deleted: true}
	v := refrule.Judge([]refrule.Rule{org, repo}, refrule.Actor{ID: bob}, del)
	if v.Allowed() || len(v.Bypassed) != 1 || v.Bypassed[0].Rule != repo.ID || v.Bypassed[0].Reason != "release manager" || !v.Bypassed[0].Bypassed {
		t.Errorf("a bypass of the repository's rule does not lift the Organization's: %+v", v)
	}
	orgOnly := refrule.Judge([]refrule.Rule{repo}, refrule.Actor{ID: bob}, del)
	if !orgOnly.Allowed() || len(orgOnly.Bypassed) != 1 {
		t.Errorf("the bypass of the only rule: %+v", orgOnly)
	}
	if v := refrule.Judge([]refrule.Rule{repo}, refrule.Actor{ID: ann}, del); v.Allowed() || len(v.Bypassed) != 0 {
		t.Errorf("someone who may not bypass: %+v", v)
	}
	// A credential bypasses as the id it acts as, never as the person or Station it acts for: there is no way to name that in an Actor.
	if v := refrule.Judge([]refrule.Rule{repo}, refrule.Actor{ID: uuid.New()}, del); v.Allowed() {
		t.Errorf("a credential of another id bypassed the rule: %+v", v)
	}
}

func TestAForcedUpdateOfARefWithABypassIsRecordedAndNeedsNoFastForward(t *testing.T) {
	r := with("refs/heads/main", func(r *refrule.Rule) {
		r.AllowForce = false
		r.Bypass = []uuid.UUID{bob}
		r.BypassReason = "rebase day"
	})
	v := refrule.Judge([]refrule.Rule{r}, refrule.Actor{ID: bob}, refrule.Change{Ref: "refs/heads/main"})
	if v.NeedsFastForward || len(v.Bypassed) != 1 || v.Bypassed[0].Kind != refrule.KindMaybeForce {
		t.Errorf("the bypass of an update of a branch is recorded as one that may have forced it: %+v", v)
	}
	tag := with("refs/tags/v1", func(r *refrule.Rule) {
		r.AllowForce = false
		r.Bypass, r.BypassReason = []uuid.UUID{bob}, "retag"
	})
	if v := refrule.Judge([]refrule.Rule{tag}, refrule.Actor{ID: bob}, refrule.Change{Ref: "refs/tags/v1"}); len(v.Bypassed) != 1 || v.Bypassed[0].Kind != refrule.KindForce {
		t.Errorf("a tag is moved by name, so its bypass is a force for sure: %+v", v)
	}
}

func TestAnAnswerOfProtectedIsGivenForTheFullRefName(t *testing.T) {
	rules := []refrule.Rule{with("refs/heads/main", func(r *refrule.Rule) { r.AllowDirect = false }), with("refs/tags/v*", func(r *refrule.Rule) { r.AllowCreate = false })}
	for ref, want := range map[string]bool{"refs/heads/main": true, "refs/heads/feature": false, "refs/tags/v1": false, "refs/tags/main": false} {
		if got, err := refrule.Protected(rules, ref); err != nil || got != want {
			t.Errorf("%s protected: %v, want %v", ref, got, want)
		}
	}
}

// Git's receive checks fast-forward for branches only, so a rule that forbids forcing a tag (or any ref outside refs/heads/) is held by name:
// every update of such a ref is refused, and the one who may bypass the rule still moves it.
func TestAnUpdateOfATagThatARuleForbidsToForceIsRefusedByName(t *testing.T) {
	r := with("refs/tags/v*", func(r *refrule.Rule) {
		r.AllowForce = false
		r.Bypass = []uuid.UUID{bob}
		r.BypassReason = "release manager"
	})
	update := refrule.Change{Ref: "refs/tags/v1"}
	v := refrule.Judge([]refrule.Rule{r}, refrule.Actor{ID: ann}, update)
	if got := kinds(v.Refused); strings.Join(got, ",") != refrule.KindForce || v.NeedsFastForward {
		t.Errorf("a forced update of a tag: refused %v, needs fast-forward %v", got, v.NeedsFastForward)
	}
	if v := refrule.Judge([]refrule.Rule{r}, refrule.Actor{ID: bob}, update); !v.Allowed() || len(v.Bypassed) != 1 {
		t.Errorf("the bypass of a forced update of a tag: %+v", v)
	}
	for _, other := range []refrule.Change{{Ref: "refs/tags/v1", Created: true}, {Ref: "refs/tags/v1", Deleted: true}} {
		if v := refrule.Judge([]refrule.Rule{r}, refrule.Actor{ID: ann}, other); !v.Allowed() {
			t.Errorf("%+v is refused: %+v", other, v)
		}
	}
}

// Where no rule covers a ref, a branch is not forced and a tag is neither moved nor removed: only a rule that covers the ref and allows it
// lets either be done, and no bypass is in question because there is no rule.
func TestWhereNoRuleCoversARefABranchIsNotForcedAndATagIsNotMovedOrRemoved(t *testing.T) {
	who := refrule.Actor{ID: ann}
	cases := []struct {
		name    string
		rules   []refrule.Rule
		change  refrule.Change
		refused string
		needsFF bool
	}{
		{"a branch updated", nil, refrule.Change{Ref: "refs/heads/topic"}, "", true},
		{"a branch made", nil, refrule.Change{Ref: "refs/heads/topic", Created: true}, "", false},
		{"a branch deleted", nil, refrule.Change{Ref: "refs/heads/topic", Deleted: true}, "", false},
		{"a tag made", nil, refrule.Change{Ref: "refs/tags/v1", Created: true}, "", false},
		{"a tag moved", nil, refrule.Change{Ref: "refs/tags/v1"}, refrule.KindForce, false},
		{"a tag removed", nil, refrule.Change{Ref: "refs/tags/v1", Deleted: true}, refrule.KindDelete, false},
		{"a branch a rule allows to force", []refrule.Rule{allowing("refs/heads/topic")}, refrule.Change{Ref: "refs/heads/topic"}, "", false},
		{"a tag a rule allows to move", []refrule.Rule{allowing("refs/tags/v*")}, refrule.Change{Ref: "refs/tags/v1"}, "", false},
		{"a tag a rule allows to remove", []refrule.Rule{allowing("refs/tags/v*")}, refrule.Change{Ref: "refs/tags/v1", Deleted: true}, "", false},
		{"a tag another rule covers", []refrule.Rule{allowing("refs/tags/w*")}, refrule.Change{Ref: "refs/tags/v1"}, refrule.KindForce, false},
	}
	for _, c := range cases {
		v := refrule.Judge(c.rules, who, c.change)
		if got := strings.Join(kinds(v.Refused), ","); got != c.refused || v.NeedsFastForward != c.needsFF || len(v.Bypassed) != 0 {
			t.Errorf("%s: refused %q, needs fast-forward %v, bypassed %d; want %q, %v", c.name, got, v.NeedsFastForward, len(v.Bypassed), c.refused, c.needsFF)
		}
	}
}

// allowing is a rule that allows everything, which is how a rule lets a ref be forced, moved or removed.
func allowing(pattern string) refrule.Rule { return with(pattern, func(*refrule.Rule) {}) }
