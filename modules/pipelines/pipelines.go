package pipelines

import (
	"context"
	"embed"
	"errors"
	"slices"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

//go:embed contract.yaml
var contractYAML []byte

//go:embed migrations/*.sql
var migrations embed.FS

// Name is the module's name: its migration source, its database schema and the prefix of its kinds.
const Name = "pipelines"

// eraseBatch is how many pipelines one call of the module's erasure removes: the size of a statement, not a limit of anyone's.
const eraseBatch = 500

// Module is the pipeline records module: hand it to the server's set of modules (module.Load). The zero value is the module a server
// serves; its store of bytes is the kernel's (Kit.Blobs).
type Module struct {
	// store, set by the module's own tests, stands in for the kernel's way to the bytes of a step.
	store byteStore
	// check, set by the module's own tests, stands in for the reading of a definition.
	check checker
	// Covered reads what the refs named for a pipeline's secrets cover in its repository, which the server gives from the Git part. Nil on a
	// server with none: then a setting is not told what it covers.
	Covered CoveredFunc
}

// Manifest says what the module brings: its table, its part of the contract, its kinds of entry, its settings and its part in the
// deletion of an Organization.
func (Module) Manifest() module.Manifest {
	return module.Manifest{
		Name:       Name,
		Explain:    "Keeps the records of an Organization's pipelines: the repository each one reads its definition from, the credential reference it uses and the branch and file it names.",
		Migrations: &module.Migrations{FS: migrations},
		Contract:   contractYAML,
		Decisions:  []string{PermissionCredentials},
		Asks:       []string{PermissionCredentials, PermissionGitRead, permissionPlace},
		Records:    append(append(append(append(kinds(), flightKinds()...), triggerKinds()...), grantKinds()...), slices.Concat(cloneKinds(), secretRefKinds(), fileReadKinds())...),
		Needs:      []string{"git"},
		Resources:  []projects.KindDecl{{Name: resourcePipeline, Explain: "A pipeline of the Organization.", Read: "pipelines.read"}},
		Graph: module.GraphDecl{Nodes: []module.GraphNodeKind{{Name: TargetPipeline, Explain: "A pipeline of the Organization, by its id.",
			Props: []module.GraphProp{{Name: "name", Type: module.GraphString, Max: nameBound}}}}},
		PlaceJob:      KindPlace,
		Subscriptions: []module.Subscription{{Signal: SignalRefUpdated, Job: JobPush}, {Signal: SignalPullMerged, Job: JobPull}, {Signal: SignalRemoved, Job: JobUnlink}},
		Jobs: []module.JobKind{
			{Kind: KindCount, Explain: "Counts the Flights of one pipeline for the sums its Project is shown with, after a change of build or of the default branch."},
			{Kind: KindPlace, Explain: "Gives a page of the pipelines that have no place in a Project one, beside their repositories, and queues itself while there are more."},
			{Kind: JobUnlink, Explain: "Takes the link to a hosted repository off the pipelines linked to it, once the repository is removed for good, and records why."},
			{Kind: JobPushStart, Explain: "Starts the Flight of one pipeline for one push, as the pusher, once; it records why when it starts none, and is retried when the pipeline or its repository is at a limit."},
			{Kind: JobPush, Explain: "Queues the start of a Flight for each pipeline linked to a repository, for a push to one of its branches or tags, once for each pipeline however often the push is delivered."},
			{Kind: JobPull, Explain: "Queues the start of a Flight for each pipeline linked to a repository, for a pull request that was merged with its target to be tested."},
			{Kind: JobPlanLost, Explain: "Fails a Flight as lost, once the queue has lost the item that read its definition: the Flight ends failed with the cause station_lost. A read of the file without a Flight ends failed the same way."},
			{Kind: JobDeadline, Explain: "Cancels a Flight that has not ended at its deadline, with every step that has not ended: the Flight ends canceled with the cause deadline."},
			{Kind: JobReplace, Explain: "Cancels the Flights that older pushes to a branch started, once a newer push has one and the pipeline's file says that it replaces them."},
			{Kind: JobStartWaiting, Explain: "Starts the steps of a Flight that waits for the older ones it replaces, once nothing of them can run any more: they have ended, and the lease of a Station that did not answer is over."},
			{Kind: JobReadAgain, Explain: "Has a Station read the definition of a Flight again, once the pause after a read that the Git server did not answer is over."},
			{Kind: JobFileReadOver, Explain: "Gives up a read of the file of a pipeline that was asked for without a Flight, when no Station has done it within two minutes, and says why."},
			{Kind: JobRetry, Explain: "Queues an attempt that waits for its time: once the pause its definition asks for between the attempts is over, or once no Station can still run an earlier one."},
			{Kind: JobSilent, Explain: "Ends the steps of a canceled Flight whose Stations did not say that they stopped them, after two minutes when the Station answers and when its lease ends when it does not: each ends canceled with the cause station_silent, and the Flight with them."},
			{Kind: JobSilentBefore, Explain: "The same work under the name that earlier servers queue it with."},
			{Kind: JobCleanUp, Explain: "Stops what is left of the clean-up of a canceled Flight, the steps that run always, fifteen minutes after the cancel or after the lease of a Station that does not answer."},
			{Kind: JobPurge, Explain: "Removes a pipeline that is being purged a page at a time: lets go of the stored logs and artifacts of a page of its attempts, removes them and then their Flight, and queues itself until nothing is left."},
			{Kind: JobStepLost, Explain: "Fails a step attempt as lost, once the queue has lost the item that ran it: the attempt ends failed with the cause station_lost and the Flight goes on from there."},
		},
		Blobs:  blobKinds(),
		Sealed: []module.SealedColumn{{Table: testFailuresTable, Column: testMessageColumn}},
		Items: []module.ItemKind{{
			Kind: KindPlanItem, Explain: "Reading the definition of a Flight at its ref, or the file of a pipeline for somebody who asked to see it: a Station of the pipeline's pool reads the file and reports what it found to the module's own route, which finishes the item.",
			OnLost: JobPlanLost,
		}, {
			Kind: KindStepItem, Explain: "Running one attempt of a step of a Flight: a Station of the pipeline's pool runs it and reports the result to the module's own route, which finishes the item. The Station writes the step's log while it runs and its artifacts at the end, through the kernel's routes for the objects of an item it holds.",
			OnLost: JobStepLost, Writes: stepWrites(),
		}},
		Settings: append([]module.Setting{{
			Name: SettingMaxPipelines, Explain: "How many pipelines an Organization may hold: live, archived and in the trash alike, until each is removed for good.",
			Class: blob.ClassOperational, Type: module.SettingInt, Default: "200", Min: 1, Max: 10000, Organization: true,
		}}, append(append(flightSettings(), grantSettings()...), byteSettings()...)...),
		Participant: participant{},
	}
}

// Start binds a handler to every operation of the contract.
func (m Module) Start(_ context.Context, kit *module.Kit) error {
	records := New(kit.Settings()).WithLookups(kit.Lookups()).WithAuthorizer(kit)
	if units := kit.Stations(); units != nil {
		records.WithPools(units)
	}
	var queue jobEnqueuer // a nil interface, not a nil queue in one: a server without a queue removes a pipeline in one unit (see startPurge)
	if q := kit.Jobs(); q != nil {
		queue = q
	}
	flights := m.flights(kit, records, queue)
	if kit.Blobs() != nil && queue == nil {
		return ErrNoJobs
	}
	records.WithBytes(flights.blobs, queue)
	records.withKitRegister(kit)
	h := &handlers{Records: records, Flights: flights, check: m.check, covered: m.Covered}
	if h.check == nil {
		h.check = Check
	}
	r := kit.API()
	return errors.Join(
		bindJobs(kit, h),
		api.HandleOrg(r, "pipelinesHeldPlan", h.heldPlan),
		api.HandleOrg(r, "pipelinesFinishPlan", h.finishPlan),
		api.HandleOrg(r, "pipelinesHeldStep", h.heldStep),
		api.HandleOrg(r, "pipelinesFinishStep", h.finishStep),
		api.HandleOrg(r, "pipelinesDivideStep", h.divideStep),
		api.HandleOrgFile(r, "pipelinesReadInput", h.readInput),
		api.HandleOrg(r, "pipelinesAskFileRead", h.askFileRead),
		api.HandleOrg(r, "pipelinesGetFileRead", h.getFileRead),
		api.HandleOrg(r, "pipelinesListPipelines", h.listPipelines),
		api.HandleOrg(r, "pipelinesCreatePipeline", h.createPipeline),
		api.HandleOrg(r, "pipelinesGetPipeline", h.getPipeline),
		api.HandleOrg(r, "pipelinesUpdatePipeline", h.updatePipeline),
		api.HandleOrg(r, "pipelinesArchivePipeline", h.archivePipeline),
		api.HandleOrg(r, "pipelinesUnarchivePipeline", h.unarchivePipeline),
		api.HandleOrg(r, "pipelinesTrashPipeline", h.trashPipeline),
		api.HandleOrg(r, "pipelinesListTrash", h.listTrash),
		api.HandleOrg(r, "pipelinesRestorePipeline", h.restorePipeline),
		api.HandleOrg(r, "pipelinesPurgePipeline", h.purgePipeline),
		api.HandleOrg(r, operationStartFlight, h.startFlight),
		api.HandleOrg(r, "pipelinesCancelFlight", h.cancelFlight),
		api.HandleOrg(r, "pipelinesPlanRerun", h.planRerun),
		api.HandleOrg(r, "pipelinesRerunFlight", h.rerunFlight),
		api.HandleOrg(r, "pipelinesSetSecretRefs", h.setSecretRefs),
		api.HandleOrg(r, "pipelinesSetCredential", h.setCredential),
		api.HandleOrg(r, "pipelinesCreateSecretGrant", h.createSecretGrant),
		api.HandleOrg(r, "pipelinesListSecretGrants", h.listSecretGrants),
		api.HandleOrg(r, "pipelinesRevokeSecretGrant", h.revokeSecretGrant),
		api.HandleOrg(r, "pipelinesListFlights", h.listFlights),
		api.HandleOrg(r, "pipelinesGetFlight", h.getFlight),
		api.HandleOrg(r, "pipelinesGetPipelineFile", h.getPipelineFile),
		api.HandleOrg(r, "pipelinesGetFlightByNumber", h.getFlightByNumber),
		api.HandleOrg(r, "pipelinesValidateDefinition", h.validateDefinition),
		api.HandleOrg(r, "pipelinesListFlightSteps", h.listFlightSteps),
		api.HandleOrgFile(r, "pipelinesReadStepLog", h.readStepLog),
		api.HandleOrg(r, "pipelinesReadStepLogText", h.readStepLogText),
		api.HandleOrg(r, "pipelinesListFlightArtifacts", h.listFlightArtifacts),
		api.HandleOrgFile(r, "pipelinesDownloadArtifact", h.downloadArtifact),
		api.HandleOrg(r, "pipelinesListFlightSplits", h.listFlightSplits),
		api.HandleOrg(r, "pipelinesListSplitItems", h.listSplitItems),
		api.HandleOrg(r, "pipelinesListFlightTests", h.listFlightTests),
		api.HandleOrg(r, "pipelinesListFlightTestFailures", h.listFlightTestFailures),
		api.HandleOrgFile(r, "pipelinesDownloadTests", h.downloadTests),
		api.HandleOrg(r, "pipelinesListTestFailures", h.listTestFailures),
		asksWhoMayRun(r),
	)
}

// flights are the work on Flights with what the server hands the module.
func (m Module) flights(kit *module.Kit, records *Records, queue jobEnqueuer) *Flights {
	flights := NewFlights(records, kit.Stations(), kit.Clock()).WithJobs(queue).WithBlobs(kit.Blobs()).WithVariables(kit).WithLogger(kit.Logger()).WithLedger(kit).WithReports(kit.Reports())
	if m.store != nil {
		flights.blobs = m.store
	}
	if s := kit.Sealer(); s != nil {
		flights.sealer = s
	}
	return flights
}

// bindJobs binds the jobs the module queues for itself.
func bindJobs(kit *module.Kit, h *handlers) error {
	return errors.Join(
		kit.Job(JobPush, h.OnPush, jobs.KindOptions{}),
		kit.Job(JobPull, h.OnPull, jobs.KindOptions{}),
		kit.Job(JobPushStart, h.StartPush, jobs.KindOptions{}),
		kit.Job(JobUnlink, Unlink, jobs.KindOptions{}),
		kit.Job(KindPlace, h.PlaceJob, jobs.KindOptions{}),
		kit.Job(KindCount, h.CountJob, jobs.KindOptions{}),
		kit.Job(JobPlanLost, h.PlanLost, jobs.KindOptions{}),
		kit.Job(JobStepLost, h.StepLost, jobs.KindOptions{}),
		kit.Job(JobDeadline, h.Deadline, jobs.KindOptions{}),
		kit.Job(JobReplace, h.Replace, jobs.KindOptions{}),
		kit.Job(JobReadAgain, h.ReadAgain, jobs.KindOptions{}),
		kit.Job(JobFileReadOver, h.FileReadOver, jobs.KindOptions{}),
		kit.Job(JobRetry, h.Retry, jobs.KindOptions{}),
		kit.Job(JobStartWaiting, h.StartWaiting, jobs.KindOptions{}),
		kit.Job(JobCleanUp, h.CleanUp, jobs.KindOptions{}),
		kit.Job(JobSilent, h.Silent, jobs.KindOptions{}),
		kit.Job(JobSilentBefore, h.Silent, jobs.KindOptions{}),
		kit.Job(JobPurge, h.PurgeJob, jobs.KindOptions{}),
	)
}

// asksWhoMayRun declares, for each operation that answers a pipeline with can.run, that it asks whether the caller could start a
// Flight. It comes after the handlers are bound.
func asksWhoMayRun(r *api.Registry) error {
	var errs []error
	for _, id := range []string{
		"pipelinesListPipelines", "pipelinesCreatePipeline", "pipelinesGetPipeline", "pipelinesUpdatePipeline", "pipelinesArchivePipeline",
		"pipelinesUnarchivePipeline", "pipelinesRestorePipeline", "pipelinesSetSecretRefs", "pipelinesSetCredential",
	} {
		errs = append(errs, api.AlsoAsks(r, id, operationStartFlight))
	}
	return errors.Join(errs...)
}

// participant is the module's part in the deletion of an Organization: it never refuses, and erases the pipelines a batch at a time,
// then the Organization's count.
type participant struct{}

func (participant) Refuse(context.Context, *work.Unit) error { return nil }

func (participant) Erase(ctx context.Context, e *work.Erasure) (done bool, err error) {
	err = e.Do(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		q, org := pipelinesdb.New(tx), e.Organization()
		// What hangs on a pipeline goes first, a batch of one kind at a time, so a pipeline's removal never cascades over more rows than a
		// batch: the attempts, the pull requests of the Flights, the Flights, the definitions the Flights named, the Flight numbers, then the pipelines.
		for _, erase := range []func() (int64, error){
			func() (int64, error) {
				return q.EraseAttempts(ctx, pipelinesdb.EraseAttemptsParams{OrgID: org, Batch: eraseBatch})
			},
			func() (int64, error) {
				return q.EraseFlightPulls(ctx, pipelinesdb.EraseFlightPullsParams{OrgID: org, Batch: eraseBatch})
			},
			func() (int64, error) {
				return q.EraseFlights(ctx, pipelinesdb.EraseFlightsParams{OrgID: org, Batch: eraseBatch})
			},
			func() (int64, error) {
				return q.EraseDefinitions(ctx, pipelinesdb.EraseDefinitionsParams{OrgID: org, Batch: eraseBatch})
			},
			func() (int64, error) {
				return q.EraseFileReads(ctx, pipelinesdb.EraseFileReadsParams{OrgID: org, Batch: eraseBatch})
			},
			func() (int64, error) {
				return q.EraseDefinitionFiles(ctx, pipelinesdb.EraseDefinitionFilesParams{OrgID: org, Batch: filesPage})
			},
			func() (int64, error) {
				return q.EraseFlightCounters(ctx, pipelinesdb.EraseFlightCountersParams{OrgID: org, Batch: eraseBatch})
			},
			func() (int64, error) {
				return q.EraseGrants(ctx, pipelinesdb.EraseGrantsParams{OrgID: org, Batch: eraseBatch})
			},
			func() (int64, error) {
				return q.EraseItemTimes(ctx, pipelinesdb.EraseItemTimesParams{OrgID: org, Batch: eraseBatch})
			},
			func() (int64, error) {
				return q.EraseBatch(ctx, pipelinesdb.EraseBatchParams{OrgID: org, Batch: eraseBatch})
			},
		} {
			n, eraseErr := erase()
			if eraseErr != nil || n > 0 {
				// A batch was removed (or failed): the call ends, and the next one carries on with what is left.
				return eraseErr
			}
		}
		// The rows are gone, so the counts go with them.
		_, eraseErr := q.EraseCounts(ctx, org)
		done = eraseErr == nil
		return eraseErr
	})
	return done, err
}
