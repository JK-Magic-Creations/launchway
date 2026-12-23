package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
)

// The reconciler makes the disk follow the records where a job was lost: a repository made while the transport was off, or one
// whose making gave up. It only ever makes: it queues the making of a repository that has a record on the platform's Git server and
// no directory, and it removes nothing, ever. A directory with no record is reported (how many, and the first ids) for an operator
// to look at; it may be a repository restored by hand, or one whose record a backup lost, and it is the operator's to decide.
//
// It works one Organization at a time, a page of records a job, and queues its own next page, so a million repositories are a
// million small jobs spread over time and never one long sweep of every Organization. It is started for one Organization by the
// operation gitReconcileDisk (held by git.admin), which an operator calls for each Organization that needs it.

// KindReconcile is the kind of the job that compares one page of an Organization's records with its disk.
const KindReconcile = "git.reconcile"

const (
	// orphanScan is how many directories of an Organization the first page looks at for ones with no record, and orphanIDsReported how
	// many of their ids the entry carries.
	orphanScan        = 1000
	orphanIDsReported = 6
	// orphanIDsBound is the most the field of ids holds: ids of 36 characters and the commas between them.
	orphanIDsBound = orphanIDsReported*37 + 1
	// reconcileAskedKey keeps what an operator or a token asks for to one pass waiting for each Organization, however often it asks.
	reconcileAskedKey = "git.reconcile-asked"
)

type reconcileTask struct {
	// After is the id of the last record of the page before, empty for the first page.
	After string `json:"after,omitempty"`
	// Waiting asks only about the repositories that are waited for (git.repository_storage), which are few: the wait of each that is on
	// disk ends. A creation queues it, for a repository made by a server that does not end the wait itself.
	Waiting bool `json:"waiting,omitempty"`
}

// reconcileDisk starts the reconciler for the Organization of the call, and answers that it is queued. A disk the server does not
// keep refuses it.
func (h *Hosting) reconcileDisk(ctx context.Context, call *api.OrgCall, _ ReconcileBody) (ReconcileQueued, error) {
	if h.disk == nil && !h.heldByPeer {
		return ReconcileQueued{}, problem(refuse(ErrInvalid, "this server keeps no repositories on disk"))
	}
	if _, err := h.jobs.EnqueueFor(ctx, call.Unit, KindReconcile, reconcileTask{}, jobs.DedupKey(reconcileAskedKey)); err != nil {
		return ReconcileQueued{}, err
	}
	call.SetStatus(202)
	return ReconcileQueued{Queued: true}, nil
}

// ReconcileBody is the body of gitReconcileDisk: it takes no fields.
type ReconcileBody struct{}

// ReconcileQueued is the answer of gitReconcileDisk.
type ReconcileQueued struct {
	Queued bool `json:"queued"`
}

// reconcile is the handler of the job. It does no disk work of its own: its unit reads a page of records, looks at the disk for
// each, and queues what is missing.
func (h *Hosting) reconcile(_ context.Context, _ work.Ref, payload []byte) (jobs.Record, error) {
	var t reconcileTask
	if err := json.Unmarshal(payload, &t); err != nil {
		return nil, fmt.Errorf("git: the reconcile job's payload is not one: %w", err)
	}
	after := uuid.Nil
	if t.After != "" {
		var err error
		if after, err = uuid.Parse(t.After); err != nil {
			return nil, fmt.Errorf("git: the reconcile job names no record: %w", err)
		}
	}
	if h.disk == nil {
		return nil, ErrDiskNotReady
	}
	if t.Waiting {
		return func(ctx context.Context, u *work.Unit) error { return h.endWaits(ctx, u, after) }, nil
	}
	return func(ctx context.Context, u *work.Unit) error { return h.reconcilePage(ctx, u, after) }, nil
}

// queueHead queues the change of HEAD of a repository whose HEAD is not the default branch the record names. One that cannot be read is left
// to the next pass: the repository is there and serves.
func (h *Hosting) queueHead(ctx context.Context, u *work.Unit, repository uuid.UUID, branch string) error {
	if head, err := h.disk.Head(u.Organization(), repository); err == nil && head != branch {
		return h.enqueueDisk(ctx, u, diskTask{Repository: repository.String(), Wanted: wantHead})
	}
	return nil
}

