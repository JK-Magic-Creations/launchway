package data_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// fakeRoot is a root in memory: a marker, and whether anything is stored.
type fakeRoot struct {
	marker   []byte
	has      bool
	occupied bool
	writes   int
	failNext error
}

func (r *fakeRoot) ReadMarker() ([]byte, bool, error) { return r.marker, r.has, nil }

func (r *fakeRoot) WriteMarker(b []byte) error {
	if r.failNext != nil {
		err := r.failNext
		r.failNext = nil
		return err
	}
	if r.has {
		return errors.New("a marker exists")
	}
	r.marker, r.has, r.writes = b, true, r.writes+1
	return nil
}

func (r *fakeRoot) ReplaceMarker(b []byte) error {
	r.marker, r.has, r.writes = b, true, r.writes+1
	return nil
}

func (r *fakeRoot) Occupied() (bool, error) { return r.occupied, nil }

var now = time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)

func idOf(t *testing.T, r *fakeRoot) uuid.UUID {
	t.Helper()
	m, err := data.DecodeStorageMarker(r.marker)
	if err != nil {
		t.Fatal(err)
	}
	return m.ID
}

// found is the record of a holder, with whether there is one.
func found(t *testing.T, s *data.StorageRoots, kind, holder string) (out struct {
	data.StorageRecord
	ok bool
}) {
	t.Helper()
	rec, ok, err := s.Find(t.Context(), kind, holder)
	if err != nil {
		t.Fatal(err)
	}
	out.StorageRecord, out.ok = rec, ok
	return out
}

// newOwnerStore is a store on a fresh database through the owner login, the login the operator's adopt runs as.
func newOwnerStore(t *testing.T) *data.StorageRoots {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), testlib.OwnerURL(t, testlib.DatabaseURL(t)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return data.NewStorageRoots(pool)
}

func newStore(t *testing.T) *data.StorageRoots { return data.NewStorageRoots(testlib.Database(t)) }

// The first start of a holder claims its root: the marker is written, the record made with the same id, and the next start uses it.
func TestTheFirstStartClaimsTheRootAndTheNextUsesIt(t *testing.T) {
	s, root := newStore(t), &fakeRoot{}
	if err := s.Verify(t.Context(), root, "git", "platform", now, nil); err != nil {
		t.Fatal(err)
	}
	rec, ok, err := s.Find(t.Context(), "git", "platform")
	if err != nil || !ok || rec.ID != idOf(t, root) || rec.InUse {
		t.Fatalf("the record: %+v %v %v, the marker %s", rec, ok, err, root.marker)
	}
	m, err := data.DecodeStorageMarker(root.marker)
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != data.StorageMarkerVersion || m.Kind != "git" || m.Holder != "platform" || !m.Created.Equal(now) {
		t.Errorf("the marker: %+v", m)
	}
	if err = s.Verify(t.Context(), root, "git", "platform", now, nil); err != nil || root.writes != 1 {
		t.Errorf("the second start: %v after %d writes", err, root.writes)
	}
}

// A crash after the marker and before the record leaves a marker and no record: an empty root takes it as its own, and a root that
// holds data is refused, because the database is then older than the root.
func TestACrashBetweenTheMarkerAndTheRecordIsMendedOnAnEmptyRootAndRefusedOnOneWithData(t *testing.T) {
	s, root := newStore(t), &fakeRoot{}
	root.failNext = nil
	if err := s.Verify(t.Context(), root, "git", "platform", now, nil); err != nil {
		t.Fatal(err)
	}
	other := newStore(t) // another database that never saw the claim: the marker is all that is left
	if err := other.Verify(t.Context(), root, "git", "platform", now, nil); err != nil {
		t.Fatalf("an empty root with a marker: %v", err)
	}
	if rec := found(t, other, "git", "platform"); !rec.ok || rec.ID != idOf(t, root) {
		t.Errorf("the record after the mend: %+v", rec)
	}
	behind := newStore(t)
	root.occupied = true
	if err := behind.Verify(t.Context(), root, "git", "platform", now, nil); !errors.Is(err, data.ErrDatabaseBehind) {
		t.Errorf("a database restored from before the claim: %v, want ErrDatabaseBehind", err)
	}
	if rec := found(t, behind, "git", "platform"); rec.ok {
		t.Error("a root with data was recorded without the operator")
	}
}

