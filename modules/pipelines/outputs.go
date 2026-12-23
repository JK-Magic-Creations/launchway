package pipelines

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// The outputs of a step: the files and directories it hands to the steps that need it. The Station that ran the step packs each into one tar
// file and writes it like an artifact, under the fence of its hold; the Station that runs a step that needs it, which may be another one in
// another network, reads it through this module for as long as it holds that step. The two never speak to each other.
//
// What sets an output apart from an artifact: other steps stand on it. So a step that did not hand on what its definition names has failed,
// nobody but those steps reads it, and it is kept for a week and not for as long as people want to look at it.

// KindOutputKept is the entry of an output a step handed on.
const KindOutputKept entry.Kind = "pipelines.output_kept"

// outputDays is how long an output is kept.
const outputDays = 7

// outputSlot is the name of the object a Station writes the output of a place in the step's sorted list of outputs.
func outputSlot(i int) string { return "output-" + strconv.Itoa(i+1) }

// OutputResult is an output a Station says it wrote: its name, how many files it holds and the SHA-256 of the stored tar file.
type OutputResult struct {
	Name   string `json:"name"`
	Files  int    `json:"files"`
	SHA256 string `json:"sha256"`
}

// StepOutput is what a step handed on, as a step that needs it is told of it.
type StepOutput struct {
	ID         uuid.UUID
	Step, Name string
	Type, Path string
	Files      int
	Bytes      int64
	SHA256     string
}

// What a Station names of what it runs, in the header Launchway-Station-Runs, for what was added to a step after the first release.
const (
	runsOutputs   = "outputs"
	runsResources = "resources"
	runsServices  = "services"
	runsSplit     = "split"
)

// For is the work as a Station that runs the named things is given it. One that does not name what the step needs would leave it out without
// a word, as it knows no such field: it is given commands that say so and fail, and nothing of the step's own.
func (w StepWork) For(runs []string) StepWork {
	if w.Refused {
		return w // the Station is given nothing of the step
	}
	var missing []string
	for _, need := range []struct {
		name string
		is   bool
	}{{runsOutputs, len(w.Outputs)+len(w.Inputs) > 0}, {runsServices, len(w.Services) > 0}, {runsResources, w.Resources != nil}, {runsSplit, w.Split != nil}} {
		if need.is && !slices.Contains(runs, need.name) {
			missing = append(missing, need.name)
		}
	}
	if len(missing) == 0 {
		return w
	}
	return StepWork{
		FlightID: w.FlightID, Step: w.Step, Attempt: w.Attempt, RepositoryURL: w.RepositoryURL, Commit: w.Commit, Ref: w.Ref, RefKind: w.RefKind, Event: w.Event,
		Checkout: definition.Checkout{Submodules: definition.SubmodulesOff}, Image: w.Image, TimeoutSeconds: w.TimeoutSeconds,
		Run: "echo 'This Station is older than the server and cannot give the step its " + strings.Join(missing, " and ") + ". Update the Station, then run the Flight again.' >&2\nexit 1",
	}
}

// keptOutput is an output of the attempt that ends, found good.
type keptOutput struct {
	definition.Output
	object uuid.UUID
	files  int
	bytes  int64
	sha256 string
}

// takeOutputs finds what the Station wrote for each output the step's definition names, before the attempt ends. An attempt that succeeded
// without one of them, or with more than the settings allow, has failed: the result it answers says so. One that failed hands on nothing.
func (f *Flights) takeOutputs(ctx context.Context, u *work.Unit, s stepOf, item uuid.UUID, in StepResult) (StepResult, []keptOutput, error) {
	declared := s.step().Outputs
	if in.Idle || in.Outcome != stations.OutcomeSucceeded || len(declared) == 0 || flight.StepStatus(s.attempt.Status).Final() {
		return in, nil, nil
	}
	if f.blobs == nil {
		return failedFor(in, CodeOutputNotKept, declared[0].Name), nil, nil
	}
	written, err := f.blobs.Written(ctx, u, item, in.Fence)
	if err != nil {
		return in, nil, err
	}
	lim, err := f.limitsOf(ctx, u, s)
	if err != nil {
		return in, nil, err
	}
	var kept []keptOutput
	for i, o := range declared {
		k, code, oerr := f.takeOutput(ctx, u, o, objectNamed(written, outputSlot(i)), in.Outputs, lim)
		if oerr != nil {
			return in, nil, oerr
		}
		if code != "" {
			return failedFor(in, code, o.Name), nil, nil
		}
		lim.used += k.bytes
		kept = append(kept, k)
	}
	return in, kept, nil
}

