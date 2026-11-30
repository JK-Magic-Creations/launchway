package policy

import (
	"strings"
	"testing"
)

// A policy may say that nobody can waive it: `waivers: none`.
func TestParseWaiversNone(t *testing.T) {
	ps, err := ParseFile([]byte("policies:\n  - name: a\n    mode: enforce\n    waivers: none\n    rules: { tests: {} }\n  - name: b\n    mode: enforce\n    rules: { tests: {} }\n"), "x.yaml", "org")
	if err != nil {
		t.Fatal(err)
	}
	if ps[0].Waivers != WaiversNone || ps[1].Waivers != "" || !ps[0].NoWaivers() || ps[1].NoWaivers() {
		t.Fatalf("%+v %+v", ps[0], ps[1])
	}
	for _, bad := range []string{"admin", "yes"} {
		_, err := ParseFile([]byte("policies:\n  - name: a\n    mode: enforce\n    waivers: "+bad+"\n    rules: { tests: {} }\n"), "x.yaml", "org")
		if err == nil || !strings.Contains(err.Error(), "waivers") || !strings.Contains(err.Error(), "none") {
			t.Errorf("waivers: %s: %v", bad, err)
		}
	}
}

// A waiver on file for a policy that cannot be waived does not pass its rule, whatever it says, and the decision says why.
func TestAWaiverDoesNotPassAPolicyThatCannotBeWaived(t *testing.T) {
	w := Waiver{ID: "wvr_1", Project: "shop", Policy: "p", Rule: RuleTests, Reason: "hotfix", GrantedBy: "sam", GrantedAt: t0 - 1000, ExpiresAt: t0 + 3600000}
	for _, none := range []bool{false, true} {
		set := Set{Sources: []Source{{Name: "org", Policies: []Policy{{Name: "p", Mode: ModeEnforce, Waivers: map[bool]string{true: WaiversNone}[none], Rules: Rules{Tests: &Tests{Min: 1}}}}}}}
		ev := Evaluate(set, deployInput(Evidence{}), []Waiver{w}, t0)
		r := ev.Policies[0].Rules[0]
		if none {
			if r.Verdict != ResultFail || !ev.Blocked() || !strings.Contains(strings.Join(r.Notes, "|"), "cannot be waived") {
				t.Fatalf("waived a policy that says waivers: none: %+v", r)
			}
		} else if r.Verdict != ResultWaived {
			t.Fatalf("an ordinary policy was not waived: %+v", r)
		}
	}
}
