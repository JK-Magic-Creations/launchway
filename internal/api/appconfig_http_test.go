package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/configstore"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/toggles"
	"github.com/jk-magic-creations/launchway/internal/togglestore"
)

type testSnapshots struct{ svc *togglestore.Service }

func (s testSnapshots) Build(ctx context.Context, project, env string) (*toggles.Ruleset, error) {
	sn, err := s.svc.Current(ctx, project, env)
	if err != nil {
		return nil, err
	}
	return sn.Ruleset, nil
}

func testConfig(eng *engine.Engine, tg *togglestore.Service) *configstore.Service {
	return configstore.New(configstore.Deps{Store: eng.AppConfigStore(), Scope: eng.ConfigScope, Toggles: testSnapshots{tg},
		Environments: func() []string { return []string{"dev", "production"} },
		Environment: func(n string) configstore.Env {
			return configstore.Env{Known: n == "dev" || n == "production", Protected: n == "production", Target: "cluster-" + n}
		}})
}

func TestApplicationConfigurationOverHTTPAndOFREP(t *testing.T) {
	e := setupAuth(t, envOpts{})
	ada, otto, dana, vic := e.signIn(t, "ada"), e.signIn(t, "otto"), e.signIn(t, "dana"), e.signIn(t, "vic")
	u := e.srv.URL
	cfg := u + "/api/v1/projects/pay-api/applications/cart/config"

	// A viewer reads, an operator defines; another team sees nothing.
	if r := vic.do("PUT", cfg+"/settings/pool", `{"type":"number","reason":"x"}`); r.status != 403 {
		t.Fatalf("a viewer defined a setting: %d", r.status)
	}
	if r := dana.get(cfg); r.status != 404 {
		t.Fatalf("another team's configuration: %d", r.status)
	}
	for _, d := range []string{
		`{"type":"number","rules":{"min":1,"max":100},"safe":10,"description":"connections","reason":"new"}`,
	} {
		if r := otto.do("PUT", cfg+"/settings/pool", d); r.status != 200 {
			t.Fatalf("%d %s", r.status, r.body)
		}
	}
	if r := otto.do("PUT", cfg+"/settings/rate", `{"type":"number","mode":"live","reason":"new"}`); r.status != 200 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	// Validation: a value out of range is refused.
	if r := otto.do("PUT", cfg+"/values/pool", `{"environment":"dev","value":500,"reason":"x"}`); r.status != 400 || !strings.Contains(string(r.body), "above the maximum") {
		t.Fatalf("a value above the maximum: %d %s", r.status, r.body)
	}
	if r := otto.do("PUT", cfg+"/values/pool", `{"environment":"dev","value":20,"reason":"start"}`); r.status != 200 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	if r := otto.do("PUT", cfg+"/values/rate", `{"environment":"dev","value":5,"reason":"start"}`); r.status != 200 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	// Production waits for another person; the one who asked cannot approve.
	var out struct {
		Waiting bool
		Change  struct{ ID int64 }
	}
	r := otto.do("PUT", cfg+"/values/pool", `{"environment":"production","value":40,"reason":"launch"}`)
	r.json(t, &out)
	if r.status != 202 || !out.Waiting {
		t.Fatalf("%d %s", r.status, r.body)
	}
	decide := func(b *browser, what string) response {
		return b.do("POST", u+"/api/v1/projects/pay-api/config-changes/"+strconv.FormatInt(out.Change.ID, 10)+"/"+what, `{"comment":"ok"}`)
	}
	if r := decide(otto, "approve"); r.status != 403 {
		t.Fatalf("self approval: %d", r.status)
	}
	if r := decide(vic, "approve"); r.status != 403 {
		t.Fatalf("a viewer approved: %d", r.status)
	}
	if r := decide(ada, "approve"); r.status != 200 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	// An advance, then a retreat to the declared safe value: not held.
	r = otto.do("PUT", cfg+"/values/pool", `{"environment":"production","value":60,"reason":"more"}`)
	r.json(t, &out)
	decide(ada, "approve")
	if r := otto.do("POST", cfg+"/retreat/pool", `{"environment":"production","reason":"incident"}`); r.status != 200 || strings.Contains(string(r.body), `"waiting":true`) {
		t.Fatalf("retreat: %d %s", r.status, r.body)
	}
	var ex struct {
		Value any
		Why   struct{ Rule string }
	}
	if r := vic.get(cfg + "/explain/pool?environment=production"); r.status != 200 {
		t.Fatalf("%d", r.status)
	} else {
		r.json(t, &ex)
		if ex.Value != 10.0 || ex.Why.Rule == "" {
			t.Fatalf("explain: %s", r.body)
		}
	}
	// Compare and history.
	if r := vic.get(cfg + "/compare?from=dev&to=production"); r.status != 200 || !strings.Contains(string(r.body), `"pool"`) {
		t.Fatalf("%d %s", r.status, r.body)
	}
	if r := vic.get(cfg + "/history?setting=pool"); r.status != 200 || !strings.Contains(string(r.body), `"retreat":true`) {
		t.Fatalf("history: %d %s", r.status, r.body)
	}
	// A secret is only a reference.
	otto.do("PUT", cfg+"/settings/db.password", `{"type":"secret","reason":"x"}`)
	if r := otto.do("PUT", cfg+"/values/db.password", `{"environment":"dev","value":"hunter2","reason":"x"}`); r.status != 400 {
		t.Fatalf("a secret value: %d %s", r.status, r.body)
	}
	// Import is planned unless it is applied.
	if r := otto.do("POST", cfg+"/import", `{"environment":"dev","format":"env","text":"A=1\nSECRET_TOKEN=abc\n"}`); r.status != 200 || !strings.Contains(string(r.body), `"planned"`) || strings.Contains(string(r.body), "abc") {
		t.Fatalf("import: %d %s", r.status, r.body)
	}

	// Keys: made by an operator, shown once, listed without the secret.
	code, key := func() (int, string) {
		r := otto.do("POST", cfg+"/keys", `{"environment":"dev","name":"cart pods"}`)
		var k struct{ Key string }
		r.json(t, &k)
		return r.status, k.Key
	}()
	if code != 201 || !strings.HasPrefix(key, "lwc_") {
		t.Fatalf("%d %q", code, key)
	}
	if r := otto.get(cfg + "/keys"); strings.Contains(string(r.body), key) || strings.Contains(string(r.body), "secret_hash") {
		t.Fatalf("the key list shows a secret: %s", r.body)
	}
	_, prodKey := func() (int, string) {
		r := otto.do("POST", cfg+"/keys", `{"environment":"production"}`)
		var k struct{ Key string }
		r.json(t, &k)
		return r.status, k.Key
	}()

	// OFREP: the live setting is a value flag; a static one is not served.
	st, _, body := sdkCall(t, "POST", u+"/ofrep/v1/evaluate/flags/config.rate", key, `{"context":{"targetingKey":"pod-1"}}`)
	var ev openFeatureEval
	_ = json.Unmarshal([]byte(body), &ev)
	if st != 200 || ev.Value != 5.0 || ev.Reason == "" || ev.Key != "config.rate" {
		t.Fatalf("OFREP single: %d %s", st, body)
	}
	if st, _, body := sdkCall(t, "POST", u+"/ofrep/v1/evaluate/flags/config.pool", key, `{}`); st != 404 || !strings.Contains(body, "FLAG_NOT_FOUND") {
		t.Fatalf("a static setting over OFREP: %d %s", st, body)
	}
	if st, _, body := sdkCall(t, "POST", u+"/ofrep/v1/evaluate/flags/config.rate", key, `{"context":{"targetingKey":7}}`); st != 400 || !strings.Contains(body, "INVALID_CONTEXT") {
		t.Fatalf("a bad context: %d %s", st, body)
	}
	if st, _, body := sdkCall(t, "POST", u+"/ofrep/v1/evaluate/flags/config.rate", key, `{not json`); st != 400 || !strings.Contains(body, "PARSE_ERROR") {
		t.Fatalf("a bad body: %d %s", st, body)
	}
	st, hdr, body := sdkCall(t, "POST", u+"/ofrep/v1/evaluate/flags", key, `{"context":{"targetingKey":"pod-1"}}`)
	etag := hdr.Get("ETag")
	if st != 200 || etag == "" || !strings.Contains(body, `"config.rate"`) {
		t.Fatalf("OFREP bulk: %d %s %s", st, etag, body)
	}
	if st, _, _ := sdkCall(t, "POST", u+"/ofrep/v1/evaluate/flags", key, `{"context":{"targetingKey":"pod-1"}}`, "If-None-Match", etag); st != 304 {
		t.Fatalf("If-None-Match: %d", st)
	}
	// A key reads only its own environment, and nothing else works as a key.
	if _, _, body := sdkCall(t, "POST", u+"/ofrep/v1/evaluate/flags", prodKey, `{}`); strings.Contains(body, "config.rate") {
		t.Fatalf("a production key saw a dev value (production has none): %s", body)
	}
	for _, k := range []string{"", "lwc_", "lwc_000000000000_x", key + "x", "token"} {
		if st, _, _ := sdkCall(t, "POST", u+"/ofrep/v1/evaluate/flags", k, `{}`); st != 401 {
			t.Errorf("key %q: %d", k, st)
		}
	}
	// A server key is a secret: a request from a web page is refused and no CORS header is given. A client key is
	// for a page, sees no setting, and is answered with the page's origin.
	if st, hdr, _ := sdkCall(t, "POST", u+"/ofrep/v1/evaluate/flags", key, `{}`, "Origin", "https://evil.example"); st != 403 || hdr.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("a server key was used from a page: %d %q", st, hdr.Get("Access-Control-Allow-Origin"))
	}
	var ck struct{ Key string }
	if r := otto.do("POST", cfg+"/keys", `{"environment":"dev","name":"web","kind":"client"}`); r.status != 201 {
		t.Fatalf("%d %s", r.status, r.body)
	} else {
		r.json(t, &ck)
	}
	if !strings.HasPrefix(ck.Key, "lwp_") {
		t.Fatalf("client key %q", ck.Key)
	}
	st, hdr, body = sdkCall(t, "POST", u+"/ofrep/v1/evaluate/flags", ck.Key, `{}`, "Origin", "https://shop.example.com")
	if st != 200 || hdr.Get("Access-Control-Allow-Origin") != "https://shop.example.com" || strings.Contains(body, "config.") {
		t.Fatalf("a client key from a page: %d %q %s", st, hdr.Get("Access-Control-Allow-Origin"), body)
	}
	if st, _, _ := sdkCall(t, "POST", u+"/ofrep/v1/evaluate/flags/config.rate", ck.Key, `{}`); st != 404 {
		t.Fatalf("a client key read a setting: %d", st)
	}
	if st, _, _ := sdkCall(t, "GET", u+"/flagd/v1/flags", ck.Key, ""); st != 200 {
		t.Fatalf("%d", st)
	}
	// flagd reads the same flags as definitions.
	st, hdr, body = sdkCall(t, "GET", u+"/flagd/v1/flags", key, "")
	if st != 200 || !strings.Contains(body, `"config.rate"`) || !strings.Contains(body, "flagd.dev/schema") || hdr.Get("ETag") == "" {
		t.Fatalf("flagd: %d %s", st, body)
	}
	if st, _, _ := sdkCall(t, "GET", u+"/flagd/v1/flags", key, "", "If-None-Match", hdr.Get("ETag")); st != 304 {
		t.Fatalf("flagd If-None-Match: %d", st)
	}
	// The application's key revoked stops at once.
	var listed struct{ Keys []struct{ ID string } }
	otto.get(cfg+"/keys?environment=dev").json(t, &listed)
	if r := otto.do("DELETE", cfg+"/keys/"+listed.Keys[0].ID, ""); r.status != 200 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	if st, _, _ := sdkCall(t, "POST", u+"/ofrep/v1/evaluate/flags", key, `{}`); st != 401 {
		t.Fatalf("a revoked key: %d", st)
	}
	// What a key cannot do: change anything.
	if st, _, _ := sdkCall(t, "PUT", cfg+"/values/rate", prodKey, `{"value":1}`); st == http.StatusOK {
		t.Fatalf("a key changed a value")
	}
}

