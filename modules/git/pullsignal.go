package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/pulls"
)

// A pull request is tested as what its target will hold: the change merged with the target, not the change alone. When it is opened, and each
// time its source moves, a long job of its own makes that merge, keeps it under a ref of the server's own, and tells the modules that
// subscribed. The branches stay where they are. A change that cannot be merged gives no signal: the pull request says why itself
// (gitGetPullMergeability). When the target moves on, nothing is made again: the signal carries the commit of the target it was made with, so
// whoever keeps a result can tell that it is old.

const (
	// KindPullTest is the job that merges a pull request with its target to be tested.
	KindPullTest = "git.pull_test"
	// KindPullTestMerged is the entry of such a merge.
	KindPullTestMerged entry.Kind = "git.pull_test_merged"
	// KindPullTestEnded is the entry of a merge that could not be made for retipGiveUpAfter and is not tried again.
	KindPullTestEnded entry.Kind = "git.pull_test_ended"
	// KindPullTestAsked is the entry of somebody who asked for one more.
	KindPullTestAsked entry.Kind = "git.pull_test_asked"
	// SignalPullTestMerge is the signal of such a merge (PullTestSignal is its payload).
	SignalPullTestMerge = "git.pull_request_test_merge"
)

// PullTestSignal is the payload of SignalPullTestMerge. Commit is Head merged with Base, the commit of the target branch Into, and Ref the ref
// that keeps it. Order numbers the merges of one pull request: a later one, of a newer change or of the same one asked for again, has a larger one. Changed lists the paths the pull request changes
// in the target when ChangedKnown is set; an unknown list is not an empty one. Pusher is who moved the source, or opened or reopened the pull
// request, and Holds which of the permissions the module asks after they hold.
type PullTestSignal struct {
	Repository   uuid.UUID `json:"repository"`
	Number       int64     `json:"number"`
	Order        int64     `json:"order"`
	Ref          string    `json:"ref"`
	Head         string    `json:"head"`
	Base         string    `json:"base"`
	Into         string    `json:"into"`
	Commit       string    `json:"commit"`
	Changed      []string  `json:"changed"`
	ChangedKnown bool      `json:"changed_known"`
	RecordedAt   time.Time `json:"recorded_at"`
	PusherKind   string    `json:"pusher_kind"`
	Pusher       uuid.UUID `json:"pusher"`
	Holds        []string  `json:"holds"`
	HoldsUnknown bool      `json:"holds_unknown"`
}

func pullTestKinds() []entry.Spec {
	return []entry.Spec{{Kind: KindPullTestMerged, Explain: "The change of a pull request was merged with its target to be tested, and kept beside the branches, which did not move: the commit of the change, the one of the target, and the merge.", Fields: []entry.Field{
		{Name: "number", Type: entry.FieldInt}, {Name: "head", Type: entry.FieldString, Max: 64}, {Name: "base", Type: entry.FieldString, Max: 64}, {Name: "commit", Type: entry.FieldString, Max: 64},
	}}, {Kind: KindPullTestEnded, Explain: "The change of a pull request could not be merged with its target to be tested for a day, as the server was busy or did not answer, and is not tried again: the next push, or asking for a test, makes it.", Fields: []entry.Field{
		{Name: "number", Type: entry.FieldInt}, {Name: "head", Type: entry.FieldString, Max: 64}, {Name: "retries", Type: entry.FieldInt},
	}}, {Kind: KindPullTestAsked, Explain: "Somebody asked that the change of a pull request is merged with its target as it is now and tested again.", Fields: []entry.Field{
		{Name: "number", Type: entry.FieldInt}, {Name: "head", Type: entry.FieldString, Max: 64},
	}}}
}

// changer is who gave a pull request what is to be tested, and what they hold of what the module asks after.
type changer struct {
	Kind         string    `json:"kind"`
	ID           uuid.UUID `json:"id"`
	Holds        []string  `json:"holds"`
	HoldsUnknown bool      `json:"holds_unknown"`
}

// pullTest is the payload of KindPullTest: a pull request at the change to be tested.
type pullTest struct {
	Repository  uuid.UUID `json:"repository"`
	PullRequest uuid.UUID `json:"pull_request"`
	Number      int32     `json:"number"`
	// Test is which merge to test of the pull request this is.
	Test   int64  `json:"test"`
	Head   string `json:"head"`
	Source string `json:"source"`
	Target string `json:"target"`
	// At is when the change was recorded: the merge is dated so, and made twice it is the same commit.
	At time.Time `json:"at"`
	By changer   `json:"by"`
	// Retries is how many times the merge could not be made then and was queued again.
	Retries int32 `json:"retries,omitempty"`
}

