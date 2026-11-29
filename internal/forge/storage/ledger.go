package storage

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	istore "github.com/jk-magic-creations/launchway/internal/store"
)

// PackState is where a pack is in its life.
type PackState string

const (
	// PackPending: uploaded and registered, no ref points into it yet. A push
	// that dies leaves one; maintenance collects it after a day.
	PackPending PackState = "pending"
	// PackLive: part of the repository.
	PackLive PackState = "live"
	// PackRetired: replaced by a consolidated pack; its blob is deleted after
	// the grace period.
	PackRetired PackState = "retired"
	// PackOrphan: its blob is gone.
	PackOrphan PackState = "orphan"
)

// Pack is one row of the manifest.
type Pack struct {
	ID      string // SHA-256 of the pack file, in hex
	BlobKey string
	Bytes   int64
	Objects int64
	State   PackState
	Born    int64 // the generation that made it live
	Died    int64 // the generation that retired it
}

// RefUpdate is one line of a push. Old and New are full object names; all
// zeros (or empty) means "does not exist".
type RefUpdate struct{ Name, Old, New string }

// ErrStale means a compare-and-swap failed: a ref is not where the pusher said
// it was. Nothing was changed. It is what the loser of a race gets.
type ErrStale struct{ Ref, Have, Want string }

func (e *ErrStale) Error() string {
	return fmt.Sprintf("the branch moved: %s is at %s, not at %s", e.Ref, short(e.Have), short(e.Want))
}

// ErrNotFound is returned for a repository the database does not know.
var ErrNotFound = errors.New("repository not found")

func short(s string) string {
	switch {
	case s == "":
		return "(nothing)"
	case len(s) > 10:
		return s[:10]
	}
	return s
}

func isZero(s string) bool { return strings.Trim(s, "0") == "" }

func norm(s string) string {
	if isZero(s) {
		return ""
	}
	return s
}

func nowMS() int64 { return time.Now().UnixMilli() }

// Ledger is the database side of the storage. Its statements are in internal/store (Forge.Ledger...) and act for the
// Organization the context belongs to: the repository IDs it is given are the ones that Organization's own lookups
// returned, and another Organization's repository has no generation, refs, packs or lease in this Organization's ledger.
type Ledger struct {
	db   *engine.Database
	rows *istore.Forge
}

// NewLedger wraps the engine's database.
func NewLedger(db *engine.Database) *Ledger { return &Ledger{db: db, rows: db.ForgeRows()} }

func (l *Ledger) sc(ctx context.Context) istore.Scope { return l.db.ScopeOf(ctx) }

// missing is the error for a repository the ledger does not know.
func missing(err error, repo string) error {
	if errors.Is(err, istore.ErrNotFound) {
		return fmt.Errorf("%w: %s", ErrNotFound, repo)
	}
	return err
}

func packOf(p istore.LedgerPack) Pack {
	return Pack{ID: p.ID, BlobKey: p.BlobKey, Bytes: p.Bytes, Objects: p.Objects, State: PackState(p.State), Born: p.Born, Died: p.Died}
}

// Create makes a repository exist: generation 0, no refs. Creating one that
// exists changes nothing.
func (l *Ledger) Create(ctx context.Context, repo string) error {
	return l.rows.LedgerCreate(l.sc(ctx), repo, nowMS())
}

// Exists reports whether the repository is known.
func (l *Ledger) Exists(ctx context.Context, repo string) (bool, error) {
	return l.rows.LedgerExists(l.sc(ctx), repo)
}

// Generation reads the repository's generation: the one cheap read a cache
// checks itself against.
func (l *Ledger) Generation(ctx context.Context, repo string) (int64, error) {
	g, err := l.rows.LedgerGeneration(l.sc(ctx), repo)
	return g, missing(err, repo)
}

// RegisterPack records an uploaded pack as pending. Registering a pack that is
// already there (a retried push, the same content pushed twice) changes
// nothing.
func (l *Ledger) RegisterPack(ctx context.Context, repo string, p Pack) error {
	return l.rows.LedgerRegisterPack(l.sc(ctx), repo, istore.LedgerPack{ID: p.ID, BlobKey: p.BlobKey, Bytes: p.Bytes, Objects: p.Objects}, nowMS())
}

