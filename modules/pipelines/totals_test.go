package pipelines_test

import (
	"context"
	"io/fs"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// A day of the sums ends at midnight UTC: a Flight that ended just before it belongs to it, not to the next one.
func TestAFlightThatEndsJustBeforeMidnightCountsForThatDay(t *testing.T) {
	w := newFlightWorld(t)
	p := w.pipeline(t, w.a, "midnight")
	script, err := fs.ReadFile(os.DirFS("testdata"), "flight_at_midnight.sql")
	if err != nil {
		t.Fatal(err)
	}
	testlib.Seed(t, w.appURL, w.a.Organization().ID(), strings.ReplaceAll(string(script), "__PIPELINE__", p.ID.String()))
	since := time.Date(2025, 12, 20, 0, 0, 0, 0, time.UTC)
	want := int32(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Unix() / (24 * 60 * 60) % (1 << 31))
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		rows, err := pipelinesdb.New(u.Tx()).CountFlightDays(ctx, pipelinesdb.CountFlightDaysParams{OrgID: u.Organization(),
			PipelineID: p.ID, Since: since, Recent: since, RowLimit: 10})
		if err == nil && (len(rows) != 2 || rows[0].Day != want) {
			t.Errorf("counted %+v, want one Flight on day %d", rows, want)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
