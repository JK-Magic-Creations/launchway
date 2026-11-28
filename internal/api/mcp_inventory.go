package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCP tools for the inventory of Projects (docs/guide/projects.md): Projects as application services, their
// components, the CMDB connection, changes and incidents. Each calls the same route the web page and the command
// line use, so the permissions and the checks are the same.

type projectNameIn struct {
	Project string `json:"project" jsonschema:"the Project's name (a Project's permanent name, unit)"`
}

type setServiceIn struct {
	Project             string  `json:"project" jsonschema:"the Project's name"`
	Owner               *string `json:"owner,omitempty" jsonschema:"the person accountable for the application service (the ATC)"`
	SupportGroup        *string `json:"support_group,omitempty" jsonschema:"the group that supports it"`
	BusinessApplication *string `json:"business_application,omitempty" jsonschema:"the business application it belongs to"`
	CMDBID              *string `json:"cmdb_id,omitempty" jsonschema:"the application service's id in the CMDB"`
	PCIScope            *bool   `json:"pci_scope,omitempty" jsonschema:"whether it is in the scope of card-data rules"`
	Organization        *string `json:"organization,omitempty" jsonschema:"the business unit"`
}

type componentsIn struct {
	Pending    bool   `json:"pending,omitempty" jsonschema:"instead, the links a repository's file or a rule proposed that wait for confirmation (with project, only that Project's)"`
	Project    string `json:"project,omitempty" jsonschema:"only this Project's components"`
	Unassigned bool   `json:"unassigned,omitempty" jsonschema:"only components no Project holds"`
}

type componentIDIn struct {
	ID string `json:"id" jsonschema:"the component's id (cmp_...)"`
}

type setComponentIn struct {
	ID      string    `json:"id" jsonschema:"the component's id (cmp_...)"`
	CMDBID  *string   `json:"cmdb_id,omitempty" jsonschema:"the component's id in the CMDB"`
	Allowed *[]string `json:"allowed_environments,omitempty" jsonschema:"the environments it may launch to (a pattern such as prod-* works); an empty list removes the limit"`
}

type assignComponentIn struct {
	ID      string `json:"id" jsonschema:"the component's id (cmp_...)"`
	Project string `json:"project" jsonschema:"the Project"`
	Home    bool   `json:"home,omitempty" jsonschema:"make this Project the component's home (the one that owns it)"`
}

type addRuleIn struct {
	Kind    string `json:"kind" jsonschema:"cmdb (the repository's service file names this application service), topic or name"`
	Pattern string `json:"pattern" jsonschema:"what to match; * and ? work"`
	Project string `json:"project" jsonschema:"the Project the matching repositories go under"`
}

type ruleIDIn struct {
	ID string `json:"id" jsonschema:"the rule's id (rul_...)"`
}

type setConnectionIn struct {
	Provider string          `json:"provider" jsonschema:"builtin, servicenow, rest or code"`
	Config   json.RawMessage `json:"config,omitempty" jsonschema:"the connection's settings as a JSON object: servicenow takes instance, optional tables, query, relation_type, service_mapping and component_mapping (fields and transforms in expr); rest takes url; code takes flight, file and step"`
	Secret   json.RawMessage `json:"secret,omitempty" jsonschema:"the credentials as a JSON object (username and password, or token; rest may add header); sealed under the root key and never shown again; leave out to keep the saved ones"`
}

type importServiceIn struct {
	CMDBID string `json:"cmdb_id" jsonschema:"the application service's id in the CMDB"`
	Name   string `json:"name,omitempty" jsonschema:"the new Project's name; by default made from the service's name"`
}

type inventoryIDIn struct {
	ID string `json:"id" jsonschema:"the difference's id (dif_...)"`
}

type recordChangeIn struct {
	Project     string `json:"project" jsonschema:"the Project's name"`
	ExternalID  string `json:"external_id,omitempty" jsonschema:"the change record's number, when a person opened it elsewhere"`
	ComponentID string `json:"component_id,omitempty" jsonschema:"the component it is about"`
	RunID       string `json:"run_id,omitempty" jsonschema:"the Flight it covered"`
	Summary     string `json:"summary,omitempty" jsonschema:"what is changing"`
	State       string `json:"state,omitempty" jsonschema:"where the change stands"`
	ApprovedBy  string `json:"approved_by,omitempty" jsonschema:"a note of who approved it; it is kept as a note by you, not as an approval Launchway checked"`
	Environment string `json:"environment,omitempty" jsonschema:"the environment, for a change filed in the CMDB"`
	Version     string `json:"version,omitempty" jsonschema:"the version, for a change filed in the CMDB"`
	File        bool   `json:"file,omitempty" jsonschema:"open the change record in the CMDB in charge and keep its number"`
}

