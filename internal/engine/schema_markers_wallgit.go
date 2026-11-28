package engine

// What schema 81 (the wall: Git hosting core and Runner identities) brought, in the shape of an entry of schemaMarkers.
var schemaMarkersWallGit = schemaMarker{
	schema: schemaWallGit, feature: "Organization-scoped Git hosting core and Runner identities",
	tables: []string{"base_limits"},
	columns: []string{"forge_connections.base_id", "forge_repositories.base_id", "forge_events.base_id", "forge_deliveries.base_id",
		"outside_hooks.base_id", "repo_aliases.base_id", "repo_trash.base_id", "ssh_keys.base_id", "runners.base_id",
		"runner_join_tokens.base_id", "runner_identities.base_id", "runner_access_tokens.base_id", "runner_assertions.base_id"},
}

func init() { schemaMarkers = append(schemaMarkers, schemaMarkersWallGit) }
