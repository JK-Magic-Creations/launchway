package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/ledgerfix"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// The callers of the toggles tests, by the id the bearer names: a person who made a passkey assertion just now, an application that carries none,
// and an agent, which has a recent assertion in this test so that the refusal is the one of agents and not the one of the passkey;
// a person whose last assertion is an hour old; and a person who has just stepped up through an identity provider.
const (
	togglesPerson = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4b01"
	togglesApp    = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4b02"
	togglesAgent  = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4b03"
	togglesStale  = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4b04"
	togglesByIDP  = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4b05"
)

// togglesCallers authenticates the callers above; the assertion of the person is stamped with the server's clock.
type togglesCallers struct{ clock clock.Clock }

func (c togglesCallers) Authenticate(_ context.Context, r *http.Request) (api.Principal, error) {
	text, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	id, err := uuid.Parse(text)
	if !ok || err != nil {
		return api.Principal{}, api.ErrUnauthenticated
	}
	switch text {
	case togglesStale:
		return api.Principal{ID: id, Kind: entry.ActorPerson, Via: entry.ViaSession, AuthTime: c.clock.Now().Add(-time.Hour)}, nil
	case togglesByIDP:
		return api.Principal{ID: id, Kind: entry.ActorPerson, Via: entry.ViaSession, AuthTime: c.clock.Now(), Provider: uuid.MustParse(togglesByIDP)}, nil
	case togglesPerson:
		return api.Principal{ID: id, Kind: entry.ActorPerson, Via: entry.ViaSession, AuthTime: c.clock.Now()}, nil
	case togglesAgent:
		return api.Principal{ID: id, Kind: entry.ActorAgent, Via: entry.ViaToken, TokenRef: uuid.New(), AuthTime: c.clock.Now()}, nil
	}
	return api.Principal{ID: id, Kind: entry.ActorPerson, Via: entry.ViaToken, TokenRef: uuid.New()}, nil
}

// togglesWorld is the real server, with the real delivery and toggles modules over one database, and an Organization acme.
type togglesWorld struct {
	r       *running
	setup   setup
	project string
	base    string
	org     uuid.UUID
}