// takeOutput holds one output to what the Station said of it, to what is stored and to the limits. It answers the code the step fails with
// when it is not to be had.
func (f *Flights) takeOutput(ctx context.Context, u *work.Unit, o definition.Output, object uuid.UUID, said []OutputResult, lim artifactLimits) (keptOutput, string, error) {
	i := slices.IndexFunc(said, func(r OutputResult) bool { return r.Name == o.Name })
	if i < 0 || object == uuid.Nil || !shaHex(said[i].SHA256) || said[i].Files < 0 {
		return keptOutput{}, CodeOutputNotKept, nil
	}
	rd, err := f.blobs.Read(ctx, u, object)
	switch {
	case errors.Is(err, blob.ErrNotFound) || module.IsQuarantined(err) || err == nil && !rd.State().Final:
		return keptOutput{}, CodeOutputNotKept, nil
	case err != nil:
		return keptOutput{}, "", err
	}
	size := rd.State().Size
	if int64(said[i].Files) > lim.maxFiles || lim.used+size > lim.budget {
		return keptOutput{}, CodeOutputTooLarge, nil
	}
	return keptOutput{Output: o, object: object, files: said[i].Files, bytes: size, sha256: said[i].SHA256}, "", nil
}

// objectNamed is the id of the object written under a name, or the nil id.
func objectNamed(written []stations.WrittenObject, name string) uuid.UUID {
	for _, w := range written {
		if w.Name == name {
			return w.ID
		}
	}
	return uuid.Nil
}

// failedFor is the result of a step that ended well and that cannot stand, for one of its outputs.
func failedFor(in StepResult, code, output string) StepResult {
	in.Outcome, in.Code, in.Output = stations.OutcomeFailed, code, output
	return in
}

// insertOutputs notes the outputs of the attempt, and records what each was: what a later step worked with can be compared with it.
func insertOutputs(ctx context.Context, u *work.Unit, s stepOf, outs []keptOutput) error {
	for _, o := range outs {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if _, err = pipelinesdb.New(u.Tx()).InsertOutput(ctx, pipelinesdb.InsertOutputParams{
			OrgID: u.Organization(), ID: id, FlightID: s.flight.ID, AttemptID: s.attempt.ID, Name: o.Name, Type: o.Type, Path: o.Path,
			ObjectID: o.object, Files: clampInt32(int64(o.files)), Bytes: o.bytes, Sha256: o.sha256,
		}); err != nil {
			return err
		}
		if err = u.Record(ctx, entry.Entry{Kind: KindOutputKept, Target: flightTarget(s.flight.ID), Facts: map[string]any{
			"flight": s.flight.ID, "step": s.attempt.Step, "attempt": int64(s.attempt.Attempt), "name": o.Name, "files": int64(o.files), "bytes": o.bytes, "sha256": o.sha256,
		}}); err != nil {
			return err
		}
	}
	return nil
}

