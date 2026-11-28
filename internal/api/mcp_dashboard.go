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
	Action  string          `json:"action,omitempty" jsonschema:"get (default), widgets, set, reset, get_role, set_role, reset_role; shared, share, unshare, use, unfollow (layouts shared with a Project); custom_list, custom_create, custom_update, custom_delete, custom_data (custom widgets)"`
	Project string          `json:"project,omitempty" jsonschema:"for shared, share, unshare and use: the Project whose shared layout it is"`
	Scope   string          `json:"scope,omitempty" jsonschema:"a level below Home (project, application, environment, repository or pipeline) for get, set, reset, widgets, get_role, set_role and reset_role"`
	ScopeID string          `json:"scope_id,omitempty" jsonschema:"with scope: what the layout is for, such as web or web/prod"`
	Mode    string          `json:"mode,omitempty" jsonschema:"for use: adopt (a copy of your own) or follow (kept in sync until you arrange your own)"`
	Name    string          `json:"name,omitempty" jsonschema:"for share: what the shared layout is called"`
	ID      string          `json:"id,omitempty" jsonschema:"for custom_update, custom_delete and custom_data: the id of the custom widget (x-...)"`
	Widget  json.RawMessage `json:"widget,omitempty" jsonschema:"for custom_create and custom_update: {\"title\",\"view\":\"list|number|chart|table|line-of-changes\",\"sizes\":[\"m\"],\"audience\":\"person|project|organization\",\"project\",\"settings\",\"source\":{\"kind\":\"query|insights|code\",...}}; custom_list shows the entities, filters and metrics a source may use"`
	Role    string          `json:"role,omitempty" jsonschema:"developer, team-lead, approver or administrator: which role's default get shows, and which one get_role, set_role and reset_role act on"`
	Layout  json.RawMessage `json:"layout,omitempty" jsonschema:"for set and set_role: {\"widgets\":[{\"id\":\"needs\",\"size\":\"m\",\"scope\":\"mine\"}]}; widgets lists the ids, sizes and scopes"`
}

type dashboardOut struct {
	Result any `json:"result" jsonschema:"what the API answered"`
}

func addDashboardTool(srv *mcp.Server, c *mcpCall) {
	addTool(srv, c, &mcp.Tool{Name: "dashboard", Annotations: changes("Home dashboard", true, false),
		Description: "The widgets on the {Home} page. action get (default) reads this person's arrangement and the default of a role; widgets lists the catalog (each widget's question, sizes, scopes and levels); set replaces this person's arrangement and reset goes back to the role's default; get_role, set_role and reset_role read and change a role's default and need an administrator (audited). shared, share and unshare read, set and remove the layout a Project's lead shares with it; use adopts it (a copy) or follows it (kept in sync until you arrange your own) and unfollow stops following. custom_list, custom_create, custom_update, custom_delete and custom_data manage widgets made from a definition (a query, an Insights measure or a lookup step) and read what one shows."},
		mcpCallTimeout, dashboard)
}

func dashboard(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in dashboardIn) (dashboardOut, error) {
	var method, path string
	var body any
	q, sc := "", ""
	if in.Role != "" {
		q = "?role=" + url.QueryEscape(in.Role)
	}
	if in.Scope != "" {
		sc = "scope=" + url.QueryEscape(in.Scope) + "&id=" + url.QueryEscape(in.ScopeID)
		if q == "" {
			q = "?" + sc
		} else {
			q += "&" + sc
		}
	}
	switch in.Action {
	case "", "get":
		method, path = http.MethodGet, "/api/v1/me/dashboard"+q
	case "widgets":
		method, path = http.MethodGet, "/api/v1/dashboard/widgets"+scopeQuery(in.Scope)
	case "set":
		method, path, body = http.MethodPut, "/api/v1/me/dashboard"+q, in.Layout
	case "reset":
		method, path = http.MethodDelete, "/api/v1/me/dashboard"+q
	case "get_role":
		method, path = http.MethodGet, "/api/v1/dashboards/roles/"+url.PathEscape(in.Role)+scopeQuery(in.Scope)
	case "set_role":
		method, path, body = http.MethodPut, "/api/v1/dashboards/roles/"+url.PathEscape(in.Role)+scopeQuery(in.Scope), in.Layout
	case "reset_role":
		method, path = http.MethodDelete, "/api/v1/dashboards/roles/"+url.PathEscape(in.Role)+scopeQuery(in.Scope)
	case "shared":
		method, path = http.MethodGet, "/api/v1/projects/"+url.PathEscape(in.Project)+"/dashboard"
	case "share":
		b := map[string]any{"name": in.Name}
		if in.Layout != nil { // without one, the caller's own arrangement is shared
			b["layout"] = in.Layout
		}
		method, path, body = http.MethodPut, "/api/v1/projects/"+url.PathEscape(in.Project)+"/dashboard", b
	case "unshare":
		method, path = http.MethodDelete, "/api/v1/projects/"+url.PathEscape(in.Project)+"/dashboard"
	case "use":
		method, path, body = http.MethodPost, "/api/v1/me/dashboard/shared"+q, map[string]string{"project": in.Project, "mode": in.Mode}
	case "unfollow":
		method, path = http.MethodDelete, "/api/v1/me/dashboard/shared"+q
	case "custom_list":
		method, path = http.MethodGet, "/api/v1/dashboard/custom-widgets"
	case "custom_create":
		method, path, body = http.MethodPost, "/api/v1/dashboard/custom-widgets", in.Widget
	case "custom_update":
		method, path, body = http.MethodPut, "/api/v1/dashboard/custom-widgets/"+url.PathEscape(in.ID), in.Widget
	case "custom_delete":
		method, path = http.MethodDelete, "/api/v1/dashboard/custom-widgets/"+url.PathEscape(in.ID)
	case "custom_data":
		method, path = http.MethodGet, "/api/v1/dashboard/custom-widgets/"+url.PathEscape(in.ID)+"/data"
	default:
		return dashboardOut{}, fmt.Errorf("unknown action %q", in.Action)
	}
	var out any
	if err := c.apiJSON(ctx, "dashboard", method, path, body, &out); err != nil {
		return dashboardOut{}, err
	}
	return dashboardOut{Result: out}, nil
}

func scopeQuery(scope string) string {
	if scope == "" {
		return ""
	}
	return "?scope=" + url.QueryEscape(scope)
}
