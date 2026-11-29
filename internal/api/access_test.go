package api

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
)

// The people in the permission matrix, in the order of each row's
// expectations: nobody signed in, then signed in with no binding, a viewer
// of pay-*, an operator of pay-*, an operator of web only (so pay-api is
// another team's project), and an admin.
var matrixPeople = []string{"", "nobody", "vic", "otto", "dana", "ada"}

// allowed means the permission check let the call through; what happened
// next (200, 201, 409...) is the handler's business.
const allowed = -1

type matrixRow struct {
	method, path, body string
	want               [6]int
}

// permissionTable has one row for every route. A route missing from it
// fails TestEveryRouteIsInThePermissionTable. {pay} is a run of pay-api.
var permissionTable = map[string]matrixRow{
	"GET /healthz":                               {"GET", "/healthz", "", [6]int{200, 200, 200, 200, 200, 200}},
	"GET /schema/pipeline.json":                  {"GET", "/schema/pipeline.json", "", [6]int{200, 200, 200, 200, 200, 200}},
	"GET /readyz":                                {"GET", "/readyz", "", [6]int{200, 200, 200, 200, 200, 200}},
	"POST /api/runner/v1/lease":                  {"POST", "/api/runner/v1/lease", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/start":                  {"POST", "/api/runner/v1/start", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/heartbeat":              {"POST", "/api/runner/v1/heartbeat", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/logs":                   {"POST", "/api/runner/v1/logs", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/finish":                 {"POST", "/api/runner/v1/finish", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/runs":                   {"POST", "/api/runner/v1/runs", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/warm":                   {"POST", "/api/runner/v1/warm", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/leave":                  {"POST", "/api/runner/v1/leave", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/deploy/lease":           {"POST", "/api/runner/v1/deploy/lease", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/deploy/watch":           {"POST", "/api/runner/v1/deploy/watch", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/deploy/observe":         {"POST", "/api/runner/v1/deploy/observe", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/deploy/commands":        {"POST", "/api/runner/v1/deploy/commands", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/deploy/command-done":    {"POST", "/api/runner/v1/deploy/command-done", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/deploy/verify/lease":    {"POST", "/api/runner/v1/deploy/verify/lease", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/deploy/pull-request":    {"POST", "/api/runner/v1/deploy/pull-request", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/deploy/verify/interval": {"POST", "/api/runner/v1/deploy/verify/interval", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"GET /api/v1/runs/{id}/verifications":        {"GET", "/api/v1/runs/{pay}/verifications", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/verifications":                  {"GET", "/api/v1/verifications", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/runs/{id}/steps/{step}/verify/controls": {"GET", "/api/v1/runs/{pay}/steps/x/verify/controls", "",
		[6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/runs/{id}/steps/{step}/verify/override": {"POST", "/api/v1/runs/{pay}/steps/x/verify/override", `{"outcome":"passed","reason":"checked by hand"}`,
		[6]int{401, 404, 403, 404, 404, 404}},
	"GET /api/v1/health-sources":                      {"GET", "/api/v1/health-sources", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/ai/models":                           {"GET", "/api/v1/ai/models", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/runs/{id}/steps/{step}/explanations": {"GET", "/api/v1/runs/{pay}/steps/x/explanations", "", [6]int{401, 404, 200, 200, 404, 200}},
	"POST /api/v1/runs/{id}/steps/{step}/explain": {"POST", "/api/v1/runs/{pay}/steps/x/explain", `{"model":"local"}`,
		[6]int{401, 404, 403, 409, 404, 409}},
	// Enrolment proves itself with a join token or a signed assertion in
	// the body: an empty body is refused by the handler.
	"POST /api/runner/v2/join":   {"POST", "/api/runner/v2/join", "{}", [6]int{400, 400, 400, 400, 400, 400}},
	"POST /api/runner/v2/token":  {"POST", "/api/runner/v2/token", "{}", [6]int{400, 400, 400, 400, 400, 400}},
	"POST /api/runner/v2/rotate": {"POST", "/api/runner/v2/rotate", "{}", [6]int{400, 400, 400, 400, 400, 400}},
	// Pools are seen by whoever sees runners. Managing runners needs the
	// role runner_admin names (admin by default) on every project.
	"GET /api/v1/runner-pools":       {"GET", "/api/v1/runner-pools", "", [6]int{401, 403, 200, 200, 200, 200}},
	"GET /api/v1/runner-join-tokens": {"GET", "/api/v1/runner-join-tokens", "", [6]int{401, 403, 403, 403, 403, 200}},
	"POST /api/v1/runner-join-tokens": {"POST", "/api/v1/runner-join-tokens", `{"pool":"default"}`,
		[6]int{401, 403, 403, 403, 403, 201}},
	"POST /api/v1/runner-join-tokens/{id}/revoke": {"POST", "/api/v1/runner-join-tokens/join_nope/revoke", "",
		[6]int{401, 403, 403, 403, 403, 404}},
	"POST /api/v1/runners/{id}/revoke": {"POST", "/api/v1/runners/rnr_nope/revoke", "{}", [6]int{401, 403, 403, 403, 403, 404}},
	"POST /api/v1/runners/{id}/rotate": {"POST", "/api/v1/runners/rnr_nope/rotate", "", [6]int{401, 403, 403, 403, 403, 404}},
	// Commands on a deployment: operators of the run's project (and of the
	// environment); the run has no such deployment, so the handler says 404.
	"GET /api/v1/runs/{id}/deployments/{dep}/controls":                 {"GET", "/api/v1/runs/{pay}/deployments/dep_x/controls", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/runs/{id}/deployments/{dep}/promote":                 {"POST", "/api/v1/runs/{pay}/deployments/dep_x/promote", "", [6]int{401, 404, 403, 404, 404, 404}},
	"POST /api/v1/runs/{id}/deployments/{dep}/promote-full":            {"POST", "/api/v1/runs/{pay}/deployments/dep_x/promote-full", "", [6]int{401, 404, 403, 404, 404, 404}},
	"POST /api/v1/runs/{id}/deployments/{dep}/abort":                   {"POST", "/api/v1/runs/{pay}/deployments/dep_x/abort", "", [6]int{401, 404, 403, 404, 404, 404}},
	"POST /api/v1/runs/{id}/deployments/{dep}/retry":                   {"POST", "/api/v1/runs/{pay}/deployments/dep_x/retry", "", [6]int{401, 404, 403, 404, 404, 404}},
	"POST /api/v1/runs/{id}/deployments/{dep}/commands/{cmd}/withdraw": {"POST", "/api/v1/runs/{pay}/deployments/dep_x/commands/cmd_x/withdraw", "", [6]int{401, 404, 403, 404, 404, 404}},
	// Rolling back after success: the plan and the request need the viewer and
	// the operator role of the project; pay-api has no environment prod here,
	// and {pay} is no rollback run, which the handlers say after the check.
	"GET /api/v1/projects/{name}/rollback":           {"GET", "/api/v1/projects/pay-api/rollback?environment=prod", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/projects/{name}/rollbacks":         {"POST", "/api/v1/projects/pay-api/rollbacks", `{"environment":"prod","reason":"x"}`, [6]int{401, 404, 403, 404, 404, 404}},
	"GET /api/v1/rollbacks/review":                   {"GET", "/api/v1/rollbacks/review", "", [6]int{401, 200, 200, 200, 200, 200}},
	"POST /api/v1/runs/{id}/review":                  {"POST", "/api/v1/runs/{pay}/review", `{"comment":"x"}`, [6]int{401, 404, 403, 409, 404, 409}},
	"GET /auth/login":                                {"GET", "/auth/login", "", [6]int{302, 302, 302, 302, 302, 302}},
	"GET /auth/callback":                             {"GET", "/auth/callback", "", [6]int{302, 302, 302, 302, 302, 302}},
	"POST /auth/logout":                              {"POST", "/auth/logout", "", [6]int{204, 204, 204, 204, 204, 204}},
	"GET /api/v1/info":                               {"GET", "/api/v1/info", "", [6]int{200, 200, 200, 200, 200, 200}},
	"GET /api/v1/me":                                 {"GET", "/api/v1/me", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/projects":                           {"GET", "/api/v1/projects", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/search":                             {"GET", "/api/v1/search?q=pay", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/repository-list":                    {"GET", "/api/v1/repository-list", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/home":                               {"GET", "/api/v1/home", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/findings/summary":                   {"GET", "/api/v1/findings/summary", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/runners/summary":                    {"GET", "/api/v1/runners/summary", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/attention":                          {"GET", "/api/v1/attention", "", [6]int{401, 200, 200, 200, 200, 200}},
	"POST /api/v1/attention/dismiss":                 {"POST", "/api/v1/attention/dismiss", `{"key":"failed:x"}`, [6]int{401, 200, 200, 200, 200, 200}},
	"POST /api/v1/attention/restore":                 {"POST", "/api/v1/attention/restore", `{"key":"failed:x"}`, [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/organize/{area}":                    {"GET", "/api/v1/organize/pipelines", "", [6]int{401, 200, 200, 200, 200, 200}},
	"POST /api/v1/organize/{area}/folders":           {"POST", "/api/v1/organize/pipelines/folders", `{"scope":"base","name":"x"}`, [6]int{401, 403, 403, 403, 403, 201}},
	"PATCH /api/v1/organize/folders/{id}":            {"PATCH", "/api/v1/organize/folders/none", `{"name":"y"}`, [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/organize/folders/{id}":           {"DELETE", "/api/v1/organize/folders/none", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/organize/{area}/move":              {"POST", "/api/v1/organize/pipelines/move", `{"item":"nothing","folder":""}`, [6]int{401, 404, 404, 404, 404, 404}},
	"PUT /api/v1/organize/{area}/labels":             {"PUT", "/api/v1/organize/pipelines/labels", `{"item":"nothing","labels":["a"]}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/layouts/{page}":                     {"GET", "/api/v1/layouts/home", "", [6]int{401, 200, 200, 200, 200, 200}},
	"PUT /api/v1/layouts/{page}":                     {"PUT", "/api/v1/layouts/home", `{"scope":"base","data":{}}`, [6]int{401, 403, 403, 403, 403, 200}},
	"DELETE /api/v1/layouts/{page}":                  {"DELETE", "/api/v1/layouts/home?scope=base", "", [6]int{401, 403, 403, 403, 403, 200}},
	"GET /api/v1/dashboard/widgets":                  {"GET", "/api/v1/dashboard/widgets", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/me/dashboard":                       {"GET", "/api/v1/me/dashboard", "", [6]int{401, 200, 200, 200, 200, 200}},
	"PUT /api/v1/me/dashboard":                       {"PUT", "/api/v1/me/dashboard", `{"widgets":[{"id":"needs","size":"m","scope":"mine"}]}`, [6]int{401, 200, 200, 200, 200, 200}},
	"DELETE /api/v1/me/dashboard":                    {"DELETE", "/api/v1/me/dashboard", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/dashboards/roles/{role}":            {"GET", "/api/v1/dashboards/roles/developer", "", [6]int{401, 403, 403, 403, 403, 200}},
	"PUT /api/v1/dashboards/roles/{role}":            {"PUT", "/api/v1/dashboards/roles/developer", `{"widgets":[{"id":"needs","size":"m","scope":"mine"}]}`, [6]int{401, 403, 403, 403, 403, 200}},
	"DELETE /api/v1/dashboards/roles/{role}":         {"DELETE", "/api/v1/dashboards/roles/developer", "", [6]int{401, 403, 403, 403, 403, 200}},
	"GET /api/v1/projects/{name}/dashboard":          {"GET", "/api/v1/projects/pay-api/dashboard", "", [6]int{401, 404, 200, 200, 404, 200}},
	"PUT /api/v1/projects/{name}/dashboard":          {"PUT", "/api/v1/projects/pay-api/dashboard", `{"layout":{"widgets":[{"id":"needs","size":"m"}]}}`, [6]int{401, 404, 403, 403, 404, 200}},
	"DELETE /api/v1/projects/{name}/dashboard":       {"DELETE", "/api/v1/projects/pay-api/dashboard", "", [6]int{401, 404, 403, 403, 404, 200}},
	"POST /api/v1/me/dashboard/shared":               {"POST", "/api/v1/me/dashboard/shared", `{"project":"pay-api","mode":"x"}`, [6]int{401, 400, 400, 400, 400, 400}},
	"DELETE /api/v1/me/dashboard/shared":             {"DELETE", "/api/v1/me/dashboard/shared", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/dashboard/custom-widgets":           {"GET", "/api/v1/dashboard/custom-widgets", "", [6]int{401, 200, 200, 200, 200, 200}},
	"POST /api/v1/dashboard/custom-widgets":          {"POST", "/api/v1/dashboard/custom-widgets", `{}`, [6]int{401, 400, 400, 400, 400, 400}},
	"PUT /api/v1/dashboard/custom-widgets/{id}":      {"PUT", "/api/v1/dashboard/custom-widgets/x-nothing", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/dashboard/custom-widgets/{id}":   {"DELETE", "/api/v1/dashboard/custom-widgets/x-nothing", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/dashboard/custom-widgets/{id}/data": {"GET", "/api/v1/dashboard/custom-widgets/x-nothing/data", "", [6]int{401, 404, 404, 404, 404, 404}},
	"PUT /api/v1/me/layouts/{page}":                  {"PUT", "/api/v1/me/layouts/home", `{}`, [6]int{401, 200, 200, 200, 200, 200}},
	"DELETE /api/v1/me/layouts/{page}":               {"DELETE", "/api/v1/me/layouts/home", "", [6]int{401, 200, 200, 200, 200, 200}},
	"DELETE /api/v1/me/layouts":                      {"DELETE", "/api/v1/me/layouts", "", [6]int{401, 200, 200, 200, 200, 200}},
	"POST /api/v1/me/favorites":                      {"POST", "/api/v1/me/favorites", `{"item":"project:nothing","on":true}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/layouts-export":                     {"GET", "/api/v1/layouts-export?scope=base", "", [6]int{401, 403, 403, 403, 403, 200}},
	"POST /api/v1/layouts-import":                    {"POST", "/api/v1/layouts-import?dry_run=1", `{"version":1,"scope":"base"}`, [6]int{401, 403, 403, 403, 403, 200}},
	"GET /api/v1/activity":                           {"GET", "/api/v1/activity", "", [6]int{401, 200, 200, 200, 200, 200}},
	"PUT /api/v1/activity":                           {"PUT", "/api/v1/activity", `{"kind":"page","obj":"/x","title":"X","href":"/x"}`, [6]int{401, 204, 204, 204, 204, 204}},
	"DELETE /api/v1/activity":                        {"DELETE", "/api/v1/activity", "", [6]int{401, 200, 200, 200, 200, 200}},
	"PUT /api/v1/activity/pause":                     {"PUT", "/api/v1/activity/pause", `{"paused":false}`, [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/pipelines":                          {"GET", "/api/v1/pipelines", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/runs/{id}/log-search":               {"GET", "/api/v1/runs/{pay}/log-search?q=x", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/launch-lines":                       {"GET", "/api/v1/launch-lines", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/settings/approvals":                 {"GET", "/api/v1/settings/approvals", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/projects/{name}":                    {"GET", "/api/v1/projects/pay-api", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/projects/{name}/refs":               {"GET", "/api/v1/projects/pay-api/refs", "", [6]int{401, 404, 200, 200, 404, 200}},
	"POST /api/v1/projects/{name}/runs": {"POST", "/api/v1/projects/pay-api/runs", `{"ref":"main"}`,
		[6]int{401, 404, 403, 201, 404, 201}},
	"GET /api/v1/projects/{name}/pipeline":  {"GET", "/api/v1/projects/pay-api/pipeline?ref=main", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/projects/{name}/pipelines": {"GET", "/api/v1/projects/pay-api/pipelines", "", [6]int{401, 404, 200, 200, 404, 200}},
	// An empty save is refused by the handler (no base commit), after the permission check.
	"POST /api/v1/projects/{name}/pipeline": {"POST", "/api/v1/projects/pay-api/pipeline", `{}`, [6]int{401, 404, 403, 400, 404, 400}},
	// Draft runs need the role drafts.allow names: operator by default.
	"POST /api/v1/projects/{name}/draft-runs": {"POST", "/api/v1/projects/pay-api/draft-runs", draftBody, [6]int{401, 404, 403, 201, 404, 201}},
	"GET /api/v1/runs":                        {"GET", "/api/v1/runs", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/runs/{id}":                   {"GET", "/api/v1/runs/{pay}", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/runs/{id}/events":            {"GET", "/api/v1/runs/{pay}/events", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/runs/{id}/pipeline-file":     {"GET", "/api/v1/runs/{pay}/pipeline-file", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/runs/{id}/steps/{step}/logs": {"GET", "/api/v1/runs/{pay}/steps/gate/logs", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/runs/{id}/tests":             {"GET", "/api/v1/runs/{pay}/tests", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/runs/{id}/tests/cases":       {"GET", "/api/v1/runs/{pay}/tests/cases", "", [6]int{401, 404, 200, 200, 404, 200}},
	// {pay} has no test results: 404 after the permission check too (see TestTestResultsFollowAccess).
	"GET /api/v1/runs/{id}/tests/cases/{case}": {"GET", "/api/v1/runs/{pay}/tests/cases/1", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/projects/{name}/tests":        {"GET", "/api/v1/projects/pay-api/tests", "", [6]int{401, 404, 200, 200, 404, 200}},
	// No test has run: 404 after the permission check too (see TestTestResultsFollowAccess).
	"GET /api/v1/projects/{name}/tests/history": {"GET", "/api/v1/projects/pay-api/tests/history?key=k", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/queue":                         {"GET", "/api/v1/queue", "", [6]int{401, 200, 200, 200, 200, 200}},
	// {evt} is the event that started {pay}: invisible to people who cannot read pay-api; replaying needs the operator role.
	"GET /api/v1/projects/{name}/event-sources":                      {"GET", "/api/v1/projects/pay-api/event-sources", "", [6]int{401, 404, 200, 200, 404, 200}},
	"POST /api/v1/projects/{name}/event-sources":                     {"POST", "/api/v1/projects/pay-api/event-sources", `{}`, [6]int{401, 404, 403, 409, 404, 409}},
	"POST /api/v1/projects/{name}/event-sources/{source}":            {"POST", "/api/v1/projects/pay-api/event-sources/x", `{}`, [6]int{401, 404, 403, 404, 404, 404}},
	"DELETE /api/v1/projects/{name}/event-sources/{source}":          {"DELETE", "/api/v1/projects/pay-api/event-sources/x", "", [6]int{401, 404, 403, 404, 404, 404}},
	"POST /api/v1/projects/{name}/event-sources/{source}/test":       {"POST", "/api/v1/projects/pay-api/event-sources/x/test", `{}`, [6]int{401, 404, 403, 404, 404, 404}},
	"GET /api/v1/projects/{name}/run-triggers":                       {"GET", "/api/v1/projects/pay-api/run-triggers", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/projects/{name}/run-triggers/graph":                 {"GET", "/api/v1/projects/pay-api/run-triggers/graph", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/projects/{name}/run-triggers":                      {"POST", "/api/v1/projects/pay-api/run-triggers", `{}`, [6]int{401, 404, 403, 400, 404, 400}},
	"POST /api/v1/projects/{name}/run-triggers/graph":                {"POST", "/api/v1/projects/pay-api/run-triggers/graph", `{}`, [6]int{401, 404, 403, 404, 404, 404}},
	"DELETE /api/v1/projects/{name}/run-triggers/{trigger}":          {"DELETE", "/api/v1/projects/pay-api/run-triggers/x", "", [6]int{401, 404, 403, 404, 404, 404}},
	"GET /api/v1/projects/{name}/run-trigger-allows":                 {"GET", "/api/v1/projects/pay-api/run-trigger-allows", "", [6]int{401, 404, 200, 200, 404, 200}},
	"POST /api/v1/projects/{name}/run-trigger-allows":                {"POST", "/api/v1/projects/pay-api/run-trigger-allows", `{"downstream_project":"nothing"}`, [6]int{401, 404, 403, 404, 404, 404}},
	"DELETE /api/v1/projects/{name}/run-trigger-allows/{downstream}": {"DELETE", "/api/v1/projects/pay-api/run-trigger-allows/web", "", [6]int{401, 404, 403, 404, 404, 404}},
	"GET /api/v1/events":              {"GET", "/api/v1/events", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/events/{id}":         {"GET", "/api/v1/events/{evt}", "", [6]int{401, 404, 200, 200, 404, 200}},
	"POST /api/v1/events/{id}/replay": {"POST", "/api/v1/events/{evt}/replay", `{}`, [6]int{401, 404, 403, allowed, 404, allowed}},
	"POST /api/v1/runs/{id}/queue":    {"POST", "/api/v1/runs/{pay}/queue", `{"action":"hold"}`, [6]int{401, 404, 403, allowed, 404, allowed}},
	"POST /api/v1/runs/{id}/trust":    {"POST", "/api/v1/runs/{pay}/trust", `{}`, [6]int{401, 404, 403, allowed, 404, allowed}},
	"POST /api/v1/runs/{id}/cancel":   {"POST", "/api/v1/runs/{pay}/cancel", "", [6]int{401, 404, 403, allowed, 404, allowed}},
	"POST /api/v1/runs/{id}/resume":   {"POST", "/api/v1/runs/{pay}/resume", "", [6]int{401, 404, 403, allowed, 404, allowed}},
	// {pay} is waiting for an approval, so it cannot be re-run yet: 409 after the permission check.
	"GET /api/v1/runs/{id}/rerun":                 {"GET", "/api/v1/runs/{pay}/rerun?from=gate", "", [6]int{401, 404, 409, 409, 404, 409}},
	"POST /api/v1/runs/{id}/rerun":                {"POST", "/api/v1/runs/{pay}/rerun", `{"from":"gate"}`, [6]int{401, 404, 403, allowed, 404, allowed}},
	"POST /api/v1/runs/{id}/steps/{step}/approve": {"POST", "/api/v1/runs/{pay}/steps/gate/approve", "", [6]int{401, 404, 403, allowed, 404, allowed}},
	"POST /api/v1/runs/{id}/steps/{step}/reject":  {"POST", "/api/v1/runs/{pay}/steps/gate/reject", "", [6]int{401, 404, 403, allowed, 404, allowed}},
	"GET /api/v1/approvals":                       {"GET", "/api/v1/approvals", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/notifications":                   {"GET", "/api/v1/notifications", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/runners":                         {"GET", "/api/v1/runners", "", [6]int{401, 403, 200, 200, 200, 200}},
	"GET /api/v1/artifact-store":                  {"GET", "/api/v1/artifact-store", "", [6]int{401, 403, 200, 200, 200, 200}},
	"GET /api/v1/environments":                    {"GET", "/api/v1/environments", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/deployments":                     {"GET", "/api/v1/deployments", "", [6]int{401, 200, 200, 200, 200, 200}},
	"POST /api/v1/validate":                       {"POST", "/api/v1/validate", "pipeline: x", [6]int{401, 403, 200, 200, 200, 200}},
	"POST /api/v1/import/pipeline":                {"POST", "/api/v1/import/pipeline", `{"files":[]}`, [6]int{401, 403, 200, 200, 200, 200}},
	"GET /api/v1/stream":                          {"GET", "/api/v1/stream", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/tokens":                          {"GET", "/api/v1/tokens", "", [6]int{401, 200, 200, 200, 200, 200}},
	"POST /api/v1/tokens":                         {"POST", "/api/v1/tokens", `{"name":"matrix"}`, [6]int{401, 201, 201, 201, 201, 201}},
	"DELETE /api/v1/tokens/{id}":                  {"DELETE", "/api/v1/tokens/tok_nope", "", [6]int{401, 404, 404, 404, 404, 404}},
	// The built-in registry's management routes. This server has no registry
	// (registry_e2e_test.go covers it on): what passes the permission check
	// gets 404 feature_off.
	"GET /api/v1/registry":                                 {"GET", "/api/v1/registry", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/registry/gc":                              {"GET", "/api/v1/registry/gc", "", [6]int{401, 403, 403, 403, 403, 404}},
	"POST /api/v1/registry/gc":                             {"POST", "/api/v1/registry/gc", `{"dry_run":true}`, [6]int{401, 403, 403, 403, 403, 404}},
	"GET /api/v1/registry/policy":                          {"GET", "/api/v1/registry/policy", "", [6]int{401, 403, 403, 403, 403, 404}},
	"PUT /api/v1/registry/policy":                          {"PUT", "/api/v1/registry/policy", `{}`, [6]int{401, 403, 403, 403, 403, 404}},
	"GET /api/v1/projects/{name}/registry":                 {"GET", "/api/v1/projects/pay-api/registry", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/projects/{name}/registry/images":          {"GET", "/api/v1/projects/pay-api/registry/images?repository=pay-api/x", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/projects/{name}/registry/image":           {"GET", "/api/v1/projects/pay-api/registry/image?repository=pay-api/x&reference=1", "", [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/projects/{name}/registry/image":        {"DELETE", "/api/v1/projects/pay-api/registry/image?repository=pay-api/x&reference=1", "", [6]int{401, 404, 403, 404, 404, 404}},
	"DELETE /api/v1/projects/{name}/registry/tag":          {"DELETE", "/api/v1/projects/pay-api/registry/tag?repository=pay-api/x&tag=1", "", [6]int{401, 404, 403, 404, 404, 404}},
	"GET /api/v1/projects/{name}/registry/policy":          {"GET", "/api/v1/projects/pay-api/registry/policy", "", [6]int{401, 404, 404, 404, 404, 404}},
	"PUT /api/v1/projects/{name}/registry/policy":          {"PUT", "/api/v1/projects/pay-api/registry/policy", `{}`, [6]int{401, 404, 403, 404, 404, 404}},
	"GET /api/v1/projects/{name}/registry/retention":       {"GET", "/api/v1/projects/pay-api/registry/retention", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/projects/{name}/registry/retention":      {"POST", "/api/v1/projects/pay-api/registry/retention", `{}`, [6]int{401, 404, 403, 404, 404, 404}},
	"GET /api/v1/service-accounts":                         {"GET", "/api/v1/service-accounts", "", [6]int{401, 403, 403, 403, 403, 200}},
	"POST /api/v1/service-accounts":                        {"POST", "/api/v1/service-accounts", `{"name":"matrix-svc"}`, [6]int{401, 403, 403, 403, 403, 201}},
	"PATCH /api/v1/service-accounts/{name}":                {"PATCH", "/api/v1/service-accounts/nobody", `{"disabled":true}`, [6]int{401, 403, 403, 403, 403, 404}},
	"DELETE /api/v1/service-accounts/{name}":               {"DELETE", "/api/v1/service-accounts/nobody", "", [6]int{401, 403, 403, 403, 403, 404}},
	"GET /api/v1/service-accounts/{name}/tokens":           {"GET", "/api/v1/service-accounts/nobody/tokens", "", [6]int{401, 403, 403, 403, 403, 404}},
	"POST /api/v1/service-accounts/{name}/tokens":          {"POST", "/api/v1/service-accounts/nobody/tokens", `{"name":"x"}`, [6]int{401, 403, 403, 403, 403, 404}},
	"GET /api/v1/repositories/{owner}/{name}/credentials":  {"GET", "/api/v1/repositories/acme/nope/credentials", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/credentials": {"POST", "/api/v1/repositories/acme/nope/credentials", `{"name":"x","access":"read"}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/archive":                                  {"GET", "/api/v1/archive", "", [6]int{401, 403, 200, 200, 200, 200}},
	"GET /api/v1/archive/{id}":                             {"GET", "/api/v1/archive/run_nope", "", [6]int{401, 403, 404, 404, 404, 404}},
	"GET /api/v1/archive/{id}/logs":                        {"GET", "/api/v1/archive/run_nope/logs?step=a", "", [6]int{401, 403, 404, 404, 404, 404}},
	"GET /api/v1/archive/{id}/bundle":                      {"GET", "/api/v1/archive/run_nope/bundle", "", [6]int{401, 403, 404, 404, 404, 404}},
	"PUT /api/v1/runs/{id}/keep":                           {"PUT", "/api/v1/runs/{pay}/keep", `{"kept":true}`, [6]int{401, 404, 403, allowed, 404, allowed}},
	"GET /api/v1/log-search":                               {"GET", "/api/v1/log-search?q=needle", "", [6]int{401, 403, 200, 200, 200, 200}},
	"GET /api/v1/history/preview":                          {"GET", "/api/v1/history/preview", "", [6]int{401, 403, 403, 403, 403, 200}},
	"GET /api/v1/history/policy":                           {"GET", "/api/v1/history/policy", "", [6]int{401, 403, 403, 403, 403, 200}},
	"PUT /api/v1/history/policy":                           {"PUT", "/api/v1/history/policy", `{}`, [6]int{401, 403, 403, 403, 403, 200}},
	"GET /api/v1/audit/export":                             {"GET", "/api/v1/audit/export", "", [6]int{401, 403, 403, 403, 403, 200}},
	"GET /api/v1/audit/verify":                             {"GET", "/api/v1/audit/verify", "", [6]int{401, 403, 403, 403, 403, 200}},
	"GET /api/v1/audit":                                    {"GET", "/api/v1/audit", "", [6]int{401, 403, 403, 403, 403, 200}},
	// Step resources: anyone signed in reads, an admin changes.
	"GET /api/v1/step-resources":                 {"GET", "/api/v1/step-resources", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/step-resources/limits":          {"GET", "/api/v1/step-resources/limits", "", [6]int{401, 200, 200, 200, 200, 200}},
	"PUT /api/v1/step-resources/limits":          {"PUT", "/api/v1/step-resources/limits", `{"memory_per_thread":"1Gi"}`, [6]int{401, 403, 403, 403, 403, 200}},
	"GET /api/v1/step-resources/defaults/{kind}": {"GET", "/api/v1/step-resources/defaults/step", "", [6]int{401, 200, 200, 200, 200, 200}},
	"PUT /api/v1/step-resources/defaults/{kind}": {"PUT", "/api/v1/step-resources/defaults/step", `{"cpu":"1","memory":"2Gi"}`, [6]int{401, 403, 403, 403, 403, 200}},
	// Git over SSH: keys, deploy keys and protected branches; with hosting off the answer is 404 feature_off (the SSH status is plain: off).
	"GET /api/v1/ssh": {"GET", "/api/v1/ssh", "", [6]int{401, 200, 200, 200, 200, 200}},
	// Notifications people receive: the person's own inbox and choices (feature off answers 404), the administrators' mail settings, and the public mute link.
	"GET /api/v1/inbox":               {"GET", "/api/v1/inbox", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/inbox/count":         {"GET", "/api/v1/inbox/count", "", [6]int{401, 404, 404, 404, 404, 404}},
	"PUT /api/v1/inbox/read":          {"PUT", "/api/v1/inbox/read", `{"ids":["x"]}`, [6]int{401, 404, 404, 404, 404, 404}},
	"PUT /api/v1/inbox/done":          {"PUT", "/api/v1/inbox/done", `{"ids":["x"]}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/notices/preferences": {"GET", "/api/v1/notices/preferences", "", [6]int{401, 404, 404, 404, 404, 404}},
	"PUT /api/v1/notices/preferences": {"PUT", "/api/v1/notices/preferences", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/mail":                {"GET", "/api/v1/mail", "", [6]int{401, 403, 403, 403, 403, 200}},
	"POST /api/v1/mail/test":          {"POST", "/api/v1/mail/test", `{}`, [6]int{401, 403, 403, 403, 403, 409}},
	"GET /notices/unsubscribe":        {"GET", "/notices/unsubscribe?token=x", "", [6]int{404, 404, 404, 404, 404, 404}},
	"POST /notices/unsubscribe":       {"POST", "/notices/unsubscribe?token=x", "", [6]int{404, 404, 404, 404, 404, 404}},
	// Verified commits: signing keys of the person, signatures of a repository's objects, the installation's key; feature off answers 404.
	"GET /api/v1/user/signing-keys":                                   {"GET", "/api/v1/user/signing-keys", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/user/signing-keys":                                  {"POST", "/api/v1/user/signing-keys", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/user/signing-keys/{id}":                           {"DELETE", "/api/v1/user/signing-keys/k", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/user/signing-keys/{id}/revoke":                      {"POST", "/api/v1/user/signing-keys/k/revoke", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/signatures":              {"GET", "/api/v1/repositories/o/x/signatures?shas=abcdef1", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/signing/installation-key":                            {"GET", "/api/v1/signing/installation-key", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /.well-known/launchway/signing-key.pub":                      {"GET", "/.well-known/launchway/signing-key.pub", "", [6]int{404, 404, 404, 404, 404, 404}},
	"GET /api/v1/user/ssh-keys":                                       {"GET", "/api/v1/user/ssh-keys", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/user/ssh-keys":                                      {"POST", "/api/v1/user/ssh-keys", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/user/ssh-keys/{id}":                               {"DELETE", "/api/v1/user/ssh-keys/k", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/deploy-keys":             {"GET", "/api/v1/repositories/o/x/deploy-keys", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/deploy-keys":            {"POST", "/api/v1/repositories/o/x/deploy-keys", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/repositories/{owner}/{name}/deploy-keys/{id}":     {"DELETE", "/api/v1/repositories/o/x/deploy-keys/k", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/commits":                 {"GET", "/api/v1/repositories/o/x/commits", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/files":                   {"GET", "/api/v1/repositories/o/x/files", "", [6]int{401, 404, 404, 404, 404, 404}},
	"PUT /api/v1/repositories/{owner}/{name}/files":                   {"PUT", "/api/v1/repositories/o/x/files", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/files":                  {"POST", "/api/v1/repositories/o/x/files", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/inspections":             {"GET", "/api/v1/repositories/o/x/inspections", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/inspections":            {"POST", "/api/v1/repositories/o/x/inspections", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/repositories/{owner}/{name}/files":                {"DELETE", "/api/v1/repositories/o/x/files", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/branches":                {"GET", "/api/v1/repositories/o/x/branches", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/branches":               {"POST", "/api/v1/repositories/o/x/branches", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/repositories/{owner}/{name}/branches":             {"DELETE", "/api/v1/repositories/o/x/branches?name=x", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/branches/delete-stale":  {"POST", "/api/v1/repositories/o/x/branches/delete-stale", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/branches/suggest":        {"GET", "/api/v1/repositories/o/x/branches/suggest?item=A-1", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/branches/from-item":     {"POST", "/api/v1/repositories/o/x/branches/from-item", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/branches/rename":        {"POST", "/api/v1/repositories/o/x/branches/rename", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/tags":                   {"POST", "/api/v1/repositories/o/x/tags", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/repositories/{owner}/{name}/tags":                 {"DELETE", "/api/v1/repositories/o/x/tags?name=x", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/activity":                {"GET", "/api/v1/repositories/o/x/activity", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/owners/{owner}/activity":                             {"GET", "/api/v1/owners/o/activity", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/languages":               {"GET", "/api/v1/repositories/o/x/languages", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/contributors":            {"GET", "/api/v1/repositories/o/x/contributors", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/tags":                    {"GET", "/api/v1/repositories/o/x/tags", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/commits/{sha}":           {"GET", "/api/v1/repositories/o/x/commits/abc", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/diff":                    {"GET", "/api/v1/repositories/o/x/diff?from=root&to=abc", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/diff/patch":              {"GET", "/api/v1/repositories/o/x/diff/patch?from=root&to=abc", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/blame":                   {"GET", "/api/v1/repositories/o/x/blame?path=a", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/search":                  {"GET", "/api/v1/repositories/o/x/search?q=a", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/raw":                     {"GET", "/api/v1/repositories/o/x/raw?path=a", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/archive/issues":          {"GET", "/api/v1/repositories/o/x/archive/issues", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/archive/issues":         {"POST", "/api/v1/repositories/o/x/archive/issues", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/archive/issues/{number}": {"GET", "/api/v1/repositories/o/x/archive/issues/1", "", [6]int{401, 404, 404, 404, 404, 404}},
	// Work tracking: reads and changes at pay-api follow the project's roles; an item, link, sprint or agent that does not exist is not found after the check.
	"GET /api/v1/work/items":                                    {"GET", "/api/v1/work/items?scope=project:pay-api", "", [6]int{401, 200, 200, 200, 200, 200}},
	"POST /api/v1/work/items":                                   {"POST", "/api/v1/work/items?scope=project:pay-api", `{"title":"x"}`, [6]int{401, 403, 403, -1, 403, -1}},
	"GET /api/v1/work/items/{ref}":                              {"GET", "/api/v1/work/items/PAY-1", "", [6]int{401, 404, 404, 404, 404, 404}},
	"PATCH /api/v1/work/items/{ref}":                            {"PATCH", "/api/v1/work/items/PAY-1", `{"title":"y"}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/work/items/{ref}/rank":                        {"POST", "/api/v1/work/items/PAY-1/rank", `{"where":"top"}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/work/items/{ref}/move":                        {"POST", "/api/v1/work/items/PAY-1/move", `{"state":"done"}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/work/items/{ref}/take-over":                   {"POST", "/api/v1/work/items/PAY-1/take-over", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/work/items/{ref}/history":                      {"GET", "/api/v1/work/items/PAY-1/history", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/work/items/{ref}/comments":                     {"GET", "/api/v1/work/items/PAY-1/comments", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/work/items/{ref}/comments":                    {"POST", "/api/v1/work/items/PAY-1/comments", `{"body":"x"}`, [6]int{401, 404, 404, 404, 404, 404}},
	"PATCH /api/v1/work/comments/{id}":                          {"PATCH", "/api/v1/work/comments/wc_nope", `{"body":"x"}`, [6]int{401, 404, 404, 404, 404, 404}},
	"PUT /api/v1/work/items/{ref}/reactions/{reaction}":         {"PUT", "/api/v1/work/items/PAY-1/reactions/heart", "", [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/work/items/{ref}/reactions/{reaction}":      {"DELETE", "/api/v1/work/items/PAY-1/reactions/heart", "", [6]int{401, 404, 404, 404, 404, 404}},
	"PUT /api/v1/work/comments/{id}/reactions/{reaction}":       {"PUT", "/api/v1/work/comments/wc_nope/reactions/heart", "", [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/work/comments/{id}/reactions/{reaction}":    {"DELETE", "/api/v1/work/comments/wc_nope/reactions/heart", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/work/items/{ref}/time":                         {"GET", "/api/v1/work/items/PAY-1/time", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/work/items/{ref}/time":                        {"POST", "/api/v1/work/items/PAY-1/time", `{"minutes":5}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/work/items/{ref}/timer":                       {"POST", "/api/v1/work/items/PAY-1/timer", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/work/timer":                                    {"GET", "/api/v1/work/timer", "", [6]int{401, 200, 200, 200, 200, 200}},
	"POST /api/v1/work/timer/stop":                              {"POST", "/api/v1/work/timer/stop", "", [6]int{401, 404, 404, 404, 404, 404}},
	"PATCH /api/v1/work/time/{id}":                              {"PATCH", "/api/v1/work/time/wt_nope", `{"minutes":5}`, [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/work/time/{id}":                             {"DELETE", "/api/v1/work/time/wt_nope", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/work/time":                                     {"GET", "/api/v1/work/time", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/work/time/export":                              {"GET", "/api/v1/work/time/export", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/account/summary":                               {"GET", "/api/v1/account/summary", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/account/sessions":                              {"GET", "/api/v1/account/sessions", "", [6]int{401, 200, 200, 200, 200, 200}},
	"POST /api/v1/account/sessions/end-others":                  {"POST", "/api/v1/account/sessions/end-others", "", [6]int{401, 200, 200, 200, 200, 200}},
	"DELETE /api/v1/account/sessions/{id}":                      {"DELETE", "/api/v1/account/sessions/000000000000", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/people/{name}":                                 {"GET", "/api/v1/people/zz-unknown", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/units/{name}/team":                             {"GET", "/api/v1/units/nothing/team", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/work/items/{ref}/decision":                     {"GET", "/api/v1/work/items/PAY-1/decision", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/work/items/{ref}/decision/accept":             {"POST", "/api/v1/work/items/PAY-1/decision/accept", `{"answer":"x"}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/work/items/{ref}/decision/supersede":          {"POST", "/api/v1/work/items/PAY-1/decision/supersede", `{"by":"PAY-2"}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/work/decisions":                                {"GET", "/api/v1/work/decisions", "", [6]int{401, 200, 200, 200, 200, 200}},
	"POST /api/v1/repositories/{owner}/{name}/decisions/export": {"POST", "/api/v1/repositories/o/x/decisions/export", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/work/comments/{id}/edits":                      {"GET", "/api/v1/work/comments/wc_nope/edits", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/work/items/{ref}/links":                        {"GET", "/api/v1/work/items/PAY-1/links", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/work/items/{ref}/links":                       {"POST", "/api/v1/work/items/PAY-1/links", `{"kind":"relates","to":"PAY-2"}`, [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/work/links/{id}":                            {"DELETE", "/api/v1/work/links/wl_nope", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/work/items/{ref}/code":                         {"GET", "/api/v1/work/items/PAY-1/code", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/work/items/{ref}/code":                        {"POST", "/api/v1/work/items/PAY-1/code", `{"kind":"pull","repo":"o/x","ref":"1"}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/work/items/{ref}/delivery":                     {"GET", "/api/v1/work/items/PAY-1/delivery", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/work/items/{ref}/attachments":                  {"GET", "/api/v1/work/items/PAY-1/attachments", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/work/items/{ref}/attachments":                 {"POST", "/api/v1/work/items/PAY-1/attachments?name=a.txt", `x`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/work/attachments/{id}":                         {"GET", "/api/v1/work/attachments/wa_nope", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/work/views":                                    {"GET", "/api/v1/work/views?scope=project:pay-api", "", [6]int{401, 404, 200, 200, 404, 200}},
	"POST /api/v1/work/views":                                   {"POST", "/api/v1/work/views", `{"scope":"project:pay-api","name":"v","query":"state:open"}`, [6]int{401, 404, -1, -1, 404, -1}},
	"DELETE /api/v1/work/views/{id}":                            {"DELETE", "/api/v1/work/views/wv_nope", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/work/by-code":                                  {"GET", "/api/v1/work/by-code?kind=pull&repo=o/x&ref=1", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/work/board":                                    {"GET", "/api/v1/work/board?scope=project:pay-api", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/work/milestones":                               {"GET", "/api/v1/work/milestones?scope=project:pay-api", "", [6]int{401, 404, 200, 200, 404, 200}},
	"POST /api/v1/work/milestones":                              {"POST", "/api/v1/work/milestones", `{"scope":"project:pay-api","title":"m1"}`, [6]int{401, 403, 403, -1, 403, -1}},
	"PATCH /api/v1/work/milestones/{id}":                        {"PATCH", "/api/v1/work/milestones/wm_nope", `{"title":"m"}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/work/sprints":                                  {"GET", "/api/v1/work/sprints?scope=project:pay-api", "", [6]int{401, 404, 200, 200, 404, 200}},
	"POST /api/v1/work/sprints":                                 {"POST", "/api/v1/work/sprints", `{"scope":"project:pay-api","name":"s1"}`, [6]int{401, 403, 403, -1, 403, -1}},
	"GET /api/v1/work/sprints/{id}":                             {"GET", "/api/v1/work/sprints/ws_nope", "", [6]int{401, 404, 404, 404, 404, 404}},
	"PATCH /api/v1/work/sprints/{id}":                           {"PATCH", "/api/v1/work/sprints/ws_nope", `{"name":"s"}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/work/sprints/{id}/start":                      {"POST", "/api/v1/work/sprints/ws_nope/start", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/work/sprints/{id}/complete":                   {"POST", "/api/v1/work/sprints/ws_nope/complete", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/work/sprints/{id}/burndown":                    {"GET", "/api/v1/work/sprints/ws_nope/burndown", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/work/charts/velocity":                          {"GET", "/api/v1/work/charts/velocity?scope=project:pay-api", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/work/charts/flow":                              {"GET", "/api/v1/work/charts/flow?scope=project:pay-api", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/work/charts/times":                             {"GET", "/api/v1/work/charts/times?scope=project:pay-api", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/work/roadmap":                                  {"GET", "/api/v1/work/roadmap?scope=project:pay-api", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/work/release-notes":                            {"GET", "/api/v1/work/release-notes?scope=project:pay-api", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/work/settings":                                 {"GET", "/api/v1/work/settings?scope=project:pay-api", "", [6]int{401, 404, 200, 200, 404, 200}},
	"PUT /api/v1/work/settings":                                 {"PUT", "/api/v1/work/settings", `{"scope":"project:pay-api","settings":{}}`, [6]int{401, 403, 403, 403, 403, -1}},
	"GET /api/v1/work/inbox":                                    {"GET", "/api/v1/work/inbox", "", [6]int{401, 200, 200, 200, 200, 200}},
	"POST /api/v1/work/inbox/read":                              {"POST", "/api/v1/work/inbox/read", `{"ids":[]}`, [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/work/home":                                     {"GET", "/api/v1/work/home", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/work/agents":                                   {"GET", "/api/v1/work/agents", "", [6]int{401, 200, 200, 200, 200, 200}},
	"POST /api/v1/work/agents":                                  {"POST", "/api/v1/work/agents", `{"name":"bot","scope":{"kind":"project","id":"pay-api"},"projects":["pay-api"]}`, [6]int{401, 403, 403, 403, 403, -1}},
	"GET /api/v1/work/agents/{name}":                            {"GET", "/api/v1/work/agents/nobot", "", [6]int{401, 404, 404, 404, 404, 404}},
	"PATCH /api/v1/work/agents/{name}":                          {"PATCH", "/api/v1/work/agents/nobot", `{"disabled":true}`, [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/work/agents/{name}":                         {"DELETE", "/api/v1/work/agents/nobot", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/work/agents/{name}/rotate-token":              {"POST", "/api/v1/work/agents/nobot/rotate-token", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/work/agents/{name}/actions":                    {"GET", "/api/v1/work/agents/nobot/actions", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/work/spend":                                    {"GET", "/api/v1/work/spend", "", [6]int{401, 200, 200, 200, 200, 200}},
	"POST /api/v1/work/autonomy/clear-pause":                    {"POST", "/api/v1/work/autonomy/clear-pause", `{"scope":"project:pay-api","reason":"looked"}`, [6]int{401, 403, 403, 403, 403, -1}},
	"GET /api/v1/work/samples":                                  {"GET", "/api/v1/work/samples", "", [6]int{401, 200, 200, 200, 200, 200}},
	"POST /api/v1/work/samples/{id}/complete":                   {"POST", "/api/v1/work/samples/wsm_nope/complete", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/work/agent/me":                                 {"GET", "/api/v1/work/agent/me", "", [6]int{401, 403, 403, 403, 403, 403}},
	"GET /api/v1/work/agent/queue":                              {"GET", "/api/v1/work/agent/queue", "", [6]int{401, 403, 403, 403, 403, 403}},
	"POST /api/v1/work/agent/claim":                             {"POST", "/api/v1/work/agent/claim", `{}`, [6]int{401, 403, 403, 403, 403, 403}},
	"POST /api/v1/work/agent/items/{ref}/heartbeat":             {"POST", "/api/v1/work/agent/items/PAY-1/heartbeat", `{}`, [6]int{401, 403, 403, 403, 403, 403}},
	"POST /api/v1/work/agent/items/{ref}/hand-back":             {"POST", "/api/v1/work/agent/items/PAY-1/hand-back", `{"reason":"x"}`, [6]int{401, 403, 403, 403, 403, 403}},
	"POST /api/v1/work/agent/items/{ref}/request-review":        {"POST", "/api/v1/work/agent/items/PAY-1/request-review", `{"summary":"x"}`, [6]int{401, 403, 403, 403, 403, 403}},
	"POST /api/v1/work/agent/items/{ref}/usage":                 {"POST", "/api/v1/work/agent/items/PAY-1/usage", `{"tokens":1}`, [6]int{401, 403, 403, 403, 403, 403}},
	"POST /api/v1/work/agent/pull-review":                       {"POST", "/api/v1/work/agent/pull-review", `{}`, [6]int{401, 403, 403, 403, 403, 403}},
	// BUG, not intended: with Git hosting off the handler dereferences s.Forge (work_agents.go workPullReviews) and answers 500.
	"GET /api/v1/work/pull-reviews":                              {"GET", "/api/v1/work/pull-reviews?repo=o/x", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/work/proposals":                                 {"GET", "/api/v1/work/proposals?scope=project:pay-api", "", [6]int{401, 404, 200, 200, 404, 200}},
	"POST /api/v1/work/proposals":                                {"POST", "/api/v1/work/proposals", `{"scope":"project:pay-api","source":"lint","proposals":[]}`, [6]int{401, 403, 403, allowed, 403, allowed}},
	"POST /api/v1/work/proposals/accept":                         {"POST", "/api/v1/work/proposals/accept", `{"scope":"project:pay-api","source":"lint","groups":["g"]}`, [6]int{401, 403, 403, allowed, 403, allowed}},
	"POST /api/v1/work/proposals/dismiss":                        {"POST", "/api/v1/work/proposals/dismiss", `{"scope":"project:pay-api","source":"lint","groups":["g"],"reason":"x"}`, [6]int{401, 403, 403, allowed, 403, allowed}},
	"POST /api/v1/work/proposals/merge":                          {"POST", "/api/v1/work/proposals/merge", `{"scope":"project:pay-api","source":"lint","groups":["g"],"into":"h"}`, [6]int{401, 403, 403, allowed, 403, allowed}},
	"POST /api/v1/work/health":                                   {"POST", "/api/v1/work/health", `{"repository":"o/x"}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/work/import/stories":                           {"POST", "/api/v1/work/import/stories", `{"scope":"project:pay-api","items":[],"preview":true}`, [6]int{401, 403, 403, 403, 403, -1}},
	"POST /api/v1/work/import/archive":                           {"POST", "/api/v1/work/import/archive", `{"repository":"o/x","preview":true}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/protected-branches": {"GET", "/api/v1/repositories/o/x/protected-branches", "", [6]int{401, 404, 404, 404, 404, 404}},
	"PUT /api/v1/repositories/{owner}/{name}/protected-branches": {"PUT", "/api/v1/repositories/o/x/protected-branches", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/download":           {"GET", "/api/v1/repositories/o/x/download", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/projects/{name}/badges":                         {"GET", "/api/v1/projects/pay-api/badges", "", [6]int{401, 404, 200, 200, 404, 200}},
	"PUT /api/v1/projects/{name}/badges":                         {"PUT", "/api/v1/projects/pay-api/badges", `{"enabled":false}`, [6]int{401, 404, 403, 403, 404, 200}},
	"GET /public/badges/{name}/status.svg":                       {"GET", "/public/badges/pay-api/status.svg", "", [6]int{404, 404, 404, 404, 404, 404}},
	"GET /public/badges/{name}/release.svg":                      {"GET", "/public/badges/pay-api/release.svg", "", [6]int{404, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/pull-template":      {"GET", "/api/v1/repositories/o/x/pull-template", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repository-trash":                               {"GET", "/api/v1/repository-trash", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repository-trash/{id}/restore":                 {"POST", "/api/v1/repository-trash/rep_x/restore", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/repository-trash/{id}":                       {"DELETE", "/api/v1/repository-trash/rep_x", `{"confirm":"o/x"}`, [6]int{401, 403, 403, 403, 403, 404}},
	"GET /api/v1/hosting-settings":                               {"GET", "/api/v1/hosting-settings", "", [6]int{401, 200, 200, 200, 200, 200}},
	"PUT /api/v1/hosting-settings":                               {"PUT", "/api/v1/hosting-settings", `{}`, [6]int{401, 403, 403, 403, 403, 200}},
	"GET /api/v1/repositories/{owner}/{name}/protected-tags":     {"GET", "/api/v1/repositories/o/x/protected-tags", "", [6]int{401, 404, 404, 404, 404, 404}},
	"PUT /api/v1/repositories/{owner}/{name}/protected-tags":     {"PUT", "/api/v1/repositories/o/x/protected-tags", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	// Webhooks of a repository (its administrators) and of an owner (an administrator); with hosting off what passes the check is 404 feature_off.
	"GET /api/v1/repositories/{owner}/{name}/hooks":                                       {"GET", "/api/v1/repositories/o/x/hooks", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/hooks":                                      {"POST", "/api/v1/repositories/o/x/hooks", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"PATCH /api/v1/repositories/{owner}/{name}/hooks/{id}":                                {"PATCH", "/api/v1/repositories/o/x/hooks/h", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/repositories/{owner}/{name}/hooks/{id}":                               {"DELETE", "/api/v1/repositories/o/x/hooks/h", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/hooks/{id}/test":                            {"POST", "/api/v1/repositories/o/x/hooks/h/test", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/hooks/{id}/deliveries":                       {"GET", "/api/v1/repositories/o/x/hooks/h/deliveries", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/hooks/{id}/deliveries/{delivery}/redeliver": {"POST", "/api/v1/repositories/o/x/hooks/h/deliveries/d/redeliver", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/owners/{owner}/hooks":                                                    {"GET", "/api/v1/owners/o/hooks", "", [6]int{401, 403, 403, 403, 403, 404}},
	"POST /api/v1/owners/{owner}/hooks":                                                   {"POST", "/api/v1/owners/o/hooks", `{}`, [6]int{401, 403, 403, 403, 403, 404}},
	"PATCH /api/v1/owners/{owner}/hooks/{id}":                                             {"PATCH", "/api/v1/owners/o/hooks/h", `{}`, [6]int{401, 403, 403, 403, 403, 404}},
	"DELETE /api/v1/owners/{owner}/hooks/{id}":                                            {"DELETE", "/api/v1/owners/o/hooks/h", "", [6]int{401, 403, 403, 403, 403, 404}},
	"POST /api/v1/owners/{owner}/hooks/{id}/test":                                         {"POST", "/api/v1/owners/o/hooks/h/test", "", [6]int{401, 403, 403, 403, 403, 404}},
	"GET /api/v1/owners/{owner}/hooks/{id}/deliveries":                                    {"GET", "/api/v1/owners/o/hooks/h/deliveries", "", [6]int{401, 403, 403, 403, 403, 404}},
	"POST /api/v1/owners/{owner}/hooks/{id}/deliveries/{delivery}/redeliver":              {"POST", "/api/v1/owners/o/hooks/h/deliveries/d/redeliver", "", [6]int{401, 403, 403, 403, 403, 404}},
	// Pull requests, with hosting off (404 for everyone signed in; the checks of role come after the repository is found).
	"GET /api/v1/repositories/{owner}/{name}/pulls":                                        {"GET", "/api/v1/repositories/o/x/pulls", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/pulls":                                       {"POST", "/api/v1/repositories/o/x/pulls", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/pulls/{number}":                               {"GET", "/api/v1/repositories/o/x/pulls/1", "", [6]int{401, 404, 404, 404, 404, 404}},
	"PATCH /api/v1/repositories/{owner}/{name}/pulls/{number}":                             {"PATCH", "/api/v1/repositories/o/x/pulls/1", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/pulls/{number}/merge":                        {"POST", "/api/v1/repositories/o/x/pulls/1/merge", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/pulls/{number}/revert":                       {"POST", "/api/v1/repositories/o/x/pulls/1/revert", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/pulls/{number}/files":                         {"GET", "/api/v1/repositories/o/x/pulls/1/files", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/pulls/{number}/patch":                         {"GET", "/api/v1/repositories/o/x/pulls/1/patch", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/pulls/{number}/commits":                       {"GET", "/api/v1/repositories/o/x/pulls/1/commits", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/pulls/{number}/conversation":                  {"GET", "/api/v1/repositories/o/x/pulls/1/conversation", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/pulls/{number}/comments":                     {"POST", "/api/v1/repositories/o/x/pulls/1/comments", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"PATCH /api/v1/repositories/{owner}/{name}/pulls/{number}/comments/{id}":               {"PATCH", "/api/v1/repositories/o/x/pulls/1/comments/c", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/repositories/{owner}/{name}/pulls/{number}/comments/{id}":              {"DELETE", "/api/v1/repositories/o/x/pulls/1/comments/c", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/pulls/{number}/comments/{id}/apply":          {"POST", "/api/v1/repositories/o/x/pulls/1/comments/c/apply", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/pulls/{number}/suggestions/apply":            {"POST", "/api/v1/repositories/o/x/pulls/1/suggestions/apply", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/pulls/{number}/queue":                         {"GET", "/api/v1/repositories/o/x/pulls/1/queue", ``, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/pulls/{number}/queue":                        {"POST", "/api/v1/repositories/o/x/pulls/1/queue", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/repositories/{owner}/{name}/pulls/{number}/queue":                      {"DELETE", "/api/v1/repositories/o/x/pulls/1/queue", ``, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/forks":                                       {"POST", "/api/v1/repositories/o/x/forks", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/forks":                                        {"GET", "/api/v1/repositories/o/x/forks", ``, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/fork":                                         {"GET", "/api/v1/repositories/o/x/fork", ``, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/sync":                                        {"POST", "/api/v1/repositories/o/x/sync", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/template":                                     {"GET", "/api/v1/repositories/o/x/template", ``, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/generate":                                    {"POST", "/api/v1/repositories/o/x/generate", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/owners/{owner}/fork-settings":                                             {"GET", "/api/v1/owners/o/fork-settings", ``, [6]int{401, 403, 403, 403, 403, 404}},
	"PUT /api/v1/owners/{owner}/fork-settings":                                             {"PUT", "/api/v1/owners/o/fork-settings", `{}`, [6]int{401, 403, 403, 403, 403, 404}},
	"POST /api/v1/repositories/{owner}/{name}/pulls/from-fork":                             {"POST", "/api/v1/repositories/o/x/pulls/from-fork", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"PUT /api/v1/repositories/{owner}/{name}/pulls/{number}/maintainer-edits":              {"PUT", "/api/v1/repositories/o/x/pulls/1/maintainer-edits", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/pulls/{number}/approve-run":                  {"POST", "/api/v1/repositories/o/x/pulls/1/approve-run", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/pulls/{number}/conflicts":                     {"GET", "/api/v1/repositories/o/x/pulls/1/conflicts", ``, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/pulls/{number}/conflicts/resolve":            {"POST", "/api/v1/repositories/o/x/pulls/1/conflicts/resolve", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/pulls/{number}/update-branch":                {"POST", "/api/v1/repositories/o/x/pulls/1/update-branch", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/pulls/{number}/viewed":                        {"GET", "/api/v1/repositories/o/x/pulls/1/viewed", ``, [6]int{401, 404, 404, 404, 404, 404}},
	"PUT /api/v1/repositories/{owner}/{name}/pulls/{number}/viewed":                        {"PUT", "/api/v1/repositories/o/x/pulls/1/viewed", `{"paths":["a"],"viewed":true}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/pulls/inbox":                                                              {"GET", "/api/v1/pulls/inbox", ``, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/pulls/{number}/checks":                        {"GET", "/api/v1/repositories/o/x/pulls/1/checks", ``, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/pulls/{number}/owners":                        {"GET", "/api/v1/repositories/o/x/pulls/1/owners", ``, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/owners/check":                                {"POST", "/api/v1/repositories/o/x/owners/check", `{"text":""}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/pulls/{number}/reviews":                      {"POST", "/api/v1/repositories/o/x/pulls/1/reviews", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/pulls/{number}/reviews/{id}/dismiss":         {"POST", "/api/v1/repositories/o/x/pulls/1/reviews/r/dismiss", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/pulls/{number}/review-requests":              {"POST", "/api/v1/repositories/o/x/pulls/1/review-requests", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/repositories/{owner}/{name}/pulls/{number}/review-requests/{reviewer}": {"DELETE", "/api/v1/repositories/o/x/pulls/1/review-requests/grace", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/graph":                                              {"GET", "/api/v1/graph", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/graph/search":                                       {"GET", "/api/v1/graph/search", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/graph/node":                                         {"GET", "/api/v1/graph/node", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/graph/neighbours":                                   {"GET", "/api/v1/graph/neighbours", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/graph/path":                                         {"GET", "/api/v1/graph/path", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/graph/impact":                                       {"GET", "/api/v1/graph/impact", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/graph/where":                                        {"GET", "/api/v1/graph/where", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/graph/contents":                                     {"GET", "/api/v1/graph/contents", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/graph/order":                                        {"GET", "/api/v1/graph/order", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/graph/rebuild-set":                                  {"GET", "/api/v1/graph/rebuild-set", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/graph/overrides":                                    {"GET", "/api/v1/graph/overrides", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/graph/needs":                                        {"GET", "/api/v1/graph/needs", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/graph/placement":                                    {"GET", "/api/v1/graph/placement", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/graph/specification":                                {"GET", "/api/v1/graph/specification", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/graph/reach":                                        {"GET", "/api/v1/graph/reach", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/graph/overrides":                                   {"POST", "/api/v1/graph/overrides", "{}", [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/graph/overrides/{id}":                            {"DELETE", "/api/v1/graph/overrides/1", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/graph/rescan":                                      {"POST", "/api/v1/graph/rescan", "{}", [6]int{401, 403, 403, 403, 403, 404}},
	"POST /api/v1/graph/rebuild":                                     {"POST", "/api/v1/graph/rebuild", "{}", [6]int{401, 403, 403, 403, 403, 404}},
	"POST /api/v1/repositories/{owner}/{name}/graph/refresh":         {"POST", "/api/v1/repositories/o/x/graph/refresh", "{}", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/requirements/proposal": {"POST", "/api/v1/repositories/o/x/requirements/proposal", "{}", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/dependencies":           {"GET", "/api/v1/repositories/o/x/dependencies", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/updates/preview":        {"GET", "/api/v1/repositories/o/x/updates/preview", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/compare":                {"GET", "/api/v1/repositories/o/x/compare", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/pull-settings":          {"GET", "/api/v1/repositories/o/x/pull-settings", "", [6]int{401, 404, 404, 404, 404, 404}},
	"PUT /api/v1/repositories/{owner}/{name}/pull-settings":          {"PUT", "/api/v1/repositories/o/x/pull-settings", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/merge-rules":            {"GET", "/api/v1/repositories/o/x/merge-rules", "", [6]int{401, 404, 404, 404, 404, 404}},
	"PUT /api/v1/repositories/{owner}/{name}/merge-rules":            {"PUT", "/api/v1/repositories/o/x/merge-rules", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	// The Gitea-style repository calls, with hosting off.
	"GET /api/v1/user":                                   {"GET", "/api/v1/user", "", [6]int{401, 200, 200, 200, 200, 200}},
	"POST /api/v1/user/repos":                            {"POST", "/api/v1/user/repos", `{"name":"x"}`, [6]int{401, 403, 403, 403, 403, 404}},
	"GET /api/v1/repos/{owner}/{name}":                   {"GET", "/api/v1/repos/o/x", "", [6]int{401, 404, 404, 404, 404, 404}},
	"PATCH /api/v1/repos/{owner}/{name}":                 {"PATCH", "/api/v1/repos/o/x", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/repos/{owner}/{name}":                {"DELETE", "/api/v1/repos/o/x", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repos/{owner}/{name}/branches/{branch}": {"GET", "/api/v1/repos/o/x/branches/main", "", [6]int{401, 404, 404, 404, 404, 404}},
	// Git over HTTP authenticates by itself (Basic or a token, never a cookie); with hosting off every call is 404 feature_off.
	"GET /git/{owner}/{name}/info/refs":         {"GET", "/git/o/x.git/info/refs?service=git-upload-pack", "", [6]int{404, 404, 404, 404, 404, 404}},
	"POST /git/{owner}/{name}/git-upload-pack":  {"POST", "/git/o/x.git/git-upload-pack", "", [6]int{404, 404, 404, 404, 404, 404}},
	"POST /git/{owner}/{name}/git-receive-pack": {"POST", "/git/o/x.git/git-receive-pack", "", [6]int{404, 404, 404, 404, 404, 404}},
	"GET /{owner}/{name}/info/refs":             {"GET", "/o/x.git/info/refs?service=git-upload-pack", "", [6]int{404, 404, 404, 404, 404, 404}},
	"POST /{owner}/{name}/git-upload-pack":      {"POST", "/o/x.git/git-upload-pack", "", [6]int{404, 404, 404, 404, 404, 404}},
	"POST /{owner}/{name}/git-receive-pack":     {"POST", "/o/x.git/git-receive-pack", "", [6]int{404, 404, 404, 404, 404, 404}},
	// Git hosting is off in this server, so what passes the check answers 404 feature_off.
	"GET /api/v1/repositories":                   {"GET", "/api/v1/repositories", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories":                  {"POST", "/api/v1/repositories", `{"name":"x"}`, [6]int{401, 403, 403, 403, 403, 404}},
	"GET /api/v1/repositories/{owner}/{name}":    {"GET", "/api/v1/repositories/o/x", "", [6]int{401, 404, 404, 404, 404, 404}},
	"PATCH /api/v1/repositories/{owner}/{name}":  {"PATCH", "/api/v1/repositories/o/x", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/repositories/{owner}/{name}": {"DELETE", "/api/v1/repositories/o/x", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/projects/{name}/lanes":          {"GET", "/api/v1/projects/pay-api/lanes", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/encryption":                     {"GET", "/api/v1/encryption", "", [6]int{401, 403, 403, 403, 403, 200}},
	"GET /api/v1/run-limits":                     {"GET", "/api/v1/run-limits", "", [6]int{401, 200, 200, 200, 200, 200}},
	"PUT /api/v1/run-limits":                     {"PUT", "/api/v1/run-limits", `{"max_run_timeout":"48h"}`, [6]int{401, 403, 403, 403, 403, 200}},

	// Build caches. Runners work under a lease (the runner routes need a
	// runner token); a project's entries are read by its viewers and
	// deleted by its operators; an administrator changes the policy.
	"POST /api/runner/v1/caches/lookup":                         {"POST", "/api/runner/v1/caches/lookup", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/caches/begin":                          {"POST", "/api/runner/v1/caches/begin", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"PUT /api/runner/v1/caches/chunk":                           {"PUT", "/api/runner/v1/caches/chunk", "x", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/caches/commit":                         {"POST", "/api/runner/v1/caches/commit", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/caches/download":                       {"POST", "/api/runner/v1/caches/download", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/caches/discard":                        {"POST", "/api/runner/v1/caches/discard", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"GET /api/state/v1/{project}/{workspace}":                   {"GET", "/api/state/v1/pay-api/nope", "", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/state/v1/{project}/{workspace}":                  {"POST", "/api/state/v1/pay-api/nope", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"PUT /api/state/v1/{project}/{workspace}":                   {"PUT", "/api/state/v1/pay-api/nope", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"DELETE /api/state/v1/{project}/{workspace}":                {"DELETE", "/api/state/v1/pay-api/nope", "", [6]int{401, 401, 401, 401, 401, 401}},
	"LOCK /api/state/v1/{project}/{workspace}/lock":             {"LOCK", "/api/state/v1/pay-api/nope/lock", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"UNLOCK /api/state/v1/{project}/{workspace}/lock":           {"UNLOCK", "/api/state/v1/pay-api/nope/lock", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/config/state-credential":               {"POST", "/api/runner/v1/config/state-credential", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"GET /api/v1/projects/{name}/state":                         {"GET", "/api/v1/projects/pay-api/state", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/projects/{name}/state/{workspace}":             {"GET", "/api/v1/projects/pay-api/state/nope", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/projects/{name}/state/{workspace}/versions":    {"GET", "/api/v1/projects/pay-api/state/nope/versions", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/projects/{name}/state/{workspace}/pull":        {"GET", "/api/v1/projects/pay-api/state/nope/pull?reason=test", "", [6]int{401, 404, 403, 404, 404, 404}},
	"PUT /api/v1/projects/{name}/state/{workspace}/push":        {"PUT", "/api/v1/projects/pay-api/state/nope/push", "{}", [6]int{401, 404, 403, allowed, 404, allowed}},
	"POST /api/v1/projects/{name}/state/{workspace}/lock":       {"POST", "/api/v1/projects/pay-api/state/nope/lock", `{"reason":"t"}`, [6]int{401, 404, 403, allowed, 404, allowed}},
	"DELETE /api/v1/projects/{name}/state/{workspace}/lock":     {"DELETE", "/api/v1/projects/pay-api/state/nope/lock", "", [6]int{401, 404, 403, allowed, 404, allowed}},
	"POST /api/v1/projects/{name}/state/{workspace}/rollback":   {"POST", "/api/v1/projects/pay-api/state/nope/rollback", "{}", [6]int{401, 404, 403, allowed, 404, allowed}},
	"GET /api/v1/runs/{id}/config-reports":                      {"GET", "/api/v1/runs/{pay}/config-reports", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/runs/{id}/config-reports/{step}":               {"GET", "/api/v1/runs/{pay}/config-reports/nope", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/runs/{id}/config-reports/{step}/rerun-failed": {"POST", "/api/v1/runs/{pay}/config-reports/nope/rerun-failed", "{}", [6]int{401, 404, 403, 404, 404, 404}},
	"GET /api/v1/projects/{name}/configuration":                 {"GET", "/api/v1/projects/pay-api/configuration", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/projects/{name}/caches":                        {"GET", "/api/v1/projects/pay-api/caches", "", [6]int{401, 404, 200, 200, 404, 200}},
	// Nothing is cached, so deleting is a 404 after the permission check.
	"DELETE /api/v1/projects/{name}/caches/{id}": {"DELETE", "/api/v1/projects/pay-api/caches/cch_nope", "", [6]int{401, 404, 403, 404, 404, 404}},
	"DELETE /api/v1/projects/{name}/caches":      {"DELETE", "/api/v1/projects/pay-api/caches?name=pip", "", [6]int{401, 404, 403, 404, 404, 404}},
	"GET /api/v1/cache-policy":                   {"GET", "/api/v1/cache-policy", "", [6]int{401, 200, 200, 200, 200, 200}},
	"PUT /api/v1/cache-policy":                   {"PUT", "/api/v1/cache-policy", `{"idle_days":9}`, [6]int{401, 403, 403, 403, 403, 200}},
	// Variables at levels. Anyone with access to something reads a level; setting
	// at a project needs the operator role, locking the admin role; the wider
	// levels need an admin of every project. A name that does not exist is a
	// 404 after the permission check, which is why the delete rows end so.
	"GET /api/v1/variables":                 {"GET", "/api/v1/variables?level=installation", "", [6]int{401, 403, 200, 200, 200, 200}},
	"PUT /api/v1/variables/{name}":          {"PUT", "/api/v1/variables/x", `{"level":"project","scope":"pay-api","type":"string","value":"v"}`, [6]int{401, 404, 403, 200, 404, 200}},
	"DELETE /api/v1/variables/{name}":       {"DELETE", "/api/v1/variables/gone?level=project&scope=pay-api", "", [6]int{401, 404, 403, 404, 404, 404}},
	"PUT /api/v1/variables/{name}/lock":     {"PUT", "/api/v1/variables/x/lock", `{"level":"project","scope":"pay-api","reason":"fixed"}`, [6]int{401, 404, 403, 403, 404, 200}},
	"DELETE /api/v1/variables/{name}/lock":  {"DELETE", "/api/v1/variables/x/lock?level=project&scope=pay-api", "", [6]int{401, 404, 403, 403, 404, 200}},
	"GET /api/v1/projects/{name}/variables": {"GET", "/api/v1/projects/pay-api/variables", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/runs/{id}/variables":       {"GET", "/api/v1/runs/{pay}/variables", "", [6]int{401, 404, 200, 200, 404, 200}},
	// Feature toggles. Viewers read; operators of the project make toggles and change
	// states (and approve other people's changes); safeguards and SDK keys need the
	// admin role. What does not exist is a 404 after the permission check.
	"GET /api/v1/projects/{name}/toggles":                          {"GET", "/api/v1/projects/pay-api/toggles", "", [6]int{401, 404, 200, 200, 404, 200}},
	"POST /api/v1/projects/{name}/toggles":                         {"POST", "/api/v1/projects/pay-api/toggles", `{"key":"t1","type":"boolean","reason":"new"}`, [6]int{401, 404, 403, allowed, 404, allowed}},
	"GET /api/v1/projects/{name}/toggle-changes":                   {"GET", "/api/v1/projects/pay-api/toggle-changes", "", [6]int{401, 404, 200, 200, 404, 200}},
	"POST /api/v1/projects/{name}/toggle-changes/{id}/revert":      {"POST", "/api/v1/projects/pay-api/toggle-changes/999999/revert", `{"reason":"x"}`, [6]int{401, 404, 403, 404, 404, 404}},
	"POST /api/v1/projects/{name}/toggle-changes/{id}/approve":     {"POST", "/api/v1/projects/pay-api/toggle-changes/999999/approve", `{}`, [6]int{401, 404, 403, 404, 404, 404}},
	"POST /api/v1/projects/{name}/toggle-changes/{id}/reject":      {"POST", "/api/v1/projects/pay-api/toggle-changes/999999/reject", `{}`, [6]int{401, 404, 403, 404, 404, 404}},
	"POST /api/v1/projects/{name}/toggle-changes/{id}/withdraw":    {"POST", "/api/v1/projects/pay-api/toggle-changes/999999/withdraw", `{}`, [6]int{401, 404, 403, 404, 404, 404}},
	"GET /api/v1/projects/{name}/toggle-timeline":                  {"GET", "/api/v1/projects/pay-api/toggle-timeline?environment=production", "", [6]int{401, 404, 200, 200, 404, 200}},
	"POST /api/v1/projects/{name}/toggle-revert-since":             {"POST", "/api/v1/projects/pay-api/toggle-revert-since", `{"environment":"production","since":1,"dry_run":true}`, [6]int{401, 404, 403, 200, 404, 200}},
	"GET /api/v1/projects/{name}/toggle-schedules":                 {"GET", "/api/v1/projects/pay-api/toggle-schedules", "", [6]int{401, 404, 200, 200, 404, 200}},
	"DELETE /api/v1/projects/{name}/toggle-schedules/{id}":         {"DELETE", "/api/v1/projects/pay-api/toggle-schedules/999999", "", [6]int{401, 404, 403, 404, 404, 404}},
	"GET /api/v1/projects/{name}/toggle-file":                      {"GET", "/api/v1/projects/pay-api/toggle-file", "", [6]int{401, 404, 200, 200, 404, 200}},
	"POST /api/v1/projects/{name}/toggle-plan":                     {"POST", "/api/v1/projects/pay-api/toggle-plan", `{"file":"toggles: {}"}`, [6]int{401, 404, 200, 200, 404, 200}},
	"POST /api/v1/projects/{name}/toggle-apply":                    {"POST", "/api/v1/projects/pay-api/toggle-apply", `{"file":"toggles: {}","reason":"x"}`, [6]int{401, 404, 403, 200, 404, 200}},
	"GET /api/v1/projects/{name}/toggles/{key}":                    {"GET", "/api/v1/projects/pay-api/toggles/nope", "", [6]int{401, 404, 404, 404, 404, 404}},
	"PATCH /api/v1/projects/{name}/toggles/{key}":                  {"PATCH", "/api/v1/projects/pay-api/toggles/nope", `{"owner":"x"}`, [6]int{401, 404, 403, 404, 404, 404}},
	"DELETE /api/v1/projects/{name}/toggles/{key}":                 {"DELETE", "/api/v1/projects/pay-api/toggles/nope?reason=x", "", [6]int{401, 404, 403, 404, 404, 404}},
	"PUT /api/v1/projects/{name}/toggles/{key}/lock":               {"PUT", "/api/v1/projects/pay-api/toggles/nope/lock", `{"reason":"x"}`, [6]int{401, 404, 403, 404, 404, 404}},
	"DELETE /api/v1/projects/{name}/toggles/{key}/lock":            {"DELETE", "/api/v1/projects/pay-api/toggles/nope/lock", "", [6]int{401, 404, 403, 404, 404, 404}},
	"PUT /api/v1/projects/{name}/toggles/{key}/environments/{env}": {"PUT", "/api/v1/projects/pay-api/toggles/nope/environments/dev", `{"state":{"on":true,"off_value":false,"fallthrough":{"value":true}},"reason":"x"}`, [6]int{401, 404, 403, 404, 404, 404}},
	"GET /api/v1/projects/{name}/toggles/{key}/history":            {"GET", "/api/v1/projects/pay-api/toggles/nope/history", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/projects/{name}/toggles/{key}/usage":              {"GET", "/api/v1/projects/pay-api/toggles/nope/usage", "", [6]int{401, 404, 200, 200, 404, 200}},
	"POST /api/v1/projects/{name}/toggles/{key}/evaluate":          {"POST", "/api/v1/projects/pay-api/toggles/nope/evaluate", `{"context":{"key":"u"}}`, [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/projects/{name}/toggle-segments":                  {"GET", "/api/v1/projects/pay-api/toggle-segments", "", [6]int{401, 404, 200, 200, 404, 200}},
	"PUT /api/v1/projects/{name}/toggle-segments/{segment}":        {"PUT", "/api/v1/projects/pay-api/toggle-segments/staff", `{"rules":[{"clauses":[{"attribute":"a","op":"equals","values":["x"]}]}],"reason":"r"}`, [6]int{401, 404, 403, 200, 404, 200}},
	"DELETE /api/v1/projects/{name}/toggle-segments/{segment}":     {"DELETE", "/api/v1/projects/pay-api/toggle-segments/gone?reason=x", "", [6]int{401, 404, 403, 404, 404, 404}},
	"GET /api/v1/projects/{name}/toggle-safeguards":                {"GET", "/api/v1/projects/pay-api/toggle-safeguards", "", [6]int{401, 404, 200, 200, 404, 200}},
	"PUT /api/v1/projects/{name}/toggle-safeguards":                {"PUT", "/api/v1/projects/pay-api/toggle-safeguards", `{"require_reason":true}`, [6]int{401, 404, 403, 403, 404, 200}},
	"GET /api/v1/projects/{name}/toggle-keys":                      {"GET", "/api/v1/projects/pay-api/toggle-keys", "", [6]int{401, 404, 403, 200, 404, 200}},
	"POST /api/v1/projects/{name}/toggle-keys":                     {"POST", "/api/v1/projects/pay-api/toggle-keys", `{"environment":"dev","kind":"server","name":"x"}`, [6]int{401, 404, 403, 403, 404, 201}},
	"POST /api/v1/projects/{name}/toggle-keys/{id}/rotate":         {"POST", "/api/v1/projects/pay-api/toggle-keys/nope/rotate", `{}`, [6]int{401, 404, 403, 403, 404, 404}},
	"DELETE /api/v1/projects/{name}/toggle-keys/{id}":              {"DELETE", "/api/v1/projects/pay-api/toggle-keys/nope", "", [6]int{401, 404, 403, 403, 404, 404}},
	// The routes for applications prove themselves with an SDK key, not a session.
	"GET /api/v1/projects/{name}/applications/{service}/config":                       {"GET", "/api/v1/projects/pay-api/applications/cart/config", ``, [6]int{401, 404, 200, 200, 404, 200}},
	"PUT /api/v1/projects/{name}/applications/{service}/config/settings/{setting}":    {"PUT", "/api/v1/projects/pay-api/applications/cart/config/settings/zz1", `{"type":"string","reason":"x"}`, [6]int{401, 404, 403, 200, 404, 200}},
	"DELETE /api/v1/projects/{name}/applications/{service}/config/settings/{setting}": {"DELETE", "/api/v1/projects/pay-api/applications/cart/config/settings/zz2?reason=x", ``, [6]int{401, 404, 403, 200, 404, 200}},
	"PUT /api/v1/projects/{name}/applications/{service}/config/values/{setting}":      {"PUT", "/api/v1/projects/pay-api/applications/cart/config/values/nope", `{"environment":"dev","value":"x","reason":"x"}`, [6]int{401, 404, 403, 404, 404, 404}},
	"POST /api/v1/projects/{name}/applications/{service}/config/retreat/{setting}":    {"POST", "/api/v1/projects/pay-api/applications/cart/config/retreat/nope", `{"environment":"dev"}`, [6]int{401, 404, 403, 404, 404, 404}},
	"GET /api/v1/projects/{name}/applications/{service}/config/explain/{setting}":     {"GET", "/api/v1/projects/pay-api/applications/cart/config/explain/nope?environment=dev", ``, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/projects/{name}/applications/{service}/config/compare":               {"GET", "/api/v1/projects/pay-api/applications/cart/config/compare?from=dev&to=production", ``, [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/projects/{name}/applications/{service}/config/history":               {"GET", "/api/v1/projects/pay-api/applications/cart/config/history", ``, [6]int{401, 404, 200, 200, 404, 200}},
	"POST /api/v1/projects/{name}/applications/{service}/config/import":               {"POST", "/api/v1/projects/pay-api/applications/cart/config/import", `{"environment":"dev","format":"env","text":"A=1"}`, [6]int{401, 404, 403, 200, 404, 200}},
	"GET /api/v1/projects/{name}/applications/{service}/config/render":                {"GET", "/api/v1/projects/pay-api/applications/cart/config/render?environment=dev", ``, [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/projects/{name}/applications/{service}/config/delivery":              {"GET", "/api/v1/projects/pay-api/applications/cart/config/delivery", ``, [6]int{401, 404, 200, 200, 404, 200}},
	"PUT /api/v1/projects/{name}/applications/{service}/config/delivery":              {"PUT", "/api/v1/projects/pay-api/applications/cart/config/delivery", `{"environment":"dev","spec":{"runtime":"vm","host":{"path":"/x"}}}`, [6]int{401, 404, 403, 200, 404, 200}},
	"GET /api/v1/projects/{name}/applications/{service}/config/keys":                  {"GET", "/api/v1/projects/pay-api/applications/cart/config/keys", ``, [6]int{401, 404, 403, 200, 404, 200}},
	"POST /api/v1/projects/{name}/applications/{service}/config/keys":                 {"POST", "/api/v1/projects/pay-api/applications/cart/config/keys", `{"environment":"dev","name":"x"}`, [6]int{401, 404, 403, 201, 404, 201}},
	"POST /api/v1/projects/{name}/applications/{service}/config/keys/{id}/rotate":     {"POST", "/api/v1/projects/pay-api/applications/cart/config/keys/nope/rotate", `{}`, [6]int{401, 404, 403, 404, 404, 404}},
	"DELETE /api/v1/projects/{name}/applications/{service}/config/keys/{id}":          {"DELETE", "/api/v1/projects/pay-api/applications/cart/config/keys/nope", ``, [6]int{401, 404, 403, 404, 404, 404}},
	"GET /api/v1/projects/{name}/config-changes":                                      {"GET", "/api/v1/projects/pay-api/config-changes", "", [6]int{401, 404, 200, 200, 404, 200}},
	"POST /api/v1/projects/{name}/config-changes/{id}/approve":                        {"POST", "/api/v1/projects/pay-api/config-changes/999999/approve", `{}`, [6]int{401, 404, 403, 404, 404, 404}},
	"POST /api/v1/projects/{name}/config-changes/{id}/reject":                         {"POST", "/api/v1/projects/pay-api/config-changes/999999/reject", `{}`, [6]int{401, 404, 403, 404, 404, 404}},
	"POST /api/v1/projects/{name}/config-changes/{id}/withdraw":                       {"POST", "/api/v1/projects/pay-api/config-changes/999999/withdraw", `{}`, [6]int{401, 404, 403, 404, 404, 404}},
	"POST /api/v1/projects/{name}/config-changes/{id}/revert":                         {"POST", "/api/v1/projects/pay-api/config-changes/999999/revert", `{}`, [6]int{401, 404, 403, 404, 404, 404}},
	"GET /ofrep/v1/configuration":                                                     {"GET", "/ofrep/v1/configuration", "", [6]int{200, 200, 200, 200, 200, 200}},
	"POST /ofrep/v1/evaluate/flags/{key}":                                             {"POST", "/ofrep/v1/evaluate/flags/x", `{}`, [6]int{401, 401, 401, 401, 401, 401}},
	"POST /ofrep/v1/evaluate/flags":                                                   {"POST", "/ofrep/v1/evaluate/flags", `{}`, [6]int{401, 401, 401, 401, 401, 401}},
	"OPTIONS /ofrep/v1/evaluate/flags/{key}":                                          {"OPTIONS", "/ofrep/v1/evaluate/flags/x", "", [6]int{204, 204, 204, 204, 204, 204}},
	"OPTIONS /ofrep/v1/evaluate/flags":                                                {"OPTIONS", "/ofrep/v1/evaluate/flags", "", [6]int{204, 204, 204, 204, 204, 204}},
	"GET /flagd/v1/flags":                                                             {"GET", "/flagd/v1/flags", "", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/deploy/config-jobs":                                          {"POST", "/api/runner/v1/deploy/config-jobs", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/deploy/config-done":                                          {"POST", "/api/runner/v1/deploy/config-done", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"GET /api/sdk/v1/ruleset":                                                         {"GET", "/api/sdk/v1/ruleset", "", [6]int{401, 401, 401, 401, 401, 401}},
	"GET /api/sdk/v1/stream":                                                          {"GET", "/api/sdk/v1/stream", "", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/sdk/v1/evaluate":                                                       {"POST", "/api/sdk/v1/evaluate", `{"context":{"key":"u"}}`, [6]int{401, 401, 401, 401, 401, 401}},
	"OPTIONS /api/sdk/v1/evaluate":                                                    {"OPTIONS", "/api/sdk/v1/evaluate", "", [6]int{204, 204, 204, 204, 204, 204}},
	"POST /api/sdk/v1/telemetry":                                                      {"POST", "/api/sdk/v1/telemetry", `{"counts":[]}`, [6]int{401, 401, 401, 401, 401, 401}},
	"GET /api/v1/projects/{name}/cache-policy":                                        {"GET", "/api/v1/projects/pay-api/cache-policy", "", [6]int{401, 404, 200, 200, 404, 200}},
	"PUT /api/v1/projects/{name}/cache-policy":                                        {"PUT", "/api/v1/projects/pay-api/cache-policy", `{"idle_days":3}`, [6]int{401, 403, 403, 403, 403, 200}},
	"DELETE /api/v1/projects/{name}/cache-policy":                                     {"DELETE", "/api/v1/projects/pay-api/cache-policy", "", [6]int{401, 403, 403, 403, 403, 200}},
	// Mirrors of hosted repositories: with hosting off every call is 404 feature_off.
	"GET /api/v1/mirrors":                                        {"GET", "/api/v1/mirrors", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/repositories/{owner}/{name}/mirrors":            {"GET", "/api/v1/repositories/o/x/mirrors", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/mirrors":           {"POST", "/api/v1/repositories/o/x/mirrors", `{"url":"https://git.example.com/x.git"}`, [6]int{401, 404, 404, 404, 404, 404}},
	"PATCH /api/v1/repositories/{owner}/{name}/mirrors/{id}":     {"PATCH", "/api/v1/repositories/o/x/mirrors/mir_x", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/repositories/{owner}/{name}/mirrors/{id}":    {"DELETE", "/api/v1/repositories/o/x/mirrors/mir_x", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/mirrors/{id}/sync": {"POST", "/api/v1/repositories/o/x/mirrors/mir_x/sync", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/repositories/{owner}/{name}/stop-mirroring":    {"POST", "/api/v1/repositories/o/x/stop-mirroring", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	// Outside Git hosts: connections (admin), a Flight's outside repository (viewer reads, admin changes); with no hosts service all are 404 for an admin.
	"POST /api/v1/outside-hosts/{name}/webhook":     {"POST", "/api/v1/outside-hosts/gh/webhook", `{}`, [6]int{404, 404, 404, 404, 404, 404}},
	"GET /api/v1/outside-host-matrix":               {"GET", "/api/v1/outside-host-matrix", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/outside-hosts":                     {"GET", "/api/v1/outside-hosts", "", [6]int{401, 403, 403, 403, 403, 404}},
	"POST /api/v1/outside-hosts":                    {"POST", "/api/v1/outside-hosts", `{"name":"gh","kind":"github"}`, [6]int{401, 403, 403, 403, 403, 404}},
	"DELETE /api/v1/outside-hosts/{name}":           {"DELETE", "/api/v1/outside-hosts/gh", "", [6]int{401, 403, 403, 403, 403, 404}},
	"POST /api/v1/outside-hosts/{name}/test":        {"POST", "/api/v1/outside-hosts/gh/test", `{}`, [6]int{401, 403, 403, 403, 403, 404}},
	"GET /api/v1/outside-hosts/{name}/repositories": {"GET", "/api/v1/outside-hosts/gh/repositories", "", [6]int{401, 403, 403, 403, 403, 404}},
	"GET /api/v1/event-source-kinds":                {"GET", "/api/v1/event-source-kinds", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/outside-hosts/{name}/webhooks":     {"GET", "/api/v1/outside-hosts/gh/webhooks", "", [6]int{401, 403, 403, 403, 403, 404}},
	"POST /api/v1/projects/{name}/outside/webhook":  {"POST", "/api/v1/projects/pay-api/outside/webhook", `{}`, [6]int{401, 403, 403, 403, 403, 404}},
	"GET /api/v1/projects/{name}/outside":           {"GET", "/api/v1/projects/pay-api/outside", "", [6]int{401, 404, 404, 404, 404, 404}},
	"PUT /api/v1/projects/{name}/outside":           {"PUT", "/api/v1/projects/pay-api/outside", `{}`, [6]int{401, 403, 403, 403, 403, 404}},
	"DELETE /api/v1/projects/{name}/outside":        {"DELETE", "/api/v1/projects/pay-api/outside", "", [6]int{401, 403, 403, 403, 403, 404}},
	// Getting repositories in: connections, import and verification (admin; hosting off is 404).
	"GET /api/v1/connections":           {"GET", "/api/v1/connections", "", [6]int{401, 403, 403, 403, 403, 404}},
	"POST /api/v1/connections":          {"POST", "/api/v1/connections", `{"name":"old","kind":"gitea"}`, [6]int{401, 403, 403, 403, 403, 404}},
	"DELETE /api/v1/connections/{name}": {"DELETE", "/api/v1/connections/old", "", [6]int{401, 403, 403, 403, 403, 404}},
	"POST /api/v1/imports":              {"POST", "/api/v1/imports", `{"connection":"old","dry_run":true}`, [6]int{401, 403, 403, 403, 403, 404}},
	"POST /api/v1/imports/verify":       {"POST", "/api/v1/imports/verify", `{"connection":"old"}`, [6]int{401, 403, 403, 403, 403, 404}},

	// Artifacts, findings and SBOMs. {pay} keeps no artifact: 404 after the
	// permission check (see TestArtifactAccess).
	"POST /api/runner/v1/artifacts/begin":    {"POST", "/api/runner/v1/artifacts/begin", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"PUT /api/runner/v1/artifacts/chunk":     {"PUT", "/api/runner/v1/artifacts/chunk?offset=0", "x", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/artifacts/commit":   {"POST", "/api/runner/v1/artifacts/commit", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"POST /api/runner/v1/artifacts/download": {"POST", "/api/runner/v1/artifacts/download", "{}", [6]int{401, 401, 401, 401, 401, 401}},
	"GET /api/v1/runs/{id}/artifacts":        {"GET", "/api/v1/runs/{pay}/artifacts", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/runs/{id}/artifacts/{artifact}/file": {"GET", "/api/v1/runs/{pay}/artifacts/art_nope/file?path=a", "",
		[6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/runs/{id}/artifacts/{artifact}/archive": {"GET", "/api/v1/runs/{pay}/artifacts/art_nope/archive", "",
		[6]int{401, 404, 404, 404, 404, 404}},
	"DELETE /api/v1/runs/{id}/artifacts/{artifact}": {"DELETE", "/api/v1/runs/{pay}/artifacts/art_nope", "",
		[6]int{401, 404, 403, 404, 404, 404}},
	"GET /api/v1/runs/{id}/findings":       {"GET", "/api/v1/runs/{pay}/findings", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/projects/{name}/security": {"GET", "/api/v1/projects/pay-api/security", "", [6]int{401, 404, 200, 200, 404, 200}},
	// Standing orders: the test server has none, so every call that passes the permission check is 404 feature_off.
	"GET /api/v1/standards/profile":                              {"GET", "/api/v1/standards/profile", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/standards/settings":                             {"GET", "/api/v1/standards/settings?level=installation", "", [6]int{401, 404, 404, 404, 404, 404}},
	"PUT /api/v1/standards/settings":                             {"PUT", "/api/v1/standards/settings", `{"level":"installation","settings":{}}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/standards/coverage":                             {"GET", "/api/v1/standards/coverage", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/projects/{name}/standards":                      {"GET", "/api/v1/projects/pay-api/standards", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/projects/{name}/standards/file":                 {"GET", "/api/v1/projects/pay-api/standards/file", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/projects/{name}/findings":                       {"GET", "/api/v1/projects/pay-api/findings", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/projects/{name}/findings/history":               {"GET", "/api/v1/projects/pay-api/findings/history", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/projects/{name}/findings/export":                {"GET", "/api/v1/projects/pay-api/findings/export", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/projects/{name}/findings/{fingerprint}":         {"GET", "/api/v1/projects/pay-api/findings/abc", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/projects/{name}/findings/accept-path":          {"POST", "/api/v1/projects/pay-api/findings/accept-path", `{"path":"docs/**","reason":"a good enough reason","expires":"2027-01-01"}`, [6]int{401, 404, 403, 404, 404, 404}},
	"POST /api/v1/projects/{name}/findings/{fingerprint}/accept": {"POST", "/api/v1/projects/pay-api/findings/abc/accept", `{"reason":"a good enough reason","expires":"2027-01-01"}`, [6]int{401, 404, 403, 404, 404, 404}},
	"POST /api/v1/projects/{name}/findings/{fingerprint}/reopen": {"POST", "/api/v1/projects/pay-api/findings/abc/reopen", "{}", [6]int{401, 404, 403, 404, 404, 404}},
	"GET /api/v1/runs/{id}/inspection":                           {"GET", "/api/v1/runs/{pay}/inspection", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/components":                                     {"GET", "/api/v1/components?name=left-pad", "", [6]int{401, 200, 200, 200, 200, 200}},

	// Shared libraries and their templates: anyone who may see a project.
	// The test server has no library called nope.
	"GET /api/v1/libraries":                        {"GET", "/api/v1/libraries", "", [6]int{401, 403, 200, 200, 200, 200}},
	"GET /api/v1/libraries/{library}/templates":    {"GET", "/api/v1/libraries/nope/templates", "", [6]int{401, 403, 404, 404, 404, 404}},
	"GET /api/v1/libraries/{library}/steps":        {"GET", "/api/v1/libraries/nope/steps", "", [6]int{401, 403, 404, 404, 404, 404}},
	"GET /api/v1/libraries/{library}/steps/{step}": {"GET", "/api/v1/libraries/nope/steps/x", "", [6]int{401, 403, 404, 404, 404, 404}},

	// Images: what a run built; a search over the projects the caller may see.
	"GET /api/v1/runs/{id}/images": {"GET", "/api/v1/runs/{pay}/images", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/runs/{id}/usage":  {"GET", "/api/v1/runs/{pay}/usage", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/images": {"GET", "/api/v1/images?repository=harbor.example.com/team/shop", "",
		[6]int{401, 200, 200, 200, 200, 200}},

	// Policies: anyone who sees a project; a run's decisions follow the
	// run. Waiving needs the admin role on the project by default (the
	// matrix has no policy, so an admin's waiver is refused as invalid,
	// and a waiver that does not exist is not found).
	"GET /api/v1/policies":         {"GET", "/api/v1/policies", "", [6]int{401, 403, 200, 200, 200, 200}},
	"GET /api/v1/runs/{id}/policy": {"GET", "/api/v1/runs/{pay}/policy", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/waivers":          {"GET", "/api/v1/waivers", "", [6]int{401, 200, 200, 200, 200, 200}},
	"POST /api/v1/projects/{name}/waivers": {"POST", "/api/v1/projects/pay-api/waivers",
		`{"policy":"gate","rule":"tests","reason":"hotfix","expires_in_hours":1}`, [6]int{401, 404, 403, 403, 404, 400}},
	"POST /api/v1/projects/{name}/waivers/{waiver}/revoke": {"POST", "/api/v1/projects/pay-api/waivers/wvr_x/revoke", "",
		[6]int{401, 404, 403, 403, 404, 404}},

	// Schema 18: like the run's and project's tests (see TestReportAccess).
	"GET /api/v1/runs/{id}/tests/compare": {"GET", "/api/v1/runs/{pay}/tests/compare", "", [6]int{401, 404, 200, 200, 404, 200}},
	// {pay} has no test results: 404 after the permission check too.
	"GET /api/v1/runs/{id}/tests/cases/{case}/attachments/{n}": {"GET", "/api/v1/runs/{pay}/tests/cases/1/attachments/0", "",
		[6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/runs/{id}/debrief":             {"GET", "/api/v1/runs/{pay}/debrief", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/runs/{id}/debrief/export":      {"GET", "/api/v1/runs/{pay}/debrief/export?format=json", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/runs/{id}/debrief/summary":     {"GET", "/api/v1/runs/{pay}/debrief/summary", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/projects/{name}/tests/flaky":   {"GET", "/api/v1/projects/pay-api/tests/flaky", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/projects/{name}/tests/timings": {"GET", "/api/v1/projects/pay-api/tests/timings", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/projects/{name}/tests/shards":  {"GET", "/api/v1/projects/pay-api/tests/shards?count=2", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/runs/{id}/coverage":            {"GET", "/api/v1/runs/{pay}/coverage", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/runs/{id}/coverage/files":      {"GET", "/api/v1/runs/{pay}/coverage/files", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/projects/{name}/coverage":      {"GET", "/api/v1/projects/pay-api/coverage", "", [6]int{401, 404, 200, 200, 404, 200}},
	"GET /api/v1/runs/{id}/reports":             {"GET", "/api/v1/runs/{pay}/reports", "", [6]int{401, 404, 200, 200, 404, 200}},
	// A hosted report needs its signed link, whoever asks (see TestHostedReports).
	"GET /hosted/{link}/{path...}": {"GET", "/hosted/art_x.zz.bad/index.html", "", [6]int{404, 404, 404, 404, 404, 404}},

	// Configuration in the database (schema 23): the overview names the
	// levels for anyone with a role; reading and changing objects needs the
	// admin role on every project. Objects that do not exist are not found
	// after the permission check.
	"GET /api/v1/config":         {"GET", "/api/v1/config", "", [6]int{401, 403, 200, 200, 200, 200}},
	"GET /api/v1/config/history": {"GET", "/api/v1/config/history", "", [6]int{401, 403, 403, 403, 403, 200}},
	"GET /api/v1/config/export":  {"GET", "/api/v1/config/export", "", [6]int{401, 403, 403, 403, 403, 200}},
	"GET /api/v1/config/imports": {"GET", "/api/v1/config/imports", "", [6]int{401, 403, 403, 403, 403, 200}},
	// Squadrons and Flights: the page of a Squadron is for anyone signed in; making, filling, moving and organizing are for admins.
	"GET /api/v1/insights":                              {"GET", "/api/v1/insights", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/units":                                 {"GET", "/api/v1/units", "", [6]int{401, 200, 200, 200, 200, 200}},
	"POST /api/v1/units":                                {"POST", "/api/v1/units", `{"name":"matrix-squadron"}`, [6]int{401, 403, 403, 403, 403, 201}},
	"GET /api/v1/units/{name}":                          {"GET", "/api/v1/units/no-such-squadron", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/units/{name}/projects":                {"POST", "/api/v1/units/no-such-squadron/projects", `{"repo":"x"}`, [6]int{401, 403, 403, 403, 403, 404}},
	"GET /api/v1/inventory":                             {"GET", "/api/v1/inventory", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/units/{name}/inventory":                {"GET", "/api/v1/units/no-such-project/inventory", "", [6]int{401, 404, 404, 404, 404, 404}},
	"PUT /api/v1/units/{name}/service":                  {"PUT", "/api/v1/units/no-such-project/service", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/inventory/components":                  {"GET", "/api/v1/inventory/components", "", [6]int{401, 200, 200, 200, 200, 200}},
	"PUT /api/v1/inventory/components/{id}":             {"PUT", "/api/v1/inventory/components/cmp_none", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/inventory/components/{id}/assign":     {"POST", "/api/v1/inventory/components/cmp_none/assign", `{"project":"no-such-project"}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/inventory/components/{id}/confirm":    {"POST", "/api/v1/inventory/components/cmp_none/confirm", `{"project":"no-such-project"}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/inventory/components/{id}/unassign":   {"POST", "/api/v1/inventory/components/cmp_none/unassign", `{"project":"no-such-project"}`, [6]int{401, 403, 403, 403, 403, 404}},
	"GET /api/v1/inventory/components/{id}/suggestions": {"GET", "/api/v1/inventory/components/cmp_none/suggestions", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/inventory/rules":                       {"GET", "/api/v1/inventory/rules", "", [6]int{401, 200, 200, 200, 200, 200}},
	"POST /api/v1/inventory/rules":                      {"POST", "/api/v1/inventory/rules", `{}`, [6]int{401, 403, 403, 403, 403, 400}},
	"DELETE /api/v1/inventory/rules/{id}":               {"DELETE", "/api/v1/inventory/rules/rul_none", "", [6]int{401, 403, 403, 403, 403, 404}},
	"GET /api/v1/inventory/connection":                  {"GET", "/api/v1/inventory/connection", "", [6]int{401, 403, 403, 403, 403, 200}},
	"PUT /api/v1/inventory/connection":                  {"PUT", "/api/v1/inventory/connection", `{"provider":"builtin"}`, [6]int{401, 403, 403, 403, 403, 200}},
	"POST /api/v1/inventory/sync":                       {"POST", "/api/v1/inventory/sync", "", [6]int{401, 403, 403, 403, 403, 200}},
	"GET /api/v1/inventory/services":                    {"GET", "/api/v1/inventory/services", "", [6]int{401, 403, 403, 403, 403, 200}},
	"POST /api/v1/inventory/import":                     {"POST", "/api/v1/inventory/import", `{}`, [6]int{401, 403, 403, 403, 403, 400}},
	"GET /api/v1/inventory/conflicts":                   {"GET", "/api/v1/inventory/conflicts", "", [6]int{401, 403, 403, 403, 403, 200}},
	"POST /api/v1/inventory/conflicts/{id}/resolve":     {"POST", "/api/v1/inventory/conflicts/dif_none/resolve", "", [6]int{401, 403, 403, 403, 403, 404}},
	"POST /api/v1/units/{name}/changes":                 {"POST", "/api/v1/units/no-such-project/changes", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/units/{name}/incidents":               {"POST", "/api/v1/units/no-such-project/incidents", `{}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/inventory/incidents/{id}/close":       {"POST", "/api/v1/inventory/incidents/inc_none/close", "", [6]int{401, 403, 403, 403, 403, 404}},
	"GET /api/v1/changes":                               {"GET", "/api/v1/changes", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/changes/{id}":                          {"GET", "/api/v1/changes/chg_none", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/changes/{id}/approve":                 {"POST", "/api/v1/changes/chg_none/approve", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/changes/{id}/reject":                  {"POST", "/api/v1/changes/chg_none/reject", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/changes/{id}/cancel":                  {"POST", "/api/v1/changes/chg_none/cancel", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/changes/{id}/emergency":               {"POST", "/api/v1/changes/chg_none/emergency", `{"reason":"down"}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/changes/{id}/review":                  {"POST", "/api/v1/changes/chg_none/review", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/change-policy":                         {"GET", "/api/v1/change-policy", "", [6]int{401, 200, 200, 200, 200, 200}},
	"PUT /api/v1/change-policy":                         {"PUT", "/api/v1/change-policy", `{}`, [6]int{401, 403, 403, 403, 403, 200}},
	"GET /api/v1/change-templates":                      {"GET", "/api/v1/change-templates", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/change-calendar":                       {"GET", "/api/v1/change-calendar", "", [6]int{401, 200, 200, 200, 200, 200}},
	"GET /api/v1/change-freezes":                        {"GET", "/api/v1/change-freezes", "", [6]int{401, 200, 200, 200, 200, 200}},
	"POST /api/v1/change-freezes":                       {"POST", "/api/v1/change-freezes", `{"starts_at":"2026-12-20","ends_at":"2026-12-21","reason":"holidays"}`, [6]int{401, 403, 403, 403, 403, 201}},
	"DELETE /api/v1/change-freezes/{id}":                {"DELETE", "/api/v1/change-freezes/frz_none", "", [6]int{401, 403, 403, 403, 403, 404}},
	"GET /api/v1/incidents":                             {"GET", "/api/v1/incidents", "", [6]int{401, 200, 200, 200, 200, 200}},
	"POST /api/v1/incidents":                            {"POST", "/api/v1/incidents", `{"project":"no-such-project","title":"down"}`, [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/incidents/{id}":                        {"GET", "/api/v1/incidents/inc_none", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/incidents/{id}/confirm":               {"POST", "/api/v1/incidents/inc_none/confirm", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/incidents/{id}/link":                  {"POST", "/api/v1/incidents/inc_none/link", `{"change":"chg_none"}`, [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/incidents/{id}/mitigate":              {"POST", "/api/v1/incidents/inc_none/mitigate", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/incidents/{id}/resolve":               {"POST", "/api/v1/incidents/inc_none/resolve", "", [6]int{401, 404, 404, 404, 404, 404}},
	"POST /api/v1/incidents/{id}/rollback":              {"POST", "/api/v1/incidents/inc_none/rollback", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/units/{name}/evidence":                 {"GET", "/api/v1/units/no-such-project/evidence", "", [6]int{401, 404, 404, 404, 404, 404}},
	"GET /api/v1/project-candidates":                    {"GET", "/api/v1/project-candidates", "", [6]int{401, 403, 403, 403, 403, 200}},
	"POST /api/v1/unit-moves/preview":                   {"POST", "/api/v1/unit-moves/preview", `{"flights":["pay-api"],"to":""}`, [6]int{401, 403, 403, 403, 403, 404}},
	"POST /api/v1/unit-moves":                           {"POST", "/api/v1/unit-moves", `{"flights":["pay-api"],"to":""}`, [6]int{401, 403, 403, 403, 403, 404}},
	"GET /api/v1/unit-organize":                         {"GET", "/api/v1/unit-organize", "", [6]int{401, 403, 403, 403, 403, 200}},
	"POST /api/v1/unit-organize":                        {"POST", "/api/v1/unit-organize", `{"groups":[]}`, [6]int{401, 403, 403, 403, 403, 400}},
	"POST /api/v1/unit-organize/undo":                   {"POST", "/api/v1/unit-organize/undo", `{"homes":{}}`, [6]int{401, 403, 403, 403, 403, 200}},
	"GET /api/v1/config/{kind}":                         {"GET", "/api/v1/config/projects", "", [6]int{401, 403, 403, 403, 403, 200}},
	"GET /api/v1/config/{kind}/{obj}":                   {"GET", "/api/v1/config/projects/nope", "", [6]int{401, 403, 403, 403, 403, 404}},
	"GET /api/v1/config/{kind}/{obj}/history": {"GET", "/api/v1/config/projects/nope/history", "",
		[6]int{401, 403, 403, 403, 403, 200}},
	"GET /api/v1/config/effective/{project}": {"GET", "/api/v1/config/effective/nope", "", [6]int{401, 403, 403, 403, 403, 404}},
	"POST /api/v1/config/import": {"POST", "/api/v1/config/import", `{"text":"libraries: []\n"}`,
		[6]int{401, 403, 403, 403, 403, 200}},
	"POST /api/v1/config/validate": {"POST", "/api/v1/config/validate", `{"changes":[{"kind":"units","name":"m","spec":{}}]}`,
		[6]int{401, 403, 403, 403, 403, 200}},
	"POST /api/v1/config/check/repository": {"POST", "/api/v1/config/check/repository", `{"repo":"/nonexistent/none"}`,
		[6]int{401, 403, 403, 403, 403, 200}},
	"POST /api/v1/config/check/signin": {"POST", "/api/v1/config/check/signin", `{"issuer":"not a url"}`,
		[6]int{401, 403, 403, 403, 403, 200}},
	"POST /api/v1/config/apply": {"POST", "/api/v1/config/apply", `{"changes":[{"kind":"units","name":"matrix-a","spec":{}}]}`,
		[6]int{401, 403, 403, 403, 403, 200}},
	"POST /api/v1/config/{kind}": {"POST", "/api/v1/config/units", `{"name":"matrix-b","spec":{"display_name":"Matrix"}}`,
		[6]int{401, 403, 403, 403, 403, 201}},
	"PUT /api/v1/config/{kind}/{obj}": {"PUT", "/api/v1/config/units/matrix-c", `{"spec":{}}`,
		[6]int{401, 403, 403, 403, 403, 201}},
	"DELETE /api/v1/config/{kind}/{obj}": {"DELETE", "/api/v1/config/units/nope", "", [6]int{401, 403, 403, 403, 403, 404}},
	"POST /api/v1/config/{kind}/{obj}/restore": {"POST", "/api/v1/config/units/nope/restore", "",
		[6]int{401, 403, 403, 403, 403, 404}},
}

// draftBody starts a draft run that waits for an approval, so it needs no
// runner.
const draftBody = `{"ref": "main", "pipeline": "pipeline: app\nsteps:\n  gate: {kind: approval, message: Ship it}\n"}`

// The routes anyone may call without signing in. Anything else must need
// an identity (or the runner token).
var publicRoutes = []string{"GET /healthz", "GET /readyz", "GET /schema/pipeline.json", "GET /auth/login", "GET /auth/callback", "POST /auth/logout", "GET /api/v1/info", "GET /.well-known/launchway/signing-key.pub", "GET /notices/unsubscribe", "POST /notices/unsubscribe", "GET /public/badges/{name}/status.svg", "GET /public/badges/{name}/release.svg",
	"GET /hosted/{link}/{path...}", "GET /access/f/open/{token}", "GET /access/f/start/{token}", "GET /access/f/s/{sid}/{path...}", "HEAD /access/f/s/{sid}/{path...}", "POST /access/f/s/{sid}/{path...}", "PUT /access/f/s/{sid}/{path...}", "PATCH /access/f/s/{sid}/{path...}", "DELETE /access/f/s/{sid}/{path...}", "OPTIONS /access/f/s/{sid}/{path...}", "GET /api/sdk/v1/ruleset", "GET /ofrep/v1/configuration", "POST /ofrep/v1/evaluate/flags/{key}", "POST /ofrep/v1/evaluate/flags", "OPTIONS /ofrep/v1/evaluate/flags/{key}", "OPTIONS /ofrep/v1/evaluate/flags", "GET /flagd/v1/flags", "GET /api/sdk/v1/stream", "POST /api/sdk/v1/evaluate", "OPTIONS /api/sdk/v1/evaluate", "POST /api/sdk/v1/telemetry", "POST /api/runner/v2/join", "POST /api/runner/v2/token", "POST /api/runner/v2/rotate", "GET /api/state/v1/{project}/{workspace}", "POST /api/state/v1/{project}/{workspace}", "PUT /api/state/v1/{project}/{workspace}", "DELETE /api/state/v1/{project}/{workspace}",
	"POST /api/v1/outside-hosts/{name}/webhook", "LOCK /api/state/v1/{project}/{workspace}/lock", "UNLOCK /api/state/v1/{project}/{workspace}/lock"}

// Every registered route must be in the permission table, and the table
// must not list routes that no longer exist.
func TestEveryRouteIsInThePermissionTable(t *testing.T) {
	var registered, open []string
	for _, rt := range (&Server{}).routes() {
		registered = append(registered, rt.pattern)
		if rt.access == public {
			open = append(open, rt.pattern)
		}
		if _, ok := permissionTable[rt.pattern]; !ok {
			t.Errorf("route %q is not in the permission table in access_test.go; add a row saying who may call it", rt.pattern)
		}
		if strings.HasPrefix(rt.pattern, "POST ") || strings.HasPrefix(rt.pattern, "DELETE ") {
			if rt.audit == "" && rt.access != public && rt.access != runnerOnly && rt.pattern != "POST /api/v1/validate" && rt.pattern != "POST /api/v1/access/sessions/{sid}/input" /* every keystroke: the session's start and end are in the Logbook */ && rt.pattern != "POST /api/v1/import/pipeline" && rt.pattern != "POST /api/v1/config/validate" && !strings.HasPrefix(rt.pattern, "POST /api/v1/config/check/") && !strings.HasSuffix(rt.pattern, "/git-upload-pack") && !strings.HasSuffix(rt.pattern, "/inputs/resolve") && !strings.HasSuffix(rt.pattern, "/inputs/validate") {
				t.Errorf("route %q changes something but records nothing in the audit log", rt.pattern)
			}
		}
	}
	for p := range permissionTable {
		if !slices.Contains(registered, p) {
			t.Errorf("the permission table lists %q, which is not a route", p)
		}
	}
	sort.Strings(open)
	want := slices.Clone(publicRoutes)
	sort.Strings(want)
	if !slices.Equal(open, want) {
		t.Errorf("public routes are %v, want %v", open, want)
	}
}

// statusOf sends a request and returns its status without reading the
// body, which for the live stream never ends.
func (b *browser) statusOf(method, url, body string, header ...string) int {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, url, strings.NewReader(body))
	if err != nil {
		b.t.Fatal(err)
	}
	if method != http.MethodGet {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(csrfHeader, "1")
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := b.client.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func TestPermissionMatrix(t *testing.T) {
	e := setupAuth(t, envOpts{mcp: &MCPOptions{}})
	pay := e.startRun(t, "pay-api")
	e.startRun(t, "web")
	evs, err := e.eng.EventLog(engine.EventFilter{Project: "pay-api"})
	if err != nil || len(evs) == 0 {
		t.Fatalf("the run left no event: %v %v", evs, err)
	}
	evt := evs[0].ID
	patterns := make([]string, 0, len(permissionTable))
	for p := range permissionTable {
		if p != "POST /auth/logout" {
			patterns = append(patterns, p)
		}
	}
	sort.Strings(patterns)
	patterns = append(patterns, "POST /auth/logout") // last: it signs the person out

	for i, user := range matrixPeople {
		b := newBrowser(t)
		name := user
		if user == "" {
			name = "(not signed in)"
		} else {
			b = e.signIn(t, user)
		}
		for _, p := range patterns {
			row := permissionTable[p]
			got := b.statusOf(row.method, e.srv.URL+strings.ReplaceAll(strings.ReplaceAll(row.path, "{pay}", pay), "{evt}", evt), row.body)
			want := row.want[i]
			ok := got == want
			if want == allowed {
				ok = got != 401 && got != 403 && got != 404 && got < 500
			}
			if !ok {
				t.Errorf("%s: %s gave %d, want %s", name, p, got, describe(want))
			}
		}
	}

	// The runner token opens the runner API and nothing else.
	b := newBrowser(t)
	if got := b.statusOf("POST", e.srv.URL+"/api/runner/v1/runs", `{"ids":[]}`, bearer("runner-secret")...); got != 200 {
		t.Errorf("runner API with the runner token: %d", got)
	}
	if got := b.statusOf("POST", e.srv.URL+"/api/runner/v1/warm", `{"runner":{"id":"r"},"limit":5}`, bearer("runner-secret")...); got != 200 {
		t.Errorf("the warm images call with the runner token: %d", got)
	}
	if got := b.statusOf("GET", e.srv.URL+"/api/v1/runs", "", "Authorization", "Bearer runner-secret"); got != 401 {
		t.Errorf("UI API with the runner token: %d", got)
	}
}

func describe(code int) string {
	if code == allowed {
		return "anything the permission check lets through"
	}
	return fmt.Sprint(code)
}

// Lists show only what the caller may see.
func TestListsAreFiltered(t *testing.T) {
	e := setupAuth(t, envOpts{})
	pay, web := e.startRun(t, "pay-api"), e.startRun(t, "web")
	type views struct{ runs, projects, approvals []string }
	see := func(user string) views {
		b := e.signIn(t, user)
		var v views
		var runs []engine.RunSummary
		b.get(e.srv.URL+"/api/v1/runs").json(t, &runs)
		for _, r := range runs {
			v.runs = append(v.runs, r.ID)
		}
		var projects []struct{ Name string }
		b.get(e.srv.URL+"/api/v1/projects").json(t, &projects)
		for _, p := range projects {
			v.projects = append(v.projects, p.Name)
		}
		var approvals []engine.Approval
		b.get(e.srv.URL+"/api/v1/approvals").json(t, &approvals)
		for _, a := range approvals {
			v.approvals = append(v.approvals, a.RunID)
		}
		// Asking for another project's runs by name shows nothing either.
		var filtered []engine.RunSummary
		b.get(e.srv.URL+"/api/v1/runs?project=web").json(t, &filtered)
		for _, r := range filtered {
			if r.Project != "web" || !slices.Contains(v.runs, r.ID) {
				t.Errorf("%s: ?project=web gave %s of %s", user, r.ID, r.Project)
			}
		}
		return v
	}
	for user, want := range map[string]views{
		"nobody": {},
		"vic":    {[]string{pay}, []string{"pay-api"}, []string{pay}},
		"dana":   {[]string{web}, []string{"web"}, []string{web}},
		"ada":    {[]string{web, pay}, []string{"pay-api", "web"}, []string{web, pay}},
	} {
		got := see(user)
		if !slices.Equal(got.runs, want.runs) || !slices.Equal(got.projects, want.projects) || !slices.Equal(got.approvals, want.approvals) {
			t.Errorf("%s sees %+v, want %+v", user, got, want)
		}
	}
}

// sse reads a live stream in the background.
type sse struct {
	mu     sync.Mutex
	events []string // "type project" for run events, "type" for others
	done   chan struct{}
	cancel context.CancelFunc
	status int
}

func (b *browser) stream(t *testing.T, url string) *sse {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	resp, err := b.client.Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	s := &sse{done: make(chan struct{}), cancel: cancel, status: resp.StatusCode}
	t.Cleanup(func() { cancel(); <-s.done })
	go func() {
		defer close(s.done)
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		typ := ""
		for sc.Scan() {
			line := sc.Text()
			if v, ok := strings.CutPrefix(line, "event: "); ok {
				typ = v
			}
			if v, ok := strings.CutPrefix(line, "data: "); ok {
				var d struct{ Project string }
				json.Unmarshal([]byte(v), &d)
				s.mu.Lock()
				s.events = append(s.events, strings.TrimSpace(typ+" "+d.Project))
				s.mu.Unlock()
			}
		}
	}()
	return s
}

func (s *sse) seen() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.events)
}

// The live stream delivers only runs the caller may see, and stops when
// their session ends.
func TestLiveStreamIsFiltered(t *testing.T) {
	e := setupAuth(t, envOpts{ping: 50 * time.Millisecond})
	streams := map[string]*sse{}
	for _, user := range []string{"nobody", "vic", "dana", "ada"} {
		streams[user] = e.signIn(t, user).stream(t, e.srv.URL+"/api/v1/stream")
	}
	pay, web := e.startRun(t, "pay-api"), e.startRun(t, "web")
	want := map[string][]string{"vic": {"run pay-api"}, "dana": {"run web"}, "ada": {"run pay-api", "run web"}, "nobody": nil}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && len(streams["ada"].seen()) < 2 {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond) // anything that should not arrive has had time to
	for user, s := range streams {
		got := slices.Compact(slices.Sorted(slices.Values(s.seen())))
		if !slices.Equal(got, want[user]) {
			t.Errorf("%s saw %v, want %v", user, got, want[user])
		}
	}

	// One run's stream, steps and logs included, needs the right to see it.
	vic := e.signIn(t, "vic")
	if s := vic.stream(t, e.srv.URL+"/api/v1/stream?run="+web); s.status != http.StatusNotFound {
		t.Errorf("vic streaming a web run: %d", s.status)
	}
	own := vic.stream(t, e.srv.URL+"/api/v1/stream?run="+pay)
	if own.status != http.StatusOK {
		t.Fatalf("vic streaming a pay-api run: %d", own.status)
	}

	// Signing out ends the streams that session opened.
	if r := vic.do(http.MethodPost, e.srv.URL+"/auth/logout", ""); r.status != http.StatusNoContent {
		t.Fatalf("logout: %d", r.status)
	}
	select {
	case <-own.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream went on after signing out")
	}
}

// Rights are checked against the project of the run itself, whatever the
// URL claims.
func TestRunRoutesUseTheRunsProject(t *testing.T) {
	e := setupAuth(t, envOpts{})
	web := e.startRun(t, "web")
	otto := e.signIn(t, "otto") // operator of pay-* only
	for _, path := range []string{"/api/v1/runs/" + web, "/api/v1/runs/" + web + "/events", "/api/v1/runs/" + web + "/steps/gate/logs"} {
		r := otto.get(e.srv.URL + path)
		if r.status != http.StatusNotFound || !strings.Contains(string(r.body), "not found: run "+web) {
			t.Errorf("%s: %d %s", path, r.status, r.body)
		}
	}
	// A run that does not exist looks the same as one that may not be seen.
	missing := otto.get(e.srv.URL + "/api/v1/runs/run_doesnotexist")
	hidden := otto.get(e.srv.URL + "/api/v1/runs/" + web)
	if missing.status != hidden.status || strings.ReplaceAll(string(hidden.body), web, "X") != strings.ReplaceAll(string(missing.body), "run_doesnotexist", "X") {
		t.Errorf("missing %d %s, hidden %d %s", missing.status, missing.body, hidden.status, hidden.body)
	}
	if r := otto.do(http.MethodPost, e.srv.URL+"/api/v1/runs/"+web+"/steps/gate/approve", ""); r.status != http.StatusNotFound {
		t.Errorf("approving another team's run: %d", r.status)
	}
	if d, _ := e.eng.GetRun(web); stepStatus(d, "gate") != engine.StepWaitingS {
		t.Errorf("the gate is %s", stepStatus(d, "gate"))
	}
}

// With sign-in on, the person who started a run may not approve it.
func TestSelfApprovalWithSignIn(t *testing.T) {
	e := setupAuth(t, envOpts{})
	otto := e.signIn(t, "otto")
	r := otto.do(http.MethodPost, e.srv.URL+"/api/v1/projects/pay-api/runs", `{"ref":"main"}`)
	var run engine.RunSummary
	r.json(t, &run)
	if run.Actor != "otto" {
		t.Fatalf("the run was started by %q", run.Actor)
	}
	base := e.srv.URL + "/api/v1/runs/" + run.ID + "/steps/gate/"
	if r := otto.do(http.MethodPost, base+"approve", ""); r.status != http.StatusForbidden {
		t.Fatalf("approving your own run: %d %s", r.status, r.body)
	}
	ada := e.signIn(t, "ada")
	if r := ada.do(http.MethodPost, base+"approve", `{"comment":"looks good"}`); r.status != http.StatusOK {
		t.Fatalf("someone else approving: %d %s", r.status, r.body)
	}
	d, _ := e.eng.GetRun(run.ID)
	if d.StepList[0].DecidedBy != "ada" {
		t.Fatalf("decided by %q", d.StepList[0].DecidedBy)
	}
}
