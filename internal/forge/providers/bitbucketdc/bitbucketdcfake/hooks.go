package bitbucketdcfake

import (
	"regexp"
	"strconv"

	"github.com/jk-magic-creations/launchway/internal/forge/hookfake"
)

func hookJSON(h *hookfake.Hook) map[string]any {
	id, _ := strconv.Atoi(h.ID)
	return map[string]any{"id": id, "name": "Launchway", "url": h.URL, "active": h.Active, "events": h.Events, "configuration": map[string]any{}}
}

// hookRoute is the repository webhook API: list, create, update, delete. The
// host has no test delivery.
func (h *Host) hookRoute(m, path string, in map[string]any) (int, any, string, bool) {
	re := regexp.MustCompile(`^/rest/api/latest/projects/` + regexp.QuoteMeta(h.Key) + `/repos/` + regexp.QuoteMeta(h.Slug) + `/webhooks(?:/(\d+))?$`)
	sm := re.FindStringSubmatch(path)
	if sm == nil {
		return 0, nil, "", false
	}
	if h.Hooks.Refuse != 0 {
		return h.Hooks.Refuse, map[string]any{"errors": []any{map[string]any{"message": "You are not permitted to access this resource"}}}, "", true
	}
	id := sm[1]
	cfg, _ := in["configuration"].(map[string]any)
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
		secret, _ := cfg["secret"].(string)
		if url == "" || secret == "" || in["name"] == "" {
			return 0, nil, "a webhook needs name, url and configuration.secret", true
		}
		return 201, hookJSON(h.Hooks.Add(url, secret, hookfake.Strings(in["events"]))), "", true
	case id != "" && m == "PUT":
		x := h.Hooks.Find(id)
		if x == nil {
			return 404, map[string]any{"errors": []any{map[string]any{"message": "no such webhook"}}}, "", true
		}
		if u, _ := in["url"].(string); u != "" {
			x.URL = u
		}
		if s, _ := cfg["secret"].(string); s != "" {
			x.Secret = s
		}
		x.Events = hookfake.Strings(in["events"])
		return 200, hookJSON(x), "", true
	case id != "" && m == "DELETE":
		if !h.Hooks.Remove(id) {
			return 404, map[string]any{"errors": []any{map[string]any{"message": "no such webhook"}}}, "", true
		}
		return 204, nil, "", true
	}
	return 0, nil, "", false
}
