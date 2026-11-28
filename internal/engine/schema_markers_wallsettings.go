package engine

// What schema 80 (the wall: configuration, variables, keys) brought, in the shape of an entry of schemaMarkers.
var schemaMarkersWallSettings = schemaMarker{
	schema: schemaWallSettings, feature: "Organization-scoped configuration, variables and keys",
	tables: []string{"encryption_base_keks"},
	columns: []string{"config_objects.base_id", "config_changes.base_id", "config_imports.base_id", "config_revisions.base_id",
		"variables.base_id", "variable_changes.base_id", "encryption_deks.base_id"},
}

func init() { schemaMarkers = append(schemaMarkers, schemaMarkersWallSettings) }
