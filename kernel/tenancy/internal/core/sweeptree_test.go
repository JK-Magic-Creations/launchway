package core

import (
	"embed"
	"errors"
	"testing"
)

//go:embed testdata/reaching
var reachingTables embed.FS

//go:embed testdata/unpaired
var unpairedTables embed.FS

// A key by which emptying an Organization could reach beyond it is refused before anything is destroyed, whatever let it into
// the schema.
func TestAKeyAcrossTheWallIsRefused(t *testing.T) {
	for name, fsys := range map[string]embed.FS{"reaching": reachingTables, "unpaired": unpairedTables} {
		t.Run(name, func(t *testing.T) {
			c, _ := orderCell(t, name, fsys)
			o := mustCreate(t, c, "stuck")
			_, err := c.BeginDeletion(t.Context(), o.ID())
			got, gerr := c.GetByID(t.Context(), o.ID())
			if !errors.Is(err, ErrCannotSweep) || gerr != nil || got.State() != Active {
				t.Errorf("beginning a deletion: %v; then %v, %v", err, got.State(), gerr)
			}
		})
	}
}
