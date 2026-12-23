// The proof that a root directory a part keeps its data on is the one the database recorded. A root is written by the part (a Git
// server's repositories, a blob placement's objects) and lives outside the database, so an empty volume mounted by mistake, a root
// restored from an old copy, or the root of another server would pass for "no data yet". The proof has two halves: a marker in the
// root (an id, the kind, the holder, the time, a format version, written with its file and directory flushed and never rewritten
// except by an operator's adopt), and a row of kernel.storage_roots with the same id. It is small and generic: the root is reached
// through the StorageRoot interface (the bytes of a marker, and whether anything is stored), so a Git storage and a blob placement
// can use the same table. It sits in this package because only the data layer may run a transaction bound to no Organization.

package data

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data/internal/dbq"
)

// StorageMarkerVersion is the version of the marker's content.
const StorageMarkerVersion = 1

// The refusals of Verify. Each says what the operator is looking at; none is a guess.
var (
	// ErrForeignRoot: the root's marker is another root's (another id, kind or holder), or the root has none and the database
	// recorded one, so the root is empty, new or from elsewhere.
	ErrForeignRoot = errors.New("data: the root is not the one the database recorded for this holder")
	// ErrDatabaseBehind: the root has a marker and holds data, and the database has no record of it: the database was restored from
	// before the root was claimed, or belongs to another installation.
	ErrDatabaseBehind = errors.New("data: the root holds data the database has no record of")
	// ErrEmptyRoot: the marker and the record agree and data was put on the root, but the root holds none now: a marker copied
	// alone, or a volume that lost its data.
	ErrEmptyRoot = errors.New("data: the root is empty but data was kept on it")
	// ErrStorageMarker: the marker is not one this version reads.
	ErrStorageMarker = errors.New("data: the marker is not readable")
)

// StorageRoot is the directory a holder keeps its data on, as Verify needs it.
type StorageRoot interface {
	// ReadMarker returns the marker's bytes, and false when there is none.
	ReadMarker() ([]byte, bool, error)
	// WriteMarker writes the marker, flushing the file and its directory, and refuses to replace one that exists.
	WriteMarker(content []byte) error
	// ReplaceMarker writes the marker over the one that exists: only an operator's adopt uses it.
	ReplaceMarker(content []byte) error
	// Occupied says whether anything is stored in the root: the existence of one entry, not a walk.
	Occupied() (bool, error)
}

// StorageMarker is what the root holds of its own identity.
type StorageMarker struct {
	Version int       `json:"version"`
	ID      uuid.UUID `json:"id"`
	Kind    string    `json:"kind"`
	Holder  string    `json:"holder"`
	Created time.Time `json:"created"`
}

// Encode is the bytes of a marker.
func (m StorageMarker) Encode() ([]byte, error) { return json.Marshal(m) }

// DecodeStorageMarker reads a marker, and refuses one of another format version or with no id.
func DecodeStorageMarker(b []byte) (StorageMarker, error) {
	var m StorageMarker
	if err := json.Unmarshal(b, &m); err != nil {
		return StorageMarker{}, fmt.Errorf("%w: %w", ErrStorageMarker, err)
	}
	if m.Version != StorageMarkerVersion || m.ID == uuid.Nil || m.Kind == "" || m.Holder == "" {
		return StorageMarker{}, fmt.Errorf("%w: version %d, id %s", ErrStorageMarker, m.Version, m.ID)
	}
	return m, nil
}

// StorageRecord is a row of kernel.storage_roots.
type StorageRecord struct {
	ID        uuid.UUID
	Kind      string
	Holder    string
	InUse     bool
	CreatedAt time.Time
	AdoptedAt *time.Time
}

// StorageRoots reads and writes the records of the roots, through any handle of the database.
type StorageRoots struct{ q *dbq.Queries }

// NewStorageRoots makes a store over a transaction or a pool's connection.
func NewStorageRoots(db DBTX) *StorageRoots { return &StorageRoots{q: dbq.New(db)} }

// Find returns the record of a holder, and false when it has none.
func (s *StorageRoots) Find(ctx context.Context, kind, holder string) (StorageRecord, bool, error) {
	row, err := s.q.StorageRoot(ctx, dbq.StorageRootParams{Kind: kind, Holder: holder})
	if errors.Is(err, pgx.ErrNoRows) {
		return StorageRecord{}, false, nil
	}
	if err != nil {
		return StorageRecord{}, false, err
	}
	r := StorageRecord{ID: row.ID, Kind: row.Kind, Holder: row.Holder, InUse: row.InUse, CreatedAt: row.CreatedAt}
	if row.AdoptedAt.Valid {
		t := row.AdoptedAt.Time
		r.AdoptedAt = &t
	}
	return r, true, nil
}

