package pipelines_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/plan"
)

// commented is a file whose comment and order only the text keeps.
const commented = "# what we ship\npipeline: shop\n" + threeSteps

func (w *flightWorld) fileOf(t *testing.T, scope tenancy.Scope, pipeline, ref string, number int64) (file pipelines.ReadFile, err error) {
	t.Helper()
	err = w.do(t, scope, true, func(ctx context.Context, u *work.Unit) (e error) {
		file, e = w.flights.FileOf(ctx, u, pipeline, ref, number)
		return e
	})
	return file, err
}

// readAt starts a Flight of a pipeline that is there at a ref and has the Station report what it read, or that it could not.
func (w *flightWorld) readAt(t *testing.T, pipeline, ref string, result func(fence int64) pipelines.PlanResult) pipelines.Flight {
	t.Helper()
	f := w.mustStart(t, w.a, pipeline, ref)
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.heldPlanOf(t, item, fence)
	if _, err := w.report(t, item, result(fence)); err != nil {
		t.Fatal(err)
	}
	got := w.flightOf(t, f.ID)
	if got.Status == flight.Queued {
		w.mustCancel(t, f.ID, "only its file is of interest") // so that the next claim is not one of its steps
	}
	return got
}

// recordStart is the record of a unit that writes rows of Flights by hand.
func recordStart(ctx context.Context, u *work.Unit, flightID, pipeline uuid.UUID) error {
	return u.Record(ctx, entry.Entry{Kind: pipelines.KindFlightStarted, Target: entry.Ref{Kind: pipelines.TargetFlight, ID: flightID},
		Facts: map[string]any{"flight": flightID, "pipeline": pipeline, "number": int64(1), "ref": "main"}})
}

func reads(text string) func(int64) pipelines.PlanResult {
	return func(fence int64) pipelines.PlanResult { return readResult(fence, text) }
}

