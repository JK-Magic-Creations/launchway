package engine

// What schema 88 (the wall: pull requests) brought, in the shape of an entry of schemaMarkers.
var schemaMarkersWallPulls = schemaMarker{
	schema: schemaWallPulls, feature: "Organization-scoped pull requests, reviews, comments and the merge queue",
	columns: []string{"pull_counters.base_id", "pull_requests.base_id", "pull_people.base_id", "pull_revisions.base_id", "pull_runs.base_id",
		"pull_reviews.base_id", "pull_comments.base_id", "pull_queue.base_id", "pull_viewed.base_id", "repo_pull_settings.base_id"},
}

func init() { schemaMarkers = append(schemaMarkers, schemaMarkersWallPulls) }