// inputsOf is what the steps the attempt's step needs handed on in its Flight. A step that was skipped, or failed with leave of the
// definition, handed on nothing.
func inputsOf(ctx context.Context, u *work.Unit, s stepOf) ([]StepOutput, error) {
	needs := s.step().Needs
	if len(needs) == 0 {
		return nil, nil
	}
	rows, err := pipelinesdb.New(u.Tx()).OutputsForSteps(ctx, pipelinesdb.OutputsForStepsParams{OrgID: u.Organization(), FlightID: s.flight.ID, Steps: needs})
	out := make([]StepOutput, 0, len(rows))
	for _, r := range rows {
		out = append(out, StepOutput{ID: r.ID, Step: r.Step, Name: r.Name, Type: r.Type, Path: r.Path, Files: int(r.Files), Bytes: r.Bytes, SHA256: r.Sha256})
	}
	return out, err
}

// ErrNoOutput says there is no such output for the step that asks: its step does not need the one that wrote it, it is of another Flight, or it
// is no longer kept. They are not told apart.
var ErrNoOutput = errors.New("pipelines: no such output for this step")

// OutputFile decides, in the unit, a Station's read of an output for the step it holds under the fence: an output of the same Flight, of the
// latest attempt of a step that this one needs. It gives the tar file, or the part of it that is asked for.
func (f *Flights) OutputFile(ctx context.Context, u *work.Unit, item uuid.UUID, fence int64, id uuid.UUID) (api.File, error) {
	held, err := f.units.HoldsIn(ctx, u, u.Actor().Ref, item, fence)
	if err != nil {
		return api.File{}, err
	}
	if held.Kind != KindStepItem {
		return api.File{}, ErrNotHeld
	}
	s, err := readStep(ctx, u, held.Subject)
	if err != nil {
		return api.File{}, err
	}
	if !s.heldBy(item, u.Actor().Ref) || flight.StepStatus(s.attempt.Status).Final() {
		return api.File{}, ErrNotHeld
	}
	needed, err := inputsOf(ctx, u, s)
	if err != nil {
		return api.File{}, err
	}
	i := slices.IndexFunc(needed, func(o StepOutput) bool { return o.ID == id })
	if i < 0 || f.blobs == nil {
		return api.File{}, ErrNoOutput
	}
	row, err := pipelinesdb.New(u.Tx()).GetOutput(ctx, pipelinesdb.GetOutputParams{OrgID: u.Organization(), ID: id})
	if err != nil {
		return api.File{}, noOutput(err)
	}
	rd, err := f.blobs.Read(ctx, u, row.ObjectID)
	if err != nil {
		return api.File{}, noOutput(err)
	}
	return streamed(rd, needed[i].Name+".tar", ErrNoOutput), nil
}

// noOutput is ErrNoOutput for what is not there, and any other error as it is.
func noOutput(err error) error {
	if tenancy.IsNoRows(err) || errors.Is(err, blob.ErrNotFound) || module.IsQuarantined(err) {
		return ErrNoOutput
	}
	return err
}

// streamed is a stored object as the server streams it, saved under the name and never shown, whole or in the part a Range names. gone is the answer when it was removed meanwhile.
func streamed(rd objectRead, name string, gone error) api.File {
	return api.File{Open: func(ctx context.Context, want api.ByteRange) (io.ReadCloser, api.FileInfo, error) {
		total := rd.State().Size
		start, length, ok := want.Resolve(total)
		if !ok {
			return nil, api.FileInfo{}, api.NotSatisfiable(total)
		}
		body, _, err := rd.Open(ctx, start, length)
		if err != nil {
			if errors.Is(err, blob.ErrNotFound) {
				return nil, api.FileInfo{}, gone
			}
			return nil, api.FileInfo{}, err
		}
		return body, api.FileInfo{Media: "application/octet-stream", Name: name, Total: total, Start: start, Length: length}, nil
	}}
}

