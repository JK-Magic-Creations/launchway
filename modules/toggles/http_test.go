package toggles_test

import (
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/modules/toggles"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles/eval"
)

const rolloutState = `{"on":true,"off_value":false,
	"rules":[{"id":"staff","description":"Staff first","clauses":[{"attribute":"email","op":"suffix","values":["@example.com"]}],"serve":{"value":true}}],
	"fallthrough":{"rollout":{"buckets":[{"value":true,"weight":2500},{"value":false,"weight":7500}]}}}`

func (s *server) make(t *testing.T, key, kind, valueType, safe string) answer {
	t.Helper()
	body := fmt.Sprintf(`{"key":%q,"type":%q`, key, valueType)
	if kind != "" {
		body += fmt.Sprintf(`,"kind":%q`, kind)
	}
	if safe != "" {
		body += `,"safe_value":` + safe
	}
	return s.status(t, 201, "make "+key, "POST", "/toggles", body+"}")
}

// A toggle is made, read, listed in pages, changed, archived and removed; each change is an entry of the ledger, and the routes answer with
// the status, the location and the ETag the contract names.
func TestATogglesLifeIsServedAndEachChangeIsInTheLedger(t *testing.T) {
	s := newServer(t)
	made := s.status(t, 201, "make", "POST", "/toggles", `{"key":"checkout-redesign","description":"The new checkout.","type":"boolean"}`)
	if made.etag == "" || !strings.HasSuffix(made.location, "/toggles/projects/"+s.defaultProject("acme").String()+"/toggles/checkout-redesign") || text(made.body, "kind") != "release" || text(made.body, "salt") == "" {
		t.Errorf("make: %v %q %q", made.body, made.etag, made.location)
	}
	s.make(t, "dark-mode", "operational", "boolean", "")
	s.status(t, 409, "a second toggle of the key", "POST", "/toggles", `{"key":"dark-mode","type":"boolean"}`)
	s.status(t, 400, "a key that is not one", "POST", "/toggles", `{"key":"Dark Mode","type":"boolean"}`)
	s.status(t, 400, "a type that is not one", "POST", "/toggles", `{"key":"x1","type":"date"}`)
	s.status(t, 422, "a safe value on a release toggle", "POST", "/toggles", `{"key":"x2","type":"boolean","safe_value":false}`)
	s.status(t, 400, "a field the contract lacks", "POST", "/toggles", `{"key":"x3","type":"boolean","extra":1}`)
	read := s.status(t, 200, "read", "GET", "/toggles/checkout-redesign", "")
	if read.etag != made.etag || text(read.body, "description") != "The new checkout." {
		t.Errorf("read: %v", read.body)
	}
	s.status(t, 404, "an unknown toggle", "GET", "/toggles/nope", "")

	page := s.status(t, 200, "the first page", "GET", "/toggles?limit=1", "")
	if len(listed(page.body)) != 1 || text(page.body, "next_cursor") == "" || keyAt(page.body, 0) != "checkout-redesign" {
		t.Fatalf("the first page: %v", page.body)
	}
	rest := s.status(t, 200, "the second page", "GET", "/toggles?limit=1&cursor="+url.QueryEscape(text(page.body, "next_cursor")), "")
	if len(listed(rest.body)) != 1 || rest.body["next_cursor"] != nil || keyAt(rest.body, 0) != "dark-mode" {
		t.Errorf("the second page: %v", rest.body)
	}
	s.status(t, 400, "a filter that is not a boolean", "GET", "/toggles?limit=1&archived=maybe", "")

	s.changeAndRemove(t, made)
}

