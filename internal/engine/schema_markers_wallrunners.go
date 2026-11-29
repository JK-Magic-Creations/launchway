package engine

// What schema 90 (the wall: the Runners' roster and the build caches) brought, in the shape of an entry of schemaMarkers.
var schemaMarkersWallRunners = schemaMarker{
	schema: schemaWallRunnersCaches, feature: "Organization-scoped build caches, cache usage and cache policy",
	columns: []string{"caches.base_id", "cache_usage.base_id", "cache_policy.base_id"},
}

func init() { schemaMarkers = append(schemaMarkers, schemaMarkersWallRunners) }
