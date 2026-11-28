package azuredevopsfake

import (
	"net/http"
	"strconv"
	"strings"
)

// Sub is one service hook subscription the fake holds.
type Sub struct {
	ID, EventType, URL, Password string
}

// Subs returns a copy of the subscriptions, for a test to read.
func (h *Host) Subs() []Sub {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]Sub(nil), h.subs...)
}

// RefuseHooks makes every subscription call answer 403.
func (h *Host) RefuseHooks() { h.mu.Lock(); h.refuseHooks = true; h.mu.Unlock() }

func subJSON(s Sub) map[string]any {
	return map[string]any{"id": s.ID, "eventType": s.EventType, "publisherId": "tfs", "consumerId": "webHooks",
		"publisherInputs": map[string]any{"projectId": "99999999-2222-3333-4444-555555555555", "repository": repoID},
		"consumerInputs":  map[string]any{"url": s.URL}}
}

// routeHooks is the service hooks subscription API: list, create, delete.
func (h *Host) routeHooks(c *call, rest string) (result, bool) {
	tail, found := strings.CutPrefix(rest, "/_apis/hooks/subscriptions")
	if !found {
		return result{}, false
	}
	if h.refuseHooks {
		return result{code: 403, out: map[string]any{"message": "TF401027: you need the Service Hooks permission"}}, true
	}
	m := c.r.Method
	switch {
	case tail == "" && m == http.MethodGet:
		vals := []any{}
		for _, s := range h.subs {
			vals = append(vals, subJSON(s))
		}
		return result{code: 200, out: list(vals...)}, true
	case tail == "" && m == http.MethodPost:
		ci, _ := c.in["consumerInputs"].(map[string]any)
		pi, _ := c.in["publisherInputs"].(map[string]any)
		url, _ := ci["url"].(string)
		pw, _ := ci["basicAuthPassword"].(string)
		et, _ := c.in["eventType"].(string)
		if url == "" || pw == "" || et == "" || pi["repository"] != repoID || c.in["consumerId"] != "webHooks" || c.in["consumerActionId"] != "httpRequest" {
			return bad("a subscription needs eventType, the web hooks consumer, a url, a basic auth password and the repository"), true
		}
		h.nextSub++
		s := Sub{ID: "sub-" + strconv.Itoa(h.nextSub), EventType: et, URL: url, Password: pw}
		h.subs = append(h.subs, s)
		return result{code: 200, out: subJSON(s)}, true
	case strings.HasPrefix(tail, "/") && m == http.MethodDelete:
		id := unesc(tail[1:])
		for i, s := range h.subs {
			if s.ID == id {
				h.subs = append(h.subs[:i], h.subs[i+1:]...)
				return result{code: 204}, true
			}
		}
		return result{code: 404, out: map[string]any{"message": "no such subscription"}}, true
	}
	return result{}, false
}
