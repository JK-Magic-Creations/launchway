package pipelines

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// A read of the file of a pipeline that is asked for, without a Flight. A Station of the pipeline's pool does it as the plan item of a Flight:
// with the same credential under the same grants, and it cannot tell the two apart. What it brings is one of the pipeline's definition files,
// which FileOf gives. Nothing is planned and no step runs.

const (
	// FileReadLimit is how long a read waits for a Station and its answer before it is given up.
	FileReadLimit = 2 * time.Minute
	// FileReadFresh is how old a read of the same ref may be that is given again in place of a new one, one that failed too, so that a page asked
	// for by many, or over and over, asks the Git server once.
	FileReadFresh = 10 * time.Second
	// MaxWaitingFileReads is how many reads of an Organization may wait at once.
	MaxWaitingFileReads = 20
	// MaxOwnFileReads is how many of those one principal may have asked for, so that nobody keeps the others out.
	MaxOwnFileReads = MaxWaitingFileReads / 2
	// keptFileReads is how many of its newest reads a pipeline keeps.
	keptFileReads = 50
)

// JobFileReadOver gives up a read of a file no Station has done in its time.
const JobFileReadOver = "pipelines.file_read_over"

// The entries of a read that was asked for.
const (
	KindFileReadAsked entry.Kind = "pipelines.file_read_asked"
	KindFileReadEnded entry.Kind = "pipelines.file_read_ended"
)

// The states of a read.
const (
	FileReadWaiting = "waiting"
	FileReadDone    = "read"
	FileReadFailed  = "failed"
)

// Why a read was given up by the server; the other codes are those of a plan item.
const (
	// CodeNoStation: no Station of the pool is connected.
	CodeNoStation = "no_station"
	// CodeNotTaken: Stations are connected and none had read the file in time.
	CodeNotTaken = "not_taken"
	// CodePipelineChanged: the pipeline was pointed elsewhere before a Station took the read.
	CodePipelineChanged = "pipeline_changed"
	// CodeNoPipelineFile: what a Station read has no steps, so it is some other file and is not kept.
	CodeNoPipelineFile = "no_pipeline_file"
	// CodeStationLost: the Station that took the read did not answer any more.
	CodeStationLost = "station_lost"
)

var (
	// ErrNoFileRead means the pipeline has no such read; only its newest are kept.
	ErrNoFileRead = errors.New("pipelines: no such read of the file")
	// ErrFileReadLimit means too many reads of the Organization wait.
	ErrFileReadLimit = errors.New("pipelines: too many reads of files wait")
)

// TargetFileRead is the kind of target of the entries of a read of a file.
const TargetFileRead = "pipelines.file_read"

func fileReadTarget(id uuid.UUID) entry.Ref { return entry.Ref{Kind: TargetFileRead, ID: id} }

func fileReadKinds() []entry.Spec {
	return []entry.Spec{{
		Kind: KindFileReadAsked, Explain: "A Station was asked to read the file of a pipeline at a ref, without a Flight.",
		Fields: []entry.Field{{Name: "read", Type: entry.FieldUUID}, {Name: "pipeline", Type: entry.FieldUUID}, {Name: "ref", Type: entry.FieldString, Max: refBound}},
	}, {
		Kind: KindFileReadEnded, Explain: "A read of the file of a pipeline ended: the code read with the commit, or why there is no file.",
		Fields: []entry.Field{{Name: "read", Type: entry.FieldUUID}, {Name: "pipeline", Type: entry.FieldUUID}, {Name: "code", Type: entry.FieldString, Max: 32}, {Name: "commit", Type: entry.FieldString, Max: 64}},
	}}
}

// FileRead is a read of the file of a pipeline that was asked for.
type FileRead struct {
	ID        uuid.UUID
	Pipeline  uuid.UUID
	Ref       string
	Status    string
	Code      string
	Problem   string
	Commit    string
	RefKind   string
	CreatedAt time.Time
	EndedAt   *time.Time
	// Connected says of a read that waits whether a Station of the pool is connected.
	Connected bool
	fileID    uuid.UUID
}

