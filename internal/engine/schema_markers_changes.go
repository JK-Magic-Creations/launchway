package engine

// What the schemas of change records brought, in the shape of entries of schemaMarkers.
var schemaMarkersChanges = []schemaMarker{
	{schema: schemaChanges, feature: "change records", tables: []string{"changes", "change_events"}},
	{schema: schemaChangeClearance, feature: "risk, types and Clearance for changes", tables: []string{"risk_policies", "change_templates", "change_approvals"},
		columns: []string{"changes.emergency_reason", "changes.emergency_by", "users.email_verified", "changes.reviewed_by", "changes.reviewed_at", "changes.review_note", "changes.template", "changes.needed"}},
	{schema: schemaChangeFreezes, feature: "freezes on changes", tables: []string{"change_freezes"}},
	{schema: schemaIncidents, feature: "incidents", tables: []string{"incidents", "incident_events", "incident_changes"}},
}

func init() { schemaMarkers = append(schemaMarkers, schemaMarkersChanges...) }
