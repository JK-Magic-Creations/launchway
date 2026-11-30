package store_test

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// A contraction whose copy holds fewer rows than the table drops nothing and fails the whole operation.
func TestContractionRefusesACopyThatLostARowAndDropsNothing(t *testing.T) {
	addr := testdb.AsOwner(testdb.New(t)) // the rebuild changes tables: the owner's work
	e, err := engine.Open(engine.Options{Database: addr})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	env := e.StoreEnv()
	for i, id := range []string{"wi_1", "wi_2"} {
		if _, err := env.DB.Exec(`INSERT INTO work_items(id, scope_kind, scope_id, number, title, created_at, updated_at) VALUES(?, 'project','acme/shop', ?, 'x', 1, 1)`, id, i+1); err != nil {
			t.Fatal(err)
		}
	}
	err = store.RebuildWithShortCopy(env, "work_items")
	if err == nil || !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("a copy that lost a row was accepted: %v", err)
	}
	var n int
	if err := env.DB.QueryRow(`SELECT COUNT(*) FROM work_items`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("work_items after the refused contraction: %d rows, %v", n, err)
	}
	if ok, _ := env.WorkKeysAreComposite(); ok {
		t.Error("the refused contraction was recorded")
	}
}
