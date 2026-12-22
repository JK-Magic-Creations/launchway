package pipelines_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// A Flight is read by the number it has in its pipeline: the same number in another pipeline is another Flight, a number no Flight has and
// a pipeline that is not there are the same answer, and the Flights of another Organization's pipeline of the same name are never read.
func TestAFlightIsReadByItsNumberInItsOwnPipeline(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	w.pipeline(t, w.a, "billing")
	first := w.mustStart(t, w.a, "payments", "")
	second := w.mustStart(t, w.a, "payments", "")
	other := w.mustStart(t, w.a, "billing", "")
	w.createPlain(t, w.b, pipe("payments"))
	get := func(org string, pipeline string, number int64) (pipelines.Flight, error) {
		scope := w.a
		if org == "b" {
			scope = w.b
		}
		var f pipelines.Flight
		err := w.do(t, scope, true, func(ctx context.Context, u *work.Unit) (err error) {
			f, err = w.flights.GetFlightByNumber(ctx, u, pipeline, number)
			return err
		})
		return f, err
	}
	for name, c := range map[string]struct {
		org, pipeline string
		number        int64
		want          uuid.UUID
	}{
		"the first of a pipeline":                     {"a", "payments", 1, first.ID},
		"the second of a pipeline":                    {"a", "payments", 2, second.ID},
		"the pipeline's name in another case":         {"a", "PAYMENTS", 2, second.ID},
		"number one of another pipeline is its own":   {"a", "billing", 1, other.ID},
		"a number no Flight of the pipeline has":      {"a", "payments", 3, uuid.Nil},
		"a number that is not a number":               {"a", "payments", 0, uuid.Nil},
		"a pipeline that is not there":                {"a", "nothing", 1, uuid.Nil},
		"another Organization's pipeline of the name": {"b", "payments", 1, uuid.Nil},
	} {
		f, err := get(c.org, c.pipeline, c.number)
		switch {
		case c.want == uuid.Nil && !errors.Is(err, pipelines.ErrNoFlight):
			t.Errorf("%s: %+v, %v, want no such Flight", name, f, err)
		case c.want != uuid.Nil && (err != nil || f.ID != c.want || f.Number != c.number):
			t.Errorf("%s: %+v, %v, want Flight %s", name, f, err, c.want)
		}
	}
}

// The statement that reads a Flight by its number names the Organization it reads for, whatever the database's own wall would show: asked
// for another Organization with the id of a pipeline of this one, it finds nothing.
func TestTheReadByNumberNamesTheOrganizationItReadsFor(t *testing.T) {
	w := newFlightWorld(t)
	p := w.pipeline(t, w.a, "payments")
	w.mustStart(t, w.a, "payments", "")
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		q := pipelinesdb.New(u.Tx())
		if _, err := q.GetFlightByNumber(ctx, pipelinesdb.GetFlightByNumberParams{OrgID: u.Organization(), PipelineID: p.ID, Number: 1}); err != nil {
			t.Errorf("the Flight of its own Organization: %v", err)
		}
		if row, err := q.GetFlightByNumber(ctx, pipelinesdb.GetFlightByNumberParams{OrgID: w.b.Organization().ID(), PipelineID: p.ID, Number: 1}); err == nil {
			t.Errorf("the statement answered a Flight of %s for the Organization %s: %+v", u.Organization(), w.b.Organization().ID(), row)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// The read by number is an index lookup on the unique index of the Organization, the pipeline and the number, never a scan.
func TestTheReadByNumberUsesTheIndexOfTheNumbers(t *testing.T) {
	w := newFlightWorld(t)
	p := w.pipeline(t, w.a, "payments")
	if err := w.cell.SetModuleSetting(t.Context(), w.a.Organization(), pipelines.Name, pipelines.SettingMaxOpenFlights, "1000"); err != nil {
		t.Fatal(err)
	}
	for range 200 {
		w.mustStart(t, w.a, "payments", "")
	}
	testlib.Analyze(t, w.appURL, "pipelines.flights")
	lit := func(id uuid.UUID) string { return "'" + id.String() + "'::uuid" }
	plan := testlib.ExplainGenericBound(t, w.appURL, w.a.Organization().ID().String(), purgeQueries, "getFlightByNumber", lit(w.a.Organization().ID()), lit(p.ID), "2")
	if len(plan.SeqScans) != 0 || !slices.Contains(plan.Indexes, "flights_org_id_pipeline_id_number_key") || plan.Read > 2 || plan.Sorted != 0 {
		t.Errorf("the read by number reads %v from beginning to end, indexes %v, %d rows, %d sorts", plan.SeqScans, plan.Indexes, plan.Read, plan.Sorted)
	}
}
