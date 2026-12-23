package git

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/pulls"
)

// GiveUp is what a disk job does on its last attempt, for the tests of what it leaves.
func (h *Hosting) GiveUp(ctx context.Context, u *work.Unit, repo uuid.UUID, wanted string, cause error) error {
	return h.giveUp(ctx, u, repo, wanted, cause)
}

// The three things a disk job wants.
const (
	WantPresent = wantPresent
	WantAbsent  = wantAbsent
	WantHead    = wantHead
)

// Maintain is the handler of the job that packs a repository.
func (h *Hosting) Maintain(ctx context.Context, org uuid.UUID, payload []byte) (jobs.Record, error) {
	return h.maintainFor(ctx, org, payload)
}

// SetLogForTest gives a module that was made without the server's kit a log.
func (h *Hosting) SetLogForTest(l *slog.Logger) { h.log = l }

// DiskSync and Reconcile are the handlers of the two jobs, for the tests that run them with a disk of their own.
func (h *Hosting) DiskSync(ctx context.Context, org uuid.UUID, attempt int, payload []byte) (jobs.Record, error) {
	return h.diskSyncFor(ctx, org, attempt, payload)
}

func (h *Hosting) Reconcile(ctx context.Context, ref work.Ref, payload []byte) (jobs.Record, error) {
	return h.reconcile(ctx, ref, payload)
}

// SettlePulls is the handler of the job that takes the revisions that pushes recorded to be read, and ReadPulls the one that reads them,
// for the Organization given, which returns the short unit that writes what it read.
func (h *Hosting) SettlePulls(ctx context.Context, u *work.Unit, payload []byte) error {
	return h.settlePulls(ctx, u, payload)
}

func (h *Hosting) ReadPulls(ctx context.Context, org uuid.UUID, payload []byte) (jobs.Record, error) {
	return h.readPullsFor(ctx, org, payload)
}

// LockPullRepository is the lock a unit takes before it opens a pull request on a repository, which a recorded push takes too.
func (*Hosting) LockPullRepository(ctx context.Context, u *work.Unit, repo uuid.UUID) error {
	return lockPullRepository(ctx, u, repo)
}

// DiskAttempts is how many attempts a disk job has.
const DiskAttempts = diskAttempts

type recordsOnlyModule struct{ Module }

func (m recordsOnlyModule) Start(_ context.Context, kit *module.Kit) error {
	return m.start(kit, true, nil)
}

// RecordsOnly is the module started so a repository of the platform's Git server is made with no disk: for the tests of the module's
// API, which look at the records and not at the directories.
func RecordsOnly(m Module) module.Module { return recordsOnlyModule{m} }

type entitledModule struct{ Module }

func (m entitledModule) Start(_ context.Context, kit *module.Kit) error {
	return m.start(kit, true, func(h *Hosting) {
		h.may = func(context.Context, *work.Unit, string) (bool, error) { return true, nil }
	})
}

// WithEveryRight is RecordsOnly for a caller who holds every permission the module asks for inside its work, which the tests' server has no
// authorizer to ask.
func WithEveryRight(m Module) module.Module { return entitledModule{m} }

// SetStations gives the module the queue of Station items, as the server's start does.
func (h *Hosting) SetStations(u *stations.Units) { h.stations = u }

// Held and Finished are a Station's two routes for a mirror push, for the tests that act as the Station.
func (h *Hosting) Held(ctx context.Context, u *work.Unit, item uuid.UUID, fence int64) (MirrorPushHeld, error) {
	return h.held(ctx, u, item, fence)
}

func (h *Hosting) Finished(ctx context.Context, u *work.Unit, item uuid.UUID, in MirrorPushResult) (MirrorPushFinished, error) {
	return h.finished(ctx, u, item, in)
}

// MarkMirrorsDue is what a recorded push does, RetryMirror and LostMirror the two jobs of the mirrors.
func (h *Hosting) MarkMirrorsDue(ctx context.Context, u *work.Unit, repo uuid.UUID) error {
	return h.markMirrorsDue(ctx, u, repo)
}

func (h *Hosting) RetryMirror(ctx context.Context, u *work.Unit, raw []byte) error {
	return h.retryMirror(ctx, u, raw)
}

func (h *Hosting) LostMirror(ctx context.Context, u *work.Unit, raw []byte) error {
	return h.lostMirror(ctx, u, raw)
}