type openFeatureEval struct {
	Key    string
	Value  any
	Reason string
}

func TestDeliveryAndDriftOverHTTP(t *testing.T) {
	e := setupAuth(t, envOpts{})
	otto := e.signIn(t, "otto")
	u := e.srv.URL
	cfg := u + "/api/v1/projects/pay-api/applications/cart/config"
	otto.do("PUT", cfg+"/settings/level", `{"type":"string","reason":"x"}`)
	otto.do("PUT", cfg+"/values/level", `{"environment":"dev","value":"info","reason":"x"}`)
	// Delivery needs a known environment and a valid spec.
	if r := otto.do("PUT", cfg+"/delivery", `{"environment":"dev","spec":{"runtime":"kubernetes"}}`); r.status != 400 {
		t.Fatalf("a delivery with no namespace: %d %s", r.status, r.body)
	}
	if r := otto.do("PUT", cfg+"/delivery", `{"environment":"dev","spec":{"runtime":"kubernetes","kubernetes":{"namespace":"cart","reload":"restart","workload_name":"cart"}}}`); r.status != 200 || !strings.Contains(string(r.body), `"channel":"runner"`) {
		t.Fatalf("%d %s", r.status, r.body)
	}
	if r := otto.do("PUT", cfg+"/delivery", `{"environment":"dev","zone":"vm","spec":{"runtime":"vm","host":{"path":"/etc/cart/app.env"}}}`); r.status != 200 || !strings.Contains(string(r.body), `"channel":"manual"`) {
		t.Fatalf("%d %s", r.status, r.body)
	}
	if r := otto.get(cfg + "/render?environment=dev&zone=vm&format=env"); r.status != 200 || !strings.Contains(string(r.body), `LEVEL=info`) || !strings.Contains(string(r.body), "systemctl") {
		t.Fatalf("render: %d %s", r.status, r.body)
	}
	if r := otto.get(cfg + "/delivery"); r.status != 200 || !strings.Contains(string(r.body), `"behind":true`) {
		t.Fatalf("a delivery no runner made yet is behind: %d %s", r.status, r.body)
	}
}
