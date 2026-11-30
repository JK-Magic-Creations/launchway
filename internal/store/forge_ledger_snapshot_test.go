package store_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/store/pgpipe"
)

// A repository with more refs and live packs than one page reads whole, and in one piece, on every database: the snapshot reads
// them in pages, so that a bound read (PostgreSQL buffers one) never holds more than its ceiling. The ceiling is lowered below the
// number of refs, so a read of all of them in one statement fails.
func TestLedgerSnapshotReadsMoreRefsThanOneBoundReadHolds(t *testing.T) {
	pt := openPathBases(t)
	f := store.NewForge(pt.env)
	sc := pt.a
	if err := f.CreateConnection(sc, store.ConnectionRow{ID: "con", Name: "launchway", Kind: "launchway", Enabled: true, CreatedAt: 1, UpdatedAt: 1, AuthKind: "token", BaseURL: "https://x.test"}); err != nil {
		t.Fatal(err)
	}
	if err := f.CreateRepository(sc, store.RepositoryRow{ID: "rep", ConnectionID: "con", Home: "ops", Name: "web", Path: "ops/web", DefaultBranch: "main", Visibility: "private", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err := f.LedgerCreate(sc, "rep", 1); err != nil {
		t.Fatal(err)
	}
	const refs, packs = 47, 23
	want := map[string]string{}
	var ups []store.LedgerRefUpdate
	for i := 0; i < refs; i++ {
		name, target := fmt.Sprintf("refs/heads/b%03d", i), fmt.Sprintf("%040x", i+1)
		want[name] = target
		ups = append(ups, store.LedgerRefUpdate{Name: name, New: target})
	}
	for i := 0; i < packs; i++ {
		id := fmt.Sprintf("pack-%03d", i)
		if err := f.LedgerRegisterPack(sc, "rep", store.LedgerPack{ID: id, BlobKey: "k/" + id, Bytes: 1, Objects: 1}, 1); err != nil {
			t.Fatal(err)
		}
		var u []store.LedgerRefUpdate
		if i == 0 {
			u = ups
		}
		if _, err := f.LedgerCommit(context.Background(), sc, "rep", u, id, store.LedgerSteps{}); err != nil {
			t.Fatal(err)
		}
	}

	// Ten rows is all one statement may return; a page is four.
	was := pgpipe.MaxBufferedRows
	pgpipe.MaxBufferedRows = 10
	t.Cleanup(func() { pgpipe.MaxBufferedRows = was })
	store.LowerLedgerReads(t, 4, 1000, 1000)

	snap, err := f.LedgerSnapshot(sc, "rep")
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Refs) != refs || len(snap.Packs) != packs {
		t.Fatalf("read %d of %d refs and %d of %d live packs", len(snap.Refs), refs, len(snap.Packs), packs)
	}
	for n, target := range want {
		if snap.Refs[n] != target {
			t.Fatalf("ref %s is %q, want %q", n, snap.Refs[n], target)
		}
	}
	for i, p := range snap.Packs {
		if p.ID != fmt.Sprintf("pack-%03d", i) { // oldest first: born in the order they were committed
			t.Fatalf("pack %d is %s", i, p.ID)
		}
	}

	// Past the total the snapshot holds, it says so.
	store.LowerLedgerReads(t, 4, 30, 1000)
	if _, err := f.LedgerSnapshot(sc, "rep"); !errors.Is(err, store.ErrLedgerTooLarge) {
		t.Fatalf("a repository with more refs than a snapshot holds: %v", err)
	}
	store.LowerLedgerReads(t, 4, 1000, 10)
	if _, err := f.LedgerSnapshot(sc, "rep"); !errors.Is(err, store.ErrLedgerTooLarge) {
		t.Fatalf("a repository with more live packs than a snapshot holds: %v", err)
	}
}
