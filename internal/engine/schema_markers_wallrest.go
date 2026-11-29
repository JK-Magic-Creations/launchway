package engine

// What schema 89 (the wall: the rest of the Git hosting) brought, in the shape of an entry of schemaMarkers.
var schemaMarkersWallRest = schemaMarker{
	schema: schemaWallRestOfGit, feature: "Organization-scoped mirrors, Git storage ledger, imported issues, languages, contributors and fork settings",
	columns: []string{"repo_mirrors.base_id", "repo_generation.base_id", "repo_refs.base_id", "repo_packs.base_id", "repo_maintenance.base_id",
		"imported_issues.base_id", "imported_comments.base_id", "repo_languages.base_id", "repo_contributors.base_id", "owner_fork_settings.base_id"},
}

func init() { schemaMarkers = append(schemaMarkers, schemaMarkersWallRest) }
