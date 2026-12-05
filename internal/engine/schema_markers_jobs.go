package engine

// What schema 95 (the jobs of online migrations) brought, in the shape of an entry of schemaMarkers.
var schemaMarkersJobs = schemaMarker{
	schema: schemaJobs, feature: "the jobs of online migrations",
	tables: []string{"migration_jobs"},
}

func init() { schemaMarkers = append(schemaMarkers, schemaMarkersJobs) }
