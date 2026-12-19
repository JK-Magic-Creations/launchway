package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// The real server speaks the tools protocol for an Organization: the tools of its own contract are listed (a decision is none), a read
// runs through the door, a decision named as a tool is unknown, and a cookie, a batch and another Organization's endpoint are refused.
func TestTheServerServesToolsThroughTheDoor(t *testing.T) {
	r := start(t, wiring{authenticator: bearer{}, authorizer: allowAll{}})
	const endpoint = "/v1/organizations/acme/mcp"
	rpc := func(who, body string, headers ...string) (int, map[string]any) {
		t.Helper()
		status, text, _ := r.call("POST", endpoint, who, body, headers...)
		var out map[string]any
		if err := json.Unmarshal([]byte(text), &out); err != nil {
			t.Fatalf("%d %q", status, text)
		}
		return status, out
	}
	status, list := rpc(alice, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "MCP-Protocol-Version", "2025-06-18")
	var got []string
	tools, _ := list["result"].(map[string]any)["tools"].([]any)
	for _, x := range tools {
		got = append(got, x.(map[string]any)["name"].(string))
	}
	if status != 200 || !slices.Contains(got, "git_list_repositories") || len(got) < 20 {
		t.Fatalf("the tools: %d %v", status, got)
	}
	for _, decision := range []string{"git_update_repository", "git_create_repository", "create_organization", "mcp_call"} {
		if slices.Contains(got, decision) {
			t.Errorf("%s is a tool", decision)
		}
	}
	_, called := rpc(alice, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"git_list_repositories","arguments":{}}}`, "MCP-Protocol-Version", "2025-06-18")
	result, _ := called["result"].(map[string]any)
	structured, _ := result["structuredContent"].(map[string]any)
	if result["isError"] != false || structured["items"] == nil {
		t.Errorf("a read through the door: %v", called)
	}
	_, unknown := rpc(alice, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"git_update_repository","arguments":{}}}`)
	if e, _ := unknown["error"].(map[string]any); e == nil || !strings.Contains(e["message"].(string), "no such tool") {
		t.Errorf("a decision named as a tool: %v", unknown)
	}
	if status, _ = rpc(alice, `[{"jsonrpc":"2.0","id":1,"method":"ping"}]`); status != 200 {
		t.Errorf("a batch: %d", status)
	}
	if status, text, _ := r.call("POST", endpoint, alice, `{"jsonrpc":"2.0","id":1,"method":"ping"}`, "Cookie", "a=b"); status != 400 {
		t.Errorf("a cookie: %d %s", status, text)
	}
	if status, _, _ := r.call("POST", "/v1/organizations/nonesuch/mcp", alice, `{"jsonrpc":"2.0","id":1,"method":"ping"}`); status != 404 {
		t.Errorf("another Organization's endpoint: %d", status)
	}
	if status, _, _ := r.call("GET", endpoint, alice, ""); status != 405 {
		t.Errorf("a GET: %d", status)
	}
	r.stop()
	<-r.done
}