func fromFileRead(r pipelinesdb.PipelinesFileRead) FileRead {
	out := FileRead{
		ID: r.ID, Pipeline: r.PipelineID, Ref: r.Ref, Status: r.Status, Code: deref(r.Code), Problem: deref(r.Problem), Commit: deref(r.Revision), RefKind: deref(r.RefKind),
		CreatedAt: r.CreatedAt, EndedAt: r.EndedAt,
	}
	if r.FileID != nil {
		out.fileID = *r.FileID
	}
	return out
}

// fileReadJob is the payload of JobFileReadOver.
type fileReadJob struct {
	Read uuid.UUID `json:"read"`
}

// AskFileRead asks a Station of the pool of the live pipeline with the name given to read its file at ref, the default branch when it is empty. A read of
// the ref that waits, or that ended a moment ago, is given in place of a new one.
func (f *Flights) AskFileRead(ctx context.Context, u *work.Unit, pipeline, ref string) (read FileRead, asked bool, err error) {
	row, pool, err := f.live(ctx, u, pipeline)
	if err != nil {
		return FileRead{}, false, err
	}
	if ref = shortRef(ref); ref == "" {
		ref = row.DefaultBranch
	}
	if err = f.mayRead(ctx, u, row, ref); err != nil {
		return FileRead{}, false, err
	}
	db, from := pipelinesdb.New(u.Tx()), sourceOf(row)
	if err = db.LockFileReads(ctx, u.Organization()); err != nil {
		return FileRead{}, false, err
	}
	last, err := db.NewestFileRead(ctx, pipelinesdb.NewestFileReadParams{OrgID: u.Organization(), PipelineID: row.ID, Ref: ref, Source: from})
	if err != nil && !tenancy.IsNoRows(err) {
		return FileRead{}, false, err
	}
	if err != nil || last.Status != FileReadWaiting && !last.EndedAt.Add(FileReadFresh).After(u.Now()) {
		if last, err = f.newFileRead(ctx, u, row.ID, pool, ref, from); err != nil {
			return FileRead{}, false, err
		}
		asked = true
	}
	read, err = f.withStations(ctx, u, fromFileRead(last), pool)
	return read, asked, err
}

// sourceOf is where a pipeline reads its file from now. What an earlier read says is shown only while that is where it was made: whoever may see the
// pipeline need not have been allowed to see the repository it was pointed at before.
func sourceOf(pr pipelinesdb.PipelinesPipeline) string {
	from, _ := pipelineListing(pr)
	return from.Source
}

// mayRead refuses a read that no Station could be given.
func (f *Flights) mayRead(ctx context.Context, u *work.Unit, row pipelinesdb.PipelinesPipeline, ref string) error {
	if err := errors.Join(validRef(ref), noPullRef(ref)); err != nil {
		return err
	}
	if f.units == nil {
		return ErrNoQueue
	}
	why, err := f.ownPoolRefusal(ctx, u, row, EventManual, nil)
	if err == nil && why != "" {
		return refuse(ErrNoPool, why)
	}
	return err
}

