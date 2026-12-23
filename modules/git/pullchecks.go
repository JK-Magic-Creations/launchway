package git

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/pulls"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/refrule"
)

// The checks of a pull request are what the pipelines that ran for it came to. A pipeline reports them (ReportPullCheck) in the unit that starts
// or ends its run, and the rules of the target branch say which of them a merge needs (required_checks). The table holds the last word of each
// check and nothing of the runs themselves.
//
// Lock order: a report is taken with the run locked and locks the checks of the pull request, and never takes the pull lock; a merge holds the
// pull lock, locks the checks and never a run. So neither waits for the other in a ring.

// ReportPullCheck is the report of a run for a pull request (PullCheckReport is its body).
const ReportPullCheck = "git.pull_check"

// pullCheckWithdrawn is the state of a report that takes a check back: the pipeline does not run for this pull request.
const pullCheckWithdrawn = "withdrawn"

// maxPullChecks is the most results one pull request holds: a pipeline and its steps are one each.
const maxPullChecks = 1000

// PullCheckReport is the body of ReportPullCheck. Head, Base and Test are those of the merge that was run (PullTestSignal: Test is its Order).
type PullCheckReport struct {
	Repository uuid.UUID `json:"repository"`
	Pull       int64     `json:"pull"`
	Head       string    `json:"head"`
	Base       string    `json:"base"`
	Test       int64     `json:"test"`
	// Source is the id of the pipeline, Name what it is called, and Step the step the result is of, empty for the pipeline.
	Source uuid.UUID `json:"source"`
	Name   string    `json:"name"`
	Step   string    `json:"step"`
	// Proposed says the pipeline file of the change was run, and not the one of the target branch.
	Proposed  bool       `json:"proposed"`
	Flight    uuid.UUID  `json:"flight"`
	Run       int64      `json:"run"`
	State     string     `json:"state"`
	Reason    string     `json:"reason"`
	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
}

func (r PullCheckReport) check() error {
	names := pulls.ValidCheckName(r.Name) && len(r.Name) <= 100 && !strings.Contains(r.Name, "/") && (r.Step == "" || pulls.ValidCheckName(r.Step))
	ended := pulls.CheckState(r.State) != pulls.CheckPending
	switch {
	case !r.namesRun():
		return errors.New("it names no run of a pull request")
	case !hexObject(r.Head) || !hexObject(r.Base):
		return errors.New("it names no commits")
	case !names || len(r.Reason) > 200:
		return errors.New("a name or the reason is none")
	case !reportable(r.State):
		return errors.New("its state is none")
	case r.StartedAt.IsZero() || (r.EndedAt != nil) != ended:
		return errors.New("it does not say when it began or ended")
	}
	return nil
}

// namesRun says whether the report names a run of a pull request.
func (r PullCheckReport) namesRun() bool {
	return r.Repository != uuid.Nil && r.Source != uuid.Nil && r.Flight != uuid.Nil && r.Pull >= 1 && r.Pull <= maxPullNumber && r.Test >= 0 && r.Run >= 0
}

// hexObject says whether s is the whole id of a commit.
func hexObject(s string) bool {
	return (len(s) == 40 || len(s) == 64) && strings.Trim(s, "0123456789abcdef") == ""
}

func reportable(state string) bool {
	switch pulls.CheckState(state) {
	case pulls.CheckPending, pulls.CheckPassed, pulls.CheckFailed, pulls.CheckCanceled, pulls.CheckSkipped, pullCheckWithdrawn:
		return true
	}
	return false
}

const maxPullNumber = 1<<31 - 1

