package pipelines_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/modulecalls/pipelines/pipelinesdbcalls"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

func TestTheWallSuitePassesThePipelinesModule(t *testing.T) {
	man := pipelines.Module{}.Manifest()
	wall.Run(t, wall.Module[pipelinesdb.Queries]{
		Name:       man.Name,
		Migrations: wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir},
		New:        func(tx tenancy.Tx) *pipelinesdb.Queries { return pipelinesdb.New(tx) },
		Calls:      pipelinesdbcalls.Calls(),
		Seed:       seedOrganization,
		Tune:       tuned,
	})
}

// seedOrganization writes rows of an Organization in every table of the module.
func seedOrganization(ctx context.Context, q *pipelinesdb.Queries, org uuid.UUID, tag string) error {
	if _, err := q.ReserveSlot(ctx, pipelinesdb.ReserveSlotParams{OrgID: org, ID: uuid.New(), Most: 100}); err != nil {
		return err
	}
	if _, err := q.ReserveGrantSlot(ctx, pipelinesdb.ReserveGrantSlotParams{OrgID: org, ID: uuid.New(), Most: 100}); err != nil {
		return err
	}
	for n, name := range []string{tag + "-one", tag + "-two"} {
		p, err := q.CreatePipeline(ctx, pipelinesdb.CreatePipelineParams{
			OrgID: org, ID: uuid.New(), Name: name, NameKey: []byte(name), RepositoryUrl: "https://git.example.com/" + name + ".git",
			DefaultBranch: "main", DefinitionPath: ".launchway/pipeline.yaml", Settings: []byte("{}"),
		})
		if err != nil {
			return err
		}
		if err = seedFlight(ctx, q, org, p.ID, seededFlight(org, n), tag+"-"+name); err != nil {
			return err
		}
		if _, err = q.InsertGrant(ctx, pipelinesdb.InsertGrantParams{OrgID: org, ID: uuid.New(), Store: "vault", KeyPattern: tag + "-" + name,
			Use: "secret", DefinitionPaths: []string{}, TargetKind: "pipeline", TargetID: p.ID, GrantedByKind: "person", GrantedBy: uuid.New()}); err != nil {
			return err
		}
		if _, err = q.KeepDefinitionFile(ctx, pipelinesdb.KeepDefinitionFileParams{OrgID: org, ID: uuid.New(), PipelineID: p.ID, Sha256: sha256Of(name), Body: []byte(name)}); err != nil {
			return err
		}
		if _, err = q.InsertFileRead(ctx, pipelinesdb.InsertFileReadParams{OrgID: org, ID: uuid.New(), PipelineID: p.ID, Ref: "main", Source: "seeded", AskedByKind: "person", AskedBy: uuid.New(), CreatedAt: time.Now()}); err != nil {
			return err
		}
		if _, err = q.InsertPushSkip(ctx, pipelinesdb.InsertPushSkipParams{OrgID: org, ID: uuid.New(), PipelineID: p.ID, EventID: uuid.New()}); err != nil {
			return err
		}
	}
	return nil
}