// changerNow is the actor of an open unit as the one whose change is tested.
func (h *Hosting) changerNow(ctx context.Context, u *work.Unit) changer {
	out := changer{Kind: string(u.Actor().Kind), ID: u.Actor().Ref, HoldsUnknown: h.may == nil}
	if h.may != nil {
		ok, err := h.may(ctx, u, permissionRunPipelines)
		out.take(ok, err)
	}
	return out
}

// changerOf is the author of a pull request, for a move of its source that nobody can be named for.
func (h *Hosting) changerOf(ctx context.Context, u *work.Unit, row gitdb.PullsToTestRow) changer {
	out := changer{Kind: row.AuthorActorKind, ID: row.AuthorPrincipal}
	if entry.ActorKind(row.AuthorActorKind) == entry.ActorPerson {
		out.HoldsUnknown = h.memberHolds == nil
		if h.memberHolds != nil {
			ok, err := h.memberHolds(ctx, u, row.AuthorPrincipal, permissionRunPipelines)
			out.take(ok, err)
		}
	}
	return out
}

func (c *changer) take(holds bool, err error) {
	c.HoldsUnknown = err != nil
	if holds && err == nil {
		c.Holds = []string{permissionRunPipelines}
	}
}

// testPulls queues the merge that each of the pull requests is tested with, as they are now, in the unit that gave them their change. by is
// nil when it is not known who made the change. The caller holds the pull lock of the repository and warmed the keys, as for every job it queues.
func (h *Hosting) testPulls(ctx context.Context, u *work.Unit, repository uuid.UUID, by *changer, ids ...uuid.UUID) error {
	if h.jobs == nil || len(ids) == 0 {
		return nil
	}
	rows, err := gitdb.New(u.Tx()).PullsToTest(ctx, gitdb.PullsToTestParams{OrgID: u.Organization(), RepositoryID: repository, Ids: ids})
	if err != nil {
		return err
	}
	for _, row := range rows {
		task := pullTest{Repository: repository, PullRequest: row.ID, Number: row.Number, Test: row.TestCount, Head: row.Head, Source: row.SourceBranch, Target: row.TargetBranch, At: u.Now()}
		if by != nil {
			task.By = *by
		} else {
			task.By = h.changerOf(ctx, u, row)
		}
		if err = h.queuePullTest(ctx, u, task); err != nil {
			return err
		}
	}
	return nil
}

// queuePullTest queues the job of one merge to test, one waiting job for each.
func (h *Hosting) queuePullTest(ctx context.Context, u *work.Unit, t pullTest, opts ...jobs.Option) error {
	opts = append(opts, jobs.DedupKey(fmt.Sprintf("pull-test/%s/%d", t.PullRequest, t.Test)))
	_, err := h.jobs.EnqueueFor(ctx, u, KindPullTest, t, opts...)
	return err
}

// testLater is the unit that ends a test whose merge could not be made now: it queues the next try, at no cost of an attempt and after a wait
// that grows, while the pull request is live and at the change. After retipGiveUpAfter from the change it says so in the entries instead.
func (h *Hosting) testLater(t pullTest) jobs.Record {
	return func(ctx context.Context, u *work.Unit) error {
		now, err := gitdb.New(u.Tx()).PullUnderTest(ctx, gitdb.PullUnderTestParams{OrgID: u.Organization(), ID: t.PullRequest})
		if tenancy.IsNoRows(err) || err == nil && (now.Head != t.Head || now.TestCount != t.Test) {
			return nil
		}
		if err != nil {
			return err
		}
		if u.Now().Sub(t.At) >= retipGiveUpAfter {
			return u.Record(ctx, entry.Entry{Kind: KindPullTestEnded, Target: pullTarget(t.PullRequest), Facts: map[string]any{"number": int64(t.Number), "head": t.Head, "retries": int64(t.Retries)}})
		}
		t.Retries++
		return h.queuePullTest(ctx, u, t, jobs.Delay(jobs.RetryDelay(int(t.Retries), retipBackoff, retipBackoffMax)))
	}
}

// cannotMergeNow says that the same merge may be made later: the server is making as many commits as it will, its storage is not there yet, or
// the server that has it does not answer. None of these is the pull request's fault, so none costs its job an attempt.
func cannotMergeNow(err error) bool {
	return errors.Is(err, gitview.ErrBusy) || errors.Is(err, gitview.ErrNotReady)
}

// testPull is the job: it makes and keeps the merge with no transaction open, and says so in one short unit. A change that cannot be merged, or
// that is no longer what the source is at, ends it with nothing said; a server that cannot make it now has it put off (testLater).
func (h *Hosting) testPull(ctx context.Context, ref work.Ref, raw []byte) (jobs.Record, error) {
	return h.testPullFor(ctx, ref.Organization(), raw)
}