// changeAndRemove is the rest of the life of the toggle checkout-redesign: changed against its version, archived, listed, removed and in
// the ledger.
func (s *server) changeAndRemove(t *testing.T, made answer) {
	t.Helper()
	body := `{"description":"The new checkout, second try."}`
	s.status(t, 428, "a change with no If-Match", "PATCH", "/toggles/checkout-redesign", body)
	s.status(t, 412, "a change with a stale If-Match", "PATCH", "/toggles/checkout-redesign", body, "If-Match", `"stale"`)
	changed := s.status(t, 200, "change", "PATCH", "/toggles/checkout-redesign", body, "If-Match", made.etag)
	if changed.etag == made.etag || text(changed.body, "description") != "The new checkout, second try." {
		t.Errorf("change: %v", changed.body)
	}
	s.status(t, 200, "a change that changes nothing", "PATCH", "/toggles/checkout-redesign", body, "If-Match", changed.etag)

	s.status(t, 409, "remove before archive", "DELETE", "/toggles/checkout-redesign", "", "If-Match", changed.etag)
	archived := s.status(t, 200, "archive", "POST", "/toggles/checkout-redesign/archive", "{}", "If-Match", changed.etag)
	if !yes(archived.body["archived"]) {
		t.Errorf("archive: %v", archived.body)
	}
	s.status(t, 200, "archive again", "POST", "/toggles/checkout-redesign/archive", "{}", "If-Match", archived.etag)
	if got := s.status(t, 200, "the list without the archived", "GET", "/toggles", ""); len(listed(got.body)) != 1 {
		t.Errorf("list: %v", got.body)
	}
	if got := s.status(t, 200, "the list with them", "GET", "/toggles?archived=true", ""); len(listed(got.body)) != 2 {
		t.Errorf("list with archived: %v", got.body)
	}
	s.status(t, 412, "remove with a stale tag", "DELETE", "/toggles/checkout-redesign", "", "If-Match", changed.etag)
	s.status(t, 204, "remove", "DELETE", "/toggles/checkout-redesign", "", "If-Match", archived.etag)
	s.status(t, 404, "a removed toggle", "GET", "/toggles/checkout-redesign", "")

	got := map[string]int{}
	for _, e := range s.rec.Entries() {
		if strings.HasPrefix(string(e.Kind), "toggles.") {
			got[string(e.Kind)]++
		}
	}
	want := map[string]int{"toggles.toggle_created": 2, "toggles.toggle_changed": 1, "toggles.toggle_archived": 1, "toggles.toggle_removed": 1}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the ledger holds %v, want %v", got, want)
	}
	if f := s.facts("toggles.toggle_created"); len(f) != 2 || f[0]["key"] != "checkout-redesign" || f[0]["type"] != "boolean" || f[0]["toggle_kind"] != "release" {
		t.Errorf("the facts of a creation: %v", f)
	}
}

// What a person without the permission asks is answered as a route that is not there, and another Organization has none of the toggles.
func TestPermissionsAndTheWallBoundWhoSeesAndChangesWhat(t *testing.T) {
	s := newServer(t)
	s.make(t, "checkout-redesign", "", "boolean", "")
	s.statusAs(t, "viewer", 200, "a viewer reads", "GET", "/toggles/checkout-redesign", "")
	s.statusAs(t, "viewer", 404, "a viewer makes", "POST", "/toggles", `{"key":"x1","type":"boolean"}`)
	s.statusAs(t, "viewer", 404, "a viewer sets a state", "PUT", "/toggles/checkout-redesign/environments/dev", rolloutState, "If-Match", `"x"`)
	s.statusAs(t, "developer", 201, "a developer makes", "POST", "/toggles", `{"key":"x1","type":"boolean"}`)
	other := s.callAs(t, "owner", "globex", "GET", "/toggles/checkout-redesign", "")
	if other.status != 404 {
		t.Errorf("another Organization reads the toggle: %d %v", other.status, other.body)
	}
	if list := s.callAs(t, "owner", "globex", "GET", "/toggles", ""); list.status != 200 || len(listed(list.body)) != 0 {
		t.Errorf("another Organization lists: %d %v", list.status, list.body)
	}
	if made := s.callAs(t, "owner", "globex", "POST", "/toggles", `{"key":"checkout-redesign","type":"boolean","kind":"kill","safe_value":false}`); made.status != 201 {
		t.Errorf("another Organization has its own key: %d %v", made.status, made.body)
	}
	if got := s.status(t, 200, "acme's own is untouched", "GET", "/toggles/checkout-redesign", ""); text(got.body, "type") != "boolean" {
		t.Errorf("acme's toggle: %v", got.body)
	}
}

