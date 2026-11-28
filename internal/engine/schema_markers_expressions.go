package engine

// What schema 71 brought: the version, fingerprint and original text of expressions.
var schemaMarkersExpressions = schemaMarker{
	schema: schemaExpressions, feature: "expression language version of event sources and run triggers",
	columns: []string{"event_sources.expr_version", "event_sources.expr_sum", "event_sources.expr_original",
		"run_triggers.expr_version", "run_triggers.expr_sum", "run_triggers.expr_original"},
}