// MarkInUse says data was put on the root of a holder. It is repeatable and does nothing once it holds.
func (s *StorageRoots) MarkInUse(ctx context.Context, kind, holder string) error {
	return s.q.MarkStorageRootInUse(ctx, dbq.MarkStorageRootInUseParams{Kind: kind, Holder: holder})
}

// Verify decides whether a root may be used by a holder, and claims it on the holder's first start. now dates a new marker.
//
//	record  marker  the root            answer
//	none    none    anything            claim, only if no other holder of the kind has a row and the presence check passes (nil: not
//	                                    checked, as in the tests of the transport alone): write the marker, then the record
//	none    yes     empty               the crash above, or the first start of a root made by hand: record the marker's id, same condition
//	none    yes     holds data          ErrDatabaseBehind: the database is older than the root
//	yes     none    anything            ErrForeignRoot: an empty volume, or another root
//	yes     yes     other id/kind/holder ErrForeignRoot
//	yes     yes     same, in use, empty ErrEmptyRoot
//	yes     yes     same, not in use, occupied   set in use, then as below
//	yes     yes     same                use it (the presence check of a start that is not a claim is CheckStoragePresence, which the
//	                                    server runs after this, with the transport held back until it ends)
//
// It does not detect an older copy of the right root: the same marker with the newer pushes missing passes.
func (s *StorageRoots) Verify(ctx context.Context, root StorageRoot, kind, holder string, now time.Time, presence StoragePresence) error {
	st, err := s.survey(ctx, root, kind, holder)
	if err != nil {
		return err
	}
	rec, marker := st.rec, st.marker
	switch {
	case !st.hasRecord:
		return s.first(ctx, root, st, kind, holder, now, presence)
	case !st.hasMarker:
		return fmt.Errorf("%w: the database recorded %s and the root has no marker", ErrForeignRoot, rec.ID)
	case marker.ID != rec.ID || marker.Kind != kind || marker.Holder != holder:
		return fmt.Errorf("%w: the database recorded %s and the root's marker says %s (%s of %s)", ErrForeignRoot, rec.ID, marker.ID, marker.Kind, marker.Holder)
	case rec.InUse && !st.occupied:
		return fmt.Errorf("%w: %s", ErrEmptyRoot, rec.ID)
	case !rec.InUse && st.occupied:
		// The record fell behind the root (a crash between a repository and its mark, or a record made before the mark): data is on
		// the root, so an empty one is a fault from now on.
		return s.q.MarkStorageRootInUse(ctx, dbq.MarkStorageRootInUseParams{Kind: kind, Holder: holder})
	}
	return nil
}

// first is the start of a holder that has no record: the claim of a root with no marker, or the record of a marker that was made
// without one (a crash between the two). Both need no other holder's row and every listed repository on the root.
func (s *StorageRoots) first(ctx context.Context, root StorageRoot, st survey, kind, holder string, now time.Time, presence StoragePresence) error {
	if err := s.refuseSecondHolder(ctx, kind, holder); err != nil {
		return err
	}
	if err := checkPresence(ctx, presence); err != nil {
		return err
	}
	if st.hasMarker {
		return s.recordMarker(ctx, root, st.marker, kind, holder)
	}
	_, err := s.claim(ctx, root, kind, holder, now)
	return err
}

// checkPresence runs the presence check, when the server gave one: a repository the database lists and the root lacks is a refusal, and
// so is a list the check could not finish, since nothing else vouches for the root.
func checkPresence(ctx context.Context, presence StoragePresence) error {
	if presence == nil {
		return nil
	}
	r, err := presence.Check(ctx)
	if err != nil {
		return err
	}
	switch {
	case r.Missing > 0:
		return fmt.Errorf("%w: %d of the %d checked are missing", ErrRepositoriesMissing, r.Missing, r.Listed)
	case r.Truncated:
		return fmt.Errorf("%w: the check was cut after %d, so the root cannot be proved the right one; raise the bound, or adopt the root with storage-adopt", ErrRepositoriesMissing, r.Listed)
	}
	return nil
}

// CheckStoragePresence is the presence check of an ordinary start: every repository the database lists must be on the root, and the list
// must be proved to its end. The server runs it after Verify with the transport held back (a walk of a large installation takes
// minutes), and serves nothing from the root until it passes. It does nothing when there is no check.
func CheckStoragePresence(ctx context.Context, presence StoragePresence) error {
	return checkPresence(ctx, presence)
}