// RecordTransport is what the Git transport does for the refs a push acknowledged.
func (h *Hosting) RecordTransport(ctx context.Context, u *work.Unit, repo uuid.UUID, updates map[string][2]string) error {
	ids := make(map[string]api.RefUpdate, len(updates))
	for name, v := range updates {
		ids[name] = api.RefUpdate{Old: v[0], New: v[1]}
	}
	return h.recordTransport(ctx, u, repo, ids)
}

// FinishMirror is the module's end of a push for the item given, whichever item the mirror holds.
func (h *Hosting) FinishMirror(ctx context.Context, u *work.Unit, mirror, item uuid.UUID, outcome, code string) error {
	return h.finishMirror(ctx, u, mirror, item, outcome, code)
}

// ResyncMirror is the job of the interval as an older build queued it, and LockMirror the lock every change of a mirror takes first.
func (h *Hosting) ResyncMirror(ctx context.Context, u *work.Unit, raw []byte) error {
	return h.endResyncChain(ctx, u, raw)
}

func (*Hosting) LockMirror(ctx context.Context, u *work.Unit, repo, id uuid.UUID) error {
	_, err := lockMirror(ctx, u, repo, id)
	return err
}

// MirrorJobKey is the key of a retry or a resync job of a mirror for a moment.
func MirrorJobKey(kind string, id uuid.UUID, at time.Time) string { return mirrorJobKey(kind, id, at) }

type browsingModule struct {
	Module
	b Browser
}

func (m browsingModule) Start(_ context.Context, kit *module.Kit) error {
	return m.start(kit, true, func(h *Hosting) { h.browse = m.b })
}

// WithBrowser is the module started with no disk and the Browser given, for the tests of the read operations.
func WithBrowser(m Module, b Browser) module.Module { return browsingModule{m, b} }

// SetBrowserForTest gives the module the Browser a pull request reads the history with.
func (h *Hosting) SetBrowserForTest(b Browser) { h.browse = b }

type maintainingModule struct {
	Module
	b Browser
	f func(ctx context.Context, u *work.Unit) (bool, error)
}

func (m maintainingModule) Start(_ context.Context, kit *module.Kit) error {
	return m.start(kit, true, func(h *Hosting) { h.browse, h.maintainer = m.b, m.f })
}

// WithMaintainerCheck is WithBrowser with the answer to "does the caller hold the maintainer permission" given by the test, which the
// tests' server has no authorizer to ask.
func WithMaintainerCheck(m Module, b Browser, f func(ctx context.Context, u *work.Unit) (bool, error)) module.Module {
	return maintainingModule{m, b, f}
}

// JudgePush is the judgement of a push before Git runs, for the tests of the rules.
func (h *Hosting) JudgePush(ctx context.Context, u *work.Unit, repo uuid.UUID, changes []api.RefChange) (api.RefPlan, error) {
	return h.judgePush(ctx, u, repo, changes)
}

// RecordUpdates is the record of the refs a push moved, with what the judge said of each.
func (h *Hosting) RecordUpdates(ctx context.Context, u *work.Unit, repo uuid.UUID, updates map[string]api.RefUpdate) error {
	return h.recordTransport(ctx, u, repo, updates)
}

// LookupCommit is the lookup other modules make of a commit in the history of a ref.
func (h *Hosting) LookupCommit(ctx context.Context, u *work.Unit, key string) (bool, error) {
	_, ok, err := h.lookupCommitOnRef(ctx, u, key)
	return ok, err
}

// LookupRepo is the lookup other modules make of a repository by id.
func (h *Hosting) LookupRepo(ctx context.Context, u *work.Unit, id uuid.UUID) (module.Found, bool, error) {
	return h.lookupRepository(ctx, u, id)
}

// LookupAddress is the lookup other modules make of a repository by an address.
func (h *Hosting) LookupAddress(ctx context.Context, u *work.Unit, address string) (module.Found, bool, error) {
	return h.lookupAddress(ctx, u, address)
}

type capturingModule struct {
	Module
	b   Browser
	got **Hosting
}

func (m capturingModule) Start(_ context.Context, kit *module.Kit) error {
	return m.start(kit, true, func(h *Hosting) { h.browse = m.b; *m.got = h })
}

// WithHostingTaken is WithBrowser that hands the test the module's own Hosting, for the tests that record a push beside a request.
func WithHostingTaken(m Module, b Browser, got **Hosting) module.Module {
	return capturingModule{m, b, got}
}

