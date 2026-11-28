package engine

// What schemas 77 to 79 brought, in the shape of entries of schemaMarkers.
var schemaMarkersInventory = []schemaMarker{
	{schema: schemaInventory, feature: "the inventory of Squadrons and components",
		tables: []string{"business_applications", "project_services", "components", "component_projects", "component_environments", "assignment_rules"}},
	{schema: schemaCMDBConnection, feature: "the CMDB connection", tables: []string{"cmdb_connection", "cmdb_conflicts"}},
	{schema: schemaChangesIncidents, feature: "changes and incidents on the inventory", tables: []string{"inventory_changes", "inventory_incidents"}},
}
