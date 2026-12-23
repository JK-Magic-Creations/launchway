package pipelines_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/stationsfix"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
)

// handsOn is a step that hands on a directory, one that needs it, one that needs that one only, and one that needs nothing.
const handsOn = head + "  build: {run: make, outputs: {dist: {type: directory, path: out/dist}}}\n" +
	"  deploy: {run: deploy, needs: build}\n  tell: {run: tell, needs: deploy}\n  other: {run: make other}\n"

const packed = "the bytes of a tar file"

func sumOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func outputResult(h held, name, body string) pipelines.StepResult {
	in := okResult(h)
	in.Outputs = []pipelines.OutputResult{{Name: name, Files: 2, SHA256: sumOf(body)}}
	return in
}

// takeNamed takes the next step, which must be the one named.
func (w *flightWorld) takeNamed(t *testing.T, step string) held {
	t.Helper()
	h := w.take(t)
	if h.work.Step != step {
		t.Fatalf("the step %s was queued, want %s", h.work.Step, step)
	}
	return h
}

// built is a Flight whose build handed its directory on; deploy is held by the Station, and other ended.
func built(t *testing.T, name string) (*bytesWorld, held) {
	t.Helper()
	b := newBytesWorldOf(t, name, handsOn)
	if b.held.work.Step != "build" {
		t.Fatalf("the first step is %s", b.held.work.Step)
	}
	b.store.put(b.held.item, b.held.fence, "output-1", newObject(packed, true))
	b.mustEnd(t, b.held, outputResult(b.held, "dist", packed))
	other := b.takeNamed(t, "other")
	b.mustEnd(t, other, okResult(other))
	return b, b.takeNamed(t, "deploy")
}

// readInput is what a Station gets of an output for the item it holds.
func (b *bytesWorld) readInput(t *testing.T, st stationsfix.Station, item uuid.UUID, fence int64, id uuid.UUID, want api.ByteRange) (string, error) {
	t.Helper()
	var file api.File
	if err := b.asOther(t, st, func(ctx context.Context, u *work.Unit) (err error) {
		file, err = b.flights.OutputFile(ctx, u, item, fence, id)
		return err
	}); err != nil {
		return "", err
	}
	body, _, err := file.Open(t.Context(), want)
	if err != nil {
		return "", err
	}
	defer func() {
		if cerr := body.Close(); cerr != nil {
			t.Error(cerr)
		}
	}()
	raw, err := io.ReadAll(body)
	return string(raw), err
}

// The step that needs another is told of what it handed on, by its place, its size and its digest, and its Station reads it, whole and in parts.
// The steps that do not need it are told nothing of it, also the one that needs it only by way of another.
func TestAStepReadsTheFilesOfTheStepItNeeds(t *testing.T) {
	b, deploy := built(t, "payments")
	if len(deploy.work.Inputs) != 1 {
		t.Fatalf("the inputs of deploy: %+v", deploy.work.Inputs)
	}
	in := deploy.work.Inputs[0]
	want := in
	want.Step, want.Name, want.Type, want.Path, want.Files, want.Bytes, want.SHA256 = "build", "dist", "directory", "out/dist", 2, int64(len(packed)), sumOf(packed)
	if in != want {
		t.Errorf("the input: %+v, want %+v", in, want)
	}
	if got, err := b.readInput(t, b.station, deploy.item, deploy.fence, in.ID, api.ByteRange{}); err != nil || got != packed {
		t.Errorf("the input as read: %q %v", got, err)
	}
	if got, err := b.readInput(t, b.station, deploy.item, deploy.fence, in.ID, api.ByteRange{Set: true, First: 4, Last: 8}); err != nil || got != packed[4:9] {
		t.Errorf("a part of the input: %q %v", got, err)
	}
	b.mustEnd(t, deploy, okResult(deploy))
	if tell := b.takeNamed(t, "tell"); len(tell.work.Inputs) != 0 {
		t.Errorf("a step that needs only deploy is told of %+v", tell.work.Inputs)
	}
	kept := b.entriesOf(pipelines.KindOutputKept)
	if len(kept) != 1 {
		t.Fatalf("%d entries of outputs", len(kept))
	}
	if f := factsIn(t, kept[0]); f["step"] != "build" || f["name"] != "dist" || f["bytes"] != float64(len(packed)) || f["sha256"] != sumOf(packed) {
		t.Errorf("the ledger says of what build handed on: %v", f)
	}
}

