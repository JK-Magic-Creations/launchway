package api

// Rows of the permission table for the routes of run inputs, schedules,
// webhooks and token administration. They are added here, beside the
// table in access_test.go, rather than in it.

func init() {
	for k, v := range map[string]matrixRow{
		"GET /api/v1/projects/{name}/inputs":           {"GET", "/api/v1/projects/pay-api/inputs?ref=main", "", [6]int{401, 404, 200, 200, 404, 200}},
		"POST /api/v1/projects/{name}/inputs/resolve":  {"POST", "/api/v1/projects/pay-api/inputs/resolve", "{}", [6]int{401, 404, 200, 200, 404, 200}},
		"POST /api/v1/projects/{name}/inputs/validate": {"POST", "/api/v1/projects/pay-api/inputs/validate", "{}", [6]int{401, 404, 200, 200, 404, 200}},
		"GET /api/v1/projects/{name}/inputs/schema":    {"GET", "/api/v1/projects/pay-api/inputs/schema?ref=main", "", [6]int{401, 404, 200, 200, 404, 200}},
		// The step of {pay} is an approval, not an input step: 404 for the resolve, 409 for an answer, after the check.
		"POST /api/v1/runs/{id}/steps/{step}/inputs/resolve": {"POST", "/api/v1/runs/{pay}/steps/gate/inputs/resolve", "{}", [6]int{401, 404, 404, 404, 404, 404}},
		"POST /api/v1/runs/{id}/steps/{step}/answer":         {"POST", "/api/v1/runs/{pay}/steps/gate/answer", `{"inputs":{}}`, [6]int{401, 404, 403, 409, 404, 409}},
		"GET /api/v1/tokens/limits":                          {"GET", "/api/v1/tokens/limits", "", [6]int{401, 200, 200, 200, 200, 200}},
		"GET /api/v1/admin/tokens":                           {"GET", "/api/v1/admin/tokens", "", [6]int{401, 403, 403, 403, 403, 200}},
		// No such token: 404 after the permission check.
		"DELETE /api/v1/admin/tokens/{id}":      {"DELETE", "/api/v1/admin/tokens/tok_nope", "", [6]int{401, 403, 403, 403, 403, 404}},
		"GET /api/v1/projects/{name}/schedules": {"GET", "/api/v1/projects/pay-api/schedules", "", [6]int{401, 404, 200, 200, 404, 200}},
		// Webhooks answer the same to everyone who cannot prove themselves,
		// signed in or not: pay-api takes none.
		"POST /api/v1/projects/{name}/git-hook":           {"POST", "/api/v1/projects/pay-api/git-hook", "{}", [6]int{404, 404, 404, 404, 404, 404}},
		"POST /api/v1/projects/{name}/webhooks/{trigger}": {"POST", "/api/v1/projects/pay-api/webhooks/deploy", "{}", [6]int{404, 404, 404, 404, 404, 404}},
		// An unknown event source is 404 to everyone, nothing revealed.
		"POST /api/v1/projects/{name}/sources/{source}": {"POST", "/api/v1/projects/pay-api/sources/x", "{}", [6]int{404, 404, 404, 404, 404, 404}},
	} {
		permissionTable[k] = v
	}
	publicRoutes = append(publicRoutes, "POST /api/v1/projects/{name}/git-hook", "POST /api/v1/projects/{name}/webhooks/{trigger}", "POST /api/v1/projects/{name}/sources/{source}")
}