// A record with no marker, in either order of a crash, is never taken as a first start: the root is empty, new or from elsewhere.
func TestARecordWithNoMarkerIsRefused(t *testing.T) {
	s, root := newStore(t), &fakeRoot{}
	if err := s.Verify(t.Context(), root, "git", "platform", now, nil); err != nil {
		t.Fatal(err)
	}
	for _, occupied := range []bool{false, true} {
		fresh := &fakeRoot{occupied: occupied}
		if err := s.Verify(t.Context(), fresh, "git", "platform", now, nil); !errors.Is(err, data.ErrForeignRoot) {
			t.Errorf("an empty volume swapped in (occupied %v): %v, want ErrForeignRoot", occupied, err)
		}
		if fresh.has {
			t.Errorf("a refused root was given a marker (occupied %v)", occupied)
		}
	}
}

// A root with another holder's or another installation's marker is refused.
func TestAForeignRootIsRefused(t *testing.T) {
	s, root := newStore(t), &fakeRoot{}
	if err := s.Verify(t.Context(), root, "git", "platform", now, nil); err != nil {
		t.Fatal(err)
	}
	foreign := &fakeRoot{occupied: true}
	if err := newStore(t).Verify(t.Context(), foreign, "git", "platform", now, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Verify(t.Context(), foreign, "git", "platform", now, nil); !errors.Is(err, data.ErrForeignRoot) {
		t.Errorf("the root of another installation: %v, want ErrForeignRoot", err)
	}
	if err := s.Verify(t.Context(), &fakeRoot{}, "git", "other", now, nil); !errors.Is(err, data.ErrForeignRoot) {
		t.Errorf("a second holder that starts with a root of its own: %v, want ErrForeignRoot (a new holder goes through the adopt)", err)
	}
	if err := s.Verify(t.Context(), root, "git", "other", now, nil); !errors.Is(err, data.ErrForeignRoot) {
		t.Errorf("the root of the platform holder used by another holder: %v, want ErrForeignRoot", err)
	}
	if err := s.Verify(t.Context(), root, "git", "third", now, nil); !errors.Is(err, data.ErrForeignRoot) {
		t.Errorf("the root of the platform holder used by a third holder: %v, want ErrForeignRoot", err)
	}
}

// A marker copied alone onto an empty root does not pass once data was kept on the root; before that, an empty root is fine.
func TestAMarkerCopiedAloneOntoAnEmptyRootIsRefusedOnceTheRootWasInUse(t *testing.T) {
	s, root := newStore(t), &fakeRoot{}
	if err := s.Verify(t.Context(), root, "git", "platform", now, nil); err != nil {
		t.Fatal(err)
	}
	copied := &fakeRoot{marker: root.marker, has: true}
	if err := s.Verify(t.Context(), copied, "git", "platform", now, nil); err != nil {
		t.Errorf("an empty root before any data was kept: %v", err)
	}
	if err := s.MarkInUse(t.Context(), "git", "platform"); err != nil {
		t.Fatal(err)
	}
	if err := s.Verify(t.Context(), copied, "git", "platform", now, nil); !errors.Is(err, data.ErrEmptyRoot) {
		t.Errorf("a copied marker on an empty root: %v, want ErrEmptyRoot", err)
	}
	root.occupied = true
	if err := s.Verify(t.Context(), root, "git", "platform", now, nil); err != nil {
		t.Errorf("the real root, with data: %v", err)
	}
}

// A holder has one root: a claim made by another server of the same holder with a root of its own, after the first, is refused and
// leaves the record as it was.
func TestASecondRootOfTheSameHolderIsRefused(t *testing.T) {
	s, first, second := newStore(t), &fakeRoot{}, &fakeRoot{}
	if err := s.Verify(t.Context(), first, "git", "platform", now, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Verify(t.Context(), second, "git", "platform", now, nil); !errors.Is(err, data.ErrForeignRoot) {
		t.Errorf("the second root: %v, want ErrForeignRoot", err)
	}
	if rec := found(t, s, "git", "platform"); rec.ID != idOf(t, first) {
		t.Errorf("the record moved to %s", rec.ID)
	}
}

// A marker this version does not read is refused, not replaced.
func TestAMarkerThatIsNotReadableIsRefused(t *testing.T) {
	root := &fakeRoot{marker: []byte(`{"version":2}`), has: true}
	if err := newStore(t).Verify(t.Context(), root, "git", "platform", now, nil); !errors.Is(err, data.ErrStorageMarker) {
		t.Errorf("a marker of another version: %v, want ErrMarker", err)
	}
	if _, err := data.DecodeStorageMarker([]byte("nope")); !errors.Is(err, data.ErrStorageMarker) {
		t.Errorf("a marker that is no JSON: %v", err)
	}
}

// The operator's adopt makes the two agree in the direction named, writes the id of the side it trusts into the other, and
// refuses to guess when both hold data that disagree unless it is told why.
func TestAdoptTrustingTheRootWritesItsIdIntoTheDatabase(t *testing.T) {
	s, root := newOwnerStore(t), &fakeRoot{}
	if err := s.Verify(t.Context(), root, "git", "platform", now, nil); err != nil {
		t.Fatal(err)
	}
	dbID := idOf(t, root)
	foreign := &fakeRoot{occupied: true}
	if err := newStore(t).Verify(t.Context(), foreign, "git", "platform", now, nil); err != nil {
		t.Fatal(err)
	}
	rootID := idOf(t, foreign)
	if _, err := s.Adopt(t.Context(), foreign, "git", "platform", data.TrustStorageRoot, "", false, now); !errors.Is(err, data.ErrStorageAdopt) {
		t.Fatalf("an adopt of two that disagree, with data, unexplained: %v, want ErrAdopt", err)
	}
	done, err := s.Adopt(t.Context(), foreign, "git", "platform", data.TrustStorageRoot, "restored the volume on 2027-01-02", false, now)
	if err != nil || done.DatabaseBefore != dbID || done.RootBefore != rootID || done.DatabaseAfter != rootID || done.RootAfter != rootID || !done.InUseAfter {
		t.Fatalf("trust the root: %+v %v", done, err)
	}
	if err = s.Verify(t.Context(), foreign, "git", "platform", now, nil); err != nil {
		t.Errorf("the root after it was trusted: %v", err)
	}
}

func TestAdoptTrustingTheDatabaseWritesItsIdIntoTheRoot(t *testing.T) {
	s, root := newOwnerStore(t), &fakeRoot{}
	if err := s.Verify(t.Context(), root, "git", "platform", now, nil); err != nil {
		t.Fatal(err)
	}
	dbID := idOf(t, root)
	if err := s.MarkInUse(t.Context(), "git", "platform"); err != nil {
		t.Fatal(err)
	}
	replaced := &fakeRoot{}
	done, err := s.Adopt(t.Context(), replaced, "git", "platform", data.TrustStorageDatabase, "the volume was replaced, the data is gone", false, now)
	if err != nil || done.DatabaseAfter != dbID || done.RootAfter != dbID || idOf(t, replaced) != dbID {
		t.Fatalf("trust the database: %+v %v", done, err)
	}
	if err = s.Verify(t.Context(), replaced, "git", "platform", now, nil); !errors.Is(err, data.ErrEmptyRoot) {
		t.Errorf("an empty root that was in use: %v, want ErrEmptyRoot", err)
	}
	if _, err = s.Adopt(t.Context(), replaced, "git", "platform", data.TrustStorageDatabase, "the repositories were all deleted", true, now); err != nil {
		t.Fatal(err)
	}
	if err = s.Verify(t.Context(), replaced, "git", "platform", now, nil); err != nil {
		t.Errorf("an empty root the operator said is empty: %v", err)
	}
}

func TestAdoptWithNothingToTrustOrNoDirectionIsRefused(t *testing.T) {
	s := newOwnerStore(t)
	if _, err := s.Adopt(t.Context(), &fakeRoot{}, "git", "platform", 0, "", false, now); !errors.Is(err, data.ErrStorageAdopt) {
		t.Errorf("no direction: %v", err)
	}
	if _, err := s.Adopt(t.Context(), &fakeRoot{}, "git", "platform", data.TrustStorageDatabase, "", false, now); !errors.Is(err, data.ErrStorageAdopt) {
		t.Errorf("trust a database with no record: %v", err)
	}
	if err := s.Verify(t.Context(), &fakeRoot{}, "git", "platform", now, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Adopt(t.Context(), &fakeRoot{}, "git", "platform", data.TrustStorageRoot, "", false, now); !errors.Is(err, data.ErrStorageAdopt) {
		t.Errorf("trust a root with no marker when the holder has a record: %v", err)
	}
}

// A failed marker write leaves no record behind: the record is only made after the marker is on disk.
func TestAFailedMarkerWriteLeavesNoRecord(t *testing.T) {
	s, root := newStore(t), &fakeRoot{failNext: errors.New("the disk is full")}
	if err := s.Verify(t.Context(), root, "git", "platform", now, nil); err == nil {
		t.Fatal("a root that could not be marked was claimed")
	}
	if rec := found(t, s, "git", "platform"); rec.ok {
		t.Error("a record was made for a root with no marker")
	}
}

// A marker with the recorded id but another kind or holder is not the recorded root's: the id alone does not make it so.
func TestAMarkerWithTheRecordedIdButAnotherHolderIsRefused(t *testing.T) {
	s, root := newStore(t), &fakeRoot{}
	if err := s.Verify(t.Context(), root, "git", "platform", now, nil); err != nil {
		t.Fatal(err)
	}
	m, err := data.DecodeStorageMarker(root.marker)
	if err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*data.StorageMarker){"holder": func(m *data.StorageMarker) { m.Holder = "other" }, "kind": func(m *data.StorageMarker) { m.Kind = "blob" }} {
		edited := m
		edit(&edited)
		b, err := edited.Encode()
		if err != nil {
			t.Fatal(err)
		}
		if err = s.Verify(t.Context(), &fakeRoot{marker: b, has: true}, "git", "platform", now, nil); !errors.Is(err, data.ErrForeignRoot) {
			t.Errorf("a marker with another %s: %v, want ErrForeignRoot", name, err)
		}
	}
}

// The database lets only the owner login change what a root's record says: the application login may make the row at a first start
// and mark the root in use, and cannot change the id, take the mark back, change who the row is for or remove it; the owner login
// (the operator's adopt) can.
func TestOnlyTheOwnerLoginChangesWhatTheRecordOfARootSays(t *testing.T) {
	appURL := testlib.DatabaseURL(t)
	app, err := data.Open(t.Context(), data.Config{URL: appURL, Name: "launchway-roots-test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	owner, err := data.OpenOwner(t.Context(), data.Config{URL: testlib.OwnerURL(t, appURL), Name: "launchway-roots-test"}, testlib.OwnerLogin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(owner.Close)
	root := &fakeRoot{}
	if err = data.VerifyStorageRoot(t.Context(), app, root, "git", "platform", now, nil); err != nil {
		t.Fatalf("the application login makes the row of a first start: %v", err)
	}
	if err = data.MarkStorageRootInUse(t.Context(), app, "git", "platform"); err != nil {
		t.Fatalf("the application login marks the root in use: %v", err)
	}
	recorded := idOf(t, root)
	elsewhere := &fakeRoot{occupied: true}
	other := data.StorageMarker{Version: data.StorageMarkerVersion, ID: uuid.New(), Kind: "git", Holder: "platform", Created: now}
	b, err := other.Encode()
	if err != nil {
		t.Fatal(err)
	}
	elsewhere.marker, elsewhere.has = b, true
	// The application login cannot move the record to another root, with the operator's own command or by any statement.
	if _, err = data.AdoptStorageRoot(t.Context(), app, elsewhere, "git", "platform", data.TrustStorageRoot, "a reason", false, now); err == nil {
		t.Error("the application login changed the id of a root")
	}
	for name, statement := range map[string]string{
		"change the id":             "UPDATE kernel.storage_roots SET id = gen_random_uuid() WHERE holds = 'git'",
		"take the in-use mark back": "UPDATE kernel.storage_roots SET has_data = false WHERE holds = 'git'",
		"change who it is for":      "UPDATE kernel.storage_roots SET holder = 'other' WHERE holds = 'git'",
		"change the time of adopt":  "UPDATE kernel.storage_roots SET adopted_at = now() WHERE holds = 'git'",
		"remove it":                 "DELETE FROM kernel.storage_roots WHERE holds = 'git'",
	} {
		if err = app.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
			_, execErr := tx.Exec(ctx, statement)
			return execErr
		}); err == nil {
			t.Errorf("the application login was let %s", name)
		}
	}
	if rec, ok, ferr := data.FindStorageRoot(t.Context(), app, "git", "platform"); ferr != nil || !ok || rec.ID != recorded || !rec.InUse {
		t.Errorf("the record after the refusals: %+v %v %v", rec, ok, ferr)
	}
	if _, err = data.AdoptStorageRoot(t.Context(), owner, elsewhere, "git", "platform", data.TrustStorageRoot, "restored the volume", false, now); err != nil {
		t.Fatalf("the owner login adopts: %v", err)
	}
	if err = data.VerifyStorageRoot(t.Context(), app, elsewhere, "git", "platform", now, nil); err != nil {
		t.Errorf("the root the owner adopted: %v", err)
	}
}

// fakePresence answers the presence check with a report.
type fakePresence struct{ data.PresenceReport }

func (f fakePresence) Check(context.Context) (data.PresenceReport, error) {
	return f.PresenceReport, nil
}

// A claim is the one trusted moment of a root, so it is proved: the database may list no repository that the root lacks, and the list
// must be proved to its end. A new installation lists none.
func TestAClaimNeedsEveryListedRepositoryOnTheRoot(t *testing.T) {
	for name, c := range map[string]struct {
		report data.PresenceReport
		want   error
	}{
		"a new installation lists none":                  {data.PresenceReport{}, nil},
		"every listed repository is on the root":         {data.PresenceReport{Listed: 3}, nil},
		"a listed repository is missing":                 {data.PresenceReport{Listed: 3, Missing: 1}, data.ErrRepositoriesMissing},
		"the list is longer than the start can prove":    {data.PresenceReport{Listed: 5000, Truncated: true}, data.ErrRepositoriesMissing},
		"every repository is missing from an empty root": {data.PresenceReport{Listed: 3, Missing: 3}, data.ErrRepositoriesMissing},
	} {
		t.Run(name, func(t *testing.T) {
			s, root := newStore(t), &fakeRoot{}
			err := s.Verify(t.Context(), root, "git", "platform", now, fakePresence{c.report})
			if !errors.Is(err, c.want) {
				t.Fatalf("the claim: %v, want %v", err, c.want)
			}
			if c.want != nil && (root.writes != 0 || found(t, s, "git", "platform").ok) {
				t.Error("a refused claim left a marker or a record")
			}
		})
	}
}

// A marker with no record on an empty root is mended by recording its id, but not while the database lists repositories the root lacks:
// a copied marker plus one repository does not pass.
func TestAMarkerWithNoRecordIsNotRecordedWhileRepositoriesAreMissing(t *testing.T) {
	s, root := newStore(t), &fakeRoot{}
	if err := newStore(t).Verify(t.Context(), root, "git", "platform", now, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Verify(t.Context(), root, "git", "platform", now, fakePresence{data.PresenceReport{Listed: 7, Missing: 7}}); !errors.Is(err, data.ErrRepositoriesMissing) {
		t.Fatalf("a marker alone with repositories listed: %v, want ErrRepositoriesMissing", err)
	}
	if found(t, s, "git", "platform").ok {
		t.Error("the marker's id was recorded")
	}
}

// At every start, not only at the claim, a repository the database lists and the root lacks is refused, and a list cut at the bound is
// refused too: nothing vouches for the root but the check. With no check, nothing is asked.
func TestEveryStartChecksThatTheListedRepositoriesAreOnTheRoot(t *testing.T) {
	for name, c := range map[string]struct {
		check data.StoragePresence
		want  error
	}{
		"every one is on the root":      {fakePresence{data.PresenceReport{Listed: 9}}, nil},
		"one is missing":                {fakePresence{data.PresenceReport{Listed: 9, Missing: 1}}, data.ErrRepositoriesMissing},
		"the list was cut at the bound": {fakePresence{data.PresenceReport{Listed: 9000, Truncated: true}}, data.ErrRepositoriesMissing},
		"the list is empty and was cut": {fakePresence{data.PresenceReport{Truncated: true}}, data.ErrRepositoriesMissing},
		"no check was given":            {nil, nil},
	} {
		if err := data.CheckStoragePresence(t.Context(), c.check); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

// A record that fell behind its root (data on the root, the mark not set) is set at the next start.
func TestARecordBehindItsOccupiedRootIsMarkedInUse(t *testing.T) {
	s, root := newStore(t), &fakeRoot{occupied: true}
	if err := s.Verify(t.Context(), root, "git", "platform", now, nil); err != nil {
		t.Fatal(err)
	}
	if rec := found(t, s, "git", "platform"); rec.InUse {
		t.Fatal("a new record is in use")
	}
	if err := s.Verify(t.Context(), root, "git", "platform", now, nil); err != nil {
		t.Fatal(err)
	}
	if rec := found(t, s, "git", "platform"); !rec.InUse {
		t.Error("the record stayed behind its occupied root")
	}
}

// An adopt that changes what to believe needs the operator's reason: other ids or a missing marker with data on a side, and
// clearing the mark that data was put on the root, even with -root-is-empty. A new holder, with nothing on either side, needs none.
func TestAnAdoptThatCouldLoseDataNeedsAReason(t *testing.T) {
	s := newOwnerStore(t)
	// A new holder is made by the adopt, from an empty root, with no reason.
	fresh := &fakeRoot{}
	done, err := s.Adopt(t.Context(), fresh, "git", "replica", data.TrustStorageRoot, "", false, now)
	if err != nil || done.DatabaseAfter == uuid.Nil || done.DatabaseAfter != idOf(t, fresh) || done.InUseAfter {
		t.Fatalf("a new holder from an empty root: %+v %v", done, err)
	}
	// A new holder over a root that already holds data needs a reason.
	held := &fakeRoot{occupied: true}
	if _, err = s.Adopt(t.Context(), held, "git", "second", data.TrustStorageRoot, "", false, now); !errors.Is(err, data.ErrStorageAdopt) {
		t.Errorf("a new holder over data, no reason: %v, want ErrAdopt", err)
	}
	if _, err = s.Adopt(t.Context(), held, "git", "second", data.TrustStorageRoot, "the replica's volume", false, now); err != nil {
		t.Errorf("a new holder over data, with a reason: %v", err)
	}
	// Clearing the mark needs a reason, with the flag or without it.
	if err = s.MarkInUse(t.Context(), "git", "replica"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Adopt(t.Context(), fresh, "git", "replica", data.TrustStorageDatabase, "", true, now); !errors.Is(err, data.ErrStorageAdopt) {
		t.Errorf("-root-is-empty with no reason: %v, want ErrAdopt", err)
	}
	if _, err = s.Adopt(t.Context(), fresh, "git", "replica", data.TrustStorageRoot, "", false, now); !errors.Is(err, data.ErrStorageAdopt) {
		t.Errorf("trusting an empty root over a record in use, no reason: %v, want ErrAdopt", err)
	}
}

// A marker with no row is refused when another holder of the kind has a row, as a claim is: a new holder goes only through the adopt.
func TestAMarkerWithNoRecordIsRefusedWhileAnotherHolderHasARoot(t *testing.T) {
	s := newStore(t)
	if err := s.Verify(t.Context(), &fakeRoot{}, "git", "platform", now, nil); err != nil {
		t.Fatal(err)
	}
	marked := &fakeRoot{}
	if err := newStore(t).Verify(t.Context(), marked, "git", "second", now, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Verify(t.Context(), marked, "git", "second", now, nil); !errors.Is(err, data.ErrForeignRoot) {
		t.Errorf("a marker with no row while another holder has one: %v, want ErrForeignRoot", err)
	}
}

// busyPresence asks the database, from the pool the claim runs in, whether a transaction stands open while the check runs.
type busyPresence struct {
	pool *data.Pool
	open int64
}

func (b *busyPresence) Check(ctx context.Context) (data.PresenceReport, error) {
	err := b.pool.InTx(ctx, data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND state = 'idle in transaction'").Scan(&b.open)
	})
	return data.PresenceReport{}, err
}

// The presence check of a claim runs before the claim's transaction, not inside it: a walk of minutes inside a transaction would hold
// the cleanup of the whole database back.
func TestTheClaimWalksBeforeItsTransactionAndNotInsideIt(t *testing.T) {
	pool, err := data.Open(t.Context(), data.Config{URL: testlib.DatabaseURL(t), Name: "launchway-roots-test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	b := &busyPresence{pool: pool, open: -1}
	if err = data.VerifyStorageRoot(t.Context(), pool, &fakeRoot{}, "git", "platform", now, b); err != nil {
		t.Fatal(err)
	}
	if b.open != 0 {
		t.Errorf("%d transactions stood open while the check ran", b.open)
	}
	if _, ok, ferr := data.FindStorageRoot(t.Context(), pool, "git", "platform"); ferr != nil || !ok {
		t.Errorf("the claim was not made: %v %v", ok, ferr)
	}
	// A holder that has its record is not walked at all by this check.
	again := &busyPresence{pool: pool, open: -1}
	if err = data.VerifyStorageRoot(t.Context(), pool, &fakeRoot{marker: nil}, "git", "platform", now, again); err == nil || again.open != -1 {
		t.Errorf("a holder with a record: err %v, walked %d", err, again.open)
	}
}
