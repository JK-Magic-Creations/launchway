package pipelines

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationrule"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// Where a step runs. The file says which pool and which labels (definition.StationOf), the pool says whose work it takes
// (stations.PoolInfo.Refuses), and this file joins the two. A pool is asked when a Flight is started, when its definition is read, when a
// step is queued and when a Station reads it: a file is written by whoever pushes a branch, and what a pool serves may change meanwhile.

// placement is where a step runs: the pool, the labels a Station must have, and why the pool does not take the work ("" when it does).
type placement struct {
	pool    stations.PoolInfo
	labels  []string
	refusal string
}

// pipelineListing is the pipeline as it reads now, as a pool lists it, and the id of the hosted repository it is linked to ("" for none).
func pipelineListing(pr pipelinesdb.PipelinesPipeline) (seen stationrule.Listing, link string) {
	if pr.RepositoryID != nil {
		link = pr.RepositoryID.String()
	}
	return stationrule.Listing{ID: pr.ID.String(), Source: stationrule.Source(pr.RepositoryUrl, link, pr.DefinitionPath, pr.DefaultBranch)}, link
}

// readsFrom is where a pipeline reads its definition from now, as a Flight keeps it in read_source.
func (p Pipeline) readsFrom() string {
	link := ""
	if p.RepositoryID != uuid.Nil {
		link = p.RepositoryID.String()
	}
	return stationrule.Source(p.RepositoryURL, link, p.DefinitionPath, p.DefaultBranch)
}

// recordReadFrom keeps on a Flight where the plan work names the definition to be read from. stale says the pipeline's address is not its
// linked repository's own.
func (f *Flights) recordReadFrom(ctx context.Context, u *work.Unit, id uuid.UUID, pr pipelinesdb.PipelinesPipeline, stale bool) error {
	seen, _ := pipelineListing(pr)
	var own *uuid.UUID
	if pr.RepositoryID != nil && f.records.lookups != nil && !stale {
		own = pr.RepositoryID
	}
	said, err := pipelinesdb.New(u.Tx()).RecordReadFrom(ctx, pipelinesdb.RecordReadFromParams{OrgID: u.Organization(), ID: id, Source: seen.Source, Repository: own})
	if err != nil || said == 0 {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindReadFrom, Target: flightTarget(id), Facts: map[string]any{
		"flight": id, "address": truncate(pr.RepositoryUrl, 256), "file": truncate(pr.DefinitionPath, 256), "branch": truncate(pr.DefaultBranch, 256),
	}})
}

// poolAsk is what a pool is asked about the work of a pipeline. own says whether the pool is the pipeline's own choice rather than one a
// file names. read is the Flight whose definition has been read, nil before that. handOut says a Station is about to be given the work.
type poolAsk struct {
	pool    stations.PoolInfo
	own     bool
	event   string
	read    *pipelinesdb.PipelinesFlight
	handOut bool
}

// readElsewhere says whether the definition a Flight read did not come from where the pipeline reads it now, or was not recorded.
func (a poolAsk) readElsewhere(source string) bool {
	return a.read != nil && (a.read.ReadSource == nil || *a.read.ReadSource != source)
}

// refusalOf says why a pool does not take the work of a pipeline, "" when it does.
//
// A pool that takes the work by its list takes it from where it was read and from where the pipeline reads now, which have to be the same.
// A listed repository is the pipeline's while its address is that repository's own: for a definition already read that is what the Flight
// recorded, and the Git module is asked only as the work is handed out, so a run goes on to be queued while it does not answer.
func (f *Flights) refusalOf(ctx context.Context, u *work.Unit, pr pipelinesdb.PipelinesPipeline, ask poolAsk) (string, error) {
	seen, link := pipelineListing(pr)
	if (!ask.own || ask.pool.Limited) && ask.readElsewhere(seen.Source) {
		return fmt.Sprintf("the definition of this run was not read from where the pipeline reads it now, and the pool %q takes only work that was: start a new run", ask.pool.Name), nil
	}
	reason := ask.pool.Refuses(ask.own, ask.event, seen)
	if reason == "" {
		return "", nil
	}
	listed, err := f.repositoryListed(ctx, u, pr, link, ask)
	if err != nil || listed {
		return "", err
	}
	return refusalWords(ask.pool, reason, ask.event), nil
}

