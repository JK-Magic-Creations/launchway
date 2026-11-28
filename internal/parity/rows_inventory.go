package parity

// The rows of the inventory of Projects: application services, components, the connection to a CMDB, changes and
// incidents, and the evidence pack (docs/guide/projects.md).

func init() {
	const tf = "not needed by terraform"
	rows = append(rows,
		Row{Route: "GET /api/v1/inventory", MCP: "list_inventory", CLI: "inventory list", Terraform: tf, Status: Equal},
		Row{Route: "GET /api/v1/units/{name}/inventory", MCP: "get_project_inventory", CLI: "inventory show", Terraform: tf, Status: Equal},
		Row{Route: "PUT /api/v1/units/{name}/service", MCP: "set_project_service", CLI: "inventory set", Terraform: tf, Status: Equal},
		Row{Route: "GET /api/v1/inventory/components", MCP: "list_components", CLI: "inventory components", Terraform: tf, Status: Equal},
		Row{Route: "PUT /api/v1/inventory/components/{id}", MCP: "set_component", CLI: "inventory component set", Terraform: tf, Status: Equal},
		Row{Route: "POST /api/v1/inventory/components/{id}/assign", MCP: "assign_component", CLI: "inventory assign", Terraform: tf, Status: Equal},
		Row{Route: "POST /api/v1/inventory/components/{id}/unassign", MCP: "unassign_component", CLI: "inventory unassign", Terraform: tf, Status: Equal},
		Row{Route: "POST /api/v1/inventory/components/{id}/confirm", MCP: "confirm_component", CLI: "inventory confirm", Terraform: tf, Status: Equal},
		Row{Route: "GET /api/v1/inventory/components/{id}/suggestions", MCP: "suggest_assignments", CLI: "inventory suggest", Terraform: tf, Status: Equal},
		Row{Route: "GET /api/v1/inventory/rules", MCP: "list_assignment_rules", CLI: "inventory rules list", Terraform: tf, Status: Equal},
		Row{Route: "POST /api/v1/inventory/rules", MCP: "add_assignment_rule", CLI: "inventory rules add", Terraform: tf, Status: Equal},
		Row{Route: "DELETE /api/v1/inventory/rules/{id}", MCP: "delete_assignment_rule", CLI: "inventory rules delete", Terraform: tf, Status: Equal},
		Row{Route: "GET /api/v1/inventory/connection", MCP: "get_cmdb_connection", CLI: "inventory connection get", Terraform: tf, Status: Equal},
		Row{Route: "PUT /api/v1/inventory/connection", MCP: "set_cmdb_connection", CLI: "inventory connection set", Terraform: tf, Status: Equal},
		Row{Route: "POST /api/v1/inventory/sync", MCP: "sync_inventory", CLI: "inventory sync", Terraform: tf, Status: Equal},
		Row{Route: "GET /api/v1/inventory/services", MCP: "list_cmdb_services", CLI: "inventory services", Terraform: tf, Status: Equal},
		Row{Route: "POST /api/v1/inventory/import", MCP: "import_cmdb_service", CLI: "inventory import", Terraform: tf, Status: Equal},
		Row{Route: "GET /api/v1/inventory/conflicts", MCP: "list_cmdb_differences", CLI: "inventory differences", Terraform: tf, Status: Equal},
		Row{Route: "POST /api/v1/inventory/conflicts/{id}/resolve", MCP: "resolve_cmdb_difference", CLI: "inventory differences resolve", Terraform: tf, Status: Equal},
		Row{Route: "POST /api/v1/units/{name}/changes", MCP: "record_change", CLI: "inventory change add", Terraform: tf, Status: Equal},
		Row{Route: "POST /api/v1/units/{name}/incidents", MCP: "record_incident", CLI: "inventory incident add", Terraform: tf, Status: Equal},
		Row{Route: "POST /api/v1/inventory/incidents/{id}/close", MCP: "close_incident", CLI: "inventory incident close", Terraform: tf, Status: Equal},
		Row{Route: "GET /api/v1/changes", MCP: "list_changes", CLI: "change list", Terraform: tf, Status: Equal},
		Row{Route: "GET /api/v1/changes/{id}", MCP: "get_change", CLI: "change show", Terraform: tf, Status: Equal},
		Row{Route: "POST /api/v1/changes/{id}/approve", MCP: "approve_change", CLI: "change approve", Terraform: tf, Status: Equal},
		Row{Route: "POST /api/v1/changes/{id}/reject", MCP: "reject_change", CLI: "change reject", Terraform: tf, Status: Equal},
		Row{Route: "POST /api/v1/changes/{id}/cancel", MCP: "cancel_change", CLI: "change cancel", Terraform: tf, Status: Equal},
		Row{Route: "POST /api/v1/changes/{id}/emergency", MCP: "declare_emergency_change", CLI: "change emergency", Terraform: tf, Status: Equal},
		Row{Route: "POST /api/v1/changes/{id}/review", MCP: "review_change", CLI: "change review", Terraform: tf, Status: Equal},
		Row{Route: "GET /api/v1/change-policy", MCP: "get_change_policy", CLI: "change policy show", Terraform: tf, Status: Equal},
		Row{Route: "PUT /api/v1/change-policy", MCP: "set_change_policy", CLI: "change policy set", Terraform: tf, Status: Equal},
		Row{Route: "GET /api/v1/change-templates", MCP: "list_change_templates", CLI: "change templates", Terraform: tf, Status: Equal},
		Row{Route: "GET /api/v1/units/{name}/evidence", CLI: "inventory evidence", Terraform: tf, Status: Exempt,
			Reason: "the pack is a file for an auditor (a zip, or a stream of lines); an agent reads the same facts through get_project_inventory and verify_audit"},
	)
}
