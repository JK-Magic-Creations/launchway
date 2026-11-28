package engine

// What schemas 72 and 73 brought, in the shape of entries of schemaMarkers.
var schemaMarkersHistory = schemaMarker{
	schema: schemaHistory, feature: "run retention, the run archive and kept runs",
	tables: []string{"history_policy", "run_archive"}, columns: []string{"runs.kept", "runs.pruning_at", "runs.prune_after"},
}

var schemaMarkersAuditChain = schemaMarker{
	schema: schemaAuditChain, feature: "the audit hash chain",
	columns: []string{"audit.prev_hash", "audit.hash", "audit.seq"},
}
