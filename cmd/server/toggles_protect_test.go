package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/trail"
)

// The toggles of acme on the real server with the real rights: a maintainer and a developer in browsers of their own, the token of
// each, a token of the maintainer's that holds a delegation of everything, and, unless the world is bare, a production environment.
type protectWorld struct {
	*gitTokenWorld
	maintainer, developer *teammate
	delegated             string
	base                  string // of the toggles of the Project, below the Organization
	project               string
}

func startProtect(t *testing.T) *protectWorld {
	t.Helper()
	w := startBare(t)
	w.environment(t, "production", "production")
	return w
}

// environment has the Owner make an environment of the tier.
func (w *protectWorld) environment(t *testing.T, name, tier string) {
	t.Helper()
	w.session.stepUp(t, w.r)
	status, body := w.r.browse(w.session.cookies, "POST", "/v1/organizations/acme/delivery/environments", map[string]any{"name": name, "tier": tier}, "Idempotency-Key", uuid.NewString())
	if status != http.StatusCreated {
		t.Fatalf("the environment %s: %d %s", name, status, body)
	}
}

// startBare is the world with no environment.
func startBare(t *testing.T) *protectWorld {
	t.Helper()
	w := &protectWorld{gitTokenWorld: newGitTokenWorld(t)}
	w.maintainer = w.joins(t, "Morgan Example", access.RoleMaintainer)
	w.developer = w.joins(t, "Devon Example", "developer")

	w.maintainer.stepUp(t, w.r)
	status, body := w.r.browse(w.maintainer.cookies, "POST", "/v1/organizations/acme/tokens", map[string]any{"name": "agent", "role": access.RoleMaintainer})
	var made access.CreatedToken
	if err := json.Unmarshal(body, &made); status != http.StatusCreated || err != nil {
		t.Fatalf("a token to delegate to: %d %s", status, body)
	}
	status, body = w.r.browse(w.maintainer.cookies, "POST", "/v1/organizations/acme/delegations", map[string]any{"token_id": made.ID, "everything": true, "anywhere": true,
		"secrets": []map[string]any{{"store": "local", "key": "app/deploy"}}})
	if status != http.StatusCreated {
		t.Fatalf("the delegation: %d %s", status, body)
	}
	w.delegated = made.Token

	_, projects, _ := w.sendAs(t, w.maintainer.signs, "GET", "/projects", "", "")
	items, ok := projects["items"].([]any)
	if !ok || len(items) == 0 {
		t.Fatalf("no Project: %v", projects)
	}
	w.project = text(obj(items[0])["id"])
	w.base = "/toggles/projects/" + w.project + "/toggles"
	return w
}

// ask sends a request of the API as the caller, holds it to the status and answers the body and the ETag.
func (w *protectWorld) ask(t *testing.T, want int, what string, as func(*http.Request), method, path, body, etag string) (map[string]any, string) {
	t.Helper()
	status, out, tag := w.sendAs(t, as, method, path, body, etag)
	if status != want {
		t.Errorf("%s: %d %v, want %d", what, status, out, want)
	}
	return out, tag
}

func (w *protectWorld) read(t *testing.T, key string) (map[string]any, string) {
	t.Helper()
	return w.ask(t, 200, "read "+key, w.maintainer.signs, "GET", w.base+"/"+key, "", "")
}

// tool calls a tool with the token and answers whether it was done, and what was said.
func (w *protectWorld) tool(t *testing.T, token, name, args string) (done bool, said string) {
	t.Helper()
	_, body, _ := w.sendAs(t, withToken(token), "POST", "/mcp", fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, name, args), "")
	result := obj(body["result"])
	return result != nil && !is(result["isError"], true), fmt.Sprint(body)
}

// The refusal the protected route gives a token.
const tokenRefused = "This operation needs a signed-in person: an API token cannot call it."

// refusedToAll holds that a change is refused to the developer in their browser (no toggles.protect), to the tokens of a developer
// and of a maintainer, to a delegated token and, when tool is named, to the maintainer's token through the tools.
func (w *protectWorld) refusedToAll(t *testing.T, what, method, path, body, etag, tool, args string) {
	t.Helper()
	got, _ := w.ask(t, 403, what+" by a developer's session", w.developer.signs, method, path, body, etag)
	if got["code"] != "forbidden" || !strings.Contains(text(got["detail"]), "toggles.protect") {
		t.Errorf("%s by a developer's session: %v", what, got)
	}
	for who, token := range map[string]string{"a developer's token": w.developer.token, "a maintainer's token": w.maintainer.token, "a delegated token": w.delegated} {
		got, _ = w.ask(t, 403, what+" by "+who, withToken(token), method, path, body, etag)
		if got["code"] != "sign_in_required" || !strings.HasPrefix(text(got["detail"]), tokenRefused) {
			t.Errorf("%s by %s: %v", what, who, got)
		}
	}
	if tool == "" {
		return
	}
	if done, said := w.tool(t, w.maintainer.token, tool, args); done || !strings.Contains(said, tokenRefused) {
		t.Errorf("%s by a tool: done %v: %s", what, done, said)
	}
}

