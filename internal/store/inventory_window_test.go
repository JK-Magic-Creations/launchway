package store_test

import (
	"testing"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// The change and incident lists of a Project take a window of millisecond times, and 0 for "no upper bound". PostgreSQL
// types a parameter compared with a bare 0 as a 32-bit integer and refused a millisecond time, so on PostgreSQL both lists
// failed (the evidence pack went out incomplete); this runs them with a window like a real one, on whichever database the
// tests use (it is the PostgreSQL run that failed before the cast). TestInventoryTakeoverAndVisibility in internal/api
// covers the same through the evidence pack.
func TestChangeAndIncidentListsTakeAWindowOfMilliseconds(t *testing.T) {
	e, err := engine.Open(engine.Options{Database: testdb.New(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	inv := store.NewInventory(e.StoreEnv())
	const from, to = int64(1786870800000), int64(1794646800000)
	for _, upper := range []int64{to, 0} {
		if _, err := inv.Changes(e.LiveScope(), "payments", from, upper); err != nil {
			t.Fatalf("changes, window to %d: %v", upper, err)
		}
		if _, err := inv.Incidents(e.LiveScope(), "payments", from, upper); err != nil {
			t.Fatalf("incidents, window to %d: %v", upper, err)
		}
	}
}
