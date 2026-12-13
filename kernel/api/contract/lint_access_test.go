package contract_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

func accessFragment(t *testing.T) contract.Fragment {
	t.Helper()
	f := read(t, "contract/testdata/access.yaml")
	f.Identity = true
	return f
}

func lintRules(t *testing.T, frag contract.Fragment) []string {
	t.Helper()
	doc, err := contract.Merge(core(t), things(t), frag)
	if err != nil {
		t.Fatal(err)
	}
	var rules []string
	for _, f := range doc.Lint() {
		rules = append(rules, f.Rule+" "+f.Operation)
	}
	return rules
}

// The made-up identity fragment is the shape of a ceremony, a cookie and a step-up: it passes the lint as it is.
func TestTheShapeOfACeremonyAndAStepUpPassesTheLint(t *testing.T) {
	if rules := lintRules(t, accessFragment(t)); len(rules) != 0 {
		t.Fatalf("the control was refused: %v", rules)
	}
}

// Each way a ceremony, a cookie or a step-up leaves its one shape is refused by the rule that names it. The first row is the
// bite of the rule that keeps a route that changes something behind authentication: without the ceremony's name the route is
// what it always was, refused.
func TestTheLintRefusesEachWayACeremonyOrAStepUpLeavesItsShape(t *testing.T) {
	for _, m := range []mutation{
		{name: "an unauthenticated route that changes something and names no ceremony", from: "      x-launchway-ceremony: sign_in_finish\n", to: "", rule: "auth"},
		{name: "a ceremony that is not one of the steps", from: "x-launchway-ceremony: sign_in_finish", to: "x-launchway-ceremony: reset_everything", rule: "ceremony"},
		{name: "an empty ceremony", from: "x-launchway-ceremony: sign_in_finish", to: "x-launchway-ceremony: \"\"", rule: "auth"},
		{name: "a ceremony outside its class", from: "      x-launchway-class: ceremony\n      x-launchway-scope: global\n      x-launchway-auth: none", to: "      x-launchway-class: default\n      x-launchway-scope: global\n      x-launchway-auth: none", rule: "ceremony"},
		{name: "the ceremony class on another route", from: "      x-launchway-class: quick\n", to: "      x-launchway-class: ceremony\n", rule: "ceremony"},
		{name: "a ceremony that is not a POST", from: "  /v1/test-access/sign-in:\n    post:", to: "  /v1/test-access/sign-in:\n    put:", rule: "ceremony"},
		{name: "a ceremony that needs authentication", from: "      x-launchway-auth: none\n", to: "      x-launchway-auth: required\n", rule: "ceremony"},
		{name: "a ceremony that takes no body", from: "      requestBody:\n        required: true\n", to: "      requestBody:\n        required: false\n", rule: "ceremony"},
		{name: "a ceremony with a step-up", from: "      x-launchway-ceremony: sign_in_finish\n", to: "      x-launchway-ceremony: sign_in_finish\n      x-launchway-step-up: 60\n", rule: "ceremony"},
		{name: "a step-up of no time", from: "x-launchway-step-up: 300", to: "x-launchway-step-up: 0", rule: "step-up"},
		{name: "a step-up longer than the longest", from: "x-launchway-step-up: 300", to: "x-launchway-step-up: 901", rule: "step-up"},
		{name: "a step-up that is not a number of seconds", from: "x-launchway-step-up: 300", to: "x-launchway-step-up: soon", rule: "step-up"},
		{name: "a step-up that does not declare its error", from: "x-launchway-error-codes: [step_up_required]", to: "x-launchway-error-codes: [unauthenticated]", rule: "step-up"},
		{name: "a cookie without the host prefix", from: "        - name: __Host-test-ceremony\n", to: "        - name: test-ceremony\n", rule: "cookie"},
		{name: "a cookie read as an unbounded text", from: "            pattern: \"^[A-Za-z0-9_-]{1,100}$\"\n            maxLength: 100\n      requestBody", to: "      requestBody", rule: "cookie"},
		{name: "a cookie set without the host prefix", from: "[__Host-test-session]", to: "[test-session]", rule: "cookie"},
		{name: "a route outside any Organization that changes something without the header against forged requests", from: "      parameters:\n        - $ref: \"#/components/parameters/CSRF\"\n      responses:", to: "      responses:", rule: "csrf"},
		{name: "that header with another value", from: "      parameters:\n        - $ref: \"#/components/parameters/CSRF\"\n      responses:", to: "      parameters:\n        - name: X-Launchway-CSRF\n          in: header\n          required: true\n          description: Not the server's value.\n          schema: {type: string, enum: [\"yes\"]}\n      responses:", rule: "csrf"},
	} {
		frag := accessFragment(t)
		text := strings.Replace(string(frag.Data), m.from, m.to, 1)
		if text == string(frag.Data) {
			t.Errorf("%s: the mutation changed nothing", m.name)
			continue
		}
		frag.Data = []byte(text)
		rules := lintRules(t, frag)
		found := false
		for _, r := range rules {
			found = found || strings.HasPrefix(r, m.rule+" ")
		}
		if !found {
			t.Errorf("%s: no finding of the rule %s in %v", m.name, m.rule, rules)
		}
	}
}