// Commit is the commit point of a push. In one transaction it compares and
// swaps every ref, makes the pack live (if the push had one) and bumps the
// generation. When any ref is not where the pusher said, it changes nothing and
// returns *ErrStale. On PostgreSQL the generation row is locked first, so
// pushes to one repository are serialised; on SQLite the transaction holds the
// write lock. faults.Hit is called between the statements, so tests can end a
// process, or fail the connection, at each of them.
func (l *Ledger) Commit(ctx context.Context, repo string, ups []RefUpdate, pack string, f Faults) (int64, error) {
	in := make([]istore.LedgerRefUpdate, len(ups))
	for i, u := range ups {
		in[i] = istore.LedgerRefUpdate{Name: u.Name, Old: norm(u.Old), New: u.New}
	}
	hit := func(point string) func() error { return func() error { return f.Hit(point) } }
	gen, err := l.rows.LedgerCommit(ctx, l.sc(ctx), repo, in, pack, istore.LedgerSteps{
		AfterCheck: hit(PtTxAfterCheck), AfterRefs: hit(PtTxAfterRefs), AfterPack: hit(PtTxAfterPack),
		// The connection is lost just before the commit statement: nothing is kept.
		BeforeCommit: func() error {
			if err := f.Hit(PtTxBeforeCommit); err != nil {
				return err
			}
			return f.Drop("before")
		}})
	var stale *istore.LedgerStale
	switch {
	case errors.As(err, &stale):
		return 0, &ErrStale{Ref: stale.Ref, Have: stale.Have, Want: stale.Want}
	case err != nil:
		return 0, missing(err, repo)
	}
	// The commit happened; what follows is the loss of the answer.
	if err := f.Drop("after"); err != nil {
		return gen, err
	}
	if err := f.Hit(PtTxAfterCommit); err != nil {
		return gen, err
	}
	return gen, nil
}

// Snapshot is a consistent reading of a repository.
type Snapshot struct {
	Gen     int64
	Refs    map[string]string
	Packs   []Pack // live, oldest first
	Flagged string // why the repository is flagged, "" if not
}

// Snapshot reads the generation, the refs and the live packs, and reads the
// generation again: if it moved, a push committed in between and the reading
// is taken afresh, so what is returned is one generation's state.
func (l *Ledger) Snapshot(ctx context.Context, repo string) (Snapshot, error) {
	r, err := l.rows.LedgerSnapshot(l.sc(ctx), repo)
	if err != nil {
		if errors.Is(err, istore.ErrLedgerChurn) {
			return Snapshot{}, errors.New("the repository kept changing while it was being read")
		}
		return Snapshot{Refs: map[string]string{}}, missing(err, repo)
	}
	s := Snapshot{Gen: r.Gen, Refs: r.Refs, Flagged: r.Flagged}
	for _, p := range r.Packs {
		s.Packs = append(s.Packs, packOf(p))
	}
	return s, nil
}

// Consolidate adds a consolidated pack as live and retires every live pack
// born at or before snapshotGen, in one transaction, bumping the generation so
// caches notice. Packs that arrived after the snapshot stay live: the
// consolidated pack does not contain them.
func (l *Ledger) Consolidate(ctx context.Context, repo string, snapshotGen int64, np Pack) error {
	return l.rows.LedgerConsolidate(ctx, l.sc(ctx), repo, snapshotGen, np.ID, nowMS())
}

// packsWhere lists packs of a repository in a state, older than a cut-off
// (Unix ms) on the given timestamp column.
func (l *Ledger) packsWhere(ctx context.Context, repo string, state PackState, col string, before int64) ([]Pack, error) {
	rows, err := l.rows.LedgerPacksWhere(l.sc(ctx), repo, string(state), col, before)
	if err != nil {
		return nil, err
	}
	var out []Pack
	for _, p := range rows {
		out = append(out, packOf(p))
	}
	return out, nil
}

// Retired lists packs retired at or before the cut-off.
func (l *Ledger) Retired(ctx context.Context, repo string, before int64) ([]Pack, error) {
	return l.packsWhere(ctx, repo, PackRetired, "retired_at", before)
}

// Pending lists pending packs registered at or before the cut-off.
func (l *Ledger) Pending(ctx context.Context, repo string, before int64) ([]Pack, error) {
	return l.packsWhere(ctx, repo, PackPending, "created_at", before)
}

// SetPackState moves a pack from one state to another.
func (l *Ledger) SetPackState(ctx context.Context, repo, pack string, from, to PackState) error {
	return l.rows.LedgerSetPackState(l.sc(ctx), repo, pack, string(from), string(to))
}

// Lease takes the repository's maintenance lease for d, or reports that
// another holder has it.
func (l *Ledger) Lease(ctx context.Context, repo, holder string, d time.Duration) (bool, error) {
	now := nowMS()
	return l.rows.LedgerLease(l.sc(ctx), repo, holder, now+d.Milliseconds(), now)
}

// Flag marks a repository as damaged, with the reason, so that people see it
// and maintenance does not make it worse. An empty reason clears the flag.
func (l *Ledger) Flag(ctx context.Context, repo, why string) error {
	return l.rows.LedgerFlag(l.sc(ctx), repo, why)
}

// Usage is what a repository takes in the blob store.
type Usage struct {
	LiveBytes    int64
	PendingBytes int64
	RetiredBytes int64
	LivePacks    int
	Objects      int64
}

// Usage sums the manifest.
func (l *Ledger) Usage(ctx context.Context, repo string) (Usage, error) {
	var u Usage
	rows, err := l.rows.LedgerUsage(l.sc(ctx), repo)
	if err != nil {
		return u, err
	}
	for _, r := range rows {
		switch PackState(r.State) {
		case PackLive:
			u.LiveBytes, u.LivePacks, u.Objects = r.Bytes, r.Packs, r.Objects
		case PackPending:
			u.PendingBytes = r.Bytes
		case PackRetired:
			u.RetiredBytes = r.Bytes
		}
	}
	return u, nil
}