// repositoryListed says whether the pool takes the work because it lists the repository the pipeline is linked to.
func (f *Flights) repositoryListed(ctx context.Context, u *work.Unit, pr pipelinesdb.PipelinesPipeline, link string, ask poolAsk) (bool, error) {
	if link == "" || f.records.lookups == nil || ask.pool.Refuses(false, ask.event, stationrule.Listing{ID: link}) != "" {
		return false, nil
	}
	if ask.read != nil {
		if ask.read.ReadRepository == nil || ask.read.ReadRepository.String() != link {
			return false, nil
		}
		if !ask.handOut {
			return true, nil
		}
	}
	found, ok, err := f.records.lookups.Find(ctx, u, LookupRepository, *pr.RepositoryID)
	return err == nil && ok && isAddress(pr.RepositoryUrl, found.Address), err
}

// refusalWords says why a pool does not take the work of a pipeline.
func refusalWords(pool stations.PoolInfo, reason, event string) string {
	switch reason {
	case stations.PoolNotEvent:
		return fmt.Sprintf("the pool %q takes no work of a %s start (it takes %s)", pool.Name, event, strings.Join(pool.Events, ", "))
	case stations.PoolChanged:
		return fmt.Sprintf("the listing of this pipeline on the pool %q has ended, as its address, repository link, file or default branch changed since: someone who manages Stations lists it again", pool.Name)
	case stations.PoolNotListed:
		return fmt.Sprintf("the pool %q does not serve this pipeline: someone who manages Stations lists the pipeline or its repository among what the pool serves", pool.Name)
	}
	return ""
}

// placeStep is where a step of a Flight runs, as the pipeline and its pools stand now.
func (f *Flights) placeStep(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, pr pipelinesdb.PipelinesPipeline, def *definition.Definition, step definition.Step) (placement, error) {
	name, labels := def.StationOf(step)
	out := placement{labels: labels}
	var there bool
	var err error
	if name == "" {
		out.pool, there, err = f.units.PoolIn(ctx, u, poolOf(pr.PoolID))
		name = "of the pipeline"
	} else {
		out.pool, there, err = f.units.PoolByNameIn(ctx, u, name)
	}
	if err != nil {
		return out, err
	}
	if !there {
		out.refusal = fmt.Sprintf("there is no pool of Stations named %q", name)
		return out, nil
	}
	event := eventOf(fl)
	out.refusal, err = f.refusalOf(ctx, u, pr, poolAsk{pool: out.pool, own: out.pool.ID == poolOf(pr.PoolID), event: event, read: &fl})
	return out, err
}

// ownPoolRefusal says why the pipeline's own pool, which reads its file and runs the steps that name no other, does not take the work of
// a start of this kind; "" when it does, and when the pipeline names a pool that is not there, which the queue answers for.
func (f *Flights) ownPoolRefusal(ctx context.Context, u *work.Unit, pr pipelinesdb.PipelinesPipeline, event string, read *pipelinesdb.PipelinesFlight) (string, error) {
	if f.units == nil {
		return "", nil
	}
	pool, there, err := f.units.PoolIn(ctx, u, poolOf(pr.PoolID))
	if err != nil || !there {
		return "", err
	}
	return f.refusalOf(ctx, u, pr, poolAsk{pool: pool, own: true, event: event, read: read})
}

