package engine

// What the schemas of change records brought, in the shape of entries of schemaMarkers.
var schemaMarkersChanges = []schemaMarker{
	{schema: schemaChanges, feature: "change records", tables: []string{"changes", "change_events"}},
}

func init() { schemaMarkers = append(schemaMarkers, schemaMarkersChanges...) }