type recordIncidentIn struct {
	Project     string `json:"project" jsonschema:"the Project's name"`
	Title       string `json:"title" jsonschema:"what happened"`
	ExternalID  string `json:"external_id,omitempty" jsonschema:"the incident's number, when a person opened it elsewhere"`
	Severity    string `json:"severity,omitempty" jsonschema:"how serious it is, as the CMDB writes it"`
	ComponentID string `json:"component_id,omitempty" jsonschema:"the component it is about"`
	CausedBy    string `json:"caused_by,omitempty" jsonschema:"the change likely to have caused it (its id or number)"`
	File        bool   `json:"file,omitempty" jsonschema:"open the incident in the CMDB in charge and keep its number"`
}

func (c *mcpCall) invTool(ctx context.Context, tool, method, path string, body any) (squadronOut, error) {
	return squadronCall(ctx, c, tool, method, path, body)
}

func addInventoryTools(srv *mcp.Server, c *mcpCall) {
	ro := func(name, title, desc string, h toolFunc[struct{}, squadronOut]) {
		addTool(srv, c, &mcp.Tool{Name: name, Annotations: readOnly(title), Description: desc}, mcpCallTimeout, h)
	}
	ro("list_inventory", "List Projects as application services",
		"Every Project with its owner (ATC), support group, business application, CMDB id, PCI scope flag, how many Repositories and components it has and its health; the business applications; the CMDB connection and when it last synced; how many components no Project holds and how many differences from the CMDB wait for a person. A small installation's inventory is made by itself from its repositories, pipelines and images.",
		func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, _ struct{}) (squadronOut, error) {
			return c.invTool(ctx, "list_inventory", http.MethodGet, "/api/v1/inventory", nil)
		})
	addTool(srv, c, &mcp.Tool{Name: "get_project_inventory", Annotations: readOnly("Get a Project's inventory"),
		Description: "One Project: its application-service facts, its components (repositories, pipelines, images) with their CMDB ids and allowed environments, what is launched in each environment and where a component may not launch, Flights in the air, Clearances waiting, linked changes and incidents, the change failure rate and the delivery measures of the last 90 days."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in projectNameIn) (squadronOut, error) {
			return c.invTool(ctx, "get_project_inventory", http.MethodGet, apiPath("/api/v1/units/%s/inventory", in.Project), nil)
		})
	addTool(srv, c, &mcp.Tool{Name: "set_project_service", Annotations: changes("Set a Project's application-service facts", false, true),
		Description: "Set a Project's owner (ATC), support group, business application, CMDB id, PCI scope flag and organization; a value left out is not changed. For an administrator or the Project's owner. A sync from a CMDB never overwrites what is set here: it reports the difference. Audited."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in setServiceIn) (squadronOut, error) {
			return c.invTool(ctx, "set_project_service", http.MethodPut, apiPath("/api/v1/units/%s/service", in.Project), in)
		})
	addTool(srv, c, &mcp.Tool{Name: "list_components", Annotations: readOnly("List components"),
		Description: "The components (repositories, pipelines and images) with the Projects each belongs to, its home Project, CMDB id and the environments it may launch to. With unassigned, only those no Project holds."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in componentsIn) (squadronOut, error) {
			q := url.Values{}
			if in.Project != "" {
				q.Set("project", in.Project)
			}
			if in.Unassigned {
				q.Set("unassigned", "1")
			}
			if in.Pending {
				q.Set("pending", "1")
			}
			return c.invTool(ctx, "list_components", http.MethodGet, "/api/v1/inventory/components?"+q.Encode(), nil)
		})
	addTool(srv, c, &mcp.Tool{Name: "set_component", Annotations: changes("Set a component's CMDB id and allowed environments", false, true),
		Description: "Set a component's id in the CMDB and the environments it may launch to. Once a component has allowed environments, a Launch of its Repository to any other environment is refused with a message that names them; a component with none is not limited. For an administrator or the owner of its home Project. Audited."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in setComponentIn) (squadronOut, error) {
			return c.invTool(ctx, "set_component", http.MethodPut, apiPath("/api/v1/inventory/components/%s", in.ID), in)
		})
	addTool(srv, c, &mcp.Tool{Name: "assign_component", Annotations: changes("Assign a component to a Project", false, true),
		Description: "Put a component under a Project by hand; a component may belong to several Projects and has one home. Rules and service files never take it out again. For an administrator or the Project's owner. Audited."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in assignComponentIn) (squadronOut, error) {
			return c.invTool(ctx, "assign_component", http.MethodPost, apiPath("/api/v1/inventory/components/%s/assign", in.ID), in)
		})
	addTool(srv, c, &mcp.Tool{Name: "unassign_component", Annotations: changes("Take a component out of a Project", false, true),
		Description: "Take a component out of a Project, and keep rules and service files from putting it back. For an administrator or the Project's owner. Audited."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in assignComponentIn) (squadronOut, error) {
			return c.invTool(ctx, "unassign_component", http.MethodPost, apiPath("/api/v1/inventory/components/%s/unassign", in.ID), in)
		})
	addTool(srv, c, &mcp.Tool{Name: "confirm_component", Annotations: changes("Confirm a proposed assignment", false, true),
		Description: "Count a link that a repository's own file or an assignment rule proposed: until then it waits and counts for nothing. For an administrator or the Project's owner, who must be able to read the repository. To refuse it, use unassign_component. Audited."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in assignComponentIn) (squadronOut, error) {
			return c.invTool(ctx, "confirm_component", http.MethodPost, apiPath("/api/v1/inventory/components/%s/confirm", in.ID), in)
		})
	addTool(srv, c, &mcp.Tool{Name: "suggest_assignments", Annotations: readOnly("Suggest Projects for a component"),
		Description: "The Projects a component might belong to, best first, with the reason: its repository's service file names the application service, a rule fits, its Repository already sits in the Project's Project, or the names are alike."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in componentIDIn) (squadronOut, error) {
			return c.invTool(ctx, "suggest_assignments", http.MethodGet, apiPath("/api/v1/inventory/components/%s/suggestions", in.ID), nil)
		})
	ro("list_assignment_rules", "List assignment rules", "The rules that put repositories under Projects by CMDB id, topic or name pattern.",
		func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, _ struct{}) (squadronOut, error) {
			return c.invTool(ctx, "list_assignment_rules", http.MethodGet, "/api/v1/inventory/rules", nil)
		})
	addTool(srv, c, &mcp.Tool{Name: "record_change", Annotations: changes("Record a change", false, false),
		Description: "Tie a change record to a Project and, optionally, a component and a Flight. With file, open the change record in the CMDB in charge and keep its number; otherwise give the number a person opened elsewhere. For an administrator or the Project's owner. Audited."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in recordChangeIn) (squadronOut, error) {
			return c.invTool(ctx, "record_change", http.MethodPost, apiPath("/api/v1/units/%s/changes", in.Project), in)
		})
	addTool(srv, c, &mcp.Tool{Name: "record_incident", Annotations: changes("Record an incident", false, false),
		Description: "Tie an incident to a Project, a component and the change likely to have caused it. With file, open the incident in the CMDB in charge and keep its number. For an administrator or the Project's owner. Audited."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in recordIncidentIn) (squadronOut, error) {
			return c.invTool(ctx, "record_incident", http.MethodPost, apiPath("/api/v1/units/%s/incidents", in.Project), in)
		})
	addTool(srv, c, &mcp.Tool{Name: "close_incident", Annotations: changes("Close an incident", false, true),
		Description: "Mark an incident closed. For an administrator or the owner of its Project. Audited."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in inventoryIDIn) (squadronOut, error) {
			return c.invTool(ctx, "close_incident", http.MethodPost, apiPath("/api/v1/inventory/incidents/%s/close", in.ID), nil)
		})
	if !c.mayAdminister {
		return
	}
	addTool(srv, c, &mcp.Tool{Name: "add_assignment_rule", Annotations: changes("Add an assignment rule", false, false),
		Description: "Administrators only. Add a rule that keeps putting repositories (and their pipelines) under a Project: by the application service id their service file names (cmdb), by a topic or by a name pattern. It is evaluated at once and at every refresh. Audited."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in addRuleIn) (squadronOut, error) {
			return c.invTool(ctx, "add_assignment_rule", http.MethodPost, "/api/v1/inventory/rules", in)
		})
	addTool(srv, c, &mcp.Tool{Name: "delete_assignment_rule", Annotations: changes("Delete an assignment rule", true, true),
		Description: "Administrators only. Stop a rule. What it already assigned stays assigned. Audited."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in ruleIDIn) (squadronOut, error) {
			return c.invTool(ctx, "delete_assignment_rule", http.MethodDelete, apiPath("/api/v1/inventory/rules/%s", in.ID), nil)
		})
	ro("get_cmdb_connection", "Get the CMDB connection", "Administrators only. The provider in charge of the inventory (builtin, servicenow, rest or code), its settings (never its credentials), when it last synced and how that went.",
		func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, _ struct{}) (squadronOut, error) {
			return c.invTool(ctx, "get_cmdb_connection", http.MethodGet, "/api/v1/inventory/connection", nil)
		})
	addTool(srv, c, &mcp.Tool{Name: "set_cmdb_connection", Annotations: changes("Set the CMDB connection", true, true),
		Description: "Administrators only. Put one provider in charge of the inventory: servicenow (the Table API, with field mapping and transforms as configuration), rest (a service that answers the operations list_services, get_service, list_components, upsert_component, link, file_change and file_incident) or code (a step on a runner that answers the same operations), or builtin to turn the connection off. The address must be allowed by the egress allow-list. Credentials are sealed under the root key. Audited."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in setConnectionIn) (squadronOut, error) {
			return c.invTool(ctx, "set_cmdb_connection", http.MethodPut, "/api/v1/inventory/connection", in)
		})
	addTool(srv, c, &mcp.Tool{Name: "sync_inventory", Annotations: changes("Sync the inventory", false, true),
		Description: "Administrators only. Refresh the built-in inventory from the repositories, pipelines and images Launchway knows and, with a CMDB in charge, read its application services and components and create the components it lacks. A sync never overwrites what a person set or what it finds changed in the CMDB: the answer counts the differences it left. Audited."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, _ struct{}) (squadronOut, error) {
			return c.invTool(ctx, "sync_inventory", http.MethodPost, "/api/v1/inventory/sync", nil)
		})
	ro("list_cmdb_services", "List the CMDB's application services", "Administrators only. The application services the CMDB in charge holds, and the Project each is bound to.",
		func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, _ struct{}) (squadronOut, error) {
			return c.invTool(ctx, "list_cmdb_services", http.MethodGet, "/api/v1/inventory/services", nil)
		})
	addTool(srv, c, &mcp.Tool{Name: "import_cmdb_service", Annotations: changes("Make a Project from an application service", false, true),
		Description: "Administrators only. Make a Project from an application service in the CMDB and bind it: its owner, support group, business application, PCI scope and components come from the CMDB. Audited."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in importServiceIn) (squadronOut, error) {
			return c.invTool(ctx, "import_cmdb_service", http.MethodPost, "/api/v1/inventory/import", in)
		})
	ro("list_cmdb_differences", "List differences from the CMDB", "Administrators only. The differences a sync found between Launchway and the CMDB and left alone.",
		func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, _ struct{}) (squadronOut, error) {
			return c.invTool(ctx, "list_cmdb_differences", http.MethodGet, "/api/v1/inventory/conflicts", nil)
		})
	addTool(srv, c, &mcp.Tool{Name: "resolve_cmdb_difference", Annotations: changes("Resolve a difference", false, true),
		Description: "Administrators only. Mark a difference as dealt with, once the value was changed in whichever system was wrong. The next sync reports it again if it is still there. Audited."},
		mcpCallTimeout, func(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in inventoryIDIn) (squadronOut, error) {
			return c.invTool(ctx, "resolve_cmdb_difference", http.MethodPost, apiPath("/api/v1/inventory/conflicts/%s/resolve", in.ID), nil)
		})
}