func (w *protectWorld) createArgs(body string) string {
	return fmt.Sprintf(`{"project":%q,"idempotency_key":%q,"body":%s}`, w.project, uuid.NewString(), body)
}

func (w *protectWorld) archiveArgs(key, etag string) string {
	return fmt.Sprintf(`{"project":%q,"toggle":%q,"if_match":%q,"idempotency_key":%q,"body":{}}`, w.project, key, etag, uuid.NewString())
}

// protectedEntries holds that the ledger's entries of the kind about the key say, in the order they were made, whether each was a
// protected change.
func (w *protectWorld) protectedEntries(t *testing.T, kind, key string, want ...string) {
	t.Helper()
	entries := w.auditEntries(t, kind, len(want))
	slices.SortStableFunc(entries, func(a, b trail.Entry) int { return a.Time.Compare(b.Time) })
	var got []string
	for _, e := range entries {
		facts := map[string]string{}
		for _, f := range e.Facts {
			facts[f.Name] = f.Value
		}
		if facts["key"] == key {
			got = append(got, facts["protected"])
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("the ledger's %s of %s: protected %v, want %v", kind, key, got, want)
	}
}

// A kill switch that serves true at rest changes what production answers the moment it is made.
func TestMakingAToggleThatServesOnAtRestIsAProtectedChange(t *testing.T) {
	w := startProtect(t)
	const body = `{"key":"new-kill","type":"boolean","kind":"kill","safe_value":true}`
	w.refusedToAll(t, "making a kill switch that serves true", "POST", w.base, body, "", "toggles_create_toggle", w.createArgs(body))
	w.ask(t, 404, "no toggle was made", w.maintainer.signs, "GET", w.base+"/new-kill", "", "")
	w.maintainer.stepUp(t, w.r)
	w.ask(t, 201, "by a maintainer with a passkey", w.maintainer.signs, "POST", w.base, body, "")
	w.protectedEntries(t, "toggles.toggle_created", "new-kill", "true")
}

// A toggle that is off in production by a stored state answers the application's own default once it is archived.
func TestArchivingAToggleIsAProtectedChange(t *testing.T) {
	w := startProtect(t)
	w.ask(t, 201, "make it", withToken(w.developer.token), "POST", w.base, `{"key":"off-in-prod","type":"boolean"}`, "")
	path := w.base + "/off-in-prod/environments/production"
	_, tag := w.ask(t, 200, "read its state", w.maintainer.signs, "GET", path, "", "")
	w.maintainer.stepUp(t, w.r)
	w.ask(t, 200, "store it as off in production", w.maintainer.signs, "PUT", path+"/protected", `{"on":false,"off_value":false,"fallthrough":{"value":true}}`, tag)

	_, tag = w.read(t, "off-in-prod")
	w.refusedToAll(t, "archiving", "POST", w.base+"/off-in-prod/archive", "{}", tag, "toggles_archive_toggle", w.archiveArgs("off-in-prod", tag))
	if kept, _ := w.read(t, "off-in-prod"); is(kept["archived"], true) {
		t.Errorf("it was archived: %v", kept)
	}
	w.maintainer.stepUp(t, w.r)
	w.ask(t, 200, "by a maintainer with a passkey", w.maintainer.signs, "POST", w.base+"/off-in-prod/archive", "{}", tag)
	w.protectedEntries(t, "toggles.toggle_archived", "off-in-prod", "true")
}

// The swap: a toggle is archived, removed and its key made again as a kill switch that serves true. Each step is a protected change,
// and a key that was removed is not made again by the ordinary way, whatever the new toggle serves.
func TestAKeyCannotBeSwappedWithoutTheProtectedStep(t *testing.T) {
	w := startProtect(t)
	const plain = `{"key":"new-payments","type":"boolean"}`
	w.ask(t, 201, "make it", withToken(w.developer.token), "POST", w.base, plain, "")
	_, tag := w.read(t, "new-payments")
	w.refusedToAll(t, "archiving", "POST", w.base+"/new-payments/archive", "{}", tag, "toggles_archive_toggle", w.archiveArgs("new-payments", tag))
	w.maintainer.stepUp(t, w.r)
	_, tag = w.ask(t, 200, "archive it", w.maintainer.signs, "POST", w.base+"/new-payments/archive", "{}", tag)

	if status, body := w.r.browse(w.developer.cookies, "DELETE", "/v1/organizations/acme"+w.base+"/new-payments", nil, "If-Match", tag); status != 403 || !strings.Contains(string(body), "toggles.protect") {
		t.Errorf("removal by a developer's session: %d %s", status, body)
	}
	for who, token := range map[string]string{"a developer's token": w.developer.token, "a maintainer's token": w.maintainer.token, "a delegated token": w.delegated} {
		if got, _ := w.ask(t, 403, "removal by "+who, withToken(token), "DELETE", w.base+"/new-payments", "", tag); got["code"] != "sign_in_required" {
			t.Errorf("removal by %s: %v", who, got)
		}
	}
	if done, said := w.tool(t, w.maintainer.token, "toggles_remove_toggle", `{"confirm":"toggles_remove_toggle"}`); done || !strings.Contains(said, "There is no such tool.") {
		t.Errorf("removal by a tool: %v %s", done, said)
	}
	w.maintainer.stepUp(t, w.r)
	if status, body := w.r.browse(w.maintainer.cookies, "DELETE", "/v1/organizations/acme"+w.base+"/new-payments", nil, "If-Match", tag); status != 204 {
		t.Fatalf("removal by a maintainer: %d %s", status, body)
	}
	w.protectedEntries(t, "toggles.toggle_removed", "new-payments", "true")

	for _, body := range []string{plain, `{"key":"new-payments","type":"boolean","kind":"kill","safe_value":true}`} {
		w.refusedToAll(t, "making the removed key again", "POST", w.base, body, "", "toggles_create_toggle", w.createArgs(body))
	}
	w.ask(t, 404, "the key is still free", w.maintainer.signs, "GET", w.base+"/new-payments", "", "")
	w.maintainer.stepUp(t, w.r)
	w.ask(t, 201, "by a maintainer with a passkey", w.maintainer.signs, "POST", w.base, plain, "")
	w.protectedEntries(t, "toggles.toggle_created", "new-payments", "false", "true")
}

// What cannot change production stays as easy as it was, for a token and for a tool: an ordinary toggle, its description, its state in
// an environment that is not production-like, and the archiving of a kill switch, which answers its safe value archived as at rest.
func TestAnOrdinaryToggleChangeStaysOpenToATokenAndATool(t *testing.T) {
	w := startProtect(t)
	w.environment(t, "dev", "dev")
	dev := withToken(w.developer.token)
	_, tag := w.ask(t, 201, "a release toggle", dev, "POST", w.base, `{"key":"checkout","type":"boolean"}`, "")
	w.ask(t, 200, "its description", dev, "PATCH", w.base+"/checkout", `{"description":"The checkout."}`, tag)
	_, tag = w.ask(t, 200, "its state in dev", dev, "GET", w.base+"/checkout/environments/dev", "", "")
	w.ask(t, 200, "on in dev", dev, "PUT", w.base+"/checkout/environments/dev", `{"on":true,"off_value":false,"fallthrough":{"value":true}}`, tag)
	_, tag = w.ask(t, 201, "a kill switch that serves false", dev, "POST", w.base, `{"key":"stop-mail","type":"boolean","kind":"kill","safe_value":false}`, "")
	w.ask(t, 200, "archive the kill switch", dev, "POST", w.base+"/stop-mail/archive", "{}", tag)
	w.ask(t, 201, "another kill switch", dev, "POST", w.base, `{"key":"stop-sms","type":"boolean","kind":"kill","safe_value":false}`, "")
	_, tag = w.read(t, "stop-sms")
	if done, said := w.tool(t, w.developer.token, "toggles_create_toggle", w.createArgs(`{"key":"search","type":"boolean"}`)); !done {
		t.Errorf("a tool makes a toggle: %s", said)
	}
	if done, said := w.tool(t, w.developer.token, "toggles_archive_toggle", w.archiveArgs("stop-sms", tag)); !done {
		t.Errorf("a tool archives a kill switch: %s", said)
	}
	w.protectedEntries(t, "toggles.toggle_created", "checkout", "false")
	w.protectedEntries(t, "toggles.toggle_archived", "stop-mail", "false")
}

// removed takes the toggle away as the caller and holds the answer to 204, which has no body.
func (w *protectWorld) removed(t *testing.T, as func(*http.Request), key, etag string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodDelete, w.gitTokenWorld.base+"/v1/organizations/acme"+w.base+"/"+key, nil)
	if err != nil {
		t.Fatal(err)
	}
	as(req)
	req.Header.Set("If-Match", etag)
	res, err := w.client.Do(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	body, rerr := io.ReadAll(res.Body)
	if cerr := res.Body.Close(); rerr != nil || cerr != nil || res.StatusCode != http.StatusNoContent {
		t.Errorf("remove %s: %d %s %v %v", key, res.StatusCode, body, rerr, cerr)
	}
}

// With no production-like environment there is nothing to protect: a developer's token and tool archive and make a removed key again,
// and a developer in a browser removes, as before, whatever environments there are of other tiers and whether an archived one was
// production. Removing takes a signed-in person, as it did.
func TestWithNoProductionEveryChangeOfAToggleStaysOpen(t *testing.T) {
	w := startBare(t)
	w.environment(t, "dev", "dev")
	w.environment(t, "staging", "staging")
	w.environment(t, "old-prod", "production")
	_, old := w.ask(t, 200, "read the old production", w.session.signs, "GET", "/delivery/environments/old-prod", "", "")
	w.session.stepUp(t, w.r)
	w.ask(t, 200, "archive it", w.session.signs, "POST", "/delivery/environments/old-prod/archive", "{}", old)

	dev := withToken(w.developer.token)
	_, tag := w.ask(t, 201, "a release toggle", dev, "POST", w.base, `{"key":"checkout","type":"boolean"}`, "")
	_, tag = w.ask(t, 200, "a token archives it", dev, "POST", w.base+"/checkout/archive", "{}", tag)
	w.removed(t, w.developer.signs, "checkout", tag)
	w.ask(t, 201, "a token makes the removed key again, serving true", dev, "POST", w.base, `{"key":"checkout","type":"boolean","kind":"kill","safe_value":true}`, "")

	_, tag = w.ask(t, 201, "another", dev, "POST", w.base, `{"key":"search","type":"boolean"}`, "")
	if done, said := w.tool(t, w.developer.token, "toggles_archive_toggle", w.archiveArgs("search", tag)); !done {
		t.Errorf("a tool archives: %s", said)
	}
	_, tag = w.read(t, "search")
	w.removed(t, w.developer.signs, "search", tag)
	if done, said := w.tool(t, w.developer.token, "toggles_create_toggle", w.createArgs(`{"key":"search","type":"boolean","kind":"kill","safe_value":true}`)); !done {
		t.Errorf("a tool makes it again: %s", said)
	}
	w.protectedEntries(t, "toggles.toggle_archived", "checkout", "false")
	w.protectedEntries(t, "toggles.toggle_removed", "checkout", "false")
	w.protectedEntries(t, "toggles.toggle_created", "search", "false", "false")

	// A production-like environment made afterwards, of the Organization's own tier too, protects what is done from then on.
	w.session.stepUp(t, w.r)
	if status, body := w.r.browse(w.session.cookies, "POST", "/v1/organizations/acme/delivery/tiers", map[string]any{"key": "live-eu", "label": "Live EU", "production_like": true}, "Idempotency-Key", uuid.NewString()); status != http.StatusCreated {
		t.Fatalf("the tier: %d %s", status, body)
	}
	w.environment(t, "eu", "live-eu")
	const body = `{"key":"late","type":"boolean","kind":"kill","safe_value":true}`
	w.refusedToAll(t, "making a kill switch that serves true once there is production", "POST", w.base, body, "", "toggles_create_toggle", w.createArgs(body))
}

// The command line does these like any other change while there is no production; with one, what it prints says who can make the
// change and where. Removing has no command.
func TestTheCommandLineSaysWhoMakesAProtectedToggleChange(t *testing.T) {
	w := startBare(t)
	c := runCLI{t: t, config: t.TempDir(), cache: t.TempDir()}
	if code, _, errOut := c.run(w.maintainer.token+"\n", "auth", "login", "--server", w.gitTokenWorld.base, "--org", "acme", "--token-stdin"); code != 0 {
		t.Fatalf("login: %d %s", code, errOut)
	}
	cli := func(want int, args ...string) string {
		t.Helper()
		code, _, errOut := c.run("{}", append([]string{"toggles"}, args...)...)
		if code != want {
			t.Errorf("%v: %d %s, want %d", args, code, errOut, want)
		}
		return errOut
	}
	create := func(key string) {
		t.Helper()
		cli(0, "create-toggle", w.project, "--key", key, "--type", "boolean")
	}
	archive := func(want int, key string) string {
		t.Helper()
		return cli(want, "archive-toggle", w.project, key, "--if-match", "*", "--yes", "--body", "-")
	}
	create("one")
	create("two")
	archive(0, "one")

	w.environment(t, "production", "production")
	said := archive(1, "two")
	for _, part := range []string{"code=sign_in_required", "maintainer or an owner", "toggles.protect", "browser", "passkey", "no token, command or tool"} {
		if !strings.Contains(said, part) {
			t.Errorf("the refusal does not say %q: %s", part, said)
		}
	}
	create("three") // An ordinary toggle is made as before.
}
