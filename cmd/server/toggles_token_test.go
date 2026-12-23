package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// A developer's token, over the API or through the tools, cannot swap the toggle behind a key for another: it may archive a kill switch,
// which answers its safe value as before (toggles_protect_test.go holds what else it may not), it may not remove it, so the key stays taken.
func TestATokenCannotRemoveAToggleAndMakeItsKeyAgain(t *testing.T) {
	w := newGitTokenWorld(t)
	developer := []string{"Authorization", "Bearer " + w.mint(t, w.acme, "developer").Text}
	call := func(want int, what, method, path, body string, headers ...string) (map[string]any, string) {
		t.Helper()
		status, text, header := w.r.call(method, path, "", body, append(append([]string{}, developer...), headers...)...)
		if status != want {
			t.Fatalf("%s: %d %s, want %d", what, status, text, want)
		}
		out := map[string]any{}
		if text != "" {
			if err := json.Unmarshal([]byte(text), &out); err != nil {
				t.Fatalf("%s: %v: %s", what, err, text)
			}
		}
		return out, header.Get("ETag")
	}
	projects, _ := call(200, "the Projects", "GET", "/v1/organizations/acme/projects", "")
	items, ok := projects["items"].([]any)
	if !ok || len(items) == 0 {
		t.Fatalf("no Project: %v", projects)
	}
	base := "/v1/organizations/acme/toggles/projects/" + text(obj(items[0])["id"]) + "/toggles"
	const made = `{"key":"new-payments","type":"boolean","kind":"kill","safe_value":false}`
	call(201, "make the toggle", "POST", base, made, "Idempotency-Key", "make-new-payments-1")
	_, tag := call(200, "read it", "GET", base+"/new-payments", "")
	call(200, "archive it", "POST", base+"/new-payments/archive", "{}", "If-Match", tag)
	_, tag = call(200, "read it archived", "GET", base+"/new-payments", "")

	refused, _ := call(403, "remove it", "DELETE", base+"/new-payments", "", "If-Match", tag)
	if refused["code"] != "sign_in_required" {
		t.Errorf("the removal by a token: %v", refused)
	}
	status, answer, _ := w.r.call("POST", "/v1/organizations/acme/mcp", "",
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"toggles_remove_toggle","arguments":{"confirm":"toggles_remove_toggle"}}}`, developer...)
	if status != 200 || !strings.Contains(answer, "There is no such tool.") {
		t.Errorf("the removal by a tool: %d %s", status, answer)
	}
	again, _ := call(409, "make the key again as a kill switch", "POST", base, `{"key":"new-payments","type":"boolean","kind":"kill","safe_value":true}`,
		"Idempotency-Key", "make-new-payments-2")
	if again["code"] != "already_exists" {
		t.Errorf("the key made again: %v", again)
	}
	if kept, _ := call(200, "the toggle is as it was", "GET", base+"/new-payments", ""); yes(kept["safe_value"]) || !yes(kept["archived"]) {
		t.Errorf("the toggle: %v", kept)
	}
}
