package inventory

import (
	"context"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory/inventorydb"
)

// ChosenIndex is what the list of a query walks: the kind of index the driver names (empty for the kernel's index of paths or for a
// search by words alone) and the words in the order the list reads them, the rarest first.
func (r *Records) ChosenIndex(ctx context.Context, u *work.Unit, query ProjectQuery) (kind string, words []string, err error) {
	words, err = searchWords(query.Q)
	if err != nil {
		return "", nil, err
	}
	who, query, err := r.whose(u, query)
	if err != nil {
		return "", nil, err
	}
	d, err := driverOf(ctx, inventorydb.New(u.Tx()), u.Organization(), who, query, words)
	return d.kind, d.words, err
}

// TermsOf and WordsOf are the words kept for a Project and the words of a text.
var (
	TermsOf = termsOf
	WordsOf = wordsOf
)

// TermsBound is the most term rows one Project has.
const TermsBound = termsBound

// UseJobs gives the module the queue a test keeps, where the kernel's would be.
func (r *Records) UseJobs(q enqueuer) { r.jobs = q }

// UseStale sets how long the words job of a Product may make no progress before the sweep queues it again.
func (r *Records) UseStale(d time.Duration) { r.stale = d }