// outputsKept refuses to take over an attempt whose outputs are gone: a step that needs them would not find them.
func (f *Flights) outputsKept(ctx context.Context, u *work.Unit, a pipelinesdb.PipelinesStepAttempt) error {
	rows, err := pipelinesdb.New(u.Tx()).OutputsOfAttempt(ctx, pipelinesdb.OutputsOfAttemptParams{OrgID: u.Organization(), AttemptID: a.ID})
	if err != nil {
		return err
	}
	for _, o := range rows {
		_, err = f.blobs.Read(ctx, u, o.ObjectID)
		if errors.Is(err, blob.ErrNotFound) || module.IsQuarantined(err) {
			return refuse(ErrCannotRerun, fmt.Sprintf("the output %q of the step %q is gone, because outputs are kept for %d days: add the step to those to run again", o.Name, a.Step, outputDays))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// takeOverOutputs shows the outputs of an attempt on the one that takes it over, for the steps of the repeat that need them.
func takeOverOutputs(ctx context.Context, u *work.Unit, id, source uuid.UUID) error {
	db := pipelinesdb.New(u.Tx())
	rows, err := db.OutputsOfAttempt(ctx, pipelinesdb.OutputsOfAttemptParams{OrgID: u.Organization(), AttemptID: source})
	if err != nil {
		return err
	}
	for _, o := range rows {
		shown, ierr := uuid.NewV7()
		if ierr != nil {
			return ierr
		}
		if _, err = db.TakeOverOutput(ctx, pipelinesdb.TakeOverOutputParams{OrgID: u.Organization(), ID: shown, AttemptID: id, SourceID: source, Name: o.Name}); err != nil {
			return err
		}
	}
	return nil
}

// outputProblem says on the Flight which output a step failed for, and what to do.
func outputProblem(s stepOf, in StepResult) (definition.Problem, bool) {
	p := definition.Problem{Severity: definition.SeverityError, Code: definition.Code(in.Code), Path: "steps." + s.attempt.Step}
	step := s.attempt.Step
	switch in.Code {
	case CodeOutputMissing:
		o, _ := outputOf(s.step(), in.Output)
		p.Message = fmt.Sprintf("The step %q ended with 0 and wrote no %s at %s, which its output %q names.", step, orWord(o.Type, "file"), orWord(o.Path, "its path"), o.Name)
		p.Suggestion = "write it there, or take the output out of the definition"
	case CodeOutputTooLarge:
		o, _ := outputOf(s.step(), in.Output)
		p.Message = fmt.Sprintf("The output %[1]q of the step %[2]q cannot be handed on: it holds more bytes or files than the Organization allows (%[3]s.%[4]s, %[3]s.%[5]s, %[3]s.%[6]s), more than a Station packs, or more than the storage of the Organization has room for.", o.Name, step, Name, SettingArtifactMaxBytes, SettingArtifactMaxFlightBytes, SettingArtifactMaxFiles)
		p.Suggestion = "hand on less; raising the settings helps only up to what a Station packs, which the page of limits names"
	case CodeOutputUnusable:
		o, _ := outputOf(s.step(), in.Output)
		p.Message = fmt.Sprintf("The output %q of the step %q cannot be handed on: it holds a link that leads out of it, something that is neither a file nor a directory, or a file that could not be read or changed while it was read.", o.Name, step)
		p.Suggestion = "the last line of the step's log names it"
	case CodeOutputNotKept:
		o, _ := outputOf(s.step(), in.Output)
		p.Message = fmt.Sprintf("The step %q ended with 0, and its output %q did not reach the server, so the steps that need it cannot run.", step, o.Name)
		p.Suggestion = "run the step again"
	case CodeInputUnavailable:
		p.Message = fmt.Sprintf("The step %q did not run: its Station could not fetch the files of a step it needs, or they were not what was stored.", step)
		p.Suggestion = "run the failed steps again; when the files are gone, name the step that writes them too"
	default:
		return p, false
	}
	return p, true
}

// outputOf is the output of a step with the name. A name the definition does not know is not repeated: a Station said it.
func outputOf(st definition.Step, name string) (definition.Output, bool) {
	for _, o := range st.Outputs {
		if o.Name == name {
			return o, true
		}
	}
	return definition.Output{Name: "one of its outputs"}, false
}

func orWord(s, word string) string {
	if s == "" {
		return word
	}
	return s
}
