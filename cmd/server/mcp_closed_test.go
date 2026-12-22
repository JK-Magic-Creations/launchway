package main

import (
	"net/http"
	"slices"
	"testing"

	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// A server that is told so serves no tools endpoint: a token that may do everything over the plain API is told there is no such route.
func TestAClosedToolsEndpointIsNoRoute(t *testing.T) {
	const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	for want, extra := range map[int][]string{http.StatusOK: nil, http.StatusNotFound: {"-mcp-closed"}} {
		w := gitTokenWorldWired(t, publicGitURL, wiring{}, extra...)
		w.repository(t, "payments", gitmodule.Private)
		if status, body, _ := w.sendAs(t, withToken(w.owner.Text), "POST", "/mcp", list, ""); status != want {
			t.Errorf("the tools with %v: %d %v", extra, status, body)
		}
		if status, body, _ := w.sendAs(t, withToken(w.owner.Text), "GET", "/git/repositories/payments", "", ""); status != http.StatusOK {
			t.Errorf("the plain API with %v: %d %v", extra, status, body)
		}
	}
}

// The chart closes the tools endpoint of every server it runs, the Git role's too, when its value says so, and of none otherwise.
func TestChartClosesTheToolsEndpoint(t *testing.T) {
	seen := map[bool]int{}
	eachPod(t, func(r chartRender, o chartObject) []string {
		if c := o.component(); c != "git" && c != "server" {
			return nil
		}
		closed := r.name == "full" // its values close it
		seen[closed]++
		if slices.Contains(o.pod.Containers[0].Args, "-mcp-closed") != closed {
			return []string{o.label() + ": whether the tools endpoint is closed is not what the values say"}
		}
		return nil
	})
	if seen[true] < 2 || seen[false] == 0 {
		t.Fatalf("the renders: %v", seen)
	}
}
