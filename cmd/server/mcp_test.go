package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

const toolsEndpoint = "/v1/organizations/acme/mcp"

func obj(v any) map[string]any {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	return m
}

func text(v any) string {
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return s
}

// rpc sends one message to the endpoint of the running server as who, and reads the answer as JSON.
func (r *running) rpc(who, body string, headers ...string) (int, map[string]any) {
	r.t.Helper()
	status, answer, _ := r.call("POST", toolsEndpoint, who, body, headers...)
	var out map[string]any
	if err := json.Unmarshal([]byte(answer), &out); err != nil {
		r.t.Fatalf("%d %q", status, answer)
	}
	return status, out
}

// The real server speaks the tools protocol for an Organization: the tools of its own contract are listed (a decision is none), and a
// read runs through the door with a typed answer.
func TestTheServerListsAndRunsToolsThroughTheDoor(t *testing.T) {
	r := start(t, wiring{authenticator: bearer{}, authorizer: allowAll{}})
	status, list := r.rpc(alice, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "MCP-Protocol-Version", "2025-06-18")
	var got []string
	tools, ok := obj(list["result"])["tools"].([]any)
	if !ok {
		t.Fatalf("no tools in %v", list)
	}
	for _, x := range tools {
		got = append(got, text(obj(x)["name"]))
	}
	if status != 200 || !slices.Contains(got, "git_list_repositories") || len(got) < 20 {
		t.Fatalf("the tools: %d %v", status, got)
	}
	for _, none := range []string{"git_update_repository", "git_restore_repository", "create_organization", "mcp_call"} {
		if slices.Contains(got, none) {
			t.Errorf("%s is a tool", none)
		}
	}
	_, called := r.rpc(alice, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"git_list_repositories","arguments":{}}}`, "MCP-Protocol-Version", "2025-06-18")
	result := obj(called["result"])
	if is(result["isError"], true) || obj(result["structuredContent"])["items"] == nil {
		t.Errorf("a read through the door: %v", called)
	}
	_, unknown := r.rpc(alice, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"git_restore_repository","arguments":{}}}`)
	if !strings.Contains(text(obj(unknown["error"])["message"]), "no such tool") {
		t.Errorf("a decision named as a tool: %v", unknown)
	}
	r.stop()
	<-r.done
}

// The endpoint is bounded as the contract says: a cookie, another Organization and a GET are refused.
func TestTheToolsEndpointRefusesACookieAnotherOrganizationAndAGet(t *testing.T) {
	r := start(t, wiring{authenticator: bearer{}, authorizer: allowAll{}})
	const ping = `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	if status, answer, _ := r.call("POST", toolsEndpoint, alice, ping, "Cookie", "a=b"); status != 400 {
		t.Errorf("a cookie: %d %s", status, answer)
	}
	if status, _, _ := r.call("POST", "/v1/organizations/nonesuch/mcp", alice, ping); status != 404 {
		t.Errorf("another Organization's endpoint: %d", status)
	}
	if status, _, _ := r.call("GET", toolsEndpoint, alice, ""); status != 405 {
		t.Errorf("a GET: %d", status)
	}
	r.stop()
	<-r.done
}

// is reports that v is the boolean want, and not that it is absent or another thing.
func is(v any, want bool) bool {
	b, ok := v.(bool)
	return ok && b == want
}
