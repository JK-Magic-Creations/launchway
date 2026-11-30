package engine

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"
)

var updateChecksums = flag.Bool("update-checksums", false, "write testdata/migration_checksums.txt from this build")

const checksumsFile = "testdata/migration_checksums.txt"

// The ledger stores, for every migration, the checksum of what the database in use runs: the SQL after store.Render has filled
// in the placeholders. A change to Render, or to a placeholder, that alters what an existing migration renders to would make
// every installation's ledger disagree with the build, and the server refuse to start. This file pins those checksums for every
// migration and both databases, so the change fails here, in the repository, and not at an operator's start. The ledger's
// backfill writes migrationChecksum, the function this test pins, so the two cannot disagree. Write the file again only for a
// NEW migration (go test -run TestRenderedChecksumsArePinned -update-checksums); a changed line for an existing one is the
// mistake this test exists to catch.
func TestRenderedChecksumsArePinned(t *testing.T) {
	var want strings.Builder
	for n := 1; n <= len(migrations); n++ {
		fmt.Fprintf(&want, "%d sqlite %s postgres %s\n", n, migrationChecksum(false, n), migrationChecksum(true, n))
	}
	if *updateChecksums {
		if err := os.WriteFile(checksumsFile, []byte(want.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	f, err := os.Open(checksumsFile)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got := map[int][2]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var n int
		var a, b, c, d string
		if _, err := fmt.Sscan(sc.Text(), &n, &a, &b, &c, &d); err != nil || a != "sqlite" || c != "postgres" {
			t.Fatalf("%q: %v", sc.Text(), err)
		}
		got[n] = [2]string{b, d}
	}
	if len(got) != len(migrations) {
		t.Errorf("the file pins %d migrations and the build has %d (a new migration: run with -update-checksums and review the added line)", len(got), len(migrations))
	}
	for n := 1; n <= len(migrations); n++ {
		g, ok := got[n]
		if !ok {
			continue
		}
		if s := migrationChecksum(false, n); g[0] != s {
			t.Errorf("migration %d renders differently on SQLite: checksum %s, pinned %s. A change to store.Render or a placeholder altered an existing migration; every installation would refuse to start", n, s, g[0])
		}
		if s := migrationChecksum(true, n); g[1] != s {
			t.Errorf("migration %d renders differently on PostgreSQL: checksum %s, pinned %s. A change to store.Render or a placeholder altered an existing migration; every installation would refuse to start", n, s, g[1])
		}
	}
}
