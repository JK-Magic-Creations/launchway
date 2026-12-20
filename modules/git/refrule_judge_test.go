package git_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/refs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// judgeWorld is a repository, and the units to hold pushes to its rules in the name of a person.
type judgeWorld struct {
	units worktest.Units
	scope tenancy.Scope
	rec   *recordtest.MemoryRecorder
	repo  uuid.UUID
	h     *git.Hosting
}

func newJudgeWorld(t *testing.T) *judgeWorld {
	t.Helper()
	man := git.Module{}.Manifest()
	cell, _ := wall.NewCellAt(t, wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir}))
	h, _ := onDisk(t, git.Config{})
	w := &judgeWorld{h: h, scope: wall.NewOrganization(t, cell, "judge"), rec: recordtest.Memory()}
	if err := w.rec.Registry().Declare(man.Name, man.Records...); err != nil {
		t.Fatal(err)
	}
	w.units = worktest.Units{Module: man.Name, Recorder: w.rec, Checker: wall.Checker(t, cell, man.Bookkeeping...)}
	w.do(t, uuid.New(), false, func(ctx context.Context, u *work.Unit) error {
		r, err := w.h.Create(ctx, u, git.NewRepository{Name: "shop", DefaultBranch: "trunk"})
		w.repo = r.ID
		return err
	})
	return w
}

func (w *judgeWorld) do(t *testing.T, who uuid.UUID, readOnly bool, fn func(ctx context.Context, u *work.Unit) error) {
	t.Helper()
	if err := w.units.Do(actortest.User(t.Context(), who, uuid.New()), w.scope, readOnly, fn); err != nil {
		t.Fatal(err)
	}
}

// rule makes a rule of the repository (or of the Organization, when org is set) that forbids what the settings forbid.
func (w *judgeWorld) rule(t *testing.T, org bool, in git.RefRuleSettings) {
	t.Helper()
	repo := w.repo
	if org {
		repo = uuid.Nil
	}
	w.do(t, uuid.New(), false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.CreateRefRule(ctx, u, repo, in)
		return err
	})
}

