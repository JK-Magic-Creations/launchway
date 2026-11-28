package giteafake

import (
	"regexp"
	"strconv"

	"github.com/jk-magic-creations/launchway/internal/forge/hookfake"
)

var reHook = regexp.MustCompile(`^/api/v1/repos/acme/app/hooks(?:/(\d+)(/tests)?)?$`)

func hookJSON(h *hookfake.Hook) map[string]any {
	id, _ := strconv.Atoi(h.ID)
	return map[string]any{"id": id, "type": "gitea", "active": h.Active, "events": h.Events,
		"config": map[string]any{"url": h.URL, "content_type": "json"}}
}

// hookRoute is the repository webhook API: list, create, edit, test, delete.
func (h *Host) hookRoute(m, path string, in map[string]any) (int, any, string, bool) {
	sm := reHook.FindStringSubmatch(path)
	if sm == nil {
		return 0, nil, "", false
	}
	if h.Hooks.Refuse != 0 {
		return h.Hooks.Refuse, map[string]any{"message": "token does not have at least one of required scope(s)"}, "", true
	}
	id, test := sm[1], sm[2] != ""
	cfg, _ := in["config"].(map[string]any)
	switch {
	case id == "" && m == "GET":
		out := []any{}
		for _, x := range h.Hooks.Snapshot() {
			x := x
			out = append(out, hookJSON(&x))
		}
		return 200, out, "", true
	case id == "" && m == "POST":
		url, _ := cfg["url"].(string)
		secret, _ := cfg["secret"].(string)
		if in["type"] != "gitea" || url == "" || secret == "" || cfg["content_type"] != "json" {
			return 0, nil, "a hook needs type gitea, config.url, config.secret and content_type json", true
		}
		return 201, hookJSON(h.Hooks.Add(url, secret, hookfake.Strings(in["events"]))), "", true
	case id != "" && test && m == "POST":
		if !h.Hooks.Ping(id) {
			return 404, map[string]any{"message": "not found"}, "", true
		}
		return 204, nil, "", true
	case id != "" && !test && m == "PATCH":
		x := h.Hooks.Find(id)
		if x == nil {
			return 404, map[string]any{"message": "not found"}, "", true
		}
		if u, _ := cfg["url"].(string); u != "" {
			x.URL = u
		}
		if s, _ := cfg["secret"].(string); s != "" {
			x.Secret = s
		}
		x.Events = hookfake.Strings(in["events"])
		return 200, hookJSON(x), "", true
	case id != "" && !test && m == "DELETE":
		if !h.Hooks.Remove(id) {
			return 404, map[string]any{"message": "not found"}, "", true
		}
		return 204, nil, "", true
	}
	return 0, nil, "", false
}
