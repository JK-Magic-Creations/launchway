package engine

// What schema 87 (the wall: rules and webhooks of a repository) brought, in the shape of an entry of schemaMarkers.
var schemaMarkersWallGitRules = schemaMarker{
	schema: schemaWallGitRules, feature: "Organization-scoped branch rules, tag rules and webhooks",
	columns: []string{"branch_rules.base_id", "branch_writers.base_id", "tag_rules.base_id", "repo_webhooks.base_id", "repo_hook_deliveries.base_id"},
}

func init() { schemaMarkers = append(schemaMarkers, schemaMarkersWallGitRules) }