// refuseSecondHolder refuses the claim of a holder when another holder of the kind has a root already: a new holder goes only through
// the operator's adopt, so a second root cannot appear by a start.
func (s *StorageRoots) refuseSecondHolder(ctx context.Context, kind, holder string) error {
	n, err := s.q.CountStorageRootsOfKind(ctx, kind)
	if err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%w: %s has no root recorded and another holder of %s has; a new holder goes only through storage-adopt", ErrForeignRoot, holder, kind)
	}
	return nil
}

// claim makes the id of a root nobody has claimed: the marker is written first and flushed, then the record, so a record always
// has a marker behind it.
func (s *StorageRoots) claim(ctx context.Context, root StorageRoot, kind, holder string, now time.Time) (uuid.UUID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, err
	}
	b, err := StorageMarker{Version: StorageMarkerVersion, ID: id, Kind: kind, Holder: holder, Created: now.UTC()}.Encode()
	if err != nil {
		return uuid.Nil, err
	}
	if err = root.WriteMarker(b); err != nil {
		return uuid.Nil, err
	}
	got, err := s.q.ClaimStorageRoot(ctx, dbq.ClaimStorageRootParams{ID: id, Kind: kind, Holder: holder, At: now})
	if errors.Is(err, pgx.ErrNoRows) {
		// A server of the same holder claimed first, with a root of its own: this root is not the holder's.
		return uuid.Nil, fmt.Errorf("%w: another root was claimed for this holder first", ErrForeignRoot)
	}
	if err != nil {
		return uuid.Nil, err
	}
	if got != id {
		return uuid.Nil, fmt.Errorf("%w: the claim answered another id", ErrForeignRoot)
	}
	return id, nil
}

// recordMarker records the id of a marker the database has no record of, when the root holds nothing yet.
func (s *StorageRoots) recordMarker(ctx context.Context, root StorageRoot, m StorageMarker, kind, holder string) error {
	if m.Kind != kind || m.Holder != holder {
		return fmt.Errorf("%w: the marker is of %s of %s", ErrForeignRoot, m.Kind, m.Holder)
	}
	occupied, err := root.Occupied()
	if err != nil {
		return err
	}
	if occupied {
		return fmt.Errorf("%w: marker %s", ErrDatabaseBehind, m.ID)
	}
	got, err := s.q.ClaimStorageRoot(ctx, dbq.ClaimStorageRootParams{ID: m.ID, Kind: kind, Holder: holder, At: m.Created})
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: another root was claimed for this holder first", ErrForeignRoot)
	}
	if err != nil {
		return err
	}
	if got != m.ID {
		return fmt.Errorf("%w: the claim answered another id", ErrForeignRoot)
	}
	return nil
}

// StoragePresence is the check that every repository the database lists for this server is on the root. The data layer cannot list
// them (they belong to Organizations, behind the wall), so the server gives it a check that does: it walks the records and looks
// for each one's directory, within a bound it keeps.
type StoragePresence interface {
	// Check looks for the listed repositories on the root and reports what it saw.
	Check(ctx context.Context) (PresenceReport, error)
}

// PresenceReport is what a presence check saw.
type PresenceReport struct {
	// Listed is how many repositories the database listed that the check looked at, and Missing how many of those are not on the
	// root (no directory, or not a valid repository).
	Listed, Missing int64
	// Truncated says the check stopped at its bound before the list ended, so Listed is not all of them.
	Truncated bool
}

// ErrRepositoriesMissing means the database lists repositories for this server that the root does not hold, or a claim could not be
// proved because the list was too long to check at the start.
var ErrRepositoriesMissing = errors.New("data: the root does not hold the repositories the database lists")

// StorageDirection is which side an operator trusts when the database and the root disagree.
type StorageDirection int

// The two ways, never guessed.
const (
	// TrustStorageRoot writes the root's id into the database.
	TrustStorageRoot StorageDirection = iota + 1
	// TrustStorageDatabase writes the database's id into the root's marker.
	TrustStorageDatabase
)

// StorageAdopted is what an adopt did, for the trail: both ids before and after.
type StorageAdopted struct {
	Kind, Holder   string
	DatabaseBefore uuid.UUID
	RootBefore     uuid.UUID
	DatabaseAfter  uuid.UUID
	RootAfter      uuid.UUID
	InUseAfter     bool
}

// ErrStorageAdopt is wrapped by a refusal of an adopt: both sides hold data that disagree, or there is nothing to trust.
var ErrStorageAdopt = errors.New("data: the adopt is refused")