// newFileRead makes a read, within how many may wait, gives it to the Stations of the pool, and has it given up when none took it in time.
func (f *Flights) newFileRead(ctx context.Context, u *work.Unit, pipeline, pool uuid.UUID, ref, source string) (made pipelinesdb.PipelinesFileRead, err error) {
	db, org := pipelinesdb.New(u.Tx()), u.Organization()
	by := u.Actor()
	held, err := db.CountWaitingFileReads(ctx, pipelinesdb.CountWaitingFileReadsParams{OrgID: org, AskedBy: by.Ref, Most: MaxWaitingFileReads})
	if err != nil {
		return made, err
	}
	if held.Own >= MaxOwnFileReads {
		return made, refuse(ErrFileReadLimit, fmt.Sprintf("%d reads of files you asked for wait already, which is the most for one person: try again when one has ended", MaxOwnFileReads))
	}
	if held.Waiting >= MaxWaitingFileReads {
		return made, refuse(ErrFileReadLimit, fmt.Sprintf("%d reads of files of the Organization wait already, which is the most: try again when one has ended", MaxWaitingFileReads))
	}
	id, err := uuid.NewV7()
	if err != nil {
		return made, err
	}
	made, err = db.InsertFileRead(ctx, pipelinesdb.InsertFileReadParams{OrgID: org, ID: id, PipelineID: pipeline, Ref: ref, Source: source, AskedByKind: string(by.Kind), AskedBy: by.Ref, CreatedAt: u.Now()})
	if tenancy.IsNoRows(err) { // somebody asked before the pipeline was pointed here
		return made, refuse(ErrFileReadLimit, "another read of the file at this ref waits: ask again when it has ended")
	}
	if err != nil {
		return made, err
	}
	item, err := f.queueRead(ctx, u, pool, id)
	if err != nil {
		return made, err
	}
	if _, err = db.SetFileReadItem(ctx, pipelinesdb.SetFileReadItemParams{OrgID: org, ID: id, ItemID: &item}); err != nil {
		return made, err
	}
	if _, err = db.DeleteOldFileReads(ctx, pipelinesdb.DeleteOldFileReadsParams{OrgID: org, PipelineID: pipeline, Kept: keptFileReads}); err != nil {
		return made, err
	}
	if f.queue != nil {
		if _, err = f.queue.EnqueueFor(ctx, u, JobFileReadOver, fileReadJob{Read: id}, jobs.RunAt(u.Now().Add(FileReadLimit))); err != nil {
			return made, err
		}
	}
	return made, u.Record(ctx, entry.Entry{Kind: KindFileReadAsked, Target: fileReadTarget(id), Facts: map[string]any{"read": id, "pipeline": pipeline, "ref": ref}})
}

// GetFileRead reads a read of the live pipeline with the name given.
func (f *Flights) GetFileRead(ctx context.Context, u *work.Unit, pipeline string, id uuid.UUID) (FileRead, error) {
	pr, err := f.records.Find(ctx, u, pipeline)
	if err != nil {
		return FileRead{}, err
	}
	row, err := pipelinesdb.New(u.Tx()).GetFileRead(ctx, pipelinesdb.GetFileReadParams{OrgID: u.Organization(), ID: id})
	if tenancy.IsNoRows(err) || err == nil && row.PipelineID != pr.ID {
		return FileRead{}, ErrNoFileRead
	}
	if err != nil {
		return FileRead{}, err
	}
	now, err := pipelinesdb.New(u.Tx()).GetPipelineByID(ctx, pipelinesdb.GetPipelineByIDParams{OrgID: u.Organization(), ID: pr.ID})
	if err != nil {
		return FileRead{}, notFound(err)
	}
	if sourceOf(now) != row.Source {
		return FileRead{ID: row.ID, Pipeline: row.PipelineID, Status: FileReadFailed, Code: CodePipelineChanged, CreatedAt: row.CreatedAt, EndedAt: row.EndedAt,
			Problem: "The pipeline was pointed at another repository, file or default branch since this read was asked for. Ask again."}, nil
	}
	return f.withStations(ctx, u, fromFileRead(row), pr.PoolID)
}

// withStations says of a read that waits whether a Station can take it.
func (f *Flights) withStations(ctx context.Context, u *work.Unit, r FileRead, pool uuid.UUID) (FileRead, error) {
	if r.Status != FileReadWaiting || pool == uuid.Nil || f.units == nil {
		return r, nil
	}
	var err error
	r.Connected, err = f.anyStation(ctx, u, pool)
	return r, err
}