// The file a Station read is kept as it is in the repository and given with where and when it was read and the graph it makes, though the
// pipeline's repository is hosted elsewhere.
func TestTheFileIsShownAsTheStationReadIt(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	f := w.readAt(t, "payments", "", reads(commented))
	got, err := w.fileOf(t, w.a, "payments", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got.Form != pipelines.FormFile || got.Text != commented || got.Flight.ID != f.ID || got.Flight.Commit != testCommit || got.Flight.Ref != "main" || got.ReadAt == nil {
		t.Errorf("the file: %+v", got)
	}
	checked, err := got.Checked(t.Context())
	if err != nil || !checked.Valid || len(checked.Steps) != 4 || len(checked.Stages) != 3 {
		t.Errorf("what the planner makes of it: %+v, %v", checked, err)
	}
	if _, err = w.fileOf(t, w.b, "payments", "", 0); !errors.Is(err, pipelines.ErrNotFound) {
		t.Errorf("the file read by another Organization: %v", err)
	}
}

// Each ref has the file of its newest Flight, a Flight has its own, and a pipeline that never ran at its default branch shows what it has.
func TestTheFileIsTheOneOfTheRefOrOfTheFlight(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	older, newer := "# older\n"+threeSteps, "# newer\n"+threeSteps
	branch := w.readAt(t, "payments", "release/1", reads(older))
	if got, err := w.fileOf(t, w.a, "payments", "", 0); err != nil || got.Text != older || got.Flight.Ref != "release/1" {
		t.Errorf("with no Flight at the default branch: %+v, %v", got, err)
	}
	first := w.readAt(t, "payments", "", reads(older))
	w.readAt(t, "payments", "", reads(newer))
	last := w.readAt(t, "payments", "release/1", reads(commented))
	for _, c := range []struct {
		ref    string
		number int64
		want   string
	}{
		{"", 0, newer}, {"main", 0, newer}, {"refs/heads/main", 0, newer}, {"release/1", 0, commented},
		{"", first.Number, older}, {"", branch.Number, older}, {"", last.Number, commented},
	} {
		if got, err := w.fileOf(t, w.a, "payments", c.ref, c.number); err != nil || got.Text != c.want {
			t.Errorf("the file at %q of Flight %d: %q, %v; want %q", c.ref, c.number, got.Text, err, c.want)
		}
	}
	if n := w.holdingsOf(t, w.a).DefinitionFiles; n != 3 {
		t.Errorf("%d texts are kept of three that differ", n)
	}
	if _, err := w.fileOf(t, w.a, "payments", "", 99); !errors.Is(err, pipelines.ErrNoFlight) {
		t.Errorf("the file of a Flight that is not there: %v", err)
	}
	if _, err := w.fileOf(t, w.a, "payments", "a..b", 0); !errors.Is(err, pipelines.ErrInvalid) {
		t.Errorf("the file at a ref that is none: %v", err)
	}
}

// A file with a mistake is kept and shown with its problems: it is the one a person has to see.
func TestAFileWithAMistakeIsShownWithItsProblems(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	broken := "steps:\n  build: {image: 'registry.example/tool:1', runs: make}\n"
	if f := w.readAt(t, "payments", "", reads(broken)); f.Status != flight.Failed {
		t.Fatalf("the Flight of a broken file: %+v", f)
	}
	got, err := w.fileOf(t, w.a, "payments", "", 0)
	if err != nil || got.Text != broken {
		t.Fatalf("the file: %+v, %v", got, err)
	}
	if checked, cerr := got.Checked(t.Context()); cerr != nil || checked.Valid || len(checked.Problems) == 0 {
		t.Errorf("its check: %+v, %v", checked, cerr)
	}
}

// A path that leads to some other file does not bring its text to everybody who may see the pipeline: only what has steps is kept.
func TestAFileThatIsNoPipelineFileIsNotKept(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	for what, text := range map[string]string{
		"the settings of a program": "DB_HOST=db.example.com\nDB_NAME=shop\n", "another YAML file": "database:\n  host: db.example.com\n  footsteps: 3\n", "an empty file": "",
	} {
		f := w.readAt(t, "payments", "", reads(text))
		got, err := w.fileOf(t, w.a, "payments", "", f.Number)
		if f.Status != flight.Failed || f.FileID != uuid.Nil || !errors.Is(err, pipelines.ErrNoFile) || got.Text != "" {
			t.Errorf("%s: the Flight %s with the file %v, shown %q, %v", what, f.Status, f.FileID, got.Text, err)
		}
		if strings.Contains(fmt.Sprint(f.Problems), "db.example.com") || refusedWith(err, pipelines.ErrNoFile, "db.example.com") {
			t.Errorf("%s: a value of the file is told: %v, %v", what, f.Problems, err)
		}
	}
	for what, text := range map[string]string{
		"a mistake that is no YAML": "steps:\n  build: {image: 'x\n", "JSON": "{\"pipeline\": \"shop\",\n  \"steps\": {}}", "steps after others": "pipeline: shop\nsteps: []\n",
	} {
		f := w.readAt(t, "payments", "", reads(text))
		if got, err := w.fileOf(t, w.a, "payments", "", f.Number); err != nil || got.Text != text {
			t.Errorf("%s: shown %q, %v", what, got.Text, err)
		}
	}
}

// When there is no file the answer says why: nothing started, a Flight that waits, or what kept the Station from reading.
func TestAFileThatWasNotReadSaysWhy(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	says := func(want string) {
		t.Helper()
		_, err := w.fileOf(t, w.a, "payments", "", 0)
		if r := (*pipelines.Refusal)(nil); !errors.As(err, &r) || !errors.Is(err, pipelines.ErrNoFile) || !strings.Contains(r.Detail, want) {
			t.Errorf("the refusal is %v, want %q in it", err, want)
		}
	}
	says("yet: it is read when a Flight starts")
	w.mustStart(t, w.a, "payments", "")
	says("Flight 1 still waits for a Station")
	item, fence := w.fix.ClaimQueued(t, w.station)
	if _, err := w.report(t, item, pipelines.PlanResult{Fence: fence, Outcome: stations.OutcomeFailed, Code: pipelines.CodeNoFile}); err != nil {
		t.Fatal(err)
	}
	says("the file could not be read for Flight 1: ")
	w.readAt(t, "payments", "release/1", reads(threeSteps))
	if _, err := w.fileOf(t, w.a, "payments", "main", 0); !errors.Is(err, pipelines.ErrNoFile) {
		t.Errorf("a ref whose file was not read: %v", err)
	}
}

// A Flight planned before texts were kept shows its normalized definition, marked as that, with the same graph.
func TestAFlightOfAnEarlierVersionShowsItsNormalizedDefinition(t *testing.T) {
	w := newFlightWorld(t)
	p := w.pipeline(t, w.a, "payments")
	res := definition.Parse([]byte(commented), definition.Options{File: definition.DefaultPath, Key: "pipeline"})
	planned, err := plan.Manual(res.Definition)
	if err != nil {
		t.Fatal(err)
	}
	f := w.mustStart(t, w.a, "payments", "")
	if err = w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		q := pipelinesdb.New(u.Tx())
		id, kerr := q.KeepDefinition(ctx, pipelinesdb.KeepDefinitionParams{OrgID: u.Organization(), ID: uuid.New(), Sha256: planned.DefinitionDigest[:], Body: planned.DefinitionJSON, SchemaVersion: 1})
		if kerr != nil {
			return kerr
		}
		commit, kind, wait := testCommit, pipelines.RefBranch, flight.WaitNoStation
		_, kerr = q.PlanFlight(ctx, pipelinesdb.PlanFlightParams{OrgID: u.Organization(), ID: f.ID, Revision: &commit, RefKind: &kind, DefinitionID: &id, WaitReason: &wait})
		if kerr != nil {
			return kerr
		}
		return recordStart(ctx, u, f.ID, p.ID)
	}); err != nil {
		t.Fatal(err)
	}
	got, err := w.fileOf(t, w.a, "payments", "", 0)
	if err != nil || got.Form != pipelines.FormNormalized || got.ReadAt != nil || !strings.HasPrefix(got.Text, "{\n") || p.ID != got.Pipeline.ID {
		t.Fatalf("the file of an earlier Flight: %+v, %v", got, err)
	}
	if checked, cerr := got.Checked(t.Context()); cerr != nil || !checked.Valid || checked.Name != "shop" || len(checked.Stages) != 3 {
		t.Errorf("its graph: %+v, %v", checked, cerr)
	}
}

// The texts of a pipeline that is removed for good go in pages of their own, not all at once with the pipeline.
func TestTheRemovalOfAPipelineTakesItsFilesInPages(t *testing.T) {
	b, _, _, p := purgedWorld(t, "manyfiles")
	if err := b.do(t, b.a, false, func(ctx context.Context, u *work.Unit) error {
		q := pipelinesdb.New(u.Tx())
		for n := range 120 {
			sum := sha256.Sum256([]byte{byte(n)})
			if _, err := q.KeepDefinitionFile(ctx, pipelinesdb.KeepDefinitionFileParams{OrgID: u.Organization(), ID: uuid.New(), PipelineID: p.ID, Sha256: sum[:], Body: []byte{byte(n)}}); err != nil {
				return err
			}
		}
		return recordStart(ctx, u, uuid.New(), p.ID)
	}); err != nil {
		t.Fatal(err)
	}
	if err := b.purge(t, p, "manyfiles"); err != nil {
		t.Fatal(err)
	}
	if units, _ := b.drain(t, p.ID, 200); units < 3 {
		t.Errorf("120 texts were removed in %d units", units)
	}
	if n := b.holdingsOf(t, b.a).DefinitionFiles; n != 0 {
		t.Errorf("%d texts are left", n)
	}
}