// Adopt makes the database and a root agree, in the direction the operator names. verified is the operator's written reason for
// adopting when both the record and the marker exist and the root holds data: without it the two sides disagreeing is not mended
// by guessing which is right. rootIsEmpty says the operator checked the root holds nothing on purpose, so an empty root is no
// longer a fault.
func (s *StorageRoots) Adopt(ctx context.Context, root StorageRoot, kind, holder string, dir StorageDirection, verified string, rootIsEmpty bool, now time.Time) (StorageAdopted, error) {
	out := StorageAdopted{Kind: kind, Holder: holder}
	st, err := s.survey(ctx, root, kind, holder)
	if err != nil {
		return out, err
	}
	if st.hasMarker {
		out.RootBefore = st.marker.ID
	}
	if st.hasRecord {
		out.DatabaseBefore = st.rec.ID
	}
	if verified == "" && st.needsReason(dir, rootIsEmpty) {
		return out, fmt.Errorf("%w: the database and the root disagree, or in-use would be cleared, and either side holds data; say why with -i-have-verified", ErrStorageAdopt)
	}
	switch dir {
	case TrustStorageRoot:
		return s.trustRoot(ctx, root, st, kind, holder, rootIsEmpty, now, out)
	case TrustStorageDatabase:
		return s.trustDatabase(ctx, root, st, kind, holder, rootIsEmpty, now, out)
	default:
		return out, fmt.Errorf("%w: no direction", ErrStorageAdopt)
	}
}

// survey is what the database and the root say of one holder's root.
type survey struct {
	rec                  StorageRecord
	marker               StorageMarker
	hasRecord, hasMarker bool
	occupied             bool
}

func (s *StorageRoots) survey(ctx context.Context, root StorageRoot, kind, holder string) (survey, error) {
	var st survey
	var err error
	if st.rec, st.hasRecord, err = s.Find(ctx, kind, holder); err != nil {
		return st, err
	}
	raw, hasMarker, err := root.ReadMarker()
	if err != nil {
		return st, err
	}
	if st.hasMarker = hasMarker; hasMarker {
		if st.marker, err = DecodeStorageMarker(raw); err != nil {
			return st, err
		}
	}
	st.occupied, err = root.Occupied()
	return st, err
}

// needsReason says an adopt must carry the operator's written reason: the two sides disagree (other ids, a marker or a record missing)
// and either holds data, or the adopt would clear the mark that data was put on the root.
func (st survey) needsReason(dir StorageDirection, rootIsEmpty bool) bool {
	holdsData := st.occupied || st.rec.InUse
	disagree := !st.hasMarker || (st.hasRecord && st.marker.ID != st.rec.ID) || (!st.hasRecord && st.occupied)
	clears := st.hasRecord && st.rec.InUse && (rootIsEmpty || (dir == TrustStorageRoot && !st.occupied))
	return disagree && holdsData || clears
}

// trustRoot writes the root's id into the database.
func (s *StorageRoots) trustRoot(ctx context.Context, root StorageRoot, st survey, kind, holder string, rootIsEmpty bool, now time.Time, out StorageAdopted) (StorageAdopted, error) {
	if !st.hasMarker && !st.hasRecord {
		// A holder that has no root yet is made here, the only way to a new holder: the marker, then the record, as a first start does.
		id, err := s.claim(ctx, root, kind, holder, now)
		if err != nil {
			return out, err
		}
		inUse := st.occupied && !rootIsEmpty
		if err = s.adopted(ctx, id, inUse, kind, holder, now); err != nil {
			return out, err
		}
		out.DatabaseAfter, out.RootAfter, out.InUseAfter = id, id, inUse
		return out, nil
	}
	if !st.hasMarker {
		return out, fmt.Errorf("%w: the root has no marker to trust", ErrStorageAdopt)
	}
	if !st.hasRecord {
		if _, err := s.q.ClaimStorageRoot(ctx, dbq.ClaimStorageRootParams{ID: st.marker.ID, Kind: kind, Holder: holder, At: now}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return out, err
		}
	}
	inUse := st.occupied && !rootIsEmpty
	if err := s.adopted(ctx, st.marker.ID, inUse, kind, holder, now); err != nil {
		return out, err
	}
	out.DatabaseAfter, out.RootAfter, out.InUseAfter = st.marker.ID, st.marker.ID, inUse
	return out, nil
}