// poolProblems are the pools a definition names that the Flight may not use, each at the key that names it.
func (f *Flights) poolProblems(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, pr pipelinesdb.PipelinesPipeline, named []definition.PoolUse) ([]definition.Problem, error) {
	var out []definition.Problem
	event := eventOf(fl)
	for _, n := range named {
		pool, there, err := f.units.PoolByNameIn(ctx, u, n.Pool)
		if err != nil {
			return nil, err
		}
		why := fmt.Sprintf("there is no pool of Stations named %q", n.Pool)
		if there {
			if why, err = f.refusalOf(ctx, u, pr, poolAsk{pool: pool, own: pool.ID == poolOf(pr.PoolID), event: event, read: &fl}); err != nil {
				return nil, err
			}
		}
		if why != "" {
			out = append(out, poolProblem(pr.DefinitionPath, n, why))
		}
	}
	return out, nil
}

func poolProblem(file string, n definition.PoolUse, why string) definition.Problem {
	return definition.Problem{Severity: definition.SeverityError, Code: definition.CodeValue, File: file, Path: n.Path, Line: n.Line, Column: n.Column, Message: why}
}

// checkedPools are the pools a text being checked names that are not there, or, when the check says which pipeline the text is of, that
// do not serve it. A text of no pipeline that exists can only be held to the pool being there.
func (f *Flights) checkedPools(ctx context.Context, u *work.Unit, in CheckBody) ([]definition.Problem, error) {
	if f.units == nil || len(in.Definition) > fileBound() || !strings.Contains(in.Definition, "station") {
		return nil, nil
	}
	path := in.Path
	if path == "" {
		path = definition.DefaultPath
	}
	named := definition.Parse([]byte(in.Definition), definition.Options{File: path, Limits: definition.Limits{FileBytes: fileBound()}}).Pools
	if len(named) == 0 {
		return nil, nil
	}
	pr, known, err := namedPipeline(ctx, u, in.Pipeline)
	if err != nil {
		return nil, err
	}
	var out []definition.Problem
	for _, n := range named {
		pool, there, err := f.units.PoolByNameIn(ctx, u, n.Pool)
		if err != nil {
			return nil, err
		}
		why := ""
		switch {
		case !there:
			why = fmt.Sprintf("there is no pool of Stations named %q", n.Pool)
		case known:
			// What may start a Flight is not known of a text, so only who the pool serves is asked.
			event := ""
			if len(pool.Events) > 0 {
				event = pool.Events[0]
			}
			if why, err = f.refusalOf(ctx, u, pr, poolAsk{pool: pool, own: pool.ID == poolOf(pr.PoolID), event: event}); err != nil {
				return nil, err
			}
		}
		if why != "" {
			out = append(out, poolProblem(path, n, why))
		}
	}
	return out, nil
}

// namedPipeline is the live pipeline of the name; known is false for no name and for a name no pipeline has yet.
func namedPipeline(ctx context.Context, u *work.Unit, name string) (pr pipelinesdb.PipelinesPipeline, known bool, err error) {
	if name == "" {
		return pr, false, nil
	}
	pr, err = pipelinesdb.New(u.Tx()).LiveByKey(ctx, pipelinesdb.LiveByKeyParams{OrgID: u.Organization(), NameKey: nameKey(name)})
	if tenancy.IsNoRows(err) {
		return pr, false, nil
	}
	return pr, err == nil, err
}

// failForPool ends a pending or queued attempt whose pool takes the work no more, and answers its status.
func (*Flights) failForPool(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, r pipelinesdb.PipelinesStepAttempt, step definition.Step) (flight.StepStatus, error) {
	cause, allowed := CausePoolNotAllowed, step.OnFailure == definition.OnFailureContinue
	if _, err := pipelinesdb.New(u.Tx()).FailStepAttempt(ctx, pipelinesdb.FailStepAttemptParams{OrgID: u.Organization(), ID: r.ID, Cause: &cause, IsFailureAllowed: allowed}); err != nil {
		return "", err
	}
	return flight.StepFailed, recordStep(ctx, u, fl, r, flight.StepFailed, cause, allowed)
}

