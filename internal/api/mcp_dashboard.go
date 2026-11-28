package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type dashboardIn struct {
	Action string          `json:"action,omitempty" jsonschema:"get (default), widgets, set, reset, get_role, set_role or reset_role"`
	Role   string          `json:"role,omitempty" jsonschema:"developer, team-lead, approver or administrator: which role's default get shows, and which one get_role, set_role and reset_role act on"`
	Layout json.RawMessage `json:"layout,omitempty" jsonschema:"for set and set_role: {\"widgets\":[{\"id\":\"needs\",\"size\":\"m\",\"scope\":\"mine\"}]}; widgets lists the ids, sizes and scopes"`
}

type dashboardOut struct {
	Result any `json:"result" jsonschema:"what the API answered"`
}

func addDashboardTool(srv *mcp.Server, c *mcpCall) {
	addTool(srv, c, &mcp.Tool{Name: "dashboard", Annotations: changes("Home dashboard", true, false),
		Description: "The widgets on the {Home} page. action get (default) reads this person's arrangement and the default of a role; widgets lists the catalog (each widget's sizes, scopes and data source); set replaces this person's arrangement and reset goes back to the role's default; get_role, set_role and reset_role read and change a role's default and need an administrator (audited)."},
		mcpCallTimeout, dashboard)
}

func dashboard(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in dashboardIn) (dashboardOut, error) {
	var method, path string
	var body any
	q := ""
	if in.Role != "" {
		q = "?role=" + url.QueryEscape(in.Role)
	}
	switch in.Action {
	case "", "get":
		method, path = http.MethodGet, "/api/v1/me/dashboard"+q
	case "widgets":
		method, path = http.MethodGet, "/api/v1/dashboard/widgets"
	case "set":
		method, path, body = http.MethodPut, "/api/v1/me/dashboard"+q, in.Layout
	case "reset":
		method, path = http.MethodDelete, "/api/v1/me/dashboard"+q
	case "get_role":
		method, path = http.MethodGet, "/api/v1/dashboards/roles/"+url.PathEscape(in.Role)
	case "set_role":
		method, path, body = http.MethodPut, "/api/v1/dashboards/roles/"+url.PathEscape(in.Role), in.Layout
	case "reset_role":
		method, path = http.MethodDelete, "/api/v1/dashboards/roles/"+url.PathEscape(in.Role)
	default:
		return dashboardOut{}, fmt.Errorf("unknown action %q", in.Action)
	}
	var out any
	if err := c.apiJSON(ctx, "dashboard", method, path, body, &out); err != nil {
		return dashboardOut{}, err
	}
	return dashboardOut{Result: out}, nil
}