// A state is set in an environment that is not production-like and answers as the evaluator answers: every context gets what the
// evaluator package gives for the same ruleset, whether a rule or the rollout decided.
func TestAnEvaluationAnswersAsTheEvaluatorDoes(t *testing.T) {
	s := newServer(t)
	made := s.make(t, "checkout-redesign", "", "boolean", "")
	resting := s.status(t, 200, "the resting state", "GET", "/toggles/checkout-redesign/environments/Staging", "")
	if !no(resting.body["stored"]) || !no(resting.body["on"]) || !no(resting.body["off_value"]) || text(resting.body, "environment") != "staging" {
		t.Errorf("the resting state: %v", resting.body)
	}
	if got := s.ask(t, 200, "evaluation of the resting state", "staging", "checkout-redesign", `[{"name":"key","value":"u1"}]`); text(got.body, "reason") != "off" || !no(got.body["value"]) {
		t.Errorf("a toggle nobody has set: %v", got.body)
	}
	set := s.status(t, 200, "set the state", "PUT", "/toggles/checkout-redesign/environments/staging", rolloutState, "If-Match", resting.etag)
	if set.etag == resting.etag || !yes(set.body["stored"]) || !no(set.body["production_like"]) {
		t.Errorf("set: %v", set.body)
	}
	var state eval.State
	raw, err := json.Marshal(set.body)
	if err != nil || json.Unmarshal(raw, &state) != nil {
		t.Fatalf("the state answered: %v %v", set.body, err)
	}
	s.expectEvaluations(t, rolloutRuleset(made, state))
	if got := s.ask(t, 200, "a rollout with no key", "staging", "checkout-redesign", ""); text(got.body, "reason") != eval.ReasonNoBucketKey {
		t.Errorf("a rollout with nothing to bucket by: %v", got.body)
	}
	s.ask(t, 422, "an attribute with neither a value nor values", "staging", "checkout-redesign", `[{"name":"email"}]`)
	s.ask(t, 404, "an environment that is not one", "nowhere", "checkout-redesign", `[{"name":"key","value":"u"}]`)
	if got := s.ask(t, 200, "a toggle that is not there", "staging", "nope", `[{"name":"key","value":"u"}]`); text(got.body, "reason") != eval.ReasonNotFound || got.body["value"] != nil {
		t.Errorf("a toggle that is not there: %v", got.body)
	}
}

// A state is replaced against the version that was read, a state that equals the stored one writes nothing, and each change is an entry that
// says which environment and what it holds.
func TestAStateChangesAgainstTheVersionItWasReadAt(t *testing.T) {
	s := newServer(t)
	s.make(t, "checkout-redesign", "", "boolean", "")
	path := "/toggles/checkout-redesign/environments/dev"
	read := s.status(t, 200, "read", "GET", path, "")
	s.status(t, 428, "no If-Match", "PUT", path, rolloutState)
	s.status(t, 412, "a stale If-Match", "PUT", path, rolloutState, "If-Match", `"stale"`)
	first := s.status(t, 200, "the first change", "PUT", path, rolloutState, "If-Match", read.etag)
	s.status(t, 412, "the tag of the resting state, again", "PUT", path, rolloutState, "If-Match", read.etag)
	same := s.status(t, 200, "the same state", "PUT", path, rolloutState, "If-Match", first.etag)
	if same.etag != first.etag {
		t.Errorf("a state that changes nothing changed its version: %q %q", same.etag, first.etag)
	}
	off := s.status(t, 200, "switch it off", "PUT", path, `{"on":false,"off_value":false,"fallthrough":{"value":true}}`, "If-Match", first.etag)
	if !no(off.body["on"]) || off.etag == first.etag {
		t.Errorf("off: %v", off.body)
	}
	f := s.facts("toggles.state_changed")
	if len(f) != 2 || f[0]["environment"] != "dev" || !yes(f[0]["on"]) || f[0]["rules"] != float64(1) || !no(f[0]["protected"]) || !no(f[1]["on"]) || f[1]["version"] != float64(2) {
		t.Errorf("the entries of the ledger: %v", f)
	}
	if got := s.ask(t, 200, "evaluation after", "dev", "checkout-redesign", `[{"name":"key","value":"u"}]`); text(got.body, "reason") != eval.ReasonOff {
		t.Errorf("an evaluation of an off toggle: %v", got.body)
	}
}

