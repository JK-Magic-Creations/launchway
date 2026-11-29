package engine

// What schema 92 (the commit each step is known good at) brought, in the shape of an entry of schemaMarkers.
var schemaMarkersPathBases = schemaMarker{
	schema: schemaPathBases, feature: "the commit each step of a pipeline is known good at, per Organization",
	tables: []string{"path_bases"},
}

func init() { schemaMarkers = append(schemaMarkers, schemaMarkersPathBases) }
