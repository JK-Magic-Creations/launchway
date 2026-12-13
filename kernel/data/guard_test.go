package data_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// A guarded handle sends each statement only while its check passes; once the check fails, Exec, Query and QueryRow return
// the check's error and the transaction sees nothing.
func TestAGuardedHandleSendsNothingOnceItsCheckFails(t *testing.T) {
	w := newWidgets(t, data.Config{})
	ended := errors.New("the work ended")
	err := w.pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		var gate error
		g := data.Guard(tx, func() error { return gate })
		if err := w.rename(ctx, g, "while open"); err != nil {
			return err
		}
		gate = ended
		q := fixturedb.New(g)
		execErr := q.SetOrg(ctx, w.org.String())
		_, oneErr := q.RenameWidget(ctx, fixturedb.RenameWidgetParams{OrgID: w.org, ID: w.id, Name: "after"})
		_, queryErr := q.WidgetsAfter(ctx, fixturedb.WidgetsAfterParams{OrgID: w.org})
		_, rowErr := q.GetWidget(ctx, fixturedb.GetWidgetParams{OrgID: w.org, ID: w.id})
		for name, err := range map[string]error{"exec": execErr, "one": oneErr, "query": queryErr, "row": rowErr} {
			if !errors.Is(err, ended) {
				t.Errorf("%s after the check failed: %v", name, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := w.name(t); got != "while open" {
		t.Errorf("the widget is %q", got)
	}
}
