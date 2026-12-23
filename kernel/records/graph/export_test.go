package graph

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// EdgeSubject is the id the evidence of an edge is kept under.
func EdgeSubject(org uuid.UUID, kind string, from, to uuid.UUID) uuid.UUID {
	return edgeSubject(org, kind, from, to)
}

// Said are the things the evidence of a scope says, of at most 10,000 rows.
func Said(ctx context.Context, tx tenancy.Tx, org, scope uuid.UUID) ([]uuid.UUID, error) {
	start, end := scopeStart(), scopeEnd()
	rows, err := recordsdb.New(tx).ListEvidenceRange(ctx, recordsdb.ListEvidenceRangeParams{OrgID: org, ScopeID: scope, AfterRank: start.rank, AfterSubject: start.subject, AfterFile: start.file,
		ThroughRank: end.rank, ThroughSubject: end.subject, ThroughFile: end.file, Most: 10000})
	out := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.SubjectID)
	}
	return out, err
}

// SetFarIDs gives the edges named the far ids given, both ends the same, and none where far is shorter: what a build that does not
// know them leaves, and what a wrong id looks like.
func SetFarIDs(ctx context.Context, tx tenancy.Tx, org uuid.UUID, ids, far []uuid.UUID) error {
	_, err := recordsdb.New(tx).FillEdgeFarIDs(ctx, recordsdb.FillEdgeFarIDsParams{OrgID: org, Ids: ids, OutFarIds: far, InFarIds: far})
	return err
}

// ScopeID and EvidenceID are the ids of a scope and of the row of a node it says, for the plans of the statements on them.
func ScopeID(org uuid.UUID, writer string, s EvidenceScope) uuid.UUID { return scopeID(org, writer, s) }

func EvidenceID(org, scope uuid.UUID, node Ref, file string) uuid.UUID {
	return evidenceID(scope, evidenceRow{subject: NodeID(org, node.Kind, node.Key), fileID: fileID(file)})
}

// LockTheNodes takes the locks a removal takes on the nodes it removes.
func LockTheNodes(ctx context.Context, tx tenancy.Tx, org uuid.UUID, ids []uuid.UUID) error {
	return lockNodes(ctx, recordsdb.New(tx), org, ids)
}
