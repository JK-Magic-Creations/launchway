package pipelines_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// seedTests gives the build step of the server's Flight a report of two tests, one of which failed, with a stored list.
func (b *bytesServer) seedTests(t *testing.T) (report uuid.UUID) {
	t.Helper()
	list, failure := uuid.New(), uuid.New()
	b.store.objects[list] = newObject("{}\n{}\n", true)
	flight := uuid.MustParse(b.flight)
	report = uuid.New()
	if err := b.units.Do(actortest.User(t.Context(), person, uuid.New()), b.scope, false, func(ctx context.Context, u *work.Unit) error {
		q := pipelinesdb.New(u.Tx())
		steps, serr := q.ListFlightArtifacts(ctx, pipelinesdb.ListFlightArtifactsParams{OrgID: u.Organization(), FlightID: flight, PageSize: 1})
		if serr != nil {
			return serr
		}
		if _, serr = q.InsertTestReport(ctx, pipelinesdb.InsertTestReportParams{
			OrgID: u.Organization(), ID: report, AttemptID: steps[0].AttemptID, ObjectID: &list, Bytes: 6, Files: 1, Total: 2, Passed: 1, Failed: 1, Listed: 2, DurationMs: 9, Problems: []byte("[]"),
		}); serr != nil {
			return serr
		}
		sealed, serr := b.sealer.SealIn(ctx, u, "pipelines.test_failures", "message_sealed", failure, []byte("want 200"))
		if serr != nil {
			return serr
		}
		one := failureParams(u.Organization(), report, "writes")
		one.ID = failure
		if one.MessageSealed, serr = module.ParseSealed(sealed); serr != nil {
			return serr
		}
		if _, serr = q.InsertTestFailure(ctx, one); serr != nil {
			return serr
		}
		return u.Record(ctx, entry.Entry{Kind: pipelines.KindStepFinished, Target: entry.Ref{Kind: pipelines.TargetFlight, ID: flight},
			Facts: map[string]any{"flight": flight, "step": "build", "attempt": int64(1), "status": "failed", "cause": "", "image_digest": ""}})
	}); err != nil {
		t.Fatal(err)
	}
	return report
}

// The tests of a Flight and of a pipeline are read over the wire by who may read pipelines, marked as text that is not to be trusted, and the
// list of all of them is saved and never shown.
func TestTheTestsOfAFlightAreReadOverTheWire(t *testing.T) {
	b := newBytesServer(t)
	report := b.seedTests(t).String()
	flight := "/flights/" + b.flight
	for path, want := range map[string]string{
		flight + "/tests":                                    `"failed":1`,
		flight + "/test-failures":                            `"message":"want 200"`,
		flight + "/test-failures?step=build":                 `"name":"writes"`,
		"/pipelines/payments/test-failures":                  `"flight_number":1`,
		"/pipelines/payments/test-failures?contains=WRI":     `"name":"writes"`,
		"/pipelines/payments/test-failures?flaky=true":       `"items":[]`,
		"/pipelines/payments/test-failures?test=" + aKey():   `"name":"writes"`,
		"/pipelines/payments/test-failures?contains=nothing": `"items":[]`,
		flight + "/test-failures?step=lint":                  `"items":[]`,
	} {
		status, body, _ := b.raw(t, "maintainer", path)
		if status != 200 || !strings.Contains(body, want) || !strings.Contains(body, `"untrusted":true`) || !strings.Contains(body, `"source":"step output"`) {
			t.Errorf("%s: %d %s, want %s", path, status, body, want)
		}
	}
	status, body, head := b.raw(t, "maintainer", flight+"/tests/"+report)
	if status != 200 || body != "{}\n{}\n" || head.Get("Content-Disposition") != "attachment; filename=build-tests.jsonl" || head.Get("Content-Type") != "application/octet-stream" {
		t.Errorf("the list: %d %q %v", status, body, head)
	}
	for name, path := range map[string]string{
		"a report that is none": flight + "/tests/" + uuid.NewString(), "another Flight": "/flights/" + uuid.NewString() + "/tests/" + report,
		"the tests of a Flight that is none": "/flights/" + uuid.NewString() + "/tests", "a pipeline that is none": "/pipelines/other/test-failures",
	} {
		if status, _, _ = b.raw(t, "maintainer", path); status != 404 {
			t.Errorf("%s: %d", name, status)
		}
	}
	for _, path := range []string{flight + "/tests", flight + "/test-failures", "/pipelines/payments/test-failures"} {
		if status, _, _ = b.raw(t, "maintainer", path+"?cursor=garbage"); status != 400 {
			t.Errorf("%s with a cursor that is not ours: %d", path, status)
		}
	}
}

// aKey is the key of the test failureParams names.
func aKey() string { return strings.Repeat("0a", 16) }