// tuned sets the values the tables' checks hold a row to; the suite's own values are not ones a pipeline can have.
func tuned(_ string, params any) {
	switch p := params.(type) {
	case *pipelinesdb.CreatePipelineParams:
		p.Name, p.NameKey, p.RepositoryUrl = "tuned", []byte("tuned"), "https://git.example.com/tuned.git"
		p.CredentialStore, p.CredentialKey, p.CredentialField = nil, nil, nil
		p.DefaultBranch, p.DefinitionPath, p.Settings = "main", ".launchway/pipeline.yaml", []byte("{}")
	case *pipelinesdb.UpdatePipelineParams:
		p.RepositoryUrl, p.DefaultBranch, p.DefinitionPath, p.Settings = "https://git.example.com/tuned.git", "main", ".launchway/pipeline.yaml", []byte("{}")
		p.CredentialStore, p.CredentialKey, p.CredentialField = nil, nil, nil
	case *pipelinesdb.InsertFlightParams:
		p.Number, p.Ref, p.StartedByKind = 1, "main", "person"
	case *pipelinesdb.InsertFlightPullParams:
		p.Number, p.Head, p.Base, p.Target = 1, strings.Repeat("a", 40), strings.Repeat("b", 40), "main"
	case *pipelinesdb.KeepDefinitionParams:
		p.Sha256, p.Body, p.SchemaVersion = bytes.Repeat([]byte{7}, 32), []byte("{}"), 1
	case *pipelinesdb.KeepDefinitionFileParams:
		p.Sha256, p.Body = bytes.Repeat([]byte{7}, 32), []byte("steps: {}")
	case *pipelinesdb.InsertFileReadParams:
		p.Ref, p.Source, p.AskedByKind = "main", "tuned", "person"
	case *pipelinesdb.InsertGrantParams:
		p.Store, p.KeyPattern, p.Field, p.Use, p.DefinitionPaths, p.TargetKind, p.GrantedByKind = "vault", "tuned", "", "secret", []string{}, "pipeline", "person"
	case *pipelinesdb.InsertStepAttemptParams:
		p.Step, p.Attempt, p.Status, p.Needs = "build", 1, "pending", []byte("[]")
	case *pipelinesdb.InsertArtifactParams:
		p.Name, p.Manifest = "dist", []byte("[]")
	case *pipelinesdb.InsertOutputParams:
		p.Name, p.Type, p.Path, p.Sha256 = "dist", "directory", "dist", strings.Repeat("a", 64)
	case *pipelinesdb.InsertTestReportParams:
		// The suite's own values are counts that do not add up.
		p.Files, p.Total, p.Passed, p.Failed, p.Errored, p.Skipped, p.Flaky, p.Listed, p.Problems = 1, 1, 1, 0, 0, 0, 0, 1, []byte("[]")
	case *pipelinesdb.InsertTestFailureParams:
		*p = failureParams(p.OrgID, p.ReportID, "tuned")
	default:
		tunedSplit(params)
		tunedInputs(params)
	}
}

// tunedSplit sets the values of the rows of a divided step.
func tunedSplit(params any) {
	switch p := params.(type) {
	case *pipelinesdb.InsertSplitParams:
		p.Step, p.Parts, p.Items, p.Bytes, p.ItemsKey, p.DealtBy, p.Dealt = "test", 2, 1, 2, strings.Repeat("a", 64), pipelines.DealtByName, []byte("[]")
		p.PartItems, p.PartMs = []int32{1, 0}, []int64{0, 0}
	case *pipelinesdb.KeepItemTimesParams:
		p.Step, p.Ids, p.ItemKeys, p.TookMs, p.SeenAt = "test", []uuid.UUID{uuid.New()}, []string{strings.Repeat("0a", 16)}, []int64{1}, time.Now()
	}
}

// tunedInputs points the statements of a Flight's inputs at a seeded Flight.
func tunedInputs(params any) {
	switch p := params.(type) {
	case *pipelinesdb.SetFlightGivenParams:
		p.ID, p.Given = seededFlight(p.OrgID, 1), []byte("{}")
	case *pipelinesdb.SetFlightInputsParams:
		p.ID, p.Resolved = seededFlight(p.OrgID, 0), []byte("[]")
	case *pipelinesdb.GivenInputsParams:
		p.ID = seededFlight(p.OrgID, 0)
	case *pipelinesdb.ResolvedInputsParams:
		p.ID = seededFlight(p.OrgID, 0)
	}
}

// seededFlight is the id of the n-th seeded Flight of an Organization.
func seededFlight(org uuid.UUID, n int) uuid.UUID { return uuid.NewSHA1(org, []byte(strconv.Itoa(n))) }

