package engine

// What schemas 72 and 73 brought, in the shape of entries of schemaMarkers.
var schemaMarkersOutsideHooks = schemaMarker{
	schema: schemaOutsideHooks, feature: "webhooks made on outside Git hosts",
	tables: []string{"outside_hooks"},
}
var schemaMarkersSourceAdapters = schemaMarker{
	schema: schemaSourceAdapters, feature: "event sources fed by adapters",
	tables:  []string{"event_source_health"},
	columns: []string{"event_sources.kind", "event_sources.config", "event_sources.config_sealed"},
}
