package data_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// A guarded handle sends each statement only while its check passes; once the check fails, Exec, Query and QueryRow return
// the check's error and the transaction sees nothing.
func TestAGuardedHandleSendsNothingOnceItsCheckFails(t *testing.T) {
	w := newWidgets(t, data.Config{})
	ended := errors.New("the work ended")
	err := w.pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		gate := &checkGate{}
		g := data.Guard(tx, gate)
		if err := w.rename(ctx, g, "while open"); err != nil {
			return err
		}
		gate.err = ended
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

// checkGate is a gate with no lock: it lets a statement in while err is nil.
type checkGate struct{ err error }

func (g *checkGate) Enter() error { return g.err }
func (*checkGate) Leave()         {}

// A guarded handle sends each statement inside its gate: it enters before the statement is sent and leaves once it was, for
// Exec, Query and QueryRow alike, so a gate that shuts after waiting for those inside knows no statement it let in is still
// on its way.
func TestAGuardedHandleSendsInsideItsGate(t *testing.T) {
	w := newWidgets(t, data.Config{})
	var steps []string
	err := w.pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		q := fixturedb.New(data.Guard(sending{DBTX: tx, steps: &steps}, &orderGate{steps: &steps}))
		if err := q.SetOrg(ctx, w.org.String()); err != nil {
			return err
		}
		if _, err := q.WidgetsAfter(ctx, fixturedb.WidgetsAfterParams{OrgID: w.org}); err != nil {
			return err
		}
		_, err := q.GetWidget(ctx, fixturedb.GetWidgetParams{OrgID: w.org, ID: w.id})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"enter", "send", "leave", "enter", "send", "leave", "enter", "send", "leave"}
	if !slices.Equal(steps, want) {
		t.Errorf("the steps are %v, want %v", steps, want)
	}
}

// sending is a handle that notes each statement it sends.
type sending struct {
	data.DBTX
	steps *[]string
}

func (s sending) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	*s.steps = append(*s.steps, "send")
	return s.DBTX.Exec(ctx, sql, args...)
}

func (s sending) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	*s.steps = append(*s.steps, "send")
	return s.DBTX.Query(ctx, sql, args...)
}

func (s sending) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	*s.steps = append(*s.steps, "send")
	return s.DBTX.QueryRow(ctx, sql, args...)
}

// orderGate lets every statement in and notes when.
type orderGate struct{ steps *[]string }

func (g *orderGate) Enter() error { *g.steps = append(*g.steps, "enter"); return nil }
func (g *orderGate) Leave()       { *g.steps = append(*g.steps, "leave") }

// The rows of a guarded statement do not hand out the connection they came on: through it a statement would run outside the gate,
// and after the transaction, on whatever transaction the pool gave the connection to next.
func TestTheRowsOfAGuardedHandleHandOutNoConnection(t *testing.T) {
	rows, err := data.Guard(connTx{}, &checkGate{}).Query(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	if rows.Conn() != nil {
		t.Error("the rows of a guarded statement handed out their connection")
	}
}

// connTx is a transaction handle whose rows hand out a connection, as the driver's do.
type connTx struct{ data.DBTX }

func (connTx) Query(context.Context, string, ...any) (pgx.Rows, error) { return connRows{}, nil }

// connRows are rows that hand out a connection.
type connRows struct{ pgx.Rows }

func (connRows) Conn() *pgx.Conn { return &pgx.Conn{} }
