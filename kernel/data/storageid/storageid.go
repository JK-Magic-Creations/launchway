package storageid

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data/internal/dbq"
)

// FormatVersion is the version of the marker's content.
const FormatVersion = 1

// The refusals of Verify. Each says what the operator is looking at; none is a guess.
var (
	// ErrForeignRoot: the root's marker is another root's (another id, kind or holder), or the root has none and the database
	// recorded one, so the root is empty, new or from elsewhere.
	ErrForeignRoot = errors.New("storageid: the root is not the one the database recorded for this holder")
	// ErrDatabaseBehind: the root has a marker and holds data, and the database has no record of it: the database was restored from
	// before the root was claimed, or belongs to another installation.
	ErrDatabaseBehind = errors.New("storageid: the root holds data the database has no record of")
	// ErrEmptyRoot: the marker and the record agree and data was put on the root, but the root holds none now: a marker copied
	// alone, or a volume that lost its data.
	ErrEmptyRoot = errors.New("storageid: the root is empty but data was kept on it")
	// ErrMarker: the marker is not one this version reads.
	ErrMarker = errors.New("storageid: the marker is not readable")
)

// Root is the directory a holder keeps its data on, as Verify needs it.
type Root interface {
	// ReadMarker returns the marker's bytes, and false when there is none.
	ReadMarker() ([]byte, bool, error)
	// WriteMarker writes the marker, flushing the file and its directory, and refuses to replace one that exists.
	WriteMarker(content []byte) error
	// ReplaceMarker writes the marker over the one that exists: only an operator's adopt uses it.
	ReplaceMarker(content []byte) error
	// Occupied says whether anything is stored in the root: the existence of one entry, not a walk.
	Occupied() (bool, error)
}

// Marker is what the root holds of its own identity.
type Marker struct {
	Version int       `json:"version"`
	ID      uuid.UUID `json:"id"`
	Kind    string    `json:"kind"`
	Holder  string    `json:"holder"`
	Created time.Time `json:"created"`
}

// Encode is the bytes of a marker.
func (m Marker) Encode() ([]byte, error) { return json.Marshal(m) }

// Decode reads a marker, and refuses one of another format version or with no id.
func Decode(b []byte) (Marker, error) {
	var m Marker
	if err := json.Unmarshal(b, &m); err != nil {
		return Marker{}, fmt.Errorf("%w: %w", ErrMarker, err)
	}
	if m.Version != FormatVersion || m.ID == uuid.Nil || m.Kind == "" || m.Holder == "" {
		return Marker{}, fmt.Errorf("%w: version %d, id %s", ErrMarker, m.Version, m.ID)
	}
	return m, nil
}

// Record is a row of kernel.storage_roots.
type Record struct {
	ID        uuid.UUID
	Kind      string
	Holder    string
	InUse     bool
	CreatedAt time.Time
	AdoptedAt *time.Time
}

// Store reads and writes the records of the roots, through any handle of the database.
type Store struct{ q *dbq.Queries }

// New makes a store over a transaction or a pool's connection.
func New(db data.DBTX) *Store { return &Store{q: dbq.New(db)} }

// Find returns the record of a holder, and false when it has none.
func (s *Store) Find(ctx context.Context, kind, holder string) (Record, bool, error) {
	row, err := s.q.StorageRoot(ctx, dbq.StorageRootParams{Kind: kind, Holder: holder})
	if errors.Is(err, pgx.ErrNoRows) {
		return Record{}, false, nil
	}
	if err != nil {
		return Record{}, false, err
	}
	r := Record{ID: row.ID, Kind: row.Kind, Holder: row.Holder, InUse: row.InUse, CreatedAt: row.CreatedAt}
	if row.AdoptedAt.Valid {
		t := row.AdoptedAt.Time
		r.AdoptedAt = &t
	}
	return r, true, nil
}

// MarkInUse says data was put on the root of a holder. It is repeatable and does nothing once it holds.
func (s *Store) MarkInUse(ctx context.Context, kind, holder string) error {
	return s.q.MarkStorageRootInUse(ctx, dbq.MarkStorageRootInUseParams{Kind: kind, Holder: holder})
}

// Verify decides whether a root may be used by a holder, and claims it on the holder's first start. now dates a new marker.
//
//	record  marker  the root            answer
//	none    none    anything            claim: write the marker, then the record (a crash between leaves a marker only)
//	none    yes     empty               the crash above, or the first start of a root made by hand: record the marker's id
//	none    yes     holds data          ErrDatabaseBehind: the database is older than the root
//	yes     none    anything            ErrForeignRoot: an empty volume, or another root
//	yes     yes     other id/kind/holder ErrForeignRoot
//	yes     yes     same, in use, empty ErrEmptyRoot
//	yes     yes     same                use it
func (s *Store) Verify(ctx context.Context, root Root, kind, holder string, now time.Time) error {
	rec, hasRecord, err := s.Find(ctx, kind, holder)
	if err != nil {
		return err
	}
	raw, hasMarker, err := root.ReadMarker()
	if err != nil {
		return err
	}
	var marker Marker
	if hasMarker {
		if marker, err = Decode(raw); err != nil {
			return err
		}
	}
	switch {
	case !hasRecord && !hasMarker:
		return s.claim(ctx, root, kind, holder, now)
	case !hasRecord:
		return s.recordMarker(ctx, root, marker, kind, holder)
	case !hasMarker:
		return fmt.Errorf("%w: the database recorded %s and the root has no marker", ErrForeignRoot, rec.ID)
	case marker.ID != rec.ID || marker.Kind != kind || marker.Holder != holder:
		return fmt.Errorf("%w: the database recorded %s and the root's marker says %s (%s of %s)", ErrForeignRoot, rec.ID, marker.ID, marker.Kind, marker.Holder)
	case rec.InUse:
		occupied, oerr := root.Occupied()
		if oerr != nil {
			return oerr
		}
		if !occupied {
			return fmt.Errorf("%w: %s", ErrEmptyRoot, rec.ID)
		}
	}
	return nil
}