// PullAuthoredBy says whether an actor is the author a pull request records.
func PullAuthoredBy(by entry.Actor, kind string, principal uuid.UUID) bool {
	return isAuthor(by, gitdb.GitPullRequest{AuthorActorKind: kind, AuthorPrincipal: principal})
}

// ReviseOnReopen is what a reopening does when the branches of the pull request moved while it was closed.
func (h *Hosting) ReviseOnReopen(ctx context.Context, u *work.Unit, row gitdb.GitPullRequest, head, base string, floor int64) (gitdb.GitPullRequest, error) {
	return h.reviseOnReopen(ctx, u, row, head, base, floor)
}

// SignalSender is what the module sends its signals with, which a test replaces by one that keeps them (SetSignalsForTest).
type SignalSender = signalSender

// SetSignalsForTest gives the module the sender of its signals: the tests keep what it is given and run the subscribers by hand.
func (h *Hosting) SetSignalsForTest(s SignalSender) { h.signals = s }

// FollowPush is the job that follows a push in the pull requests, the subscriber of git.ref_updated, with the payload of the signal.
func (h *Hosting) FollowPush(ctx context.Context, u *work.Unit, payload []byte) error {
	return h.followPush(ctx, u, payload)
}

// FollowPushWithoutKeys is FollowPush that does not ask for the keys before it takes its locks, for the tests that hold the key service and look at
// the locks the unit takes without waiting for the call that is held.
func (h *Hosting) FollowPushWithoutKeys(ctx context.Context, u *work.Unit, payload []byte) error {
	return h.followPushWith(ctx, u, payload, false)
}

// PushFloor is the number of the last push recorded, as a pull request that is made takes it.
func PushFloor(ctx context.Context, u *work.Unit) (int64, error) { return pushFloor(ctx, u) }

// RepurgeForTest drives a purge that was begun on again, as the API does for a repository that is being purged.
func (h *Hosting) RepurgeForTest(ctx context.Context, u *work.Unit, id uuid.UUID, confirm string) (bool, error) {
	return h.Repurge(ctx, u, id, confirm)
}

// MovePull is the move of a locked pull request through the state machine.
func MovePull(ctx context.Context, u *work.Unit, by uuid.UUID, row gitdb.GitPullRequest, ev pulls.Event) (gitdb.GitPullRequest, error) {
	return moveState(ctx, u, by, row, ev)
}

type queuedModule struct {
	Module
	b   Browser
	got **Hosting
	q   Queue
}

func (m queuedModule) Start(_ context.Context, kit *module.Kit) error {
	return m.start(kit, true, func(h *Hosting) { h.browse, h.jobs = m.b, m.q; *m.got = h })
}

// WithQueue is WithHostingTaken with the queue the module adds its jobs to, so a test can see the jobs a request queued and run them.
func WithQueue(m Module, b Browser, got **Hosting, q Queue) module.Module {
	return queuedModule{m, b, got, q}
}

// RetipPull is the job that reads the tips of a pull request that was opened or reopened again, for the Organization given: it returns the
// short unit that writes what it found, or nil when there is nothing to write.
func (h *Hosting) RetipPull(ctx context.Context, org uuid.UUID, payload []byte) (jobs.Record, error) {
	return h.retipPullFor(ctx, org, payload)
}

// SettleBranch is the job that reads where a branch is after a push, for the Organization given: it returns the short unit that brings the pull
// requests there, or nil when there is nothing to write.
func (h *Hosting) SettleBranch(ctx context.Context, org uuid.UUID, payload []byte) (jobs.Record, error) {
	return h.settleBranchFor(ctx, org, payload)
}

// SettleCommit is the job that records a commit of files whose request did not, for the Organization given: it returns the short unit that
// takes the intent.
func (h *Hosting) SettleCommit(ctx context.Context, org uuid.UUID, payload []byte) (jobs.Record, error) {
	return h.settleCommitFor(ctx, org, payload)
}

// SignatureOf is how a principal is named in a commit.
func (h *Hosting) SignatureOf(a entry.Actor) (gitview.Person, *gitview.Person) { return h.signature(a) }