// takePullCheck keeps a report. A run never fails for what is wrong with its report, nor for a pull request that is gone: that is logged, and
// answered with nil.
func (h *Hosting) takePullCheck(ctx context.Context, in module.Taking, raw json.RawMessage) error {
	var r PullCheckReport
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	err := dec.Decode(&r)
	if err == nil {
		err = r.check()
	}
	if err != nil {
		h.logger().Error("the report of a run for a pull request was not taken", "organization", in.Organization, "error", err)
		return nil
	}
	q := gitdb.New(in.Tx)
	row, err := q.PullOfNumber(ctx, gitdb.PullOfNumberParams{OrgID: in.Organization, RepositoryID: r.Repository, Number: int32Of(int(r.Pull))})
	if tenancy.IsNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = q.LockPullChecks(ctx, pullChecksKey(row.ID)); err != nil {
		return err
	}
	if err = q.DropOldPullChecks(ctx, gitdb.DropOldPullChecksParams{OrgID: in.Organization, PullRequestID: row.ID, TestNumber: r.Test, Head: r.Head}); err != nil {
		return err
	}
	if r.State == pullCheckWithdrawn {
		return q.WithdrawPullCheck(ctx, gitdb.WithdrawPullCheckParams{OrgID: in.Organization, PullRequestID: row.ID, SourceID: r.Source, IsProposed: r.Proposed, TestNumber: r.Test, Run: r.Run})
	}
	if r.Step == "" && r.State != string(pulls.CheckPending) {
		if err = q.DropOldPullSteps(ctx, gitdb.DropOldPullStepsParams{OrgID: in.Organization, PullRequestID: row.ID, SourceID: r.Source, IsProposed: r.Proposed, TestNumber: r.Test, Run: r.Run}); err != nil {
			return err
		}
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = q.SavePullCheck(ctx, gitdb.SavePullCheckParams{OrgID: in.Organization, ID: id, RepositoryID: r.Repository, PullRequestID: row.ID, SourceID: r.Source, Name: r.Name, Step: r.Step, IsProposed: r.Proposed,
		Head: r.Head, Base: r.Base, TestNumber: r.Test, Flight: r.Flight, Run: r.Run, State: r.State, Reason: r.Reason, StartedAt: r.StartedAt, EndedAt: r.EndedAt, Now: in.Now, Most: maxPullChecks})
	return err
}

func (h *Hosting) logger() *slog.Logger {
	if h.log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return h.log
}

func pullChecksKey(pull uuid.UUID) string { return "git.pull_checks/" + pull.String() }

// checksRead are the checks of a pull request for the commit it is at, and those a merge needs.
type checksRead struct {
	rows     []gitdb.GitPullCheck
	required []pulls.CheckVerdict
}

// readChecks reads the checks of a pull request. A merge locks them first: what a run reports until the merge is decided is then read, and
// what it reports later comes after it.
func (*Hosting) readChecks(ctx context.Context, u *work.Unit, row gitdb.GitPullRequest, required []string, lock bool) (checksRead, error) {
	q := gitdb.New(u.Tx())
	if lock {
		if err := q.LockPullChecks(ctx, pullChecksKey(row.ID)); err != nil {
			return checksRead{}, err
		}
	}
	rows, err := q.PullChecks(ctx, gitdb.PullChecksParams{OrgID: u.Organization(), PullRequestID: row.ID, Head: row.Head, Cap: maxPullChecks})
	if err != nil {
		return checksRead{}, err
	}
	results := make([]pulls.Check, 0, len(rows))
	for _, r := range rows {
		results = append(results, pulls.Check{Source: r.SourceID.String(), Name: r.Name, Step: r.Step, Head: r.Head, Run: r.Run, Proposed: r.IsProposed, State: pulls.CheckState(r.State)})
	}
	verdicts := pulls.JudgeChecks(required, row.Head, results)
	var missing []string
	for _, v := range verdicts {
		if v.State == pulls.CheckMissing {
			missing = append(missing, v.Name)
		}
	}
	unseen, err := unseenChecks(ctx, u, row.RepositoryID, missing)
	if err != nil {
		return checksRead{}, err
	}
	for i, v := range verdicts {
		verdicts[i].Unseen = slices.Contains(unseen, v.Name)
	}
	return checksRead{rows: rows, required: verdicts}, nil
}

// maxChecksSeen is the most names read to say whether checks were seen: pipelines have many steps. One past it is said not to be seen, which
// is a hint and holds nothing back.
const maxChecksSeen = 10000

// unseenChecks are those of the names that no run reported in the last pulls.CheckSeenDays days, in the repository, or anywhere in the Organization when
// it is uuid.Nil.
func unseenChecks(ctx context.Context, u *work.Unit, repo uuid.UUID, names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, nil
	}
	params := gitdb.ChecksSeenParams{OrgID: u.Organization(), Since: u.Now().AddDate(0, 0, -pulls.CheckSeenDays), Cap: maxChecksSeen}
	if repo != uuid.Nil {
		params.RepositoryID = &repo
	}
	for _, n := range names {
		pipeline, _, _ := strings.Cut(n, "/")
		params.Names = append(params.Names, pipeline)
	}
	rows, err := gitdb.New(u.Tx()).ChecksSeen(ctx, params)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, n := range names {
		if !slices.ContainsFunc(rows, func(r gitdb.ChecksSeenRow) bool { return pulls.Check{Name: r.Name, Step: r.Step}.Named(n) }) {
			out = append(out, n)
		}
	}
	return out, nil
}

