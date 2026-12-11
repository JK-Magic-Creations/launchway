package data_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

func TestViolationNamesTheRuleThatWasBroken(t *testing.T) {
	w := newWidgets(t, data.Config{})
	insert := func(ctx context.Context, q *fixturedb.Queries, p fixturedb.CreateWidgetParams) error {
		_, err := q.CreateWidget(ctx, p)
		return err
	}
	run := func(p fixturedb.CreateWidgetParams) error {
		return w.pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
			q, err := w.bind(ctx, tx)
			if err != nil {
				return err
			}
			return insert(ctx, q, p)
		})
	}
	cases := []struct {
		name       string
		params     fixturedb.CreateWidgetParams
		kind       data.ViolationKind
		constraint string
	}{
		{"unique", fixturedb.CreateWidgetParams{OrgID: w.org, ID: newID(t), Name: "start"}, data.UniqueViolation, "widgets_org_id_name_key"},
		{"check", fixturedb.CreateWidgetParams{OrgID: w.org, ID: newID(t), Name: strings.Repeat("x", 101)}, data.CheckViolation, "widgets_name_check"},
		{"policy", fixturedb.CreateWidgetParams{OrgID: newID(t), ID: newID(t), Name: "elsewhere"}, data.PolicyViolation, ""},
	}
	for _, c := range cases {
		kind, constraint, ok := data.Violation(run(c.params))
		if !ok || kind != c.kind || constraint != c.constraint {
			t.Errorf("%s: got kind %d, constraint %q, ok %v; want %d, %q", c.name, kind, constraint, ok, c.kind, c.constraint)
		}
	}
	if _, _, ok := data.Violation(errors.New("plain")); ok {
		t.Error("a plain error was read as a violation")
	}
}

func TestIsNoRowsSeesAMissingRow(t *testing.T) {
	w := newWidgets(t, data.Config{})
	err := w.pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		q, err := w.bind(ctx, tx)
		if err != nil {
			return err
		}
		_, err = q.GetWidget(ctx, fixturedb.GetWidgetParams{OrgID: w.org, ID: newID(t)})
		return err
	})
	if !data.IsNoRows(err) {
		t.Fatalf("got %v, want a missing row", err)
	}
	if data.IsNoRows(errors.New("plain")) {
		t.Error("a plain error was read as a missing row")
	}
}

// The two refusals that share a code are told apart by the field that names the routine of the server, never by the text.
func TestAPolicyRefusalAndAMissingRightAreTwoKinds(t *testing.T) {
	policy := &pgconn.PgError{Code: "42501", Routine: "ExecWithCheckOptions", Message: "words that mean nothing here"}
	right := &pgconn.PgError{Code: "42501", Routine: "aclcheck_error", Message: "row-level security policy"}
	if kind, _, ok := data.Violation(policy); !ok || kind != data.PolicyViolation {
		t.Errorf("a policy refusal: %d, %v", kind, ok)
	}
	if kind, _, ok := data.Violation(right); !ok || kind != data.PermissionDenied {
		t.Errorf("a missing right whose text mentions a policy: %d, %v", kind, ok)
	}
}
