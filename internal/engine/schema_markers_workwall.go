package engine

// What schema 93 (the wall: work items, comments and links) brought, in the shape of an entry of schemaMarkers.
var schemaMarkersWorkWall = schemaMarker{
	schema: schemaWorkWall, feature: "Organization-scoped work items, comments and links",
	columns: []string{"work_items.base_id", "work_scopes.base_id", "work_labels.base_id", "work_assignees.base_id", "work_watchers.base_id",
		"work_criteria.base_id", "work_comments.base_id", "work_comment_edits.base_id", "work_links.base_id", "work_code_links.base_id",
		"work_reactions.base_id", "work_time_entries.base_id", "work_decisions.base_id"},
}

func init() { schemaMarkers = append(schemaMarkers, schemaMarkersWorkWall) }
