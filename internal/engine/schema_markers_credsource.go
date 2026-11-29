package engine

// What schema 90 (how a credential was made) brought, in the shape of an entry of schemaMarkers.
var schemaMarkersCredentialSource = schemaMarker{
	schema: schemaCredentialSource, feature: "the source of a session, an API token and an SSH key; who minted a token",
	columns: []string{"sessions.source", "api_tokens.source", "api_tokens.minted_by", "ssh_keys.source"},
}

func init() { schemaMarkers = append(schemaMarkers, schemaMarkersCredentialSource) }
