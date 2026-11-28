package gitlabfake

import (
	"regexp"
	"strconv"

	"github.com/jk-magic-creations/launchway/internal/forge/hookfake"
)

var reHook = regexp.MustCompile(`^/api/v4/projects/acme%2Fapp/hooks(?:/(\d+)(/test/[a-z_]+)?)?$`)

func hookJSON(h *hookfake.Hook) map[string]any {
	id, _ := strconv.Atoi(h.ID)
	out := map[string]any{"id": id, "url": h.URL, "project_id": 7, "enable_ssl_verification": true}
	for _, e := range h.Events {
		out[e] = true
	}
	return out
}

// hookEventsOf reads the booleans of a hook body as event names.
func hookEventsOf(in map[string]any) []string {
	var evs []string
	for _, k := range []string{"push_events", "tag_push_events", "merge_requests_events", "note_events", "releases_events"} {
		if v, _ := in[k].(bool); v {
			evs = append(evs, k)
		}
	}
	return evs
}

// hookRoute is the project webhook API: list, add, edit, test, delete.
func (h *Host) hookRoute(m, esc string, in map[string]any) (int, any, string, bool) {
	sm := reHook.FindStringSubmatch(esc)
	if sm == nil {
		return 0, nil, "", false
	}
	if h.Hooks.Refuse != 0 {
		return h.Hooks.Refuse, map[string]any{"message": "403 Forbidden"}, "", true
	}
	id, test := sm[1], sm[2] != ""
	switch {
	case id == "" && m == "GET":
		out := []any{}
		for _, x := range h.Hooks.Snapshot() {
			x := x
			out = append(out, hookJSON(&x))
		}
		return 200, out, "", true
	case id == "" && m == "POST":
		url, _ := in["url"].(string)
		token, _ := in["token"].(string)
		if url == "" || token == "" {
			return 0, nil, "a hook needs url and token", true
		}
		return 201, hookJSON(h.Hooks.Add(url, token, hookEventsOf(in))), "", true
	case id != "" && test && m == "POST":
		if !h.Hooks.Ping(id) {
			return 404, map[string]any{"message": "404 Not Found"}, "", true
		}
		return 201, map[string]any{"message": "201 Created"}, "", true
	case id != "" && !test && m == "PUT":
		x := h.Hooks.Find(id)
		if x == nil {
			return 404, map[string]any{"message": "404 Not Found"}, "", true
		}
		if u, _ := in["url"].(string); u != "" {
			x.URL = u
		}
		if t, _ := in["token"].(string); t != "" {
			x.Secret = t
		}
		x.Events = hookEventsOf(in)
		return 200, hookJSON(x), "", true
	case id != "" && !test && m == "DELETE":
		if !h.Hooks.Remove(id) {
			return 404, map[string]any{"message": "404 Not Found"}, "", true
		}
		return 204, nil, "", true
	}
	return 0, nil, "", false
}