// The evaluator's own rules refuse a state, with the reason: a rollout that is not whole, a loop of prerequisites,
// a prerequisite that is not a toggle, a segment the module does not keep, and a rule past a bound.
func TestAStateTheEvaluatorsRulesRefuseIsNotKept(t *testing.T) {
	s := newServer(t)
	s.make(t, "alpha", "", "boolean", "")
	s.make(t, "beta", "", "boolean", "")
	put := func(key, state string) answer {
		t.Helper()
		cur := s.status(t, 200, "read", "GET", "/toggles/"+key+"/environments/dev", "")
		return s.call(t, "PUT", "/toggles/"+key+"/environments/dev", state, "If-Match", cur.etag)
	}
	refusals := []struct{ what, key, state string }{
		{"a rollout that is not whole", "alpha", `{"on":true,"off_value":false,"fallthrough":{"rollout":{"buckets":[{"value":true,"weight":10}]}}}`},
		{"a prerequisite that is not a toggle", "alpha", `{"on":true,"off_value":false,"prerequisites":[{"toggle":"ghost","value":true}],"fallthrough":{"value":true}}`},
		{"a segment", "alpha", `{"on":true,"off_value":false,"rules":[{"clauses":[{"op":"in_segment","values":["beta-users"]}],"serve":{"value":true}}],"fallthrough":{"value":true}}`},
		{"an operator that is not one", "alpha", `{"on":true,"off_value":false,"rules":[{"clauses":[{"attribute":"a","op":"matches","values":["x"]}],"serve":{"value":true}}],"fallthrough":{"value":true}}`},
	}
	for _, r := range refusals {
		if got := put(r.key, r.state); got.status != 422 && got.status != 400 {
			t.Errorf("%s: %d %v", r.what, got.status, got.body)
		}
	}
	if got := put("alpha", `{"on":true,"off_value":false,"fallthrough":{"rollout":{"by":"a.b","buckets":[{"value":true,"weight":10000}]}}}`); got.status != 422 || !strings.Contains(text(got.body, "detail"), "context attribute") {
		t.Errorf("a rollout by a name the evaluator cannot read: %d %v", got.status, got.body)
	}
	if got := put("alpha", `{"on":true,"off_value":false,"prerequisites":[{"toggle":"beta","value":true}],"fallthrough":{"value":true}}`); got.status != 200 {
		t.Fatalf("a prerequisite: %d %v", got.status, got.body)
	}
	if got := put("beta", `{"on":true,"off_value":false,"prerequisites":[{"toggle":"alpha","value":true}],"fallthrough":{"value":true}}`); got.status != 422 || !strings.Contains(text(got.body, "detail"), "loop") {
		t.Errorf("a loop of prerequisites: %d %v", got.status, got.body)
	}
	if got := s.ask(t, 200, "alpha is on and its prerequisite is off", "dev", "alpha", `[{"name":"key","value":"u"}]`); text(got.body, "reason") != eval.ReasonPrerequisite || text(got.body, "prerequisite") != "beta" {
		t.Errorf("a prerequisite that does not serve its value: %v", got.body)
	}
}

// A production-like environment is changed through the protected route, which is a decision: it needs the permission and a passkey of the last
// five minutes.
func TestAProductionChangeIsADecision(t *testing.T) {
	s := newServer(t)
	s.make(t, "checkout-redesign", "", "boolean", "")
	path := "/toggles/checkout-redesign/environments/production"
	read := s.status(t, 200, "read", "GET", path, "")
	if !yes(read.body["production_like"]) {
		t.Errorf("production is production-like: %v", read.body)
	}
	if got := s.status(t, 422, "the ordinary route in production", "PUT", path, rolloutState, "If-Match", read.etag); !strings.Contains(text(got.body, "detail"), "protected route") {
		t.Errorf("the refusal says what to do: %v", got.body)
	}
	s.statusAs(t, "developer", 404, "a developer on the protected route", "PUT", path+"/protected", rolloutState, "If-Match", read.etag)
	if got := s.statusAs(t, "stale", 401, "a passkey of long ago", "PUT", path+"/protected", rolloutState, "If-Match", read.etag); text(got.body, "code") != "step_up_required" {
		t.Errorf("a stale passkey: %v", got.body)
	}
	if got := s.status(t, 200, "the protected route", "PUT", path+"/protected", rolloutState, "If-Match", read.etag); !yes(got.body["production_like"]) || !yes(got.body["on"]) {
		t.Errorf("protected: %v", got.body)
	}
	if f := s.facts("toggles.state_changed"); len(f) != 1 || !yes(f[0]["protected"]) || !yes(f[0]["production_like"]) || f[0]["environment"] != "production" {
		t.Errorf("the entry says it was protected: %v", f)
	}
	dev := s.status(t, 200, "read dev", "GET", "/toggles/checkout-redesign/environments/dev", "")
	if got := s.status(t, 422, "the protected route in an environment that is not production-like", "PUT", "/toggles/checkout-redesign/environments/dev/protected", rolloutState, "If-Match", dev.etag); !strings.Contains(text(got.body, "detail"), "ordinary route") {
		t.Errorf("the refusal points to the ordinary route: %v", got.body)
	}
	if f := s.facts("toggles.state_changed"); len(f) != 1 {
		t.Errorf("a refused change is no entry: %v", f)
	}
}

