package api

// The MCP tools for application configuration (schema 80). Each calls the
// same routes as the API, so the answer for a caller is the API's: the same
// permissions, the same safeguards (a reason, an approval in a protected
// environment, never for a retreat), the same audit. No tool makes, rotates or
// shows an application key: a secret must not pass through an agent's context.
// Keys are made in the web page or with `launchway config app keys`.

import (
	"context"
	"net/http"
	"net/url"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type cfApp struct {
	Project string `json:"project" jsonschema:"the Repository's name, as list_projects gives it"`
	Service string `json:"service" jsonschema:"the application: one service of the Repository"`
}

type cfSetting struct {
	cfApp
	Setting string `json:"setting" jsonschema:"the setting's name, such as db.pool_size"`
}

func cfPath(app cfApp, tail string) string {
	return apiPath("/api/v1/projects/%s/applications/%s/config", app.Project, app.Service) + tail
}

func addAppConfigTools(srv *mcp.Server, c *mcpCall) {
	addTool(srv, c, &mcp.Tool{Name: "list_app_config", Annotations: readOnly("List an application's configuration"),
		Description: "An application's settings (type, mode static or live, rules, safe value) and, when an environment is given, each setting's value there with the rule that decided it, plus the changes waiting for approval. Secrets are only references."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in struct {
			cfApp
			Environment string `json:"environment,omitempty" jsonschema:"the environment whose values to show"`
			Zone        string `json:"zone,omitempty" jsonschema:"a zone within it"`
		}) (map[string]any, error) {
			return tg(ctx, c, "list_app_config", http.MethodGet, cfPath(in.cfApp, "")+"?"+url.Values{"environment": {in.Environment}, "zone": {in.Zone}}.Encode(), nil)
		})
	addTool(srv, c, &mcp.Tool{Name: "explain_app_config", Annotations: readOnly("Why a setting has its value"),
		Description: "The value of one setting in an environment (and zone) and the layer that decided it, every layer it shadowed and why, in one rule: the nearer owner wins, then the more specific place."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in struct {
			cfSetting
			Environment string `json:"environment" jsonschema:"the environment, such as production"`
			Zone        string `json:"zone,omitempty" jsonschema:"a zone within it"`
		}) (map[string]any, error) {
			return tg(ctx, c, "explain_app_config", http.MethodGet, cfPath(in.cfApp, "/explain/"+url.PathEscape(in.Setting))+"?"+url.Values{"environment": {in.Environment}, "zone": {in.Zone}}.Encode(), nil)
		})
	addTool(srv, c, &mcp.Tool{Name: "compare_app_config", Annotations: readOnly("Compare two environments' configuration"),
		Description: "What differs between two environments of an application: settings only in one, and those with different values."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in struct {
			cfApp
			From string `json:"from" jsonschema:"the first environment"`
			To   string `json:"to" jsonschema:"the second environment"`
			Zone string `json:"zone,omitempty" jsonschema:"a zone within the environment, such as eu-west"`
		}) (map[string]any, error) {
			return tg(ctx, c, "compare_app_config", http.MethodGet, cfPath(in.cfApp, "/compare")+"?"+url.Values{"from": {in.From}, "to": {in.To}, "zone": {in.Zone}}.Encode(), nil)
		})
	addTool(srv, c, &mcp.Tool{Name: "app_config_history", Annotations: readOnly("An application's configuration history"),
		Description: "Every change to an application's settings, newest first: who, when, why, how, the value before and after, whether it was a retreat, whether it was approved, and the change record it made."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in struct {
			cfApp
			Setting     string `json:"setting,omitempty" jsonschema:"only this setting"`
			Environment string `json:"environment,omitempty" jsonschema:"only this environment"`
		}) (map[string]any, error) {
			return tg(ctx, c, "app_config_history", http.MethodGet, cfPath(in.cfApp, "/history")+"?"+url.Values{"setting": {in.Setting}, "environment": {in.Environment}}.Encode(), nil)
		})
	addTool(srv, c, &mcp.Tool{Name: "app_config_delivery", Annotations: readOnly("How configuration is delivered and whether it drifted"),
		Description: "For each place an application's static settings are delivered to: the runtime, the strategy, whether the runtime is behind, and what differs between what Launchway holds and what the cluster holds (drift)."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in cfApp) (map[string]any, error) {
			return tg(ctx, c, "app_config_delivery", http.MethodGet, cfPath(in, "/delivery"), nil)
		})
	addTool(srv, c, &mcp.Tool{Name: "render_app_config", Annotations: readOnly("Render an application's static settings as a file"),
		Description: "The static settings of an application in an environment as a file (env, properties, json or yaml), with a step template that puts it on a virtual machine, a host built from an image or a function."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in struct {
			cfApp
			Environment string `json:"environment" jsonschema:"the environment, such as production"`
			Zone        string `json:"zone,omitempty" jsonschema:"a zone within the environment, such as eu-west"`
			Format      string `json:"format,omitempty" jsonschema:"env, properties, json or yaml"`
		}) (map[string]any, error) {
			return tg(ctx, c, "render_app_config", http.MethodGet, cfPath(in.cfApp, "/render")+"?"+url.Values{"environment": {in.Environment}, "zone": {in.Zone}, "format": {in.Format}}.Encode(), nil)
		})
	addTool(srv, c, &mcp.Tool{Name: "list_app_config_keys", Annotations: readOnly("List an application's keys"),
		Description: "The keys applications read live settings and toggles with (OFREP and flagd): name, prefix, expiry, last use. Never a secret; keys are made and rotated in the web page or with the CLI. Needs the operator role."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in struct {
			cfApp
			Environment string `json:"environment,omitempty" jsonschema:"the environment, such as production"`
		}) (map[string]any, error) {
			return tg(ctx, c, "list_app_config_keys", http.MethodGet, cfPath(in.cfApp, "/keys")+"?"+url.Values{"environment": {in.Environment}}.Encode(), nil)
		})
	addTool(srv, c, &mcp.Tool{Name: "list_app_config_changes_waiting", Annotations: readOnly("Configuration changes waiting for approval"),
		Description: "Changes to configuration that a protected environment holds until someone other than the person who asked approves them."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in tgProject) (map[string]any, error) {
			return tg(ctx, c, "list_app_config_changes_waiting", http.MethodGet, apiPath("/api/v1/projects/%s/config-changes", in.Project), nil)
		})
	if c.mayOperate {
		addAppConfigChangeTools(srv, c)
	}
}

func addAppConfigChangeTools(srv *mcp.Server, c *mcpCall) {
	addTool(srv, c, &mcp.Tool{Name: "define_app_config", Annotations: changes("Define a setting", false, true),
		Description: "Make or change a setting's definition: type (string, number, bool, json, duration, secret), mode (static: delivered to the runtime; live: also served over OpenFeature), rules (regex, min, max, min_length, max_length, enum, min_duration, max_duration, schema for json) and a safe value for retreats. A secret setting holds a reference such as vault://team/app#key, never the secret. Audited."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in struct {
			cfSetting
			Type        string         `json:"type" jsonschema:"string, number, bool, json, duration or secret"`
			Mode        string         `json:"mode,omitempty" jsonschema:"static (the default) or live"`
			Description string         `json:"description,omitempty" jsonschema:"one line saying what the setting is for"`
			Rules       map[string]any `json:"rules,omitempty" jsonschema:"rules the value must satisfy: regex, min, max, min_length, max_length, enum, min_duration, max_duration, schema"`
			Safe        any            `json:"safe,omitempty" jsonschema:"the declared safe value: what a retreat goes back to"`
			Reason      string         `json:"reason,omitempty" jsonschema:"why the change is made; safeguards require it"`
		}) (map[string]any, error) {
			return tg(ctx, c, "define_app_config", http.MethodPut, cfPath(in.cfApp, "/settings/"+url.PathEscape(in.Setting)),
				map[string]any{"type": in.Type, "mode": in.Mode, "description": in.Description, "rules": in.Rules, "safe": in.Safe, "reason": in.Reason})
		})
	addTool(srv, c, &mcp.Tool{Name: "set_app_config", Annotations: changes("Change a setting's value", false, true),
		Description: "Set a setting's value for an environment (and zone), or unset it. A reason is required, the value is checked against the setting's rules, and in a protected environment an advance waits for another person's approval (the answer says so). owner repository makes it a default for every application of the Repository. Audited."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in struct {
			cfSetting
			Environment string `json:"environment" jsonschema:"the environment, such as production"`
			Zone        string `json:"zone,omitempty" jsonschema:"a zone within the environment, such as eu-west"`
			Owner       string `json:"owner,omitempty" jsonschema:"application (the default) or repository"`
			Value       any    `json:"value,omitempty" jsonschema:"the value, in the setting type"`
			Unset       bool   `json:"unset,omitempty" jsonschema:"remove the value of this place instead of setting one"`
			Reason      string `json:"reason" jsonschema:"why; required"`
		}) (map[string]any, error) {
			return tg(ctx, c, "set_app_config", http.MethodPut, cfPath(in.cfApp, "/values/"+url.PathEscape(in.Setting)),
				map[string]any{"environment": in.Environment, "zone": in.Zone, "owner": in.Owner, "value": in.Value, "unset": in.Unset, "reason": in.Reason})
		})
	addTool(srv, c, &mcp.Tool{Name: "retreat_app_config", Annotations: changes("Take a setting back to its safe value", false, true),
		Description: "Take a setting back to its declared safe value, or, with none, to the value before its last change. Never held for an approval, never refused by a protected environment, always recorded. Audited."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in struct {
			cfSetting
			Environment string `json:"environment" jsonschema:"the environment, such as production"`
			Zone        string `json:"zone,omitempty" jsonschema:"a zone within the environment, such as eu-west"`
			Reason      string `json:"reason,omitempty" jsonschema:"why the change is made; safeguards require it"`
		}) (map[string]any, error) {
			return tg(ctx, c, "retreat_app_config", http.MethodPost, cfPath(in.cfApp, "/retreat/"+url.PathEscape(in.Setting)),
				map[string]any{"environment": in.Environment, "zone": in.Zone, "reason": in.Reason})
		})
	addTool(srv, c, &mcp.Tool{Name: "import_app_config", Annotations: changes("Import configuration", false, true),
		Description: "Bring configuration a team already has into an environment from an environment file (format env) or a ConfigMap (configmap). Without apply it only plans: each entry's inferred type and what would happen. A name that looks like a secret is never imported as a value. Audited when applied."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in struct {
			cfApp
			Environment string `json:"environment" jsonschema:"the environment, such as production"`
			Format      string `json:"format" jsonschema:"env or configmap"`
			Text        string `json:"text" jsonschema:"the file's text"`
			Apply       bool   `json:"apply,omitempty" jsonschema:"make the changes; without it only a plan is shown"`
			Live        bool   `json:"live,omitempty" jsonschema:"make the settings it defines live ones"`
			Reason      string `json:"reason,omitempty" jsonschema:"why the change is made; safeguards require it"`
		}) (map[string]any, error) {
			return tg(ctx, c, "import_app_config", http.MethodPost, cfPath(in.cfApp, "/import"),
				map[string]any{"environment": in.Environment, "format": in.Format, "text": in.Text, "apply": in.Apply, "live": in.Live, "reason": in.Reason})
		})
	addTool(srv, c, &mcp.Tool{Name: "configure_app_config_delivery", Annotations: changes("Say how configuration is delivered", false, true),
		Description: "Say how an environment (and zone) receives an application's static settings: spec = {runtime: kubernetes|vm|bootc|serverless, kubernetes: {namespace, config_map, reload: file|restart|none, workload_kind, workload_name}, host: {path, format, reload_command}, serverless: {provider, function}}. Kubernetes is delivered by the deploy runner (outbound only); the others get a file and a step template. Audited."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in struct {
			cfApp
			Environment string         `json:"environment" jsonschema:"the environment, such as production"`
			Zone        string         `json:"zone,omitempty" jsonschema:"a zone within the environment, such as eu-west"`
			Spec        map[string]any `json:"spec" jsonschema:"how the settings are delivered: runtime and its settings"`
		}) (map[string]any, error) {
			return tg(ctx, c, "configure_app_config_delivery", http.MethodPut, cfPath(in.cfApp, "/delivery"),
				map[string]any{"environment": in.Environment, "zone": in.Zone, "spec": in.Spec})
		})
	addTool(srv, c, &mcp.Tool{Name: "delete_app_config_setting", Annotations: changes("Delete a setting", true, false),
		Description: "Remove a setting and every value of it. Refused while a protected environment still has a value (unset it there first, which needs its approvals). A reason is required. Audited."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in struct {
			cfSetting
			Reason string `json:"reason" jsonschema:"why the change is made; safeguards require it"`
		}) (map[string]any, error) {
			return tg(ctx, c, "delete_app_config_setting", http.MethodDelete, cfPath(in.cfApp, "/settings/"+url.PathEscape(in.Setting))+"?"+url.Values{"reason": {in.Reason}}.Encode(), nil)
		})
	for _, a := range []struct{ name, route, title, desc string }{
		{"revert_app_config_change", "revert", "Revert a configuration change", "Go back over a change: the value returns to what it was before. A reason is required; a revert is a retreat, so it is never held for approval. Audited."},
		{"approve_app_config_change", "approve", "Approve a configuration change", "Approve a change that waits. Someone other than the person who asked, with the operator role in that environment. With enough approvals the change is made. Audited."},
		{"reject_app_config_change", "reject", "Reject a configuration change", "Turn a waiting change down, with a comment. Audited."},
		{"withdraw_app_config_change", "withdraw", "Withdraw a configuration change", "Take back a change you asked for that still waits. Audited."},
	} {
		a := a
		addTool(srv, c, &mcp.Tool{Name: a.name, Annotations: changes(a.title, false, false), Description: a.desc},
			mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in tgChange) (map[string]any, error) {
				return tg(ctx, c, a.name, http.MethodPost, apiPath("/api/v1/projects/%s/config-changes/%d/%s", in.Project, in.Change, a.route), map[string]any{"comment": in.Reason})
			})
	}
}
