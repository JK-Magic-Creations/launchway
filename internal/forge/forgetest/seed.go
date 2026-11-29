package forgetest

import (
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// SeedRepository makes the repository row (and the hosting connection, once) in the engine's own Organization, so that a
// test can give the repository storage a ledger: the ledger is only made for a repository the Organization has.
func SeedRepository(t testing.TB, eng *engine.Engine, id string) {
	t.Helper()
	f, sc := eng.ForgeRows(), eng.LiveScope()
	if err := f.CreateConnection(sc, store.ConnectionRow{ID: "con_seed", Name: "launchway", Kind: "launchway", Enabled: true, CreatedAt: 1, UpdatedAt: 1, AuthKind: "token"}); err != nil && !errors.Is(err, store.ErrConflict) {
		t.Fatal(err)
	}
	if err := f.CreateRepository(sc, store.RepositoryRow{ID: id, ConnectionID: "con_seed", Home: "seed", Name: id, Path: "seed/" + id, DefaultBranch: "main", Visibility: "private", CreatedAt: 1, UpdatedAt: 1}); err != nil && !errors.Is(err, store.ErrConflict) {
		t.Fatal(err)
	}
}