// A kill switch is turned off by the ordinary route even in production, and only to its safe value with everything else as it was.
func TestAKillSwitchCanAlwaysBeThrown(t *testing.T) {
	s := newServer(t)
	s.make(t, "payments-kill", "kill", "boolean", "false")
	kill := "/toggles/payments-kill/environments/production"
	resting := s.status(t, 200, "the kill switch at rest", "GET", kill, "")
	if !no(resting.body["off_value"]) {
		t.Errorf("a kill switch serves its safe value at rest: %v", resting.body)
	}
	on := s.status(t, 200, "turn the kill switch on, protected", "PUT", kill+"/protected", `{"on":true,"off_value":false,"fallthrough":{"value":true}}`, "If-Match", resting.etag)
	s.status(t, 422, "change a kill switch's rules while turning it off", "PUT", kill, `{"on":false,"off_value":false,"fallthrough":{"value":false}}`, "If-Match", on.etag)
	thrown := s.statusAs(t, "developer", 200, "a developer throws the kill switch", "PUT", kill, `{"on":false,"off_value":false,"fallthrough":{"value":true}}`, "If-Match", on.etag)
	if !no(thrown.body["on"]) {
		t.Errorf("thrown: %v", thrown.body)
	}
	if got := s.ask(t, 200, "evaluation of the kill switch", "production", "payments-kill", `[{"name":"key","value":"u"}]`); !no(got.body["value"]) || text(got.body, "reason") != eval.ReasonOff {
		t.Errorf("the safe value is served: %v", got.body)
	}
	s.status(t, 422, "a kill switch whose off value is not its safe value", "PUT", kill+"/protected", `{"on":true,"off_value":true,"fallthrough":{"value":true}}`, "If-Match", thrown.etag)
	s.status(t, 422, "a kill switch with no safe value", "POST", "/toggles", `{"key":"bad-kill","type":"boolean","kind":"kill"}`)
}

// An archived toggle is not served and takes no change; an archived environment takes none either; an environment that is not one is not found.
func TestArchivedThingsTakeNoChangeAndAnArchivedToggleIsNotServed(t *testing.T) {
	s := newServer(t)
	made := s.make(t, "checkout-redesign", "", "boolean", "")
	s.status(t, 404, "an environment that is not one", "GET", "/toggles/checkout-redesign/environments/nowhere", "")
	s.status(t, 404, "a state of a toggle that is not one", "GET", "/toggles/nope/environments/dev", "")
	old := s.status(t, 200, "an archived environment is read", "GET", "/toggles/checkout-redesign/environments/old", "")
	s.status(t, 409, "an archived environment takes no change", "PUT", "/toggles/checkout-redesign/environments/old", rolloutState, "If-Match", old.etag)
	dev := s.status(t, 200, "read dev", "GET", "/toggles/checkout-redesign/environments/dev", "")
	on := s.status(t, 200, "turn it on", "PUT", "/toggles/checkout-redesign/environments/dev", `{"on":true,"off_value":false,"fallthrough":{"value":true}}`, "If-Match", dev.etag)
	if got := s.ask(t, 200, "served", "dev", "checkout-redesign", `[{"name":"key","value":"u"}]`); !yes(got.body["value"]) || text(got.body, "reason") != eval.ReasonFallthrough {
		t.Errorf("a toggle that is on: %v", got.body)
	}
	s.status(t, 200, "archive", "POST", "/toggles/checkout-redesign/archive", "{}", "If-Match", made.etag)
	s.status(t, 409, "an archived toggle takes no change", "PUT", "/toggles/checkout-redesign/environments/dev", `{"on":false,"off_value":false,"fallthrough":{"value":true}}`, "If-Match", on.etag)
	if got := s.ask(t, 200, "an archived toggle is not served", "dev", "checkout-redesign", `[{"name":"key","value":"u"}]`); text(got.body, "reason") != eval.ReasonNotFound {
		t.Errorf("an archived toggle: %v", got.body)
	}
}