// judge holds the changes of a push, made by who, to the rules, and answers what the judge said.
func (w *judgeWorld) judge(t *testing.T, who uuid.UUID, changes ...api.RefChange) (api.RefPlan, error) {
	t.Helper()
	var plan api.RefPlan
	var err error
	if e := w.units.Do(actortest.User(t.Context(), who, uuid.New()), w.scope, true, func(ctx context.Context, u *work.Unit) error {
		plan, err = w.h.JudgePush(ctx, u, w.repo, changes)
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	return plan, err
}

var (
	zero = strings.Repeat("0", 40)
	one  = strings.Repeat("a", 40)
	two  = strings.Repeat("b", 40)
)

func del(ref string) api.RefChange    { return api.RefChange{Ref: ref, Old: one, New: zero} }
func make1(ref string) api.RefChange  { return api.RefChange{Ref: ref, Old: zero, New: one} }
func update(ref string) api.RefChange { return api.RefChange{Ref: ref, Old: one, New: two} }

func refused(t *testing.T, err error) string {
	t.Helper()
	var r *api.RefusedPush
	if !errors.As(err, &r) {
		t.Fatalf("the push was not refused by the rules: %v", err)
	}
	return r.Message
}

// Each rule refuses what it forbids, by the name of the ref alone and before anything of the push is stored: a deletion, a direct push, the
// making of a ref; a rule that forbids a forced update does not refuse it here, but tells Git to refuse every update that is not a
// fast-forward for a branch, and refuses it by name for a tag. Where no rule covers a ref, a branch is not forced and a tag is not moved
// or removed; a tag named like a protected branch is not covered by that branch's rule, so it is held to the default alone.
func TestEachRuleRefusesWhatItForbidsAndATagNamedLikeABranchIsNotCovered(t *testing.T) {
	w := newJudgeWorld(t)
	person := uuid.New()
	w.rule(t, false, git.RefRuleSettings{Pattern: "refs/heads/main", AllowDelete: false, AllowForce: true, AllowDirect: true, AllowCreate: true})
	w.rule(t, false, git.RefRuleSettings{Pattern: "refs/heads/frozen/**", AllowDelete: true, AllowForce: true, AllowDirect: false, AllowCreate: true})
	w.rule(t, false, git.RefRuleSettings{Pattern: "refs/tags/v*", AllowDelete: true, AllowForce: false, AllowDirect: true, AllowCreate: false})

	msg := func(changes ...api.RefChange) string {
		t.Helper()
		_, err := w.judge(t, person, changes...)
		return refused(t, err)
	}
	if m := msg(del("refs/heads/main")); !strings.Contains(m, "refs/heads/main: it may not be deleted") || !strings.Contains(m, "nothing was changed") {
		t.Errorf("a deletion of a protected branch: %q", m)
	}
	if m := msg(update("refs/heads/frozen/a")); !strings.Contains(m, "pushed to directly") {
		t.Errorf("a direct push: %q", m)
	}
	if m := msg(make1("refs/tags/v1")); !strings.Contains(m, "refs/tags/v1: it may not be made") {
		t.Errorf("the making of a tag: %q", m)
	}
	for _, free := range []api.RefChange{update("refs/heads/main"), make1("refs/heads/dev"), del("refs/heads/dev"), make1("refs/tags/main"), update("refs/notes/commits")} {
		if _, err := w.judge(t, person, free); err != nil {
			t.Errorf("%s moved by %s was refused: %v", free.Ref, free.Old[:4], err)
		}
	}
	if m := msg(update("refs/tags/v1")); !strings.Contains(m, "refs/tags/v1: it may not be forced") || !strings.Contains(m, "the rule \"refs/tags/v*\"") {
		t.Errorf("a forced update of a protected tag is held by name: %q", m)
	}
	if m := msg(update("refs/tags/main")); !strings.Contains(m, "no rule covers this tag") || strings.Contains(m, "refs/heads/main") {
		t.Errorf("a tag named like a protected branch is held to the default: %q", m)
	}
	if m := msg(del("refs/tags/main")); !strings.Contains(m, "refs/tags/main: it may not be deleted (no rule covers this tag") {
		t.Errorf("the deletion of a tag no rule covers: %q", m)
	}
	plan, err := w.judge(t, person, update("refs/heads/dev"))
	if err != nil || !plan.DenyNonFastForward {
		t.Errorf("an update of a branch no rule covers is held to a fast-forward: %+v %v", plan, err)
	}
	plan, err = w.judge(t, person, update("refs/heads/main"))
	if err != nil || plan.DenyNonFastForward {
		t.Errorf("an update of a branch a rule lets be forced: %+v %v", plan, err)
	}
}

// A push of many refs that breaks the rules at more than one gets one refusal with a line for each such ref and none for the others,
// and the push is refused whole.
func TestAPushThatBreaksARuleAtManyRefsIsRefusedWithALineForEachAndNothingMoves(t *testing.T) {
	w := newJudgeWorld(t)
	w.rule(t, false, git.RefRuleSettings{Pattern: "refs/heads/release/*", AllowDelete: false, AllowForce: true, AllowDirect: true, AllowCreate: true})
	w.rule(t, false, git.RefRuleSettings{Pattern: "refs/heads/main", AllowDelete: false, AllowForce: true, AllowDirect: true, AllowCreate: true})
	_, err := w.judge(t, uuid.New(), del("refs/heads/release/1"), update("refs/heads/dev"), del("refs/heads/main"))
	m := refused(t, err)
	if strings.Count(m, "\n  refs/") != 2 || !strings.Contains(m, "refs/heads/release/1") || !strings.Contains(m, "refs/heads/main") || strings.Contains(m, "refs/heads/dev") {
		t.Errorf("the lines of the refusal: %q", m)
	}
}

// A rule of the Organization is held beside the rules of the repository, and the strictest of every rule that covers a ref decides: a
// repository's rule that allows what the Organization's forbids does not allow it.
func TestARuleOfTheOrganizationCannotBeLoosenedByARuleOfARepository(t *testing.T) {
	w := newJudgeWorld(t)
	w.rule(t, true, git.RefRuleSettings{Pattern: "refs/heads/**", AllowDelete: false, AllowForce: true, AllowDirect: true, AllowCreate: true})
	w.rule(t, false, git.RefRuleSettings{Pattern: "refs/heads/dev", AllowDelete: true, AllowForce: true, AllowDirect: true, AllowCreate: true})
	_, err := w.judge(t, uuid.New(), del("refs/heads/dev"))
	if m := refused(t, err); !strings.Contains(m, "the Organization") {
		t.Errorf("the refusal does not name the Organization's rule: %q", m)
	}
}

// Those a rule names may do what it forbids, and the judge says so for the record, with the reason; a creator may make a ref the rule does
// not let others make; a person who acts for another is held to the rule the other is named in.
func TestThoseARuleNamesBypassItAndTheJudgeSaysWhichRuleAndWhy(t *testing.T) {
	w := newJudgeWorld(t)
	boss, other, creator := uuid.New(), uuid.New(), uuid.New()
	w.rule(t, false, git.RefRuleSettings{Pattern: "refs/heads/main", AllowDelete: false, AllowForce: false, AllowDirect: true, AllowCreate: true, Bypass: []uuid.UUID{boss}, BypassReason: "the release manager"})
	w.rule(t, false, git.RefRuleSettings{Pattern: "refs/tags/**", AllowDelete: true, AllowForce: true, AllowDirect: true, AllowCreate: false, Creators: []uuid.UUID{creator}})

	plan, err := w.judge(t, boss, del("refs/heads/main"), update("refs/heads/main"))
	if err != nil {
		t.Fatalf("the one who may bypass was refused: %v", err)
	}
	got := plan.Bypassed["refs/heads/main"]
	if len(got) != 2 || got[0].Reason != "the release manager" || got[0].Pattern != "refs/heads/main" || got[0].Rule == uuid.Nil {
		t.Errorf("what the judge says of the bypass: %+v", got)
	}
	if plan.DenyNonFastForward {
		t.Error("the force of one who bypasses the rule was refused to Git")
	}
	if _, err = w.judge(t, other, del("refs/heads/main")); err == nil {
		t.Error("someone who may not bypass deleted the protected branch")
	}
	if _, err = w.judge(t, creator, make1("refs/tags/v1")); err != nil {
		t.Errorf("a creator was refused: %v", err)
	}
	if _, err = w.judge(t, other, make1("refs/tags/v1")); err == nil {
		t.Error("someone who may not create made a ref the rule does not let be made")
	}
}

// Rules that cannot be read refuse the push: the judge's answer is an error that is not a refusal in words, which the transport answers
// as "the rules could not be checked" and moves nothing. Never an allowance.
func TestRulesThatCannotBeReadRefuseThePushWithNoWordsOfTheRules(t *testing.T) {
	w := newJudgeWorld(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var err error
	if e := w.units.Do(actortest.User(t.Context(), uuid.New(), uuid.New()), w.scope, true, func(_ context.Context, u *work.Unit) error {
		_, err = w.h.JudgePush(ctx, u, w.repo, []api.RefChange{update("refs/heads/dev")})
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	var r *api.RefusedPush
	if err == nil || errors.As(err, &r) {
		t.Fatalf("an unreadable rule set was answered %v", err)
	}
}

// The record of a push carries, for each ref Git acknowledged, an entry for each rule that was bypassed to move it, with the rule, what it
// forbade and the reason; a ref no rule was bypassed for has none.
func TestTheRecordOfAPushCarriesTheBypassesOfItsRefs(t *testing.T) {
	w := newJudgeWorld(t)
	rule := uuid.New()
	ids := api.RefUpdate{Old: one, New: two, Bypassed: []api.RefBypass{{Rule: rule, Kind: "force", Pattern: "refs/heads/main", Reason: "the release manager"}}}
	plain := api.RefUpdate{Old: one, New: two}
	w.do(t, uuid.New(), false, func(ctx context.Context, u *work.Unit) error {
		return w.h.RecordUpdates(ctx, u, w.repo, map[string]api.RefUpdate{"refs/heads/main": ids, "refs/heads/dev": plain})
	})
	var bypassed []entry.Row
	for _, e := range w.rec.Entries() {
		if e.Kind == git.KindRefRuleBypassed {
			bypassed = append(bypassed, e)
		}
	}
	if len(bypassed) != 1 || bypassed[0].Target.ID != rule {
		t.Fatalf("the entries of the bypass: %+v", bypassed)
	}
	facts := map[string]any{}
	if err := json.Unmarshal(bypassed[0].Facts, &facts); err != nil {
		t.Fatal(err)
	}
	if facts["reason"] != "the release manager" || facts["forbade"] != "force" || facts["repository"] != w.repo.String() {
		t.Fatalf("the facts of the bypass: %v", facts)
	}
}

// The lookup of a repository says which patterns of refs are protected in it, so a module that must treat a protected ref apart (a pipeline
// that gives secrets only to one) matches them with kernel/refs, the meaning the rules themselves use. A rule that forbids nothing protects
// nothing, and the Organization's rules are included.
func TestTheLookupOfARepositoryNamesTheProtectedPatternsOfItsRefs(t *testing.T) {
	w := newJudgeWorld(t)
	w.rule(t, false, git.RefRuleSettings{Pattern: "refs/heads/release/**", AllowDelete: true, AllowForce: true, AllowDirect: false, AllowCreate: true})
	w.rule(t, false, git.RefRuleSettings{Pattern: "refs/heads/open/**", AllowDelete: true, AllowForce: true, AllowDirect: true, AllowCreate: true})
	w.rule(t, true, git.RefRuleSettings{Pattern: "refs/tags/**", AllowDelete: false, AllowForce: true, AllowDirect: true, AllowCreate: true})
	var found module.Found
	w.do(t, uuid.New(), true, func(ctx context.Context, u *work.Unit) (err error) {
		var ok bool
		if found, ok, err = w.h.LookupRepo(ctx, u, w.repo); err == nil && !ok {
			t.Error("the repository was not found")
		}
		return err
	})
	got := append([]string(nil), found.ProtectedRefs...)
	slices.Sort(got)
	want := []string{"refs/heads/release/**", "refs/heads/trunk", "refs/tags/**"}
	if !slices.Equal(got, want) {
		t.Errorf("the protected patterns: %v, want %v", got, want)
	}
	for _, c := range []struct {
		ref  string
		want bool
	}{{"refs/heads/release/1", true}, {"refs/heads/trunk", true}, {"refs/tags/v1", true}, {"refs/heads/open/x", false}, {"refs/heads/releases/1", false}} {
		if protected := slices.ContainsFunc(found.ProtectedRefs, func(p string) bool { return refs.Match(p, c.ref) }); protected != c.want {
			t.Errorf("%s protected: %v, want %v", c.ref, protected, c.want)
		}
	}
}
