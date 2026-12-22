package graph

import "github.com/google/uuid"

// ScopeID and EvidenceID are the ids of a scope and of the row of a node it says, for the plans of the statements on them.
func ScopeID(org uuid.UUID, writer string, s EvidenceScope) uuid.UUID { return scopeID(org, writer, s) }

func EvidenceID(org, scope uuid.UUID, node Ref, file string) uuid.UUID {
	return evidenceID(scope, evidenceRow{subject: NodeID(org, node.Kind, node.Key), fileID: fileID(file)})
}