// anyStation says whether a Station of the pool is there to take work.
func (f *Flights) anyStation(ctx context.Context, u *work.Unit, pool uuid.UUID) (bool, error) {
	present, err := f.units.PresentIn(ctx, u, pool)
	return len(present) > 0, err
}

// heldFileRead is HeldPlan for a plan item that is no Flight's.
func (f *Flights) heldFileRead(ctx context.Context, u *work.Unit, item uuid.UUID, fence int64, id uuid.UUID) (PlanWork, error) {
	db := pipelinesdb.New(u.Tx())
	r, err := db.GetFileRead(ctx, pipelinesdb.GetFileReadParams{OrgID: u.Organization(), ID: id})
	if err != nil {
		return PlanWork{}, notFound(err)
	}
	if r.Status != FileReadWaiting {
		return PlanWork{}, ErrNotHeld
	}
	pr, err := db.GetPipelineByID(ctx, pipelinesdb.GetPipelineByIDParams{OrgID: u.Organization(), ID: r.PipelineID})
	if err != nil {
		return PlanWork{}, notFound(err)
	}
	why, code := "", CodePipelineChanged
	if sourceOf(pr) != r.Source {
		why = "The pipeline was pointed at another repository, file or default branch before a Station took the read. Ask again."
	} else if why, err = f.ownPoolRefusal(ctx, u, pr, EventManual, nil); err != nil {
		return PlanWork{}, err
	} else {
		code = CausePoolNotAllowed
	}
	if why != "" {
		return PlanWork{Refused: true}, f.refuseFileRead(ctx, u, item, fence, id, code, why)
	}
	return f.planWork(ctx, u, pr, PlanWork{Ref: r.Ref, Event: EventManual}, pipelinesdb.PipelinesFlight{}, cloneFor{item: item, fence: fence, read: id})
}

// refuseFileRead ends a read that a Station must not do any more, and its item with it.
func (f *Flights) refuseFileRead(ctx context.Context, u *work.Unit, item uuid.UUID, fence int64, id uuid.UUID, code, why string) error {
	r, err := pipelinesdb.New(u.Tx()).LockFileRead(ctx, pipelinesdb.LockFileReadParams{OrgID: u.Organization(), ID: id})
	if err != nil {
		return notFound(err)
	}
	if r.Status != FileReadWaiting {
		return ErrNotHeld
	}
	if _, err = f.units.FinishIn(ctx, u, u.Actor().Ref, item, fence, stations.OutcomeFailed, CodeRefused); err != nil {
		return err
	}
	return endFileRead(ctx, u, r, code, why)
}

// finishFileRead is FinishPlan for a plan item that is no Flight's.
func (f *Flights) finishFileRead(ctx context.Context, u *work.Unit, item uuid.UUID, in PlanResult, id uuid.UUID) (replayed bool, err error) {
	r, err := pipelinesdb.New(u.Tx()).LockFileRead(ctx, pipelinesdb.LockFileReadParams{OrgID: u.Organization(), ID: id})
	if err != nil {
		return false, notFound(err)
	}
	done, err := f.units.FinishIn(ctx, u, u.Actor().Ref, item, in.Fence, in.Outcome, in.Code)
	if err != nil || done.Replayed {
		return done.Replayed, err
	}
	if r.Status != FileReadWaiting {
		return false, nil
	}
	if err = in.checkAgainst(r.Ref); err != nil {
		return false, err
	}
	if in.Outcome == stations.OutcomeFailed {
		why, werr := f.whyUnreadable(ctx, u, r.PipelineID, in.Code, false)
		if werr != nil {
			return false, werr
		}
		return false, endFileRead(ctx, u, r, in.Code, why.Message)
	}
	if !hasSteps.MatchString(in.Definition) {
		return false, endFileRead(ctx, u, r, CodeNoPipelineFile, "The file at the pipeline's path has no steps, so it is no pipeline file. It is not kept or shown.")
	}
	file, err := keepText(ctx, u, r.PipelineID, in.Definition)
	if err != nil {
		return false, err
	}
	now := u.Now()
	if _, err = pipelinesdb.New(u.Tx()).EndFileRead(ctx, pipelinesdb.EndFileReadParams{
		OrgID: u.Organization(), ID: r.ID, Status: FileReadDone, Revision: &in.Commit, RefKind: &in.RefKind, FileID: &file, EndedAt: &now,
	}); err != nil {
		return false, err
	}
	return false, recordFileRead(ctx, u, r, CodeRead, in.Commit)
}

