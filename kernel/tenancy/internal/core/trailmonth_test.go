package core

import (
	"embed"
	"errors"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// noTrailMonths is a source of migrations that detaches every month of the installation's trail (see the file).
//
//go:embed testdata/notrail/*.sql
var noTrailMonths embed.FS

// When the installation's trail has no month for an entry, global work that records is refused with an error of its own: it is
// the server's fault, so it never reads as a value the caller sent that the database refused.
func TestATrailWithNoMonthIsTheServersFaultNotBadInput(t *testing.T) {
	url := testlib.DatabaseURL(t, fixture.Source(), data.Source{Name: "notrail", FS: noTrailMonths, Dir: "testdata/notrail"})
	pool, err := data.Open(t.Context(), data.Config{URL: url, LockTimeout: 400 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	c := cellOn(t, pool, "c1")
	_, err = c.Create(t.Context(), CreateParams{Slug: "no-month", Name: "No month"})
	if !errors.Is(err, ErrTrailHasNoMonth) || IsRefusedValue(err) {
		t.Errorf("making an Organization with no month in the trail: %v (refused value %v)", err, IsRefusedValue(err))
	}
	if _, err := c.GetBySlug(t.Context(), "no-month"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the Organization was made without its entry: %v", err)
	}
}