// SetHoldsForTest sets the answer to "does the one who commits hold this permission now".
func (h *Hosting) SetHoldsForTest(f func(ctx context.Context, who entry.Actor, organization, permission string) (bool, error)) {
	h.holds, h.may = f, nil
	if f != nil {
		h.may = func(ctx context.Context, u *work.Unit, permission string) (bool, error) {
			return f(ctx, u.Actor(), u.Slug(), permission)
		}
		h.memberHolds = func(ctx context.Context, u *work.Unit, member uuid.UUID, permission string) (bool, error) {
			return f(ctx, entry.Actor{Kind: entry.ActorPerson, Ref: member}, u.Slug(), permission)
		}
	}
}

// Sealer is what the module seals and opens the descriptions of pull requests with.
type Sealer = sealerOf

// SealerForTest is the sealer the module seals and opens with, for a test that makes its queue seal as the real one does.
func (h *Hosting) SealerForTest() Sealer { return h.sealer }

// HoldPullLock takes the pull lock of a repository, as every writer of its pull requests does first, for a test that holds it.
func (*Hosting) HoldPullLock(ctx context.Context, u *work.Unit, repository uuid.UUID) error {
	return lockPullRepository(ctx, u, repository)
}

// PurgeStep is the job that erases the next batch of the pull requests of a repository that is being purged.
func (h *Hosting) PurgeStep(ctx context.Context, u *work.Unit, payload []byte) error {
	return h.purgeJob(ctx, u, payload)
}

// DecideTransport is the decision the door asks of the module for a name and an operation.
func (h *Hosting) DecideTransport(ctx context.Context, u *work.Unit, name, operation string, authorize func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
	return h.decideTransport(ctx, u, name, operation, authorize)
}

// SetMaintainerForTest sets the answer to "is the actor of the unit a maintainer".
func (h *Hosting) SetMaintainerForTest(f func(ctx context.Context, u *work.Unit) (bool, error)) {
	h.maintainer = f
}

// SetQueueForTest gives the module the queue it adds its jobs to.
func (h *Hosting) SetQueueForTest(q Queue) { h.jobs = q }

// PlaceThreads is the job that looks for the lines of the comments on a pull request, for the Organization given.
func (h *Hosting) PlaceThreads(ctx context.Context, org uuid.UUID, payload []byte) (jobs.Record, error) {
	return h.placeThreadsFor(ctx, org, payload)
}

// EnqueuePlace queues that job for a pull request whose comments were last looked for in another commit.
func (h *Hosting) EnqueuePlace(ctx context.Context, u *work.Unit, pull uuid.UUID) error {
	return h.enqueuePlace(ctx, u, pull)
}

// SetSecretsReachForTest sets which refs the secrets of a pipeline may be used on and are given on.
func (h *Hosting) SetSecretsReachForTest(f SecretsReach) { h.secretsReach = f }

// TestPull is the job that merges a pull request with its target to be tested, for the Organization given.
func (h *Hosting) TestPull(ctx context.Context, org uuid.UUID, payload []byte) (jobs.Record, error) {
	return h.testPullFor(ctx, org, payload)
}

// TakePullCheck keeps a report of a run, as the kernel hands one to the module.
func (h *Hosting) TakePullCheck(ctx context.Context, u *work.Unit, body []byte) error {
	return h.takePullCheck(ctx, module.Taking{Organization: u.Organization(), Tx: u.Tx(), Now: u.Now()}, body)
}

// SetJobs gives the module the queue it adds its jobs to, as the server's start does.
func (h *Hosting) SetJobs(q Queue) { h.jobs = q }

// IntervalMirror is the job of the interval of a mirror; ResyncMirror, above, ends a job an older build queued.
func (h *Hosting) IntervalMirror(ctx context.Context, u *work.Unit, raw []byte) error {
	return h.intervalMirror(ctx, u, raw)
}

// ForgetSchedule leaves a mirror as an older build left it, with no schedule of its interval.
func (*Hosting) ForgetSchedule(ctx context.Context, u *work.Unit, id uuid.UUID) error {
	return gitdb.New(u.Tx()).DropMirrorSchedule(ctx, gitdb.DropMirrorScheduleParams{OrgID: u.Organization(), ID: id})
}

// IntervalDue is when the interval of a mirror is next due.
func (*Hosting) IntervalDue(ctx context.Context, u *work.Unit, id uuid.UUID) (time.Time, error) {
	return gitdb.New(u.Tx()).MirrorSchedule(ctx, gitdb.MirrorScheduleParams{OrgID: u.Organization(), ID: id})
}
