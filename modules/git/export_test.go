package git

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/pulls"
)

// GiveUp is what a disk job does on its last attempt, for the tests of what it leaves.
func (h *Hosting) GiveUp(ctx context.Context, u *work.Unit, repo uuid.UUID, wanted string, cause error) error {
	return h.giveUp(ctx, u, repo, wanted, cause)
}

// The two things a disk job wants.
const (
	WantPresent = wantPresent
	WantAbsent  = wantAbsent
)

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

// ResyncMirror is the job of the interval, and LockMirror the lock every change of a mirror takes first.
func (h *Hosting) ResyncMirror(ctx context.Context, u *work.Unit, raw []byte) error {
	return h.resyncMirror(ctx, u, raw)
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

// LookupRepo is the lookup other modules make of a repository by id.
func (h *Hosting) LookupRepo(ctx context.Context, u *work.Unit, id uuid.UUID) (module.Found, bool, error) {
	return h.lookupRepository(ctx, u, id)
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
func (h *Hosting) ReviseOnReopen(ctx context.Context, u *work.Unit, row gitdb.GitPullRequest, head, base string) (gitdb.GitPullRequest, error) {
	return h.reviseOnReopen(ctx, u, row, head, base)
}

// MovePull is the move of a locked pull request through the state machine.
func MovePull(ctx context.Context, u *work.Unit, by uuid.UUID, row gitdb.GitPullRequest, ev pulls.Event) (gitdb.GitPullRequest, error) {
	return moveState(ctx, u, by, row, ev)
}