// An output is read only by the Station that holds a step that needs it, under the fence it holds it, while the step runs. Everybody else, and
// every other output, is refused.
func TestAnOutputIsReadOnlyForAStepThatNeedsItAndIsHeld(t *testing.T) {
	b, deploy := built(t, "payments")
	id := deploy.work.Inputs[0].ID
	other := b.fix.JoinPool(t, b.pool)
	second := b.planFlight(t, "second", handsOn)
	for range 2 {
		h := b.take(t)
		if h.work.FlightID != second.ID || h.work.Step != "build" {
			continue
		}
		if _, err := b.readInput(t, b.station, h.item, h.fence, id, api.ByteRange{}); !errors.Is(err, pipelines.ErrNoOutput) {
			t.Errorf("a step of another Flight that needs nothing read the output: %v", err)
		}
	}
	if _, err := b.readInput(t, other, deploy.item, deploy.fence, id, api.ByteRange{}); !errors.Is(err, stations.ErrFence) {
		t.Errorf("another Station read the output: %v", err)
	}
	if _, err := b.readInput(t, b.station, deploy.item, deploy.fence+1, id, api.ByteRange{}); !errors.Is(err, stations.ErrFence) {
		t.Errorf("the output was read under another fence: %v", err)
	}
	if _, err := b.readInput(t, b.station, deploy.item, deploy.fence, uuid.New(), api.ByteRange{}); !errors.Is(err, pipelines.ErrNoOutput) {
		t.Errorf("an output that is not there: %v", err)
	}
	b.mustEnd(t, deploy, okResult(deploy))
	if _, err := b.readInput(t, b.station, deploy.item, deploy.fence, id, api.ByteRange{}); err == nil {
		t.Error("the output was read for a step that has ended")
	}
}

// A lease that ran out reads nothing: the step may be another Station's by now.
func TestAnOutputIsNotReadAfterTheLease(t *testing.T) {
	b, deploy := built(t, "payments")
	b.pass(24 * time.Hour)
	if _, err := b.readInput(t, b.station, deploy.item, deploy.fence, deploy.work.Inputs[0].ID, api.ByteRange{}); !errors.Is(err, stations.ErrFence) {
		t.Errorf("the output was read after the lease: %v", err)
	}
}

// A step that ended well and did not hand on what it names has failed, with a sentence on the Flight that names the output; so has one whose
// output passes a limit. The steps that need it do not run.
func TestAStepWithoutTheFilesItHandsOnHasFailed(t *testing.T) {
	for name, tc := range map[string]struct {
		object  *fakeObject
		said    []pipelines.OutputResult
		setting string
		value   string
		code    string
		words   string
	}{
		"the Station names none":      {object: newObject(packed, true), code: pipelines.CodeOutputNotKept, words: `its output "dist" did not reach the server`},
		"nothing was stored":          {said: []pipelines.OutputResult{{Name: "dist", Files: 1, SHA256: sumOf(packed)}}, code: pipelines.CodeOutputNotKept, words: `"dist"`},
		"it was not ended":            {object: newObject(packed, false), said: []pipelines.OutputResult{{Name: "dist", Files: 1, SHA256: sumOf(packed)}}, code: pipelines.CodeOutputNotKept, words: `"dist"`},
		"too many files":              {object: newObject(packed, true), said: []pipelines.OutputResult{{Name: "dist", Files: 3, SHA256: sumOf(packed)}}, setting: pipelines.SettingArtifactMaxFiles, value: "2", code: pipelines.CodeOutputTooLarge, words: "pipelines.artifact_max_files"},
		"past what a Flight may hold": {object: newObject(strings.Repeat("x", 1<<20+1), true), said: []pipelines.OutputResult{{Name: "dist", Files: 1, SHA256: sumOf(packed)}}, setting: pipelines.SettingArtifactMaxFlightBytes, value: "1048576", code: pipelines.CodeOutputTooLarge, words: "pipelines.artifact_max_flight_bytes"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBytesWorldOf(t, "payments", handsOn)
			if tc.setting != "" {
				if err := b.cell.SetModuleSetting(t.Context(), b.a.Organization(), pipelines.Name, tc.setting, tc.value); err != nil {
					t.Fatal(err)
				}
			}
			if tc.object != nil {
				b.store.put(b.held.item, b.held.fence, "output-1", tc.object)
			}
			in := okResult(b.held)
			in.Outputs = tc.said
			b.mustEnd(t, b.held, in)
			steps := b.stepsOf(t, b.flight.ID)
			if steps["build"].Status != flight.StepFailed || steps["build"].Cause != tc.code || steps["deploy"].Status != flight.StepSkipped {
				t.Errorf("build is %s (%s) and deploy %s, want failed (%s) and skipped", steps["build"].Status, steps["build"].Cause, steps["deploy"].Status, tc.code)
			}
			if p := b.flightOf(t, b.flight.ID).Problems; len(p) != 1 || !strings.Contains(p[0].Message, tc.words) || p[0].Suggestion == "" {
				t.Errorf("the Flight says %+v, want words with %q", p, tc.words)
			}
		})
	}
}

// What a Station says of a step whose output is missing or could not be fetched is kept as the cause, with a sentence for the person.
func TestTheCodesOfFilesBetweenStepsAreSaidOnTheFlight(t *testing.T) {
	for code, words := range map[string]string{
		pipelines.CodeOutputMissing:    `wrote no directory at out/dist, which its output "dist" names`,
		pipelines.CodeInputUnavailable: "could not fetch the files of a step it needs",
	} {
		t.Run(code, func(t *testing.T) {
			b := newBytesWorldOf(t, "payments", handsOn)
			b.mustEnd(t, b.held, pipelines.StepResult{Fence: b.held.fence, Outcome: stations.OutcomeFailed, Code: code, Output: "dist"})
			if got := b.stepsOf(t, b.flight.ID)["build"]; got.Cause != code {
				t.Errorf("the cause is %s", got.Cause)
			}
			if p := b.flightOf(t, b.flight.ID).Problems; len(p) != 1 || !strings.Contains(p[0].Message, words) {
				t.Errorf("the Flight says %+v, want %q", p, words)
			}
		})
	}
}

