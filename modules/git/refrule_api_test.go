package git_test

import (
	"fmt"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// The default branch of a new repository is protected from the start by a rule made with it, which says so as a default rule; the answer for
// a ref names the rule that covers it, and says protected only for a ref a rule forbids something of. A tag named like the branch, and a
// branch no rule covers, are not protected.
func TestANewRepositoryProtectsItsDefaultBranchAndTheAnswerForARefNamesTheRule(t *testing.T) {
	w := newServerWorld(t)
	expect(t, "create", w.call(t, "POST", "/repositories", `{"name":"payments"}`, "Idempotency-Key", key()), 201)
	rules := w.call(t, "GET", "/repositories/payments/ref-rules", "")
	expect(t, "the rules", rules, 200)
	list := items(t, rules)
	if len(list) != 1 {
		t.Fatalf("the rules of a new repository: %+v", rules)
	}
	rule := object(t, list[0])
	if rule["pattern"] != "refs/heads/main" || !isTrue(rule["default"]) || isTrue(rule["allow_delete"]) || isTrue(rule["allow_force"]) || !isTrue(rule["allow_direct"]) || rule["scope"] != "repository" {
		t.Errorf("the default rule: %v", rule)
	}
	prot := w.call(t, "GET", "/repositories/payments/ref-protection?ref=refs/heads/main", "")
	expect(t, "the main branch", prot, 200, "protected", "true", "ref", "refs/heads/main")
	if n := len(itemsOf(t, prot.body["rules"])); n != 1 {
		t.Errorf("the rules that cover main: %d", n)
	}
	for _, free := range []string{"refs/heads/dev", "refs/tags/main", "refs/heads/main2"} {
		expect(t, free, w.call(t, "GET", "/repositories/payments/ref-protection?ref="+free, ""), 200, "protected", "false")
	}
	expect(t, "a name that is no full ref", w.call(t, "GET", "/repositories/payments/ref-protection?ref=main", ""), 400)
	expect(t, "a name Git does not allow", w.call(t, "GET", "/repositories/payments/ref-protection?ref=refs/heads/a..b", ""), 422)
	expect(t, "no such repository", w.call(t, "GET", "/repositories/nothing/ref-rules", ""), 404)
}

// A rule is made, read, changed and removed for a repository and for the Organization; changing or removing one needs a passkey asserted in
// the last five minutes and is a decision; each is on the trail; a rule that asks for a linear history or signatures is refused, since the
// server cannot hold a push to them; a rule of the Organization covers every repository and is never loosened by a rule of the repository.
func TestRulesOfARepositoryAndOfTheOrganizationAreMadeChangedAndRemovedWithAFreshPasskey(t *testing.T) {
	w := newServerWorldTuned(t, func(c *api.Config) { c.Authenticator = freshWhenAsked{} })
	expect(t, "create", w.call(t, "POST", "/repositories", `{"name":"payments"}`, "Idempotency-Key", key()), 201)
	const release = `{"pattern":"refs/heads/release/**","allow_direct":false,"allow_force":false,"allow_delete":false}`
	if a := w.call(t, "POST", "/repositories/payments/ref-rules", release, "Idempotency-Key", key()); a.status != 401 || fmt.Sprint(a.body["code"]) != "step_up_required" {
		t.Errorf("the making of a rule with no fresh passkey: %d %v", a.status, a.body)
	}
	made := w.call(t, "POST", "/repositories/payments/ref-rules", release, "Idempotency-Key", key(), "X-Test-Fresh", "yes")
	expect(t, "make a rule", made, 201, "pattern", "refs/heads/release/**", "allow_create", "true", "allow_direct", "false", "default", "false", "scope", "repository")
	id := fmt.Sprint(made.body["id"])
	expect(t, "the same pattern again", w.call(t, "POST", "/repositories/payments/ref-rules", release, "Idempotency-Key", key(), "X-Test-Fresh", "yes"), 409)
	expect(t, "a bad pattern", w.call(t, "POST", "/repositories/payments/ref-rules", `{"pattern":"main"}`, "Idempotency-Key", key(), "X-Test-Fresh", "yes"), 422)
	expect(t, "a linear history", w.call(t, "POST", "/repositories/payments/ref-rules", `{"pattern":"refs/heads/x","require_linear_history":true}`, "Idempotency-Key", key(), "X-Test-Fresh", "yes"), 422, "detail~", "linear history")
	expect(t, "signed commits", w.call(t, "POST", "/repositories/payments/ref-rules", `{"pattern":"refs/heads/x","require_signed_commits":true}`, "Idempotency-Key", key(), "X-Test-Fresh", "yes"), 422, "detail~", "signed")
	expect(t, "bypass without a reason", w.call(t, "POST", "/repositories/payments/ref-rules", `{"pattern":"refs/heads/x","bypass":["0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60"]}`, "Idempotency-Key", key(), "X-Test-Fresh", "yes"), 422)
	expect(t, "read", w.call(t, "GET", "/repositories/payments/ref-rules/"+id, ""), 200, "id", id)
	expect(t, "read at no id", w.call(t, "GET", "/repositories/payments/ref-rules/0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4aff", ""), 404)

	change := `{"pattern":"refs/heads/release/**","allow_direct":true,"allow_force":false,"allow_delete":false,"bypass":["0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60"],"bypass_reason":"the release manager"}`
	path := "/repositories/payments/ref-rules/" + id
	if a := w.call(t, "PATCH", path, change, "Idempotency-Key", key()); a.status != 401 || fmt.Sprint(a.body["code"]) != "step_up_required" {
		t.Errorf("a change with no fresh passkey: %d %v", a.status, a.body)
	}
	if a := w.call(t, "DELETE", path, ""); a.status != 401 || fmt.Sprint(a.body["code"]) != "step_up_required" {
		t.Errorf("a removal with no fresh passkey: %d %v", a.status, a.body)
	}
	expect(t, "the rule is as it was", w.call(t, "GET", path, ""), 200, "allow_direct", "false")
	expect(t, "change", w.call(t, "PATCH", path, change, "Idempotency-Key", key(), "X-Test-Fresh", "yes"), 200, "allow_direct", "true", "bypass_reason", "the release manager")

	org := w.call(t, "POST", "/ref-rules", `{"pattern":"refs/tags/**","allow_delete":false,"allow_force":false}`, "Idempotency-Key", key(), "X-Test-Fresh", "yes")
	expect(t, "an Organization rule", org, 201, "scope", "organization")
	expect(t, "the Organization's rules", w.call(t, "GET", "/ref-rules", ""), 200)
	prot := w.call(t, "GET", "/repositories/payments/ref-protection?ref=refs/tags/v1", "")
	expect(t, "the Organization's rule covers a repository's ref", prot, 200, "protected", "true")
	if covering := itemsOf(t, prot.body["rules"]); len(covering) != 1 || object(t, covering[0])["scope"] != "organization" {
		t.Errorf("the rules that cover a tag: %v", prot.body["rules"])
	}
	orgPath := "/ref-rules/" + fmt.Sprint(org.body["id"])
	if a := w.call(t, "DELETE", orgPath, ""); a.status != 401 {
		t.Errorf("removing an Organization rule with no fresh passkey: %d", a.status)
	}
	expect(t, "remove the Organization's rule", w.call(t, "DELETE", orgPath, "", "X-Test-Fresh", "yes"), 200, "removed", "true")
	expect(t, "it is gone", w.call(t, "GET", orgPath, ""), 404)
	expect(t, "remove", w.call(t, "DELETE", path, "", "X-Test-Fresh", "yes"), 200, "removed", "true")
	expect(t, "removed twice", w.call(t, "DELETE", path, "", "X-Test-Fresh", "yes"), 404)
	if n := kindCount(w.kinds(), git.KindRefRuleCreated); n != 3 {
		t.Errorf("rules made on the trail: %d", n)
	}
	if n := kindCount(w.kinds(), git.KindRefRuleChanged); n != 1 {
		t.Errorf("changes on the trail: %d", n)
	}
	if n := kindCount(w.kinds(), git.KindRefRuleDeleted); n != 2 {
		t.Errorf("removals on the trail: %d", n)
	}
}

func kindCount(kinds []entry.Kind, kind entry.Kind) int {
	n := 0
	for _, k := range kinds {
		if k == kind {
			n++
		}
	}
	return n
}

func isTrue(v any) bool { b, ok := v.(bool); return ok && b }

// itemsOf is a list of an answer, or a failure of the test when it is not one.
func itemsOf(t *testing.T, v any) []any {
	t.Helper()
	list, ok := v.([]any)
	if !ok {
		t.Fatalf("not a list: %v", v)
	}
	return list
}