// endWaits ends the wait of each repository of a page of those waited for that is on disk. It makes nothing: the job that makes one, or
// its giving up, does that.
func (h *Hosting) endWaits(ctx context.Context, u *work.Unit, after uuid.UUID) error {
	q := gitdb.New(u.Tx())
	org := u.Organization()
	ids, err := q.StorageWaiting(ctx, gitdb.StorageWaitingParams{OrgID: org, After: after, PageSize: h.cfg.ReconcilePage})
	if err != nil {
		return err
	}
	var made []uuid.UUID
	for _, id := range ids {
		ok, eerr := h.disk.Exists(org, id)
		if errors.Is(eerr, ErrDiskNotReady) {
			return eerr
		}
		if eerr == nil && ok {
			made = append(made, id)
		}
	}
	if len(ids) == int(h.cfg.ReconcilePage) {
		if _, err = h.jobs.EnqueueFor(ctx, u, KindReconcile, reconcileTask{Waiting: true, After: ids[len(ids)-1].String()}); err != nil {
			return err
		}
	}
	return q.StorageMadeOf(ctx, gitdb.StorageMadeOfParams{OrgID: org, Ids: made})
}

func (h *Hosting) reconcilePage(ctx context.Context, u *work.Unit, after uuid.UUID) error {
	q := gitdb.New(u.Tx())
	org := u.Organization()
	rows, err := q.ReconcilePage(ctx, gitdb.ReconcilePageParams{OrgID: org, After: after, PageSize: h.cfg.ReconcilePage})
	if err != nil {
		return err
	}
	missing, unreadable := 0, 0
	var made []uuid.UUID
	for _, r := range rows {
		ok, eerr := h.disk.Exists(org, r.ID)
		switch {
		case errors.Is(eerr, ErrDiskNotReady):
			return eerr
		case eerr != nil:
			unreadable++ // there, and not as the server made it: left for an operator, never overwritten
		case !ok:
			if err = h.enqueueDisk(ctx, u, diskTask{Repository: r.ID.String(), Wanted: wantPresent, Branch: r.DefaultBranch}); err != nil {
				return err
			}
			missing++
		default:
			if err = h.queueHead(ctx, u, r.ID, r.DefaultBranch); err != nil {
				return err
			}
			made = append(made, r.ID)
		}
	}
	if err = q.StorageMadeOf(ctx, gitdb.StorageMadeOfParams{OrgID: org, Ids: made}); err != nil {
		return err
	}
	if len(rows) == int(h.cfg.ReconcilePage) {
		next := reconcileTask{After: rows[len(rows)-1].ID.String()}
		if _, err = h.jobs.EnqueueFor(ctx, u, KindReconcile, next); err != nil {
			return err
		}
	}
	orphans, ids, err := h.orphans(ctx, u, after)
	if err != nil {
		return err
	}
	if missing == 0 && unreadable == 0 && orphans == 0 {
		return nil
	}
	return u.Record(ctx, entry.Entry{Kind: KindDiskReconciled, Target: entry.Ref{Kind: TargetDisk, ID: org}, Facts: map[string]any{
		"checked": int64(len(rows)), "missing": int64(missing), "unreadable": int64(unreadable), "orphans": int64(orphans), "orphan_ids": ids,
	}})
}

// orphans counts the directories of the Organization (the first orphanScan of them) whose record is gone, and names the first few. They are looked
// for with the first page of the records alone.
func (h *Hosting) orphans(ctx context.Context, u *work.Unit, after uuid.UUID) (int, string, error) {
	if after != uuid.Nil {
		return 0, "", nil
	}
	listed, err := h.disk.List(u.Organization(), orphanScan)
	if err != nil {
		if errors.Is(err, ErrDiskNotReady) {
			return 0, "", err
		}
		return 0, "", nil // a directory that cannot be listed is the operator's to see in the disk's own logs
	}
	q := gitdb.New(u.Tx())
	n := 0
	var ids []string
	for _, id := range listed {
		_, err = q.RepositoryExists(ctx, gitdb.RepositoryExistsParams{OrgID: u.Organization(), ID: id})
		switch {
		case err == nil:
		case tenancy.IsNoRows(err):
			if n++; n <= orphanIDsReported {
				ids = append(ids, id.String())
			}
		default:
			return 0, "", err
		}
	}
	return n, strings.Join(ids, ","), nil
}