// endFileRead ends a read that brought no file.
func endFileRead(ctx context.Context, u *work.Unit, r pipelinesdb.PipelinesFileRead, code, problem string) error {
	now := u.Now()
	n, err := pipelinesdb.New(u.Tx()).EndFileRead(ctx, pipelinesdb.EndFileReadParams{OrgID: u.Organization(), ID: r.ID, Status: FileReadFailed, Code: &code, Problem: &problem, EndedAt: &now})
	if err != nil || n == 0 {
		return err
	}
	return recordFileRead(ctx, u, r, code, "")
}

func recordFileRead(ctx context.Context, u *work.Unit, r pipelinesdb.PipelinesFileRead, code, commit string) error {
	facts := map[string]any{"read": r.ID, "pipeline": r.PipelineID, "code": code}
	if commit != "" {
		facts["commit"] = commit
	}
	return u.Record(ctx, entry.Entry{Kind: KindFileReadEnded, Target: fileReadTarget(r.ID), Facts: facts})
}

// lostFileRead ends the read of a plan item the queue lost.
func lostFileRead(ctx context.Context, u *work.Unit, id uuid.UUID) error {
	r, err := pipelinesdb.New(u.Tx()).LockFileRead(ctx, pipelinesdb.LockFileReadParams{OrgID: u.Organization(), ID: id})
	if tenancy.IsNoRows(err) || err == nil && r.Status != FileReadWaiting {
		return nil // it went with its pipeline, or was over before
	}
	if err != nil {
		return err
	}
	return endFileRead(ctx, u, r, CodeStationLost, "The Station that read the file did not answer any more.")
}

// FileReadOver is the job that gives up a read no Station has done in its time: the item is taken back, and the read says whether a Station is there.
func (f *Flights) FileReadOver(ctx context.Context, u *work.Unit, raw []byte) error {
	var in fileReadJob
	if err := json.Unmarshal(raw, &in); err != nil {
		return fmt.Errorf("the payload of the end of a read: %w", err)
	}
	db := pipelinesdb.New(u.Tx())
	r, err := db.LockFileRead(ctx, pipelinesdb.LockFileReadParams{OrgID: u.Organization(), ID: in.Read})
	if tenancy.IsNoRows(err) || err == nil && r.Status != FileReadWaiting {
		return nil
	}
	if err != nil {
		return err
	}
	if r.ItemID != nil {
		if _, err = f.units.CancelIn(ctx, u, *r.ItemID); err != nil && !errors.Is(err, stations.ErrNotFound) {
			return err
		}
	}
	pr, err := db.GetPipelineByID(ctx, pipelinesdb.GetPipelineByIDParams{OrgID: u.Organization(), ID: r.PipelineID})
	if err != nil {
		return err
	}
	there := false
	if pr.PoolID != nil {
		if there, err = f.anyStation(ctx, u, *pr.PoolID); err != nil {
			return err
		}
	}
	if !there {
		return endFileRead(ctx, u, r, CodeNoStation, "No Station of the pipeline's pool is connected, and only a Station reads the repository. Start one, or name another pool in the pipeline.")
	}
	return endFileRead(ctx, u, r, CodeNotTaken, "The Stations of the pipeline's pool were busy and none had read the file within two minutes. Ask again.")
}