func startToggles(t *testing.T) *togglesWorld {
	t.Helper()
	s := newSetup(t)
	clk := clock.NewFake(time.Date(2026, 12, 12, 1, 2, 3, 0, time.UTC))
	scopes := organizations(t, s, clk, "acme")
	r := startOn(t, s, wiring{authenticator: togglesCallers{clock: clk}, authorizer: allowAll{}, clock: clk})
	w := &togglesWorld{r: r, setup: s, org: scopes["acme"].Organization().ID()}
	status, text, _ := r.call("GET", "/v1/organizations/acme/projects", togglesPerson, "")
	var page struct {
		Items []struct {
			ID      string `json:"id"`
			Default bool   `json:"default"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(text), &page); err != nil || status != 200 || len(page.Items) == 0 {
		t.Fatalf("the Projects: %d %s %v", status, text, err)
	}
	w.project = page.Items[0].ID
	for _, p := range page.Items {
		if p.Default {
			w.project = p.ID
		}
	}
	w.base = "/v1/organizations/acme/toggles/projects/" + w.project
	return w
}

// call sends a request as the caller and holds the answer to the status.
func (w *togglesWorld) call(t *testing.T, want int, what, method, path, who, body string, headers ...string) map[string]any {
	t.Helper()
	status, text, header := w.r.call(method, path, who, body, headers...)
	if status != want {
		t.Errorf("%s: %d %s, want %d", what, status, text, want)
	}
	out := map[string]any{}
	if text != "" && json.Unmarshal([]byte(text), &out) != nil {
		out = map[string]any{"raw": text}
	}
	out["etag"] = header.Get("ETag")
	return out
}

func (w *togglesWorld) environment(t *testing.T, body string) {
	t.Helper()
	w.call(t, 201, "make the environment "+body, "POST", "/v1/organizations/acme/delivery/environments", togglesPerson, body, "Idempotency-Key", uuid.NewString())
}

func str(m map[string]any, key string) string {
	if s, ok := m[key].(string); ok {
		return s
	}
	return ""
}

// yes says whether the value is the boolean true.
func yes(v any) bool {
	b, ok := v.(bool)
	return ok && b
}

// With the real delivery module: a state is set in an environment that is not production-like, by a token, and read under any case of the
// name.
func TestRealTogglesAnEnvironmentIsReadUnderAnyCaseAndTakesStateWhenItIsNotProductionLike(t *testing.T) {
	w := startToggles(t)
	w.environment(t, `{"name":"qa","tier":"test"}`)
	w.call(t, 201, "make the toggle", "POST", w.base+"/toggles", togglesPerson, `{"key":"checkout-redesign","type":"boolean"}`, "Idempotency-Key", uuid.NewString())
	on := `{"on":true,"off_value":false,"fallthrough":{"value":true}}`

	read := w.call(t, 200, "read in qa", "GET", w.base+"/toggles/checkout-redesign/environments/qa", togglesPerson, "")
	id := str(read, "environment_id")
	for _, name := range []string{"QA", "Qa", "qA"} {
		got := w.call(t, 200, "read as "+name, "GET", w.base+"/toggles/checkout-redesign/environments/"+name, togglesPerson, "")
		if str(got, "environment_id") != id || str(got, "environment") != "qa" {
			t.Errorf("%s reaches %v, want the environment qa (%s)", name, got, id)
		}
	}
	set := w.call(t, 200, "set in qa through a token", "PUT", w.base+"/toggles/checkout-redesign/environments/QA", togglesApp, on, "If-Match", str(read, "etag"))
	if !yes(set["stored"]) || yes(set["production_like"]) {
		t.Errorf("the state in qa: %v", set)
	}
	if got := w.call(t, 200, "read as another case", "GET", w.base+"/toggles/checkout-redesign/environments/qa", togglesPerson, ""); !yes(got["stored"]) || !yes(got["on"]) {
		t.Errorf("a state set under one case is read under another: %v", got)
	}
}

// A production-like environment takes a state only by the protected route, which a token and an agent are refused; the ordinary route
// points to it, and the protected route refuses an environment that is not production-like.
func TestRealTogglesAProductionEnvironmentTakesStateOnlyByTheProtectedRoute(t *testing.T) {
	w := startToggles(t)
	w.environment(t, `{"name":"qa","tier":"test"}`)
	w.environment(t, `{"name":"prod-eu","tier":"production"}`)
	w.call(t, 201, "make the toggle", "POST", w.base+"/toggles", togglesPerson, `{"key":"checkout-redesign","type":"boolean"}`, "Idempotency-Key", uuid.NewString())
	on := `{"on":true,"off_value":false,"fallthrough":{"value":true}}`
	read := w.call(t, 200, "read in qa", "GET", w.base+"/toggles/checkout-redesign/environments/qa", togglesPerson, "")
	prod := w.call(t, 200, "read in production", "GET", w.base+"/toggles/checkout-redesign/environments/PROD-EU", togglesPerson, "")
	if !yes(prod["production_like"]) {
		t.Fatalf("a production tier is production-like: %v", prod)
	}
	tag := str(prod, "etag")
	if got := w.call(t, 422, "the ordinary route in production", "PUT", w.base+"/toggles/checkout-redesign/environments/prod-eu", togglesPerson, on, "If-Match", tag); !strings.Contains(str(got, "detail"), "protected route") {
		t.Errorf("the refusal says what to do: %v", got)
	}
	protected := w.base + "/toggles/checkout-redesign/environments/prod-eu/protected"
	for _, refused := range []struct {
		who, what, code string
		status          int
	}{{togglesApp, "a token", "step_up_required", 401}, {togglesAgent, "an agent", "not_found", 404}} {
		status, text, _ := w.r.call("PUT", protected, refused.who, on, "If-Match", tag)
		if status != refused.status || !strings.Contains(text, `"code":"`+refused.code+`"`) {
			t.Errorf("%s on the protected route: %d %s, want %d %s", refused.what, status, text, refused.status, refused.code)
		}
	}
	if got := w.call(t, 200, "still unset", "GET", w.base+"/toggles/checkout-redesign/environments/prod-eu", togglesPerson, ""); yes(got["stored"]) {
		t.Errorf("a refused change was kept: %v", got)
	}
	if got := w.call(t, 200, "the protected route", "PUT", protected, togglesPerson, on, "If-Match", tag); !yes(got["stored"]) || !yes(got["production_like"]) {
		t.Errorf("the protected route in production: %v", got)
	}
	w.call(t, 422, "the protected route in an environment that is not production-like", "PUT", w.base+"/toggles/checkout-redesign/environments/qa/protected", togglesPerson, on, "If-Match", str(read, "etag"))
}

// An environment that is removed and made again under the same name, with a production tier, inherits no state: the toggle shows its
// resting state there, and the ledger holds no change for the new environment.
func TestRealTogglesAnEnvironmentMadeAgainUnderTheSameNameInheritsNoState(t *testing.T) {
	w := startToggles(t)
	w.environment(t, `{"name":"qa","tier":"test"}`)
	w.call(t, 201, "make the toggle", "POST", w.base+"/toggles", togglesPerson, `{"key":"checkout-redesign","type":"boolean"}`, "Idempotency-Key", uuid.NewString())
	path := w.base + "/toggles/checkout-redesign/environments/qa"
	first := w.call(t, 200, "read in qa", "GET", path, togglesPerson, "")
	old := str(first, "environment_id")
	w.call(t, 200, "set in qa", "PUT", path, togglesPerson, `{"on":true,"off_value":false,"fallthrough":{"value":true}}`, "If-Match", str(first, "etag"))

	env := "/v1/organizations/acme/delivery/environments/qa"
	archived := w.call(t, 200, "archive qa", "POST", env+"/archive", togglesPerson, "{}", "If-Match", str(w.call(t, 200, "read qa", "GET", env, togglesPerson, ""), "etag"))
	w.call(t, 204, "remove qa", "POST", env+"/remove", togglesPerson, `{"confirm":"qa"}`, "If-Match", str(archived, "etag"))
	w.environment(t, `{"name":"qa","tier":"production"}`)

	again := w.call(t, 200, "read in the new qa", "GET", path, togglesPerson, "")
	if str(again, "environment_id") == old || yes(again["stored"]) || yes(again["on"]) || !yes(again["production_like"]) {
		t.Errorf("the new environment named qa: %v, want a new id (not %s) and the resting state", again, old)
	}
	for _, got := range []map[string]any{w.call(t, 200, "evaluate in the new qa", "POST", w.base+"/environments/qa/evaluate", togglesPerson, `{"key":"checkout-redesign"}`)} {
		if yes(got["value"]) || str(got, "reason") != "off" {
			t.Errorf("the new environment serves what nobody approved there: %v", got)
		}
	}
	entries := ledgerfix.FactsOf(t, w.setup.url, []uuid.UUID{w.org}, "toggles.state_changed")
	if len(entries) != 1 || !strings.Contains(entries[0], old) || strings.Contains(entries[0], str(again, "environment_id")) {
		t.Errorf("the ledger holds %v: one change, of the old environment's id, and none for the new one", entries)
	}
}

// The toggles' marks are the ones the design names: the protected route is a decision that asks for a recent passkey and takes no token, the
// ordinary route and the evaluation take one, and the evaluation changes nothing and records nothing.
func TestTheMarksOfTheTogglesOperationsAreTheOnesTheDesignNames(t *testing.T) {
	ops := map[string]contract.Operation{}
	for _, op := range builtDocument(t).Operations() {
		ops[op.ID] = op
	}
	if p := ops["togglesSetProtectedState"]; p.Safety != contract.SafetyDecision || p.StepUp != 300 || p.Bearer {
		t.Errorf("the protected route: safety %s, step-up %d, token %v", p.Safety, p.StepUp, p.Bearer)
	}
	if o := ops["togglesSetState"]; !o.Bearer || o.Safety != contract.SafetyChange || o.StepUp != 0 {
		t.Errorf("the ordinary route: safety %s, step-up %d, token %v", o.Safety, o.StepUp, o.Bearer)
	}
	if e := ops["togglesEvaluate"]; !e.Bearer || e.Method != "POST" || len(e.Records) != 0 {
		t.Errorf("the evaluation: %s, token %v, records %v", e.Method, e.Bearer, e.Records)
	}
	for _, id := range []string{"togglesListToggles", "togglesListProjectToggles", "togglesGetToggle", "togglesGetState"} {
		if !ops[id].Bearer || !ops[id].Reads() {
			t.Errorf("%s: token %v, read %v", id, ops[id].Bearer, ops[id].Reads())
		}
	}
}

// replaceEnvironment removes the environment with the name (archive, then remove) and makes it again with the tier.
func (w *togglesWorld) replaceEnvironment(t *testing.T, name, tier string) {
	t.Helper()
	env := "/v1/organizations/acme/delivery/environments/" + name
	archived := w.call(t, 200, "archive "+name, "POST", env+"/archive", togglesPerson, "{}", "If-Match", str(w.call(t, 200, "read "+name, "GET", env, togglesPerson, ""), "etag"))
	w.call(t, 204, "remove "+name, "POST", env+"/remove", togglesPerson, `{"confirm":"`+name+`"}`, "If-Match", str(archived, "etag"))
	w.environment(t, `{"name":"`+name+`","tier":"`+tier+`"}`)
}

// A state's ETag belongs to the environment's id: the ETag read before an environment was removed and made again under the same name does not
// let a write through to the new one, on the ordinary route and on the protected one, even when the new environment's state is at the version
// the old one was.
func TestRealTogglesAStateETagReadBeforeAnEnvironmentWasMadeAgainIsStale(t *testing.T) {
	for _, route := range []struct{ name, tier, suffix string }{{"qa", "test", ""}, {"prod-eu", "production", "/protected"}} {
		t.Run(route.name, func(t *testing.T) {
			w := startToggles(t)
			w.environment(t, `{"name":"`+route.name+`","tier":"`+route.tier+`"}`)
			w.call(t, 201, "make the toggle", "POST", w.base+"/toggles", togglesPerson, `{"key":"checkout-redesign","type":"boolean"}`, "Idempotency-Key", uuid.NewString())
			path := w.base + "/toggles/checkout-redesign/environments/" + route.name
			on := `{"on":true,"off_value":false,"fallthrough":{"value":true}}`
			off := `{"on":false,"off_value":false,"fallthrough":{"value":false}}`
			first := w.call(t, 200, "set once in the old environment", "PUT", path+route.suffix, togglesPerson, on, "If-Match", str(w.call(t, 200, "read", "GET", path, togglesPerson, ""), "etag"))
			stale := str(first, "etag")

			w.replaceEnvironment(t, route.name, route.tier)
			fresh := w.call(t, 200, "read in the new environment", "GET", path, togglesPerson, "")
			if str(fresh, "environment_id") == str(first, "environment_id") {
				t.Fatalf("the new environment has the id of the old one: %v", fresh)
			}
			set := w.call(t, 200, "set once in the new environment", "PUT", path+route.suffix, togglesPerson, on, "If-Match", str(fresh, "etag"))
			if stale == str(set, "etag") {
				t.Errorf("the state of the new environment has the ETag of the old one: %s", stale)
			}
			w.call(t, 412, "a write with the ETag of the old environment", "PUT", path+route.suffix, togglesPerson, off, "If-Match", stale)
			if got := w.call(t, 200, "the state is as it was set", "GET", path, togglesPerson, ""); !yes(got["on"]) {
				t.Errorf("a refused write was kept: %v", got)
			}
		})
	}
}

// An environment whose tier is strengthened to production-like after a toggle was turned on in it, or after a toggle named another as a
// prerequisite in it, holds the archiving of both; archiving the environment lets them go, because an archived environment serves nothing.
func TestRealTogglesAToggleIsHeldByAnEnvironmentStrengthenedLaterAndFreedByItsArchiving(t *testing.T) {
	w := startToggles(t)
	w.environment(t, `{"name":"qa","tier":"test"}`)
	for _, key := range []string{"alpha", "beta", "gamma"} {
		w.call(t, 201, "make "+key, "POST", w.base+"/toggles", togglesPerson, `{"key":"`+key+`","type":"boolean"}`, "Idempotency-Key", uuid.NewString())
	}
	set := func(key, state string) {
		t.Helper()
		path := w.base + "/toggles/" + key + "/environments/qa"
		w.call(t, 200, "change the state of "+key, "PUT", path, togglesPerson, state, "If-Match", str(w.call(t, 200, "read "+key, "GET", path, togglesPerson, ""), "etag"))
	}
	set("alpha", `{"on":true,"off_value":false,"fallthrough":{"value":true}}`)
	set("beta", `{"on":false,"off_value":false,"prerequisites":[{"toggle":"gamma","value":true}],"fallthrough":{"value":true}}`)
	archive := func(key string, want int, what string) map[string]any {
		t.Helper()
		path := w.base + "/toggles/" + key
		return w.call(t, want, what, "POST", path+"/archive", togglesPerson, "{}", "If-Match", str(w.call(t, 200, "read "+key, "GET", path, togglesPerson, ""), "etag"))
	}

	env := "/v1/organizations/acme/delivery/environments/qa"
	strengthened := w.call(t, 200, "qa becomes production", "PUT", env+"/tier", togglesPerson, `{"tier":"production"}`, "If-Match", str(w.call(t, 200, "read qa", "GET", env, togglesPerson, ""), "etag"))
	if got := archive("alpha", 422, "archive a toggle that is on in the environment now production-like"); !strings.Contains(str(got, "detail"), "qa") {
		t.Errorf("the refusal names the environment: %v", got)
	}
	if got := archive("gamma", 422, "archive a prerequisite of a toggle in the environment now production-like"); !strings.Contains(str(got, "detail"), "beta") {
		t.Errorf("the refusal names the toggle that needs it: %v", got)
	}

	w.call(t, 200, "archive qa", "POST", env+"/archive", togglesPerson, "{}", "If-Match", str(strengthened, "etag"))
	archive("alpha", 200, "archive the toggle that was on, once the environment is archived")
	archive("gamma", 200, "archive the prerequisite, once the environment is archived")
}

// Environment names are letters of the alphabet, digits, dots, dashes and underscores: the contract refuses a name with an accent before
// the module reads it, so no accent variant of a name reaches an environment, or another.
func TestRealTogglesAnEnvironmentNameWithAnAccentIsRefusedByTheContract(t *testing.T) {
	w := startToggles(t)
	w.environment(t, `{"name":"qa","tier":"test"}`)
	w.call(t, 201, "make the toggle", "POST", w.base+"/toggles", togglesPerson, `{"key":"checkout-redesign","type":"boolean"}`, "Idempotency-Key", uuid.NewString())
	w.call(t, 400, "read in an accent variant", "GET", w.base+"/toggles/checkout-redesign/environments/q%C3%A1", togglesPerson, "")
	w.call(t, 400, "evaluate in an accent variant", "POST", w.base+"/environments/q%C3%A1/evaluate", togglesPerson, `{"key":"checkout-redesign"}`)
}

// A person who holds toggles.protect makes a protected change only with a passkey of the last five minutes.
func TestRealTogglesAProtectedMakeArchiveOrRemoveAsksForAFreshPasskey(t *testing.T) {
	w := startToggles(t)
	w.environment(t, `{"name":"production","tier":"production"}`)
	const kill = `{"key":"new-kill","type":"boolean","kind":"kill","safe_value":true}`
	stale := func(what, method, path, body string, headers ...string) {
		t.Helper()
		if got := w.call(t, 401, what, method, path, togglesStale, body, headers...); str(got, "code") != "step_up_required" {
			t.Errorf("%s: %v", what, got)
		}
	}
	stale("make a kill switch that serves true", "POST", w.base+"/toggles", kill)
	made := w.call(t, 201, "with a fresh passkey", "POST", w.base+"/toggles", togglesPerson, kill)
	plain := w.call(t, 201, "an ordinary toggle asks for none", "POST", w.base+"/toggles", togglesStale, `{"key":"checkout","type":"boolean"}`)
	stale("archive it", "POST", w.base+"/toggles/checkout/archive", "{}", "If-Match", str(plain, "etag"))
	archived := w.call(t, 200, "with a fresh passkey", "POST", w.base+"/toggles/checkout/archive", togglesPerson, "{}", "If-Match", str(plain, "etag"))
	w.call(t, 200, "a kill switch is archived with none", "POST", w.base+"/toggles/new-kill/archive", togglesStale, "{}", "If-Match", str(made, "etag"))
	stale("remove it", "DELETE", w.base+"/toggles/checkout", "", "If-Match", str(archived, "etag"))
}

// A step-up through an identity provider makes a protected change of a toggle as it makes one of a state by the protected route.
func TestRealTogglesAStepUpThroughAnIdentityProviderIsAcceptedAsTheProtectedRouteAcceptsIt(t *testing.T) {
	w := startToggles(t)
	w.environment(t, `{"name":"production","tier":"production"}`)
	made := w.call(t, 201, "make a kill switch that serves true", "POST", w.base+"/toggles", togglesByIDP, `{"key":"new-kill","type":"boolean","kind":"kill","safe_value":true}`)
	plain := w.call(t, 201, "make a toggle", "POST", w.base+"/toggles", togglesByIDP, `{"key":"checkout","type":"boolean"}`)
	path := w.base + "/toggles/new-kill/environments/production"
	state := w.call(t, 200, "read the state", "GET", path, togglesByIDP, "")
	w.call(t, 200, "the protected route accepts it", "PUT", path+"/protected", togglesByIDP, `{"on":true,"off_value":true,"fallthrough":{"value":false}}`, "If-Match", str(state, "etag"))
	archived := w.call(t, 200, "and so does an archiving", "POST", w.base+"/toggles/checkout/archive", togglesByIDP, "{}", "If-Match", str(plain, "etag"))
	w.call(t, 204, "and a removal", "DELETE", w.base+"/toggles/checkout", togglesByIDP, "", "If-Match", str(archived, "etag"))
	if str(made, "key") != "new-kill" {
		t.Errorf("made: %v", made)
	}
}