// claim makes the id of a root nobody has claimed: the marker is written first and flushed, then the record, so a record always
// has a marker behind it.
func (s *Store) claim(ctx context.Context, root Root, kind, holder string, now time.Time) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	b, err := Marker{Version: FormatVersion, ID: id, Kind: kind, Holder: holder, Created: now.UTC()}.Encode()
	if err != nil {
		return err
	}
	if err = root.WriteMarker(b); err != nil {
		return err
	}
	got, err := s.q.ClaimStorageRoot(ctx, dbq.ClaimStorageRootParams{ID: id, Kind: kind, Holder: holder, At: now})
	if errors.Is(err, pgx.ErrNoRows) {
		// A server of the same holder claimed first, with a root of its own: this root is not the holder's.
		return fmt.Errorf("%w: another root was claimed for this holder first", ErrForeignRoot)
	}
	if err != nil {
		return err
	}
	if got != id {
		return fmt.Errorf("%w: the claim answered another id", ErrForeignRoot)
	}
	return nil
}

// recordMarker records the id of a marker the database has no record of, when the root holds nothing yet.
func (s *Store) recordMarker(ctx context.Context, root Root, m Marker, kind, holder string) error {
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

// Direction is which side an operator trusts when the database and the root disagree.
type Direction int

// The two ways, never guessed.
const (
	// TrustRoot writes the root's id into the database.
	TrustRoot Direction = iota + 1
	// TrustDatabase writes the database's id into the root's marker.
	TrustDatabase
)

// Adopted is what an adopt did, for the trail: both ids before and after.
type Adopted struct {
	Kind, Holder   string
	DatabaseBefore uuid.UUID
	RootBefore     uuid.UUID
	DatabaseAfter  uuid.UUID
	RootAfter      uuid.UUID
	InUseAfter     bool
}

// ErrAdopt is wrapped by a refusal of an adopt: both sides hold data that disagree, or there is nothing to trust.
var ErrAdopt = errors.New("storageid: the adopt is refused")

// Adopt makes the database and a root agree, in the direction the operator names. verified is the operator's written reason for
// adopting when both the record and the marker exist and the root holds data: without it the two sides disagreeing is not mended
// by guessing which is right. rootIsEmpty says the operator checked the root holds nothing on purpose, so an empty root is no
// longer a fault.
func (s *Store) Adopt(ctx context.Context, root Root, kind, holder string, dir Direction, verified string, rootIsEmpty bool, now time.Time) (Adopted, error) {
	out := Adopted{Kind: kind, Holder: holder}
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
	if st.hasRecord && st.hasMarker && st.rec.ID != st.marker.ID && st.occupied && verified == "" {
		return out, fmt.Errorf("%w: the database recorded %s, the root's marker says %s and the root holds data; say why with -i-have-verified", ErrAdopt, st.rec.ID, st.marker.ID)
	}
	switch dir {
	case TrustRoot:
		return s.trustRoot(ctx, st, kind, holder, rootIsEmpty, now, out)
	case TrustDatabase:
		return s.trustDatabase(ctx, root, st, kind, holder, rootIsEmpty, now, out)
	default:
		return out, fmt.Errorf("%w: no direction", ErrAdopt)
	}
}

// survey is what the database and the root say of one holder's root.
type survey struct {
	rec                  Record
	marker               Marker
	hasRecord, hasMarker bool
	occupied             bool
}

func (s *Store) survey(ctx context.Context, root Root, kind, holder string) (survey, error) {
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
		if st.marker, err = Decode(raw); err != nil {
			return st, err
		}
	}
	st.occupied, err = root.Occupied()
	return st, err
}

// trustRoot writes the root's id into the database.
func (s *Store) trustRoot(ctx context.Context, st survey, kind, holder string, rootIsEmpty bool, now time.Time, out Adopted) (Adopted, error) {
	if !st.hasMarker {
		return out, fmt.Errorf("%w: the root has no marker to trust", ErrAdopt)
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
func (s *Store) trustDatabase(ctx context.Context, root Root, st survey, kind, holder string, rootIsEmpty bool, now time.Time, out Adopted) (Adopted, error) {
	if !st.hasRecord {
		return out, fmt.Errorf("%w: the database has no record to trust", ErrAdopt)
	}
	b, err := Marker{Version: FormatVersion, ID: st.rec.ID, Kind: kind, Holder: holder, Created: now.UTC()}.Encode()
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

func (s *Store) adopted(ctx context.Context, id uuid.UUID, inUse bool, kind, holder string, now time.Time) error {
	_, err := s.q.AdoptStorageRoot(ctx, dbq.AdoptStorageRootParams{ID: id, InUse: inUse, At: pgtype.Timestamptz{Time: now, Valid: true}, Kind: kind, Holder: holder})
	return err
}
