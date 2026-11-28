package githubfake

import (
	"regexp"
	"strconv"

	"github.com/jk-magic-creations/launchway/internal/forge/hookfake"
)

var reHook = regexp.MustCompile(`^/api/v3/repos/acme/app/hooks(?:/(\d+)(/pings)?)?$`)

func hookJSON(h *hookfake.Hook) map[string]any {
	id, _ := strconv.Atoi(h.ID)
	return map[string]any{"id": id, "type": "Repository", "name": "web", "active": h.Active, "events": h.Events,
		"config": map[string]any{"url": h.URL, "content_type": "json", "insecure_ssl": "0", "secret": "********"}}
}

// hookRoute is the repository webhook API: list, create, update, test, remove.
func (h *Host) hookRoute(m, path string, in map[string]any) (int, any, bool) {
	sm := reHook.FindStringSubmatch(path)
	if sm == nil {
		return 0, nil, false
	}
	if h.Hooks.Refuse != 0 {
		return h.Hooks.Refuse, map[string]any{"message": "Resource not accessible by personal access token"}, true
	}
	id, ping := sm[1], sm[2] != ""
	switch {
	case id == "" && m == "GET":
		out := []any{}
		for _, x := range h.Hooks.Snapshot() {
			x := x
			out = append(out, hookJSON(&x))
		}
		return 200, out, true
	case id == "" && m == "POST":
		cfg, _ := in["config"].(map[string]any)
		url, _ := cfg["url"].(string)
		secret, _ := cfg["secret"].(string)
		if in["name"] != "web" || url == "" || secret == "" || cfg["content_type"] != "json" {
			return h.bad("a hook needs name web, config.url, config.secret and content_type json")
		}
		x := h.Hooks.Add(url, secret, hookfake.Strings(in["events"]))
		return 201, hookJSON(x), true
	case id != "" && ping && m == "POST":
		if !h.Hooks.Ping(id) {
			return 404, map[string]any{"message": "Not Found"}, true
		}
		return 204, nil, true
	case id != "" && !ping && m == "PATCH":
		x := h.Hooks.Find(id)
		if x == nil {
			return 404, map[string]any{"message": "Not Found"}, true
		}
		cfg, _ := in["config"].(map[string]any)
		if u, _ := cfg["url"].(string); u != "" {
			x.URL = u
		}
		if s, _ := cfg["secret"].(string); s != "" {
			x.Secret = s
		}
		x.Events = hookfake.Strings(in["events"])
		return 200, hookJSON(x), true
	case id != "" && !ping && m == "DELETE":
		if !h.Hooks.Remove(id) {
			return 404, map[string]any{"message": "Not Found"}, true
		}
		return 204, nil, true
	}
	return 0, nil, false
}
