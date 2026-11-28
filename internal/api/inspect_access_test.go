package api

// Rows of the permission table for the routes that look into a delivery
// (inspect.go): the tree and manifests are for viewers, logs and controls
// for operators; the runner routes open to the runner token only.

func init() {
	for k, v := range map[string]matrixRow{
		"GET /api/v1/runs/{id}/deployments/{dep}/inspect":             {"GET", "/api/v1/runs/{pay}/deployments/dep_x/inspect", "", [6]int{401, 404, 404, 404, 404, 404}},
		"GET /api/v1/runs/{id}/deployments/{dep}/inspect/manifest":    {"GET", "/api/v1/runs/{pay}/deployments/dep_x/inspect/manifest?object=ConfigMap/a/b", "", [6]int{401, 404, 404, 404, 404, 404}},
		"GET /api/v1/runs/{id}/deployments/{dep}/inspect/logs":        {"GET", "/api/v1/runs/{pay}/deployments/dep_x/inspect/logs?pod=p", "", [6]int{401, 404, 403, 404, 404, 404}},
		"GET /api/v1/runs/{id}/deployments/{dep}/inspect/logs/stream": {"GET", "/api/v1/runs/{pay}/deployments/dep_x/inspect/logs/stream?pod=p", "", [6]int{401, 404, 403, 404, 404, 404}},
		"POST /api/v1/runs/{id}/deployments/{dep}/inspect/control":    {"POST", "/api/v1/runs/{pay}/deployments/dep_x/inspect/control", `{"action":"restart","object":"Rollout/a/b","reason":"x"}`, [6]int{401, 404, 403, 404, 404, 404}},
		"POST /api/runner/v1/deploy/inspect":                          {"POST", "/api/runner/v1/deploy/inspect", "{}", [6]int{401, 401, 401, 401, 401, 401}},
		"POST /api/runner/v1/deploy/inspect-chunk":                    {"POST", "/api/runner/v1/deploy/inspect-chunk", "{}", [6]int{401, 401, 401, 401, 401, 401}},
		"POST /api/runner/v1/deploy/inspect-done":                     {"POST", "/api/runner/v1/deploy/inspect-done", "{}", [6]int{401, 401, 401, 401, 401, 401}},
		// Access to running workloads: events and describe for operators (or a grant of access.view),
		// sessions for operators with a grant (none in this run); the session's own routes belong to
		// whoever opened it; the recording to administrators; the browser address to its signature.
		"GET /api/v1/runs/{id}/deployments/{dep}/inspect/events":   {"GET", "/api/v1/runs/{pay}/deployments/dep_x/inspect/events?pod=p", "", [6]int{401, 404, 403, 404, 404, 404}},
		"GET /api/v1/runs/{id}/deployments/{dep}/inspect/describe": {"GET", "/api/v1/runs/{pay}/deployments/dep_x/inspect/describe?pod=p", "", [6]int{401, 404, 403, 404, 404, 404}},
		"GET /api/v1/runs/{id}/deployments/{dep}/access":           {"GET", "/api/v1/runs/{pay}/deployments/dep_x/access", "", [6]int{401, 404, 404, 404, 404, 404}},
		"POST /api/v1/runs/{id}/deployments/{dep}/access/sessions": {"POST", "/api/v1/runs/{pay}/deployments/dep_x/access/sessions", `{"kind":"exec","pod":"p"}`, [6]int{401, 404, 403, 404, 404, 404}},
		"GET /api/v1/access/grants":                                {"GET", "/api/v1/access/grants", "", [6]int{401, 403, 403, 403, 403, 200}},
		"GET /api/v1/access/sessions":                              {"GET", "/api/v1/access/sessions", "", [6]int{401, 200, 200, 200, 200, 200}},
		"GET /api/v1/access/sessions/{sid}/stream":                 {"GET", "/api/v1/access/sessions/ins_x/stream", "", [6]int{401, 404, 404, 404, 404, 404}},
		"POST /api/v1/access/sessions/{sid}/input":                 {"POST", "/api/v1/access/sessions/ins_x/input", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
		"DELETE /api/v1/access/sessions/{sid}":                     {"DELETE", "/api/v1/access/sessions/ins_x", "", [6]int{401, 404, 404, 404, 404, 404}},
		"GET /api/v1/access/sessions/{sid}/recording":              {"GET", "/api/v1/access/sessions/ins_x/recording", "", [6]int{401, 403, 403, 403, 403, 404}},
		"POST /api/runner/v1/deploy/access-input":                  {"POST", "/api/runner/v1/deploy/access-input", "{}", [6]int{401, 401, 401, 401, 401, 401}},
		"GET /access/f/open/{token}":                               {"GET", "/access/f/open/bad.zz.bad", "", [6]int{404, 404, 404, 404, 404, 404}},
		"GET /access/f/start/{token}":                              {"GET", "/access/f/start/bad.zz.bad", "", [6]int{404, 404, 404, 404, 404, 404}},
		"GET /access/f/s/{sid}/{path...}":                          {"GET", "/access/f/s/ins_x/x", "", [6]int{403, 403, 403, 403, 403, 403}},
		"HEAD /access/f/s/{sid}/{path...}":                         {"HEAD", "/access/f/s/ins_x/x", "", [6]int{403, 403, 403, 403, 403, 403}},
		"POST /access/f/s/{sid}/{path...}":                         {"POST", "/access/f/s/ins_x/x", "{}", [6]int{403, 403, 403, 403, 403, 403}},
		"PUT /access/f/s/{sid}/{path...}":                          {"PUT", "/access/f/s/ins_x/x", "{}", [6]int{403, 403, 403, 403, 403, 403}},
		"PATCH /access/f/s/{sid}/{path...}":                        {"PATCH", "/access/f/s/ins_x/x", "{}", [6]int{403, 403, 403, 403, 403, 403}},
		"DELETE /access/f/s/{sid}/{path...}":                       {"DELETE", "/access/f/s/ins_x/x", "", [6]int{403, 403, 403, 403, 403, 403}},
		"OPTIONS /access/f/s/{sid}/{path...}":                      {"OPTIONS", "/access/f/s/ins_x/x", "", [6]int{403, 403, 403, 403, 403, 403}},
	} {
		permissionTable[k] = v
	}
}

// Rows of the MCP permission table for the delivery tools. The matrix run
// has no deployment dep_x: not found after the permission check, and a
// viewer is refused the logs.
func init() {
	for k, v := range map[string]mcpRow{
		"get_delivery":          {map[string]any{"run_id": "{pay}", "deployment": "dep_x"}, false, [5]string{mNotFound, mNotFound, mNotFound, mNotFound, mNotFound}},
		"get_delivery_manifest": {map[string]any{"run_id": "{pay}", "deployment": "dep_x", "object": "ConfigMap/a/b"}, false, [5]string{mNotFound, mNotFound, mNotFound, mNotFound, mNotFound}},
		"get_delivery_logs":     {map[string]any{"run_id": "{pay}", "deployment": "dep_x", "pod": "p"}, false, [5]string{mNotFound, mRefused, mNotFound, mNotFound, mNotFound}},
		"get_delivery_events":   {map[string]any{"run_id": "{pay}", "deployment": "dep_x", "pod": "p"}, false, [5]string{mNotFound, mRefused, mNotFound, mNotFound, mNotFound}},
		"describe_pod":          {map[string]any{"run_id": "{pay}", "deployment": "dep_x", "pod": "p"}, false, [5]string{mNotFound, mRefused, mNotFound, mNotFound, mNotFound}},
		"control_delivery": {map[string]any{"run_id": "{pay}", "deployment": "dep_x", "action": "restart", "object": "Rollout/a/b", "reason": "x", "confirm": true}, false,
			[5]string{mUnlisted, mUnlisted, mNotFound, mNotFound, mNotFound}},
	} {
		mcpPermissionTable[k] = v
	}
}