// trustDatabase writes the database's id into the root's marker.
func (s *StorageRoots) trustDatabase(ctx context.Context, root StorageRoot, st survey, kind, holder string, rootIsEmpty bool, now time.Time, out StorageAdopted) (StorageAdopted, error) {
	if !st.hasRecord {
		return out, fmt.Errorf("%w: the database has no record to trust", ErrStorageAdopt)
	}
	b, err := StorageMarker{Version: StorageMarkerVersion, ID: st.rec.ID, Kind: kind, Holder: holder, Created: now.UTC()}.Encode()
	if err != nil {
		return out, err
	}
	write := root.ReplaceMarker
	if !st.hasMarker {
		write = root.WriteMarker
	}
	if err = write(b); err != nil {
		return out, err
	}
	inUse := st.rec.InUse && !rootIsEmpty
	if err = s.adopted(ctx, st.rec.ID, inUse, kind, holder, now); err != nil {
		return out, err
	}
	out.DatabaseAfter, out.RootAfter, out.InUseAfter = st.rec.ID, st.rec.ID, inUse
	return out, nil
}

func (s *StorageRoots) adopted(ctx context.Context, id uuid.UUID, inUse bool, kind, holder string, now time.Time) error {
	_, err := s.q.AdoptStorageRoot(ctx, dbq.AdoptStorageRootParams{ID: id, InUse: inUse, At: pgtype.Timestamptz{Time: now, Valid: true}, Kind: kind, Holder: holder})
	return err
}

// VerifyStorageRoot is the start check of a holder: in a transaction of its own, bound to no Organization (the roots belong to the
// installation), it makes the claim of a first start or refuses a root that is not the one recorded. See StorageRoots.Verify.
//
// A claim needs the presence check, which walks the records and takes as long as the installation is large, so it is made before the
// transaction that makes the claim and not inside it: a transaction held open for minutes would hold back the cleanup of the whole
// database. The short transaction reads the state again, and the claim stands only if nothing changed in between (Verify's rules
// run against what it reads then).
func VerifyStorageRoot(ctx context.Context, pool *Pool, root StorageRoot, kind, holder string, now time.Time, presence StoragePresence) error {
	if presence != nil {
		var known bool
		if err := pool.InTx(ctx, TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx DBTX) (err error) {
			_, known, err = NewStorageRoots(tx).Find(ctx, kind, holder)
			return err
		}); err != nil {
			return err
		}
		if known {
			presence = nil // a holder that has its record is not claimed: the check of an ordinary start is the server's, after this
		} else {
			report, err := presence.Check(ctx)
			if err != nil {
				return err
			}
			presence = reported{report}
		}
	}
	return pool.InTx(ctx, TxOptions{Unbound: true}, func(ctx context.Context, tx DBTX) error {
		return NewStorageRoots(tx).Verify(ctx, root, kind, holder, now, presence)
	})
}

// reported is a presence check that has been made: it answers with what it saw.
type reported struct{ r PresenceReport }

func (p reported) Check(context.Context) (PresenceReport, error) { return p.r, nil }

// MarkStorageRootInUse records that data was put on the root of a holder. See StorageRoots.MarkInUse.
func MarkStorageRootInUse(ctx context.Context, pool *Pool, kind, holder string) error {
	return pool.InTx(ctx, TxOptions{Unbound: true}, func(ctx context.Context, tx DBTX) error {
		return NewStorageRoots(tx).MarkInUse(ctx, kind, holder)
	})
}

// StorageRootInUse says whether data of a kind was put on a root, whoever holds it: a server with no root of the kind learns from it that
// there is data it does not see.
func StorageRootInUse(ctx context.Context, pool *Pool, kind string) (inUse bool, err error) {
	err = pool.InTx(ctx, TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx DBTX) (err error) {
		inUse, err = dbq.New(tx).StorageRootInUse(ctx, kind)
		return err
	})
	return inUse, err
}

// AdoptStorageRoot makes the database and a root agree, as the operator's command says. See StorageRoots.Adopt.
func AdoptStorageRoot(ctx context.Context, pool *Pool, root StorageRoot, kind, holder string, dir StorageDirection, verified string, rootIsEmpty bool, now time.Time) (StorageAdopted, error) {
	var done StorageAdopted
	err := pool.InTx(ctx, TxOptions{Unbound: true}, func(ctx context.Context, tx DBTX) (err error) {
		done, err = NewStorageRoots(tx).Adopt(ctx, root, kind, holder, dir, verified, rootIsEmpty, now)
		return err
	})
	return done, err
}

// FindStorageRoot is the record of the root of a holder, and whether there is one. See StorageRoots.Find.
func FindStorageRoot(ctx context.Context, pool *Pool, kind, holder string) (StorageRecord, bool, error) {
	var rec StorageRecord
	var ok bool
	err := pool.InTx(ctx, TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx DBTX) (err error) {
		rec, ok, err = NewStorageRoots(tx).Find(ctx, kind, holder)
		return err
	})
	return rec, ok, err
}