// Two operations may not be the same step of a ceremony.
func TestAStepOfACeremonyIsDeclaredOnce(t *testing.T) {
	frag := accessFragment(t)
	second := strings.Replace(string(frag.Data), "  /v1/test-access/danger:", strings.Replace(strings.Split(strings.Split(string(frag.Data), "paths:\n")[1], "  /v1/test-access/danger:")[0], "/v1/test-access/sign-in:", "/v1/test-access/sign-in-again:", 1)+"  /v1/test-access/danger:", 1)
	second = strings.Replace(second, "operationId: finishTestSignIn\n", "operationId: finishTestSignInAgain\n", 2)
	second = strings.Replace(second, "operationId: finishTestSignInAgain\n", "operationId: finishTestSignIn\n", 1)
	frag.Data = []byte(second)
	found := false
	for _, r := range lintRules(t, frag) {
		found = found || strings.HasPrefix(r, "ceremony ")
	}
	if !found {
		t.Error("a step declared by two operations passed the lint")
	}
}

// Only the identity part's fragment may declare a ceremony, a cookie to set or a cookie parameter: any other fragment that does
// is refused at the merge, whatever else it says.
func TestOnlyTheIdentityFragmentMayDeclareACeremonyOrACookie(t *testing.T) {
	if _, err := contract.Merge(core(t), accessFragment(t)); err != nil {
		t.Fatalf("the identity fragment was refused: %v", err)
	}
	plain := accessFragment(t)
	plain.Identity = false
	if _, err := contract.Merge(core(t), plain); !errors.Is(err, contract.ErrMerge) {
		t.Errorf("a module's fragment with a ceremony was merged: %v", err)
	}
	const (
		ceremony = "      x-launchway-ceremony: sign_in_finish\n"
		sets     = "      x-launchway-sets-cookies: [__Host-test-session]\n"
		cookie   = "          in: cookie\n"
	)
	for name, keep := range map[string]string{"a ceremony": ceremony, "a cookie to set": sets, "a cookie parameter": cookie} {
		f := accessFragment(t)
		f.Identity = false
		text := string(f.Data)
		for _, other := range []string{ceremony, sets, cookie} {
			if other == keep {
				continue
			}
			replacement := ""
			if other == cookie {
				replacement = "          in: header\n"
			}
			text = strings.Replace(text, other, replacement, 1)
		}
		f.Data = []byte(text)
		if _, err := contract.Merge(core(t), f); !errors.Is(err, contract.ErrMerge) {
			t.Errorf("a module's fragment with only %s was merged: %v", name, err)
		}
	}
}

// A route of an Organization accepts other credentials besides a session, so it declares the header against forged requests as
// optional; a route outside any Organization accepts only the operator's session, so it requires it. Each way out is refused.
func TestTheHeaderAgainstForgedRequestsIsRequiredExactlyWhenASessionIsTheOnlyCredential(t *testing.T) {
	optional := "        - $ref: \"#/components/parameters/CSRFWithSession\"\n"
	for _, m := range []struct{ name, from, to string }{
		{name: "an Organization's route that changes something without the header", from: optional, to: ""},
		{name: "an Organization's route that requires the header of other credentials", from: optional, to: "        - $ref: \"#/components/parameters/CSRF\"\n"},
	} {
		frag := things(t)
		text := strings.Replace(string(frag.Data), m.from, m.to, 1)
		if text == string(frag.Data) {
			t.Fatalf("%s: the mutation changed nothing", m.name)
		}
		doc, err := contract.Merge(core(t), contract.Fragment{Name: frag.Name, Data: []byte(text)})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, f := range doc.Lint() {
			found = found || f.Rule == "csrf"
		}
		if !found {
			t.Errorf("%s: no finding of the rule csrf", m.name)
		}
	}
	frag := accessFragment(t)
	frag.Data = []byte(strings.Replace(string(frag.Data), "parameters/CSRF\"", "parameters/CSRFWithSession\"", 1))
	rules := lintRules(t, frag)
	if !slices.ContainsFunc(rules, func(r string) bool { return strings.HasPrefix(r, "csrf ") }) {
		t.Errorf("a route outside any Organization with the header optional: no finding of the rule csrf in %v", rules)
	}
}