// A repeat of the failed step finds what the step it needs handed on in the first Flight, as its own.
func TestWhatFailedRunsAgainWithTheFilesThatWereKept(t *testing.T) {
	b, deploy := built(t, "payments")
	b.mustEnd(t, deploy, failResult(deploy, pipelines.CodeScriptExit))
	b.mustRerun(t, b.flight.ID, pipelines.RerunSelection{Failed: true})
	again := b.takeNamed(t, "deploy")
	if len(again.work.Inputs) != 1 || again.work.Inputs[0].SHA256 != sumOf(packed) || again.work.Inputs[0].ID == deploy.work.Inputs[0].ID {
		t.Fatalf("the inputs of the repeat: %+v", again.work.Inputs)
	}
	if got, err := b.readInput(t, b.station, again.item, again.fence, again.work.Inputs[0].ID, api.ByteRange{}); err != nil || got != packed {
		t.Errorf("the input of the repeat: %q %v", got, err)
	}
	if _, err := b.readInput(t, b.station, again.item, again.fence, deploy.work.Inputs[0].ID, api.ByteRange{}); !errors.Is(err, pipelines.ErrNoOutput) {
		t.Errorf("the repeat read the output under its id in the first Flight: %v", err)
	}
}

// When the files are gone the repeat is refused before anything runs, and the refusal names the output and the step to add. With that step it runs.
func TestARepeatSaysWhenTheFilesOfAStepAreGone(t *testing.T) {
	b, deploy := built(t, "payments")
	b.mustEnd(t, deploy, failResult(deploy, pipelines.CodeScriptExit))
	clear(b.store.objects)
	_, err := b.rerun(t, b.flight.ID, pipelines.RerunSelection{Failed: true})
	if !refusedWith(err, pipelines.ErrCannotRerun, `the output "dist" of the step "build" is gone, because outputs are kept for 7 days`) {
		t.Fatalf("the repeat: %v", err)
	}
	if _, err = b.planRerun(t, b.flight.ID, pipelines.RerunSelection{Failed: true}); !refusedWith(err, pipelines.ErrCannotRerun, `"dist"`) {
		t.Errorf("the plan of the repeat: %v", err)
	}
	b.mustRerun(t, b.flight.ID, pipelines.RerunSelection{Steps: []string{"build"}})
	b.takeNamed(t, "build")
}

// A Station that does not say that it hands files on is given commands that say so and fail, never the step without its files.
func TestAnOlderStationIsNotGivenAStepWithFilesBetweenSteps(t *testing.T) {
	_, deploy := built(t, "payments")
	for name, w := range map[string]pipelines.StepWork{"the step that needs": deploy.work, "the step that hands on": {Outputs: deploy.work.Outputs, Run: "make", Inputs: deploy.work.Inputs}} {
		if got := w.For([]string{"services", ""}); !strings.Contains(got.Run, "older than the server") || !strings.HasSuffix(got.Run, "exit 1") || len(got.Inputs)+len(got.Outputs)+len(got.Secrets) != 0 {
			t.Errorf("%s, for an older Station: %+v", name, got)
		}
		if got := w.For([]string{"outputs"}); got.Run != w.Run || len(got.Inputs) != 1 {
			t.Errorf("%s, for this Station: %+v", name, got)
		}
	}
	plain := pipelines.StepWork{Run: "make"}
	if got := plain.For(nil); got.Run != "make" {
		t.Errorf("a step without files between steps, for an older Station: %+v", got)
	}
}

// The removal of a pipeline lets go of the object of an output once, as the attempt that wrote it, also when a repeat shows it.
func TestTheRemovalOfAPipelineLetsGoOfItsOutputsOnce(t *testing.T) {
	b, deploy := built(t, "payments")
	b.records.WithBytes(b.store, b.queued)
	b.mustEnd(t, deploy, failResult(deploy, pipelines.CodeScriptExit))
	b.mustRerun(t, b.flight.ID, pipelines.RerunSelection{Failed: true})
	again := b.takeNamed(t, "deploy")
	b.mustEnd(t, again, failResult(again, pipelines.CodeScriptExit))
	wrote := b.stepsOf(t, b.flight.ID)["build"].ID
	p := b.trash(t, "payments")
	b.queued.jobs = nil
	if err := b.purge(t, p, "payments"); err != nil {
		t.Fatal(err)
	}
	b.drain(t, p.ID, 200)
	if len(b.store.released) != 1 || b.store.holders[b.store.released[0]] != wrote {
		t.Errorf("the objects let go of: %v, as %v; want the output once, as %s", b.store.released, b.store.holders, wrote)
	}
}