// requiredChecks are the checks the rules that cover a branch ask for before a merge into it, each once. A rule that cannot be read is an error.
func (h *Hosting) requiredChecks(ctx context.Context, u *work.Unit, repo uuid.UUID, branch string) ([]string, error) {
	all, err := h.refRulesOf(ctx, u, repo)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range all {
		covers, cerr := refrule.Covering([]refrule.Rule{r.judged()}, branchRefPrefix+branch)
		if cerr != nil {
			return nil, cerr
		}
		if len(covers) > 0 {
			out = append(out, r.Checks...)
		}
	}
	return uniqueNames(out), nil
}

func uniqueNames(names []string) []string {
	out := make([]string, 0, len(names))
	seen := map[string]bool{}
	for _, n := range names {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

// checksWords says beside a merge what was looked at.
func checksWords(required []pulls.CheckVerdict) (judged bool, text string) {
	if len(required) == 0 {
		return false, "No rule of the target branch asks for a check, so a merge waits for none: nothing here says that a pipeline passed."
	}
	ok := 0
	for _, v := range required {
		if v.State.Satisfies() {
			ok++
		}
	}
	return true, fmt.Sprintf("%d of %d required checks passed on this commit.", ok, len(required))
}

// PullCheckBody is a check of a pull request.
type PullCheckBody struct {
	Name     string `json:"name"`
	Pipeline string `json:"pipeline"`
	Step     string `json:"step,omitempty"`
	State    string `json:"state"`
	Reason   string `json:"reason,omitempty"`
	// Proposed: the pipeline file of the change ran, and not the one of the target.
	Proposed bool   `json:"proposed"`
	Required bool   `json:"required"`
	Flight   string `json:"flight"`
	Head     string `json:"head"`
	Base     string `json:"base"`
	// Old: the target moved on since the change was merged with it for this run.
	Old       bool       `json:"old"`
	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
}

// PullChecksBody are the checks of a pull request for the commit it is at.
type PullChecksBody struct {
	Head  string          `json:"head"`
	Base  string          `json:"base"`
	Items []PullCheckBody `json:"items"`
	// Missing are the required checks nothing reported on for this commit.
	Missing []string `json:"missing"`
	// NeverSeen are those of them no run reported for a long time: the rule may have the name wrong.
	NeverSeen []string `json:"never_seen"`
	Text      string   `json:"text"`
}

// listPullChecks gives the checks of a pull request for the commit it is at (gitListPullChecks).
func (h *Hosting) listPullChecks(ctx context.Context, call *api.OrgCall, _ api.None) (PullChecksBody, error) {
	repo, row, err := h.pullOf(ctx, call)
	if err != nil {
		return PullChecksBody{}, err
	}
	required, err := h.requiredChecks(ctx, call.Unit, repo.ID, row.TargetBranch)
	if err != nil {
		return PullChecksBody{}, problem(err)
	}
	read, err := h.readChecks(ctx, call.Unit, row, required, false)
	if err != nil {
		return PullChecksBody{}, problem(err)
	}
	out := PullChecksBody{Head: row.Head, Base: row.Base, Items: make([]PullCheckBody, 0, len(read.rows)), Missing: []string{}, NeverSeen: []string{}}
	_, out.Text = checksWords(read.required)
	for _, r := range read.rows {
		c := pulls.Check{Name: r.Name, Step: r.Step}
		item := PullCheckBody{Name: c.Title(), Pipeline: r.SourceID.String(), Step: r.Step, State: r.State, Reason: r.Reason, Proposed: r.IsProposed, Flight: r.Flight.String(), Head: r.Head, Base: r.Base, Old: r.Base != row.Base, StartedAt: r.StartedAt.UTC()}
		if r.EndedAt != nil {
			ended := r.EndedAt.UTC()
			item.EndedAt = &ended
		}
		for _, name := range required {
			item.Required = item.Required || !r.IsProposed && c.Named(name)
		}
		out.Items = append(out.Items, item)
	}
	for _, v := range read.required {
		if v.State == pulls.CheckMissing {
			out.Missing = append(out.Missing, v.Name)
			if v.Unseen {
				out.NeverSeen = append(out.NeverSeen, v.Name)
			}
		}
	}
	return out, nil
}