// seedFlight writes a Flight of a pipeline, a definition and a step attempt of the Flight.
func seedFlight(ctx context.Context, q *pipelinesdb.Queries, org, pipeline, id uuid.UUID, tag string) error {
	number, err := q.TakeFlightNumber(ctx, pipelinesdb.TakeFlightNumberParams{OrgID: org, ID: uuid.New(), PipelineID: pipeline})
	if err != nil {
		return err
	}
	wait := "definition_pending"
	f, err := q.InsertFlight(ctx, pipelinesdb.InsertFlightParams{
		OrgID: org, ID: id, PipelineID: pipeline, Number: number, WaitReason: &wait, Ref: tag, StartedByKind: "person",
		StartedBy: uuid.New(), DeadlineAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		return err
	}
	if _, err = q.InsertFlightPull(ctx, pipelinesdb.InsertFlightPullParams{
		OrgID: org, ID: uuid.New(), FlightID: f.ID, RepositoryID: uuid.New(), Number: 1, Head: strings.Repeat("a", 40), Base: strings.Repeat("b", 40), Target: tag, TestOrder: 1,
	}); err != nil {
		return err
	}
	if _, err = q.KeepDefinition(ctx, pipelinesdb.KeepDefinitionParams{
		OrgID: org, ID: uuid.New(), Sha256: sha256Of(tag), Body: []byte("{}"), SchemaVersion: 1,
	}); err != nil {
		return err
	}
	attempt, err := q.InsertStepAttempt(ctx, pipelinesdb.InsertStepAttemptParams{
		OrgID: org, ID: uuid.New(), FlightID: f.ID, Step: "build", Attempt: 1, Status: "pending", Needs: []byte("[]"),
	})
	if err != nil {
		return err
	}
	// The first Flight has inputs; the second has none, so that the probe of the first write of them has a Flight to give them to.
	if id == seededFlight(org, 0) {
		if err = q.SetFlightGiven(ctx, pipelinesdb.SetFlightGivenParams{OrgID: org, ID: f.ID, Given: []byte("{}")}); err != nil {
			return err
		}
	}
	if _, err = q.InsertArtifact(ctx, pipelinesdb.InsertArtifactParams{
		OrgID: org, ID: uuid.New(), FlightID: f.ID, AttemptID: attempt.ID, Name: "dist", ObjectID: uuid.New(), Files: 0, Bytes: 0, Manifest: []byte("[]"),
	}); err != nil {
		return err
	}
	if _, err = q.InsertOutput(ctx, pipelinesdb.InsertOutputParams{
		OrgID: org, ID: uuid.New(), FlightID: f.ID, AttemptID: attempt.ID, Name: "dist", Type: "directory", Path: "dist",
		ObjectID: uuid.New(), Files: 1, Bytes: 10, Sha256: strings.Repeat("a", 64),
	}); err != nil {
		return err
	}
	if err = q.InsertSplit(ctx, pipelinesdb.InsertSplitParams{
		OrgID: org, ID: uuid.New(), FlightID: f.ID, Step: "test", Parts: 1, Items: 1, Bytes: 2, ItemsKey: strings.Repeat("a", 64), DealtBy: pipelines.DealtByName, Dealt: []byte("[]"), PartItems: []int32{1}, PartMs: []int64{0},
	}); err != nil {
		return err
	}
	if _, err = q.KeepItemTimes(ctx, pipelinesdb.KeepItemTimesParams{
		OrgID: org, Ids: []uuid.UUID{uuid.New()}, PipelineID: pipeline, Step: "test", ItemKeys: []string{strings.Repeat("0a", 16)}, TookMs: []int64{1}, SeenAt: time.Now(),
	}); err != nil {
		return err
	}
	report, err := q.InsertTestReport(ctx, pipelinesdb.InsertTestReportParams{
		OrgID: org, ID: uuid.New(), AttemptID: attempt.ID, Files: 1, Total: 1, Failed: 1, Listed: 1, Problems: []byte("[]"),
	})
	if err != nil {
		return err
	}
	_, err = q.InsertTestFailure(ctx, failureParams(org, report.ID, tag))
	return err
}

// failureParams is one test that failed, as a report holds it.
func failureParams(org, report uuid.UUID, name string) pipelinesdb.InsertTestFailureParams {
	return pipelinesdb.InsertTestFailureParams{
		OrgID: org, ReportID: report, ID: uuid.New(), TestKey: strings.Repeat("0a", 16), Suite: "api", Name: name,
		Status: pipelines.TestFailed, DurationMs: 1, MessageSealed: crypttest.Envelope(),
	}
}

func sha256Of(s string) []byte {
	sum := sha256.Sum256([]byte(s))
	return sum[:]
}
