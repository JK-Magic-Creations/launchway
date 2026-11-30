package engine

// What schema 94 (the migration ledger and the schema state) brought, in the shape of an entry of schemaMarkers.
var schemaMarkersLedger = schemaMarker{
	schema: schemaLedger, feature: "the migration ledger and the schema state",
	tables: []string{"schema_state", "schema_migrations"},
}

func init() { schemaMarkers = append(schemaMarkers, schemaMarkersLedger) }