// waitWords says what a queued step waits for, by the Stations of its pool that are there to take work.
func waitWords(pool string, labels []string, present [][]string) string {
	if len(present) == 0 {
		return fmt.Sprintf("No Station of the pool %q is connected.", pool)
	}
	has := func(station []string, label string) bool { return slices.Contains(station, label) }
	for _, l := range labels {
		if !slices.ContainsFunc(present, func(station []string) bool { return has(station, l) }) {
			return fmt.Sprintf("No connected Station of the pool %q has the label %q.", pool, l)
		}
	}
	covers := func(station []string) bool {
		return !slices.ContainsFunc(labels, func(l string) bool { return !has(station, l) })
	}
	if !slices.ContainsFunc(present, covers) {
		quoted := make([]string, len(labels))
		for i, l := range labels {
			quoted[i] = fmt.Sprintf("%q", l)
		}
		return fmt.Sprintf("No one connected Station of the pool %q has all of the labels %s.", pool, strings.Join(quoted, ", "))
	}
	return fmt.Sprintf("Waiting for a Station of the pool %q to take it.", pool)
}

// stepNamed is the step of the definition with the name; the zero step for a name it does not have.
func stepNamed(def *definition.Definition, name string) definition.Step {
	if i := slices.IndexFunc(def.Steps, func(s definition.Step) bool { return s.Name == name }); i >= 0 {
		return def.Steps[i]
	}
	return definition.Step{}
}

// placeAttempts gives the attempts of a page where they run or ran and, for one that is queued, what it waits for.
func (f *Flights) placeAttempts(ctx context.Context, u *work.Unit, of Flight, rows []pipelinesdb.PipelinesStepAttempt, out []Step) error {
	if f.units == nil || len(out) == 0 || of.DefinitionID == uuid.Nil {
		return nil
	}
	def, err := definitionOf(ctx, u, of.DefinitionID)
	if err != nil {
		return err
	}
	pr, err := pipelinesdb.New(u.Tx()).GetPipelineByID(ctx, pipelinesdb.GetPipelineByIDParams{OrgID: u.Organization(), ID: of.PipelineID})
	if err != nil {
		return notFound(err)
	}
	seen := map[string]*poolView{}
	for i := range out {
		name, labels := def.StationOf(stepNamed(def, out[i].Name))
		view, verr := f.viewPool(ctx, u, seen, poolOf(rows[i].PoolID), name, poolOf(pr.PoolID))
		if verr != nil {
			return verr
		}
		out[i].Pool, out[i].Labels = view.name, labels
		if out[i].Status == flight.StepQueued && view.there {
			out[i].Wait = waitWords(view.name, labels, view.present)
		}
	}
	return nil
}

// poolView is a pool as a page of attempts shows it, read once for the page.
type poolView struct {
	name    string
	there   bool
	present [][]string
}

// viewPool is the pool of an attempt: the one it was queued for, else the one its file names, else the pipeline's own.
func (f *Flights) viewPool(ctx context.Context, u *work.Unit, seen map[string]*poolView, queued uuid.UUID, named string, own uuid.UUID) (*poolView, error) {
	id := queued
	if id == uuid.Nil && named == "" {
		id = own
	}
	key := named
	if id != uuid.Nil {
		key = id.String()
	}
	if v, ok := seen[key]; ok {
		return v, nil
	}
	var info stations.PoolInfo
	var there bool
	var err error
	if id != uuid.Nil {
		info, there, err = f.units.PoolIn(ctx, u, id)
	} else {
		info, there, err = f.units.PoolByNameIn(ctx, u, named)
	}
	if err != nil {
		return nil, err
	}
	v := &poolView{name: named, there: there}
	if there {
		v.name = info.Name
		if v.present, err = f.units.PresentIn(ctx, u, info.ID); err != nil {
			return nil, err
		}
	}
	seen[key] = v
	return v, nil
}
