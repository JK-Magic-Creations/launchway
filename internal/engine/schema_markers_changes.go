package engine

// What the schemas of change records brought, in the shape of entries of schemaMarkers.
var schemaMarkersChanges = []schemaMarker{
	{schema: schemaChanges, feature: "change records", tables: []string{"changes", "change_events"}},
	{schema: schemaChangeClearance, feature: "risk, types and Clearance for changes", tables: []string{"risk_policies", "change_templates", "change_approvals"},
		columns: []string{"changes.emergency_reason", "changes.reviewed_by", "changes.reviewed_at", "changes.review_note", "changes.template", "changes.needed"}},
}

func init() { schemaMarkers = append(schemaMarkers, schemaMarkersChanges...) }
