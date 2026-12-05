package engine

// What schema 96 (the server roster, the operator actions and the attempt count) brought, in the shape of an entry of schemaMarkers.
var schemaMarkersHardening = schemaMarker{
	schema: schemaHardening, feature: "the server roster and the operator actions of online migrations",
	tables: []string{"cell_servers", "migration_actions"},
}

func init() { schemaMarkers = append(schemaMarkers, schemaMarkersHardening) }
