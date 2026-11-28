package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// The wall, stage S3 (schema 87): the rules of a repository (protected branches and their merge rules, pipeline writers,
// protected tags) and its webhooks with their deliveries belong to one Organization. Two Organizations hold repositories
// of the same path and the same patterns; a third, with nothing in it, is the control.

// hookSealer binds what it seals to the Organization and the row, as the real box does.
type hookSealer struct{}

func (hookSealer) SealIn(_ context.Context, org, row string, plain []byte) (string, error) {
	return "s:" + org + ":" + row + ":" + string(plain), nil
}
func (hookSealer) SealURLIn(ctx context.Context, org, row string, plain []byte) (string, error) {
	return hookSealer{}.SealIn(ctx, org, "url-"+row, plain)
}
func (hookSealer) Enabled() bool { return true }

func fillRules(t *testing.T, f *store.Forge, sc store.Scope, canary string) {
	t.Helper()
	fillForge(t, f, sc, canary)
	repo := "rep_" + canary
	n := 0
	id := func() string { n++; return "rul_" + canary + string(rune('0'+n)) }
	if err := f.SetBranchPatterns(sc, repo, []string{"main", "release/*"}, 10, "ada", id); err != nil {
		t.Fatal(err)
	}
	if err := f.SetBranchRule(sc, repo, store.BranchRuleRow{ID: "rul_" + canary + "_m", Pattern: "main", RequiredApprovals: 2, ApprovalRole: "admin", RequiredChecks: `["` + canary + `"]`, Extra: "{}"}); err != nil {
		t.Fatal(err)
	}
	if err := f.ReplaceBranchWriters(sc, repo, []store.BranchWriterRow{{ID: "wr_" + canary, Branch: "main", Projects: `["` + canary + `"]`, Files: `["a.yaml"]`, CreatedAt: 11}}, "ada"); err != nil {
		t.Fatal(err)
	}
	if err := f.ReplaceTagRules(sc, repo, []store.TagRuleRow{{ID: "tgr_" + canary, Pattern: "v*", CreateRole: "admin", Pipelines: `["` + canary + `"]`, CreatedAt: 12}}, "ada"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.AddHook(context.Background(), sc, hookSealer{}, store.RepoHookRow{ID: "hok_" + canary, RepoID: repo, Name: "ci " + canary, URL: "https://" + canary + ".test/x", Events: `["push"]`, Active: true, CreatedAt: 13, CreatedBy: "ada"}, "secret-"+canary); err != nil {
		t.Fatal(err)
	}
	if _, err := f.AddHook(context.Background(), sc, hookSealer{}, store.RepoHookRow{ID: "hok_owner_" + canary, Owner: "ops", Name: "owner " + canary, URL: "https://" + canary + ".test/o", Events: `["push"]`, Active: true, CreatedAt: 14}, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.AddDelivery(sc, store.DeliveryRow{ID: "dlv_" + canary, HookID: "hok_" + canary, Event: "push", Payload: `{"canary":"` + canary + `"}`, CreatedAt: 15, State: "pending", NextAttempt: 15}); err != nil {
		t.Fatal(err)
	}
}

func TestRulesAndWebhooksOfOneOrganizationAreNotReachableFromAnother(t *testing.T) {
	e := openMulti(t, testdb.New(t), newClock())
	tb := newTwoBases(t, e)
	f := e.ForgeRows()
	fillRules(t, f, tb.a, "AAA")
	fillRules(t, f, tb.b, "BBB")
	ctx := context.Background()

	for _, ask := range []struct {
		from  store.Scope
		other string
	}{{tb.a, "BBB"}, {tb.b, "AAA"}} {
		repo := "rep_" + ask.other
		var learned []string
		if p, _ := f.BranchPatterns(ask.from, repo); len(p) > 0 {
			learned = append(learned, "patterns")
		}
		if r, _ := f.BranchRules(ask.from, repo); len(r) > 0 {
			learned = append(learned, "merge rules")
		}
		if w, _ := f.BranchWriters(ask.from, repo); len(w) > 0 {
			learned = append(learned, "writers")
		}
		if r, _ := f.TagRules(ask.from, repo); len(r) > 0 {
			learned = append(learned, "tag rules")
		}
		if h, _ := f.HooksOfRepository(ask.from, repo); len(h) > 0 {
			learned = append(learned, "hooks")
		}
		if _, err := f.Hook(ask.from, "hok_"+ask.other); err == nil {
			learned = append(learned, "hook by id")
		}
		if _, err := f.Delivery(ask.from, "dlv_"+ask.other); err == nil {
			learned = append(learned, "delivery by id")
		}
		if d, _ := f.DeliveriesOf(ask.from, "hok_"+ask.other, 10); len(d) > 0 {
			learned = append(learned, "deliveries of a hook")
		}
		if h, _ := f.ActiveHooksFor(ask.from, repo, "no-such-owner"); len(h) > 0 {
			learned = append(learned, "hooks of an event")
		}
		if len(learned) > 0 {
			t.Errorf("an Organization learned another's: %v", learned)
		}
		// The answers equal the control's.
		_, errA := f.Hook(ask.from, "hok_"+ask.other)
		_, errC := f.Hook(tb.c, "hok_"+ask.other)
		sameError(t, "hook by id", errA, errC)
		_, errA = f.Delivery(ask.from, "dlv_"+ask.other)
		_, errC = f.Delivery(tb.c, "dlv_"+ask.other)
		sameError(t, "delivery by id", errA, errC)
		errA = f.DeleteRepoHook(ask.from, "hok_"+ask.other)
		errC = f.DeleteRepoHook(tb.c, "hok_"+ask.other)
		sameError(t, "deleting a hook", errA, errC)
		errA = f.SaveHook(ctx, ask.from, hookSealer{}, store.RepoHookRow{ID: "hok_" + ask.other, Name: "taken"}, nil)
		errC = f.SaveHook(ctx, tb.c, hookSealer{}, store.RepoHookRow{ID: "hok_" + ask.other, Name: "taken"}, nil)
		sameError(t, "saving a hook", errA, errC)
		// A rule cannot be written for another Organization's repository, and the refusal is the control's.
		errA = f.SetBranchPatterns(ask.from, repo, []string{"x"}, 1, "a", func() string { return "rul_taken" })
		errC = f.SetBranchPatterns(tb.c, repo, []string{"x"}, 1, "a", func() string { return "rul_taken" })
		sameError(t, "protecting another's repository", errA, errC)
		errA = f.ReplaceTagRules(ask.from, repo, nil, "a")
		errC = f.ReplaceTagRules(tb.c, repo, nil, "a")
		sameError(t, "replacing another's tag rules", errA, errC)
		errA = f.ReplaceBranchWriters(ask.from, repo, nil, "a")
		errC = f.ReplaceBranchWriters(tb.c, repo, nil, "a")
		sameError(t, "replacing another's writers", errA, errC)
		errA = f.SetBranchRule(ask.from, repo, store.BranchRuleRow{ID: "rul_taken", Pattern: "main"})
		errC = f.SetBranchRule(tb.c, repo, store.BranchRuleRow{ID: "rul_taken", Pattern: "main"})
		sameError(t, "a merge rule on another's repository", errA, errC)
		_, errA = f.AddHook(ctx, ask.from, hookSealer{}, store.RepoHookRow{ID: "hok_taken", RepoID: repo, Name: "x", URL: "https://x.test", Events: "[]"}, "")
		_, errC = f.AddHook(ctx, tb.c, hookSealer{}, store.RepoHookRow{ID: "hok_taken", RepoID: repo, Name: "x", URL: "https://x.test", Events: "[]"}, "")
		sameError(t, "a hook on another's repository", errA, errC)
	}

	// Every Organization's own rows are its own, under the same names.
	for _, c := range []string{"AAA", "BBB"} {
		sc := tb.a
		if c == "BBB" {
			sc = tb.b
		}
		repo := "rep_" + c
		if p, err := f.BranchPatterns(sc, repo); err != nil || strings.Join(p, ",") != "main,release/*" {
			t.Errorf("%s patterns: %v %v", c, p, err)
		}
		rules, err := f.BranchRules(sc, repo)
		if err != nil || len(rules) != 2 {
			t.Fatalf("%s merge rules: %+v %v", c, rules, err)
		}
		for _, r := range rules {
			if r.Pattern == "main" && (r.RequiredApprovals != 2 || r.RequiredChecks != `["`+c+`"]`) {
				t.Errorf("%s merge rule: %+v", c, r)
			}
		}
		if w, _ := f.BranchWriters(sc, repo); len(w) != 1 || w[0].Projects != `["`+c+`"]` {
			t.Errorf("%s writers: %+v", c, w)
		}
		if r, _ := f.TagRules(sc, repo); len(r) != 1 || r[0].Pipelines != `["`+c+`"]` {
			t.Errorf("%s tag rules: %+v", c, r)
		}
		h, err := f.Hook(sc, "hok_"+c)
		wantSecret := "s:" + store.BindingOrg(sc) + ":hok_" + c + ":secret-" + c
		if err != nil || h.SecretSealed != wantSecret || h.URL != "s:"+store.BindingOrg(sc)+":url-hok_"+c+":https://"+c+".test/x" {
			t.Errorf("%s hook: %+v %v (want a secret sealed for its own Organization, %q)", c, h, err, wantSecret)
		}
		if hs, _ := f.ActiveHooksFor(sc, repo, "ops"); len(hs) != 2 {
			t.Errorf("%s hooks of an event: %+v", c, hs)
		}
	}
	// The control has none of it.
	if p, _ := f.BranchPatterns(tb.c, "rep_AAA"); len(p) != 0 {
		t.Errorf("the empty Organization has patterns: %v", p)
	}

	// A delivery is due in its own Organization only, and claimed there.
	for _, c := range []struct {
		sc    store.Scope
		canry string
	}{{tb.a, "AAA"}, {tb.b, "BBB"}} {
		due, err := f.DueDeliveries(c.sc, "pending", 100, 10)
		if err != nil || len(due) != 1 || due[0] != "dlv_"+c.canry {
			t.Errorf("deliveries due in %s: %v %v", c.canry, due, err)
		}
	}
	if due, _ := f.DueDeliveries(tb.c, "pending", 100, 10); len(due) != 0 {
		t.Errorf("deliveries due in the empty Organization: %v", due)
	}
	if won, err := f.ClaimDelivery(tb.a, "dlv_BBB", "pending", 200, 100); err != nil || won {
		t.Errorf("A claimed B's delivery: %v %v", won, err)
	}
	if won, err := f.ClaimDelivery(tb.b, "dlv_BBB", "pending", 200, 100); err != nil || !won {
		t.Errorf("B did not claim its own delivery: %v %v", won, err)
	}
	if err := f.RecordDeliveryAttempt(tb.a, store.DeliveryRow{ID: "dlv_BBB", State: "delivered", Attempts: 1}); err != nil {
		t.Fatal(err)
	}
	if d, _ := f.Delivery(tb.b, "dlv_BBB"); d.State != "pending" {
		t.Errorf("A recorded an attempt on B's delivery: %+v", d)
	}
	if n, _ := f.HookFailures(tb.a, "hok_BBB", 1, false); n != 0 {
		t.Errorf("A counted a failure on B's hook")
	}
	if h, _ := f.Hook(tb.b, "hok_BBB"); h.Failures != 0 {
		t.Errorf("B's hook has failures: %+v", h)
	}

	// A reset of the failure count, and a prune of the log, aimed at B's hook from A change nothing of B's.
	if n, err := f.HookFailures(tb.b, "hok_BBB", 2, false); err != nil || n != 2 {
		t.Fatalf("B's own failures: %d %v", n, err)
	}
	if _, err := f.HookFailures(tb.a, "hok_BBB", 0, true); err != nil {
		t.Errorf("A reset B's failures: %v", err)
	}
	if h, _ := f.Hook(tb.b, "hok_BBB"); h.Failures != 2 {
		t.Errorf("A's reset reached B's hook: %+v", h)
	}
	if err := f.AddDelivery(tb.b, store.DeliveryRow{ID: "dlv_BBB_old", HookID: "hok_BBB", Event: "push", Payload: "{}", CreatedAt: 1, State: "delivered", NextAttempt: 1}); err != nil {
		t.Fatal(err)
	}
	if err := f.RecordDeliveryAttempt(tb.b, store.DeliveryRow{ID: "dlv_BBB_old", State: "delivered", Attempts: 1}); err != nil {
		t.Fatal(err)
	}
	if err := f.PruneRepoDeliveries(tb.a, "hok_BBB", "pending", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Delivery(tb.b, "dlv_BBB_old"); err != nil {
		t.Errorf("A's prune removed B's delivery: %v", err)
	}
	if err := f.PruneRepoDeliveries(tb.b, "hok_BBB", "pending", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Delivery(tb.b, "dlv_BBB_old"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("B's own prune did not remove its finished delivery: %v", err)
	}

	// Deleting a hook takes its log with it, in its own Organization.
	if err := f.DeleteRepoHook(tb.a, "hok_AAA"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Delivery(tb.a, "dlv_AAA"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the log of a deleted hook: %v", err)
	}
	if _, err := f.Delivery(tb.b, "dlv_BBB"); err != nil {
		t.Errorf("B's log after A deleted its hook: %v", err)
	}

	// Removing a trashed repository removes its rules and hooks in its Organization and no other's.
	if err := f.MoveRepository(tb.a, "rep_AAA", "ops", "gone", ".trash/ops/gone", "", "", 30, "ada"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.DeleteRepoRows(tb.a, "rep_AAA"); err != nil {
		t.Fatal(err)
	}
	if p, _ := f.BranchPatterns(tb.a, "rep_AAA"); len(p) != 0 {
		t.Errorf("A's patterns after its repository went: %v", p)
	}
	if p, _ := f.BranchPatterns(tb.b, "rep_BBB"); len(p) != 2 {
		t.Errorf("B's patterns after A's repository went: %v", p)
	}
}

// The contraction of the rule and webhook keys runs, keeps its rows, and refuses a column it does not know.
func TestContractGitRulesKeysChecksTheColumnsItRebuilds(t *testing.T) {
	e := mustOpenAs(t, testdb.New(t), newClock(), 0, &syncBuffer{})
	ctx := context.Background()
	f := e.ForgeRows()
	sc := e.LiveScope()
	fillRules(t, f, sc, "AAA")
	if _, err := e.db.Exec(`ALTER TABLE tag_rules ADD COLUMN surprise TEXT NOT NULL DEFAULT ''`); err != nil {
		t.Fatal(err)
	}
	if err := e.StoreEnv().ContractGitRulesKeys(ctx, schemaWallGitRules); err == nil || !strings.Contains(err.Error(), "surprise") {
		t.Fatalf("a table with an unknown column was rebuilt: %v", err)
	}
	if ok, _ := e.StoreEnv().GitRulesKeysAreComposite(); ok {
		t.Fatal("the contraction recorded itself after refusing")
	}
	if n := scalar(t, e, `SELECT count(*) FROM tag_rules`); n != 1 {
		t.Fatalf("rows after the refusal: %d", n)
	}
	if _, err := e.db.Exec(`ALTER TABLE tag_rules DROP COLUMN surprise`); err != nil {
		t.Fatal(err)
	}
	if err := e.StoreEnv().ContractGitRulesKeys(ctx, schemaWallGitRules); err != nil {
		t.Fatalf("the contraction at the current schema: %v", err)
	}
	for table, want := range map[string]int{"branch_rules": 2, "branch_writers": 1, "tag_rules": 1, "repo_webhooks": 2, "repo_hook_deliveries": 1} {
		if n := scalar(t, e, `SELECT count(*) FROM `+table+` WHERE base_id = 'bs_default'`); n != want {
			t.Errorf("%s after the contraction: %d rows in the default Organization, want %d", table, n, want)
		}
	}
	if p, err := f.BranchPatterns(sc, "rep_AAA"); err != nil || len(p) != 2 {
		t.Errorf("patterns after the contraction: %v %v", p, err)
	}
	// Run again: nothing happens.
	if err := e.StoreEnv().ContractGitRulesKeys(ctx, schemaWallGitRules); err != nil {
		t.Fatal(err)
	}
}
