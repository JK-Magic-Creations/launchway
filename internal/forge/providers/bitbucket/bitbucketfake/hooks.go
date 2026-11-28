package bitbucketfake

import (
	"regexp"

	"github.com/jk-magic-creations/launchway/internal/forge/hookfake"
)

var reHook = regexp.MustCompile(`^/2\.0/repositories/acme/app/hooks(?:/([^/]+))?$`)

func hookJSON(h *hookfake.Hook) map[string]any {
	return map[string]any{"type": "webhook_subscription", "uuid": h.ID, "url": h.URL, "active": h.Active, "events": h.Events, "description": "Launchway"}
}

// hookRoute is the repository webhook API: list, create, update, delete. The
// host has no test delivery.
func (h *Host) hookRoute(m, path string, in map[string]any) (int, any, string, bool) {
	sm := reHook.FindStringSubmatch(path)
	if sm == nil {
		return 0, nil, "", false
	}
	if h.Hooks.Refuse != 0 {
		return h.Hooks.Refuse, map[string]any{"type": "error", "error": map[string]any{"message": "Your credentials lack one or more required privilege scopes."}}, "", true
	}
	id := sm[1]
	switch {
	case id == "" && m == "GET":
		vals := []any{}
		for _, x := range h.Hooks.Snapshot() {
			x := x
			vals = append(vals, hookJSON(&x))
		}
		return 200, wrap(vals...), "", true
	case id == "" && m == "POST":
		url, _ := in["url"].(string)
		secret, _ := in["secret"].(string)
		if url == "" || secret == "" || in["active"] != true {
			return 0, nil, "a hook needs url, secret and active", true
		}
		x := h.Hooks.Add(url, secret, hookfake.Strings(in["events"]))
		x.ID = "{" + x.ID + "}"
		return 201, hookJSON(x), "", true
	case id != "" && m == "PUT":
		x := h.Hooks.Find(unbrace(id))
		if x == nil {
			x = h.Hooks.Find(id)
		}
		if x == nil {
			return 404, map[string]any{"type": "error", "error": map[string]any{"message": "no such hook"}}, "", true
		}
		if u, _ := in["url"].(string); u != "" {
			x.URL = u
		}
		if s, _ := in["secret"].(string); s != "" {
			x.Secret = s
		}
		x.Events = hookfake.Strings(in["events"])
		return 200, hookJSON(x), "", true
	case id != "" && m == "DELETE":
		if !h.Hooks.Remove(id) && !h.Hooks.Remove(unbrace(id)) {
			return 404, map[string]any{"type": "error", "error": map[string]any{"message": "no such hook"}}, "", true
		}
		return 204, nil, "", true
	}
	return 0, nil, "", false
}

func unbrace(s string) string {
	if len(s) > 2 && s[0] == '{' && s[len(s)-1] == '}' {
		return s[1 : len(s)-1]
	}
	return s
}