// Only boolean toggles are made, and a rule that compares numbers or names a segment is refused with the reason: the contract has no way
// yet to say a value that is not a boolean or a text, and no segments are kept.
func TestWhatTheContractCannotSayYetIsRefused(t *testing.T) {
	s := newServer(t)
	for _, typ := range []string{"string", "number", "json"} {
		s.status(t, 400, "a toggle of type "+typ, "POST", "/toggles", `{"key":"x1","type":"`+typ+`"}`)
	}
	s.make(t, "checkout-redesign", "", "boolean", "")
	path := "/toggles/checkout-redesign/environments/dev"
	cur := s.status(t, 200, "read", "GET", path, "")
	s.status(t, 400, "a number operator", "PUT", path, `{"on":true,"off_value":false,"rules":[{"clauses":[{"attribute":"age","op":"number_gt","values":["3"]}],"serve":{"value":true}}],"fallthrough":{"value":true}}`, "If-Match", cur.etag)
	s.status(t, 400, "a value that is not a boolean", "PUT", path, `{"on":true,"off_value":"no","fallthrough":{"value":true}}`, "If-Match", cur.etag)
	s.status(t, 400, "a clause value that is not a text", "PUT", path, `{"on":true,"off_value":false,"rules":[{"clauses":[{"attribute":"age","op":"equals","values":[3]}],"serve":{"value":true}}],"fallthrough":{"value":true}}`, "If-Match", cur.etag)
}

// The Organization holds the most toggles its setting allows, archived ones included, and another Organization's count is its own.
func TestTheOrganizationHoldsTheMostTogglesItsSettingAllows(t *testing.T) {
	s := newServer(t)
	if err := s.cell.SetModuleSetting(t.Context(), s.acme.Organization(), toggles.Name, toggles.SettingMaxToggles, "2"); err != nil {
		t.Fatal(err)
	}
	s.make(t, "first", "", "boolean", "")
	second := s.make(t, "second", "", "boolean", "")
	s.status(t, 422, "a third toggle", "POST", "/toggles", `{"key":"third","type":"boolean"}`)
	s.status(t, 200, "archive one", "POST", "/toggles/second/archive", "{}", "If-Match", second.etag)
	s.status(t, 422, "an archived toggle still counts", "POST", "/toggles", `{"key":"third","type":"boolean"}`)
	if got := s.callAs(t, "owner", "globex", "POST", "/toggles", `{"key":"third","type":"boolean"}`); got.status != 201 {
		t.Errorf("another Organization has its own limit: %d %v", got.status, got.body)
	}
}

// ask evaluates the toggle in the environment for the context (a list of attributes as JSON, or none) and holds the answer to the status.
func (s *server) ask(t *testing.T, want int, what, env, key, context string) answer {
	t.Helper()
	body := fmt.Sprintf(`{"key":%q`, key)
	if context != "" {
		body += `,"context":` + context
	}
	return s.status(t, want, what, "POST", "/environments/"+env+"/evaluate", body+"}")
}

// rolloutRuleset is the ruleset the evaluator reads for the toggle that was made and the state that was answered.
func rolloutRuleset(made answer, state eval.State) *eval.Ruleset {
	return &eval.Ruleset{Schema: eval.SchemaVersion, Environment: "staging", Toggles: map[string]eval.Flag{"checkout-redesign": {Key: "checkout-redesign", Type: eval.Boolean,
		Kind: eval.KindRelease, Salt: text(made.body, "salt"), State: state}}}
}

// expectEvaluations holds the API's answer for sixty contexts to what the evaluator answers for the same ruleset, the bucket included.
func (s *server) expectEvaluations(t *testing.T, rs *eval.Ruleset) {
	t.Helper()
	inRollout := 0
	for i := range 60 {
		key := fmt.Sprintf("user-%d", i)
		email := key + "@acme.test"
		if i%10 == 0 {
			email = key + "@example.com"
		}
		c := eval.Context{"email": email, "key": key}
		want := eval.Explain(rs, "checkout-redesign", c)
		got := s.ask(t, 200, "evaluate "+key, "staging", "checkout-redesign", fmt.Sprintf(`[{"name":"email","value":%q},{"name":"key","value":%q}]`, email, key))
		if got.body["value"] != want.Value || text(got.body, "reason") != want.Reason || text(got.body, "rule_id") != want.RuleID {
			t.Errorf("%s: the API says %v, the evaluator says %+v", key, got.body, want.Result)
		}
		if want.Reason != eval.ReasonFallthrough {
			continue
		}
		if b, ok := got.body["bucket"].(float64); !ok || int(b) != want.Bucket {
			t.Errorf("%s: bucket %v, the evaluator says %d", key, got.body["bucket"], want.Bucket)
		}
		if yes(want.Value) {
			inRollout++
		}
	}
	if inRollout == 0 || inRollout > 30 {
		t.Errorf("%d of the rollout's contexts are in the 25%%", inRollout)
	}
}
