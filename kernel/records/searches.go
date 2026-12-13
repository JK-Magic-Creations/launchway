package records

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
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
// indexes, so a statement without its index would be planned as a scan it was told not to make. The server does not start, and
// a running server refuses the reads that walk it and names it on the probe port.
var ErrNoIndex = errors.New("records: an index the reads of the trails walk is missing or not valid")

// SearchCheckEvery is how often a running server reads again from the catalogue which indexes of the trails are valid
// (SearchWatch.Run): an index dropped, or left invalid, while it runs is seen within this, and its reads are refused from then on.
const SearchCheckEvery = 30 * time.Second

// trailIndexes are the indexes of the reads of the trails, in a fixed order: each has one bit of Searches.
func trailIndexes() []string {
	return append(RequiredIndexes(), KindIndex, RequestIndex, InstallationKindIndex)
}

// Searches says which indexes of the reads of the trails are built and valid, as the catalogue said when it was last read. The
// reads of the trails refuse a read whose index is not among them. The zero value has none.
type Searches struct{ valid uint16 }

// SearchesOf is the Searches with exactly these indexes valid (the names of this package's constants; others are ignored).
func SearchesOf(valid ...string) Searches {
	var s Searches
	for i, name := range trailIndexes() {
		if slices.Contains(valid, name) {
			s.valid |= 1 << i
		}
	}
	return s
}

// AllSearches is every index valid: for tests and tools that run on a database migrated to the end.
func AllSearches() Searches { return SearchesOf(trailIndexes()...) }

// Has says whether the index is valid.
func (s Searches) Has(index string) bool {
	i := slices.Index(trailIndexes(), index)
	return i >= 0 && s.valid&(1<<i) != 0
}

// Missing names every index of the trails that is not valid, in a fixed order; none when all are.
func (s Searches) Missing() []string {
	out := []string{}
	for _, name := range trailIndexes() {
		if !s.Has(name) {
			out = append(out, name)
		}
	}
	return out
}

// MissingRequired names the indexes of RequiredIndexes that are not valid, in a fixed order; none when all are. A running server
// that reads one here has lost an index it started with: no read that walks it is served.
func (s Searches) MissingRequired() []string {
	out := []string{}
	for _, name := range RequiredIndexes() {
		if !s.Has(name) {
			out = append(out, name)
		}
	}
	return out
}

// missing is ErrNoIndex naming the required indexes that are not valid, or nil when all are.
func (s Searches) missing() error {
	if out := s.MissingRequired(); len(out) > 0 {
		return fmt.Errorf("%w: %s", ErrNoIndex, strings.Join(out, ", "))
	}
	return nil
}

// readSearches reads from the catalogue, in the transaction tx, which indexes of the trails are valid.
func readSearches(ctx context.Context, tx tenancy.Tx) (Searches, error) {
	valid, err := recordsdb.New(tx).ValidIndexes(ctx, trailIndexes())
	if err != nil {
		return Searches{}, err
	}
	return SearchesOf(valid...), nil
}

// CheckSearches reads from the catalogue, in the transaction tx, which indexes of the trails are valid; ErrNoIndex (naming
// them) when one of RequiredIndexes is missing or not valid.
func CheckSearches(ctx context.Context, tx tenancy.Tx) (Searches, error) {
	s, err := readSearches(ctx, tx)
	if err != nil {
		return Searches{}, err
	}
	if err = s.missing(); err != nil {
		return Searches{}, err
	}
	return s, nil
}

// SearchWatch holds which indexes of the trails are valid while the server runs: read once when it is made, then again every
// SearchCheckEvery (Run). The reads of the trails ask it before each read (Searches).
type SearchWatch struct {
	rec *Recorder
	now atomic.Pointer[Searches]
}

// WatchSearches reads from the catalogue which indexes of the trails are valid, and refuses (ErrNoIndex) when a required one is
// not: a server does not start without them. The watch it returns holds what it read until Run reads again.
func (r *Recorder) WatchSearches(ctx context.Context) (*SearchWatch, error) {
	w := &SearchWatch{rec: r}
	s, err := w.read(ctx)
	if err != nil {
		return nil, err
	}
	if err = s.missing(); err != nil {
		return nil, err
	}
	w.now.Store(&s)
	return w, nil
}

func (w *SearchWatch) read(ctx context.Context) (Searches, error) {
	var s Searches
	err := w.rec.catalog(ctx, func(ctx context.Context, tx tenancy.Tx) (cerr error) {
		s, cerr = readSearches(ctx, tx)
		return cerr
	})
	return s, err
}

// Searches is which indexes of the trails were valid when the catalogue was last read.
func (w *SearchWatch) Searches() Searches { return *w.now.Load() }

// Run reads the catalogue again every SearchCheckEvery, on the pacer's rhythm, until ctx ends, and keeps what it read; seen is
// told each reading, what was held before and what is held now, or the error of a reading that failed (what was held is kept).
func (w *SearchWatch) Run(ctx context.Context, p wait.Pacer, seen func(before, after Searches, err error)) error {
	return wait.EveryOn(ctx, p, SearchCheckEvery, func(ctx context.Context) {
		before := w.Searches()
		after, err := w.read(ctx)
		if err == nil {
			w.now.Store(&after)
		} else {
			after = before
		}
		seen(before, after, err)
	})
}
