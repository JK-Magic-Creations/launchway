package records

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The indexes of the searches whose key is text (the kind of an entry, the request that wrote it): an expanding step may not
// build an index of text keys on a table that already holds rows, so the step after rollout builds them, a month at a time.
// Until it has, a search by one of them would read the month whole; such a search is refused instead (Searches).
const (
	// KindIndex is the index of a search of an Organization's trail by kind.
	KindIndex = "record_entries_org_id_topic_txn_at_id_idx"
	// RequestIndex is the index of a search of an Organization's trail by request.
	RequestIndex = "record_entries_org_id_request_txn_at_id_idx"
	// InstallationKindIndex is the index of a search of the installation's trail by kind.
	InstallationKindIndex = "cell_entries_topic_txn_at_id_idx"
)

// The indexes every other read of the trails walks, built by the expanding step: the whole trail, by actor and by thing, and the
// installation's trail whole, by operator and by Organization. The keys are not among them: they come with the tables.
const (
	TimeIndex                     = "record_entries_org_id_txn_at_id_idx"
	ActorIndex                    = "record_entries_org_id_actor_ref_txn_at_id_idx"
	TargetIndex                   = "record_entries_org_id_target_id_txn_at_id_idx"
	InstallationTimeIndex         = "cell_entries_txn_at_id_idx"
	InstallationOperatorIndex     = "cell_entries_operator_ref_txn_at_id_idx"
	InstallationOrganizationIndex = "cell_entries_subject_org_id_txn_at_id_idx"
)

// RequiredIndexes are the indexes without which no read of the trails is served (TimeIndex and the rest above).
func RequiredIndexes() []string {
	return []string{TimeIndex, ActorIndex, TargetIndex, InstallationTimeIndex, InstallationOperatorIndex, InstallationOrganizationIndex}
}

// ErrNoIndex means an index that a read of the trails walks is missing or not valid: the reads hold the planner to walks of
// indexes, so a statement without its index would be planned as a scan it was told not to make. The server does not start.
var ErrNoIndex = errors.New("records: an index the reads of the trails walk is missing or not valid")

// Searches says which of the searches by a text key have their index, built and valid: the server reads it from the
// catalogue once, at start-up, and refuses the others until a later start finds their index.
type Searches struct {
	Kind, Request, InstallationKind bool
}

// AllSearches is every search ready: for tests and tools that run on a database migrated to the end.
func AllSearches() Searches { return Searches{Kind: true, Request: true, InstallationKind: true} }

// CheckSearches reads from the catalogue, in the transaction tx, which of the searches by a text key have their index; ErrNoIndex
// (naming it) when one of RequiredIndexes is missing or not valid.
func CheckSearches(ctx context.Context, tx tenancy.Tx) (Searches, error) {
	valid, err := recordsdb.New(tx).ValidIndexes(ctx, append(RequiredIndexes(), KindIndex, RequestIndex, InstallationKindIndex))
	if err != nil {
		return Searches{}, err
	}
	for _, name := range RequiredIndexes() {
		if !slices.Contains(valid, name) {
			return Searches{}, fmt.Errorf("%w: %s", ErrNoIndex, name)
		}
	}
	return Searches{
		Kind: slices.Contains(valid, KindIndex), Request: slices.Contains(valid, RequestIndex),
		InstallationKind: slices.Contains(valid, InstallationKindIndex),
	}, nil
}

// CheckSearches reads from the catalogue which of the searches by a text key have their index.
func (r *Recorder) CheckSearches(ctx context.Context) (Searches, error) {
	var s Searches
	err := r.catalog(ctx, func(ctx context.Context, tx tenancy.Tx) (cerr error) {
		s, cerr = CheckSearches(ctx, tx)
		return cerr
	})
	return s, err
}