func (h *Hosting) testPullFor(ctx context.Context, org uuid.UUID, raw []byte) (jobs.Record, error) {
	var t pullTest
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, fmt.Errorf("git: the payload of the test of a pull request: %w", err)
	}
	b, err := h.browser()
	if cannotMergeNow(err) {
		return h.testLater(t), nil
	}
	if err != nil {
		return nil, err
	}
	c := gitview.Caller{Key: "pull-test/" + org.String(), Organization: org, Repository: t.Repository, Unattended: true}
	by, _ := h.signature(entry.Actor{Kind: entry.ActorKind(t.By.Kind), Ref: t.By.ID})
	made, err := b.PrepareMerge(ctx, c, gitview.Merge{Source: t.Source, Target: t.Target, Head: t.Head, Method: gitview.MergeCommit, By: by, When: t.At,
		Message: fmt.Sprintf("Test of pull request #%d: %s merged with %s\n", t.Number, t.Source, t.Target), Keep: fmt.Sprintf("%spull/%d/merge", gitview.ServerRefs, t.Number)})
	if errors.Is(err, gitview.ErrNoMerge) {
		return nil, nil
	}
	if cannotMergeNow(err) {
		return h.testLater(t), nil
	}
	if err != nil {
		return nil, err
	}
	kept, err := b.PublishWrite(ctx, c, made)
	if cannotMergeNow(err) {
		return h.testLater(t), nil
	}
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, u *work.Unit) error { return h.sayTestMerge(ctx, u, t, made, kept) }, nil
}

// sayTestMerge records the merge and sends its signal, unless the pull request is over or its source has moved on, which has a job of its own.
// The signal's id is made from the pull request and the number of the merge, so a merge is one signal however often the job runs.
func (h *Hosting) sayTestMerge(ctx context.Context, u *work.Unit, t pullTest, made gitview.Prepared, kept gitview.Published) error {
	now, err := gitdb.New(u.Tx()).PullUnderTest(ctx, gitdb.PullUnderTestParams{OrgID: u.Organization(), ID: t.PullRequest})
	if tenancy.IsNoRows(err) || err == nil && (now.Head != t.Head || now.TestCount != t.Test) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindPullTestMerged, Target: pullTarget(t.PullRequest), Facts: map[string]any{
		"number": int64(t.Number), "head": t.Head, "base": made.Parent, "commit": made.Commit}}); err != nil || h.signals == nil {
		return err
	}
	body := PullTestSignal{Repository: t.Repository, Number: int64(t.Number), Order: t.Test, Ref: made.Ref, Head: t.Head, Base: made.Parent, Into: t.Target, Commit: made.Commit,
		Changed: append([]string{}, kept.Changed...), ChangedKnown: kept.ChangedKnown, RecordedAt: t.At, PusherKind: t.By.Kind, Pusher: t.By.ID, Holds: append([]string{}, t.By.Holds...), HoldsUnknown: t.By.HoldsUnknown}
	if raw, merr := json.Marshal(body); merr != nil || len(raw) > module.MaxSignalPayload-1024 {
		body.Changed, body.ChangedKnown = []string{}, false
	}
	return h.signals.Send(ctx, u, SignalPullTestMerge, uuid.NewSHA1(t.PullRequest, fmt.Appendf(nil, "test/%d", t.Test)), body)
}

// PullTestAsked is the answer of gitTestPullRequest.
type PullTestAsked struct {
	Head string `json:"head"`
}

// testPullAgain has a pull request tested once more, with its target as it is now (gitTestPullRequest): after the target moved on, after a rule
// began to ask for a check, or when a run was lost. Whoever may change the pull request may ask, an agent as well: its runs are given no secret.
func (h *Hosting) testPullAgain(ctx context.Context, call *api.OrgCall, _ api.None) (PullTestAsked, error) {
	repo, seen, err := h.pullOf(ctx, call)
	if err != nil {
		return PullTestAsked{}, err
	}
	if repo.Archived {
		return PullTestAsked{}, archivedCommit()
	}
	if err = h.mayChange(ctx, call, seen); err != nil {
		return PullTestAsked{}, err
	}
	u := call.Unit
	if err = h.warmKeys(ctx, u); err != nil {
		return PullTestAsked{}, err
	}
	if err = lockPullRepository(ctx, u, repo.ID); err != nil {
		return PullTestAsked{}, err
	}
	row, err := lockPullOf(ctx, u, seen.ID)
	if err != nil {
		return PullTestAsked{}, err
	}
	if !pullLive(row) {
		return PullTestAsked{}, pullProblem(pulls.Refuse("the pull request is over, so there is nothing to test"))
	}
	by := h.changerNow(ctx, u)
	if err = h.testPulls(ctx, u, repo.ID, &by, row.ID); err != nil {
		return PullTestAsked{}, err
	}
	call.SetStatus(202)
	return PullTestAsked{Head: row.Head}, u.Record(ctx, entry.Entry{Kind: KindPullTestAsked, Target: pullTarget(row.ID), Facts: map[string]any{"number": int64(row.Number), "head": row.Head}})
}
