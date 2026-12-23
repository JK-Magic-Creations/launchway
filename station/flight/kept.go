package flight

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
	"github.com/jk-magic-creations/launchway-kernel/station/state"
)

// A step that ended has a result nobody can make again, so the Station writes it to its disk before it sends anything, beside the step's log,
// and removes both once the server took them or said for good that it does not. What the server could not take is sent again beside the claims,
// in the same run or by a Station that starts again, under the fence the item was held under: the server takes it only while that fence is the
// item's. No result, and no checkout, waits for longer than keptFor. What is kept holds no output and no secret: a code, a digest and the names
// of files; the log was masked when it was written.

const (
	keptSuffix = ".result.json"
	logSuffix  = ".log"
	// keptLimit is the largest kept result the Station reads: the names and digests of the files of its artifacts.
	keptLimit = 64 << 20
	// keptFor is how long a step that ended may stay on the disk, with its checkout of a customer's code, for a server that has not
	// answered. By then the server has long given the item up.
	keptFor = 24 * time.Hour
	// leftFor is how long a log that the server did not take, or that no result was kept for, stays for the operator to read.
	leftFor = 7 * 24 * time.Hour
	// logWait is how long after its end a result waits for the log and the artifacts of its step.
	logWait = time.Hour
)

// keptResult is the file of a step that ended.
type keptResult struct {
	Item   uuid.UUID `json:"item"`
	Fence  int64     `json:"fence"`
	Flight string    `json:"flight"`
	Step   string    `json:"step"`
	// EndedAt is when the step ended, and Until when the lease the Station had then ends: past it the server is asked once more, not for longer.
	EndedAt time.Time `json:"ended_at"`
	Until   time.Time `json:"until"`
	// Artifacts are the sets of files the step keeps, and Result what is known so far: with the artifacts that were sent.
	Artifacts []artifactWork `json:"artifacts,omitempty"`
	// Outputs are what the step hands on, and IsHandedOn says that they were sent, or that the step failed for one that could not be.
	Outputs    []outputWork `json:"outputs,omitempty"`
	IsHandedOn bool         `json:"is_handed_on"`
	// HasReports says that the step names test results.
	HasReports bool       `json:"has_reports"`
	Result     stepResult `json:"result"`
	// IsNoted says that the log has the line saying the Station was started again: it is written once, however many tries there are.
	IsNoted bool `json:"is_noted"`
	// IsDone says that the server is not needed any more and only the removal is left, DropsLog that the log goes with it.
	IsDone   bool `json:"is_done"`
	DropsLog bool `json:"drops_log"`
	// IsLogEnded says that the log was sent and ended, or given up.
	IsLogEnded bool `json:"is_log_ended"`
}

// isLogTaken says whether the server has all it takes of the log: it was ended, by this run of the program or the one before, and not given up.
func (k *keptResult) isLogTaken() bool { return k.IsLogEnded && !k.Result.LogUnfinished }

// isExpired says whether a kept result is past keptFor at the time now.
func (k *keptResult) isExpired(now time.Time) bool { return now.Sub(k.EndedAt) >= keptFor }

// waitsAt are what decides whether something of the step that failed to be sent is left for the next try, by the clock (nil: no time passed
// since the step ended): only for trouble, an output for as long as the result is kept, the log and the artifacts for logWait, so that the
// result itself is not held back by them.
func (k *keptResult) waitsAt(c clock.Clock) (waits, waitsForLog func(error) bool) {
	within := func(limit time.Duration) func(error) bool {
		return func(err error) bool {
			return isTrouble(err) && (c == nil || c.Now().Sub(k.EndedAt) < limit)
		}
	}
	return within(keptFor), within(logWait)
}

// at stamps the result with now and with when the lease the Station has ends.
func (k *keptResult) at(w agent.Work) *keptResult {
	if w.Clock != nil && k.EndedAt.IsZero() {
		k.EndedAt = w.Clock.Now()
	}
	k.Until = k.EndedAt
	if w.Lease != nil {
		k.Until = k.EndedAt.Add(w.Lease())
	}
	return k
}

// isKept says whether a result of the item is kept. A disk that cannot say keeps one, so that nothing of it is removed.
func (h *StepHandler) isKept(item uuid.UUID) bool {
	_, err := os.Stat(h.keptPath(item))
	return !errors.Is(err, os.ErrNotExist)
}

func (h *StepHandler) keptPath(item uuid.UUID) string {
	return filepath.Join(h.logDir, item.String()+keptSuffix)
}

func (h *StepHandler) logPath(item uuid.UUID) string {
	return filepath.Join(h.logDir, item.String()+logSuffix)
}

// keep writes the result to the disk, whole or not at all. A disk that does not take it costs the step nothing but this safety.
func (h *StepHandler) keep(k *keptResult) {
	raw, err := json.Marshal(k)
	if err == nil {
		err = state.WriteFile(h.logDir, k.Item.String()+keptSuffix, raw)
	}
	if err != nil {
		h.logger().Warn("the result of a step that ended could not be kept on this Station's disk; it is lost if the Station stops before the server takes it",
			"item", k.Item.String(), "error", err)
	}
}

// forgetUnreadable removes a kept result that cannot be read and, when its name is an item's, that item's checkout: nothing will ever send
// them. Nothing says whether the server has the log, so it stays for leftFor.
func (h *StepHandler) forgetUnreadable(name string) error {
	item, err := uuid.Parse(strings.TrimSuffix(filepath.Base(name), keptSuffix))
	if err != nil || item.String()+keptSuffix != filepath.Base(name) {
		return removeFile(name) // no item's result, whatever its name reads as
	}
	return h.forget(item, false)
}

// isRefusedForGood says whether the server answered that it does not take this, now or later: the run is gone, the item is another's
// or the Station is no longer one of the server's. A clock that is wrong and an Organization that is suspended are mended, and are no such
// answer.
func isRefusedForGood(err error) bool {
	var answered *client.Error
	return errors.As(err, &answered) && !client.MayTryAgain(err) && !errors.Is(err, client.ErrClock) && !errors.Is(err, client.ErrSuspended)
}

// isRefused is isRefusedForGood of a result. A conflict is also what a change the server could not finish beside others is answered with, so
// it is final only when the lease cannot be renewed either.
func isRefused(ctx context.Context, w agent.Work, item uuid.UUID, fence int64, err error) bool {
	if !isRefusedForGood(err) {
		return false
	}
	if !errors.Is(err, client.ErrConflict) || w.Renew == nil {
		return true
	}
	renewed := w.Renew(ctx, item, fence)
	return errors.Is(renewed, client.ErrConflict) || errors.Is(renewed, client.ErrNotFound) || errors.Is(renewed, client.ErrRefused)
}

// forget removes what was kept of an item: its workspace, its log when the server has all it takes of it, and last its result. While one of
// the first two cannot be removed the result stays, marked as done, so that the removal is tried again and nothing is sent again.
func (h *StepHandler) forget(item uuid.UUID, isLogTaken bool) error {
	if k, err := readKept(h.logDir, item.String()+keptSuffix); err == nil && !k.IsDone {
		k.IsDone, k.DropsLog = true, isLogTaken
		h.keep(k)
	}
	var errs []error
	if err := os.RemoveAll(filepath.Join(h.Workspaces, item.String())); err != nil {
		errs = append(errs, nameless(err)) // the step chose the names in it
	}
	if isLogTaken {
		errs = append(errs, removeFile(h.logPath(item)))
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	return removeFile(h.keptPath(item))
}

func removeFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Kept is what waits on this Station's disk for the server to take it: the results of steps that ended, but not those of a step that runs
// here now, whose report is its own. It makes the handler a Deliverer.
func (h *StepHandler) Kept() ([]agent.KeptItem, error) {
	names, err := h.keptNames()
	if err != nil {
		return nil, fmt.Errorf("flight: the kept results could not be listed: %w", err)
	}
	kept := make([]agent.KeptItem, 0, len(names))
	var unread []error
	for _, name := range names {
		k, rerr := readKept(h.logDir, filepath.Base(name))
		switch {
		case errors.Is(rerr, os.ErrNotExist): // it was removed meanwhile
		case rerr != nil && !errors.Is(rerr, errBroken):
			unread = append(unread, fmt.Errorf("flight: a kept result could not be read: %w", rerr))
		case rerr != nil || k.IsDone:
			kept = append(kept, agent.KeptItem{}) // it is only to be removed, and is named so that Deliver is called
		default:
			kept = append(kept, agent.KeptItem{Item: k.Item, Fence: k.Fence})
		}
	}
	return kept, errors.Join(unread...)
}

// keptNames are the files of the kept results, without those of the steps that run here.
func (h *StepHandler) keptNames() ([]string, error) {
	entries, err := os.ReadDir(h.logDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), keptSuffix) && !h.isLive(strings.TrimSuffix(e.Name(), keptSuffix)) {
			names = append(names, filepath.Join(h.logDir, e.Name()))
		}
	}
	return names, err
}

// Deliver sends the results that wait, each once. It makes the handler a Deliverer. A result the server takes no more, or has not taken for
// keptFor, is said in the Station's log and removed; one the server could not take now stays for the next call. An error is the end of ctx.
func (h *StepHandler) Deliver(ctx context.Context, w agent.Work) error {
	names, err := h.keptNames()
	if err != nil {
		return err
	}
	for _, name := range names {
		h.deliverFile(ctx, w, name)
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	h.sweepLeft(w)
	return nil
}

// deliverFile sends the result of one file, unless a step of its item runs here, which waits meanwhile.
func (h *StepHandler) deliverFile(ctx context.Context, w agent.Work, name string) {
	sent, ok := h.sending(strings.TrimSuffix(filepath.Base(name), keptSuffix))
	if !ok {
		return
	}
	defer sent()
	k, err := readKept(h.logDir, filepath.Base(name))
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil && !errors.Is(err, errBroken) {
		h.logger().Warn("a kept result could not be read now; it stays and is tried again", "file", filepath.Base(name), "error", err)
		return
	}
	if err != nil {
		h.logger().Warn("a kept result could not be read; the step it is of is lost", "file", filepath.Base(name), "error", errors.Join(err, h.forgetUnreadable(name)))
		return
	}
	if k.IsDone {
		if err = h.forget(k.Item, k.DropsLog); err != nil {
			h.logger().Warn("what was kept of a step could not be removed", "item", k.Item.String(), "error", err)
		}
		return
	}
	if k.EndedAt.IsZero() {
		h.ageByFile(name, k)
	}
	h.deliver(ctx, w, k)
}

// errBroken says that a file was read and is no kept result, or is another item's: nothing will ever send it. Any other error of readKept is
// one of the disk or of the moment.
var errBroken = errors.New("the file is no kept result")

func readKept(dir, name string) (_ *keptResult, err error) {
	f, err := os.DirFS(dir).Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	raw, err := io.ReadAll(io.LimitReader(f, keptLimit))
	if err != nil {
		return nil, err
	}
	var k keptResult
	if err = json.Unmarshal(raw, &k); err != nil {
		return nil, fmt.Errorf("%w: %w", errBroken, err)
	}
	if k.Item.String()+keptSuffix != name {
		return nil, fmt.Errorf("%w: it is not named after its item", errBroken)
	}
	return &k, nil
}

// ageByFile gives a kept result that says no time it ended the time its file was written, and keeps that time in the file, which is
// written again while the result is sent. A file whose time cannot be read is as old as can be.
func (h *StepHandler) ageByFile(name string, k *keptResult) {
	if info, err := os.Stat(name); err == nil {
		k.EndedAt = info.ModTime()
		h.keep(k)
	}
}

// deliver sends one kept result: what is left of its log, its artifacts, then the result.
func (h *StepHandler) deliver(ctx context.Context, w agent.Work, k *keptResult) {
	log := h.logger().With("item", k.Item.String(), "flight", k.Flight, "step", k.Step)
	c, err := callerOf(h.Caller, w)
	if err != nil {
		log.Warn("a kept result cannot be sent", "error", err)
		return
	}
	w.Item, w.Fence, k.Result.Fence = k.Item, k.Fence, k.Fence
	left := k.Until.Sub(w.Clock.Now())
	w.Lease = func() time.Duration { return left }
	// The Station's own clock gives nothing up before the server was asked: a result that is past keptFor is sent once all the same.
	gaveUp := func() bool { return k.isExpired(w.Clock.Now()) }
	// While it is not, what the server could not take now waits for the next try, with nothing marked as done or as lost.
	waits, waitsForLog := k.waitsAt(w.Clock)
	stream := &running{}
	if obj := h.objectsFor(w); obj != nil {
		stream.logStream = newLogStream(obj, limited(w, h.SendLimit), h.logPath(k.Item), h.LogMax, h.logger())
	}
	if !k.IsLogEnded && stream.logStream != nil && h.takeUpLog(ctx, stream.logStream, k, waitsForLog, log) {
		return
	}
	// The step's secrets are not on the disk, so nothing can be hidden in what is written now: an error goes without the names in it, and the test
	// results, which hold what the tests printed, are not read.
	if h.handOn(ctx, w, stream, k, nameless, waits) || h.sendRest(ctx, w, stream, k, nameless, waitsForLog) {
		log.Warn("the server could not take what a step left: it stays on this Station's disk and is tried again", "ended_at", k.EndedAt)
		return
	}
	if ctx.Err() != nil {
		return // the program stops: what was not sent is sent at the next start
	}
	if k.HasReports && k.Result.Tests == nil && !k.Result.Idle {
		k.Result.Tests = &testsResult{Problems: []reportProblem{{Text: "The test results were not read: the Station was started again after the step had ended."}}}
	}
	h.sendKeptResult(ctx, w, c, k, gaveUp, log)
}

// takeUpLog goes on with the log of a kept result from where the server has it, and says whether the result waits for the next try.
func (h *StepHandler) takeUpLog(ctx context.Context, stream *logStream, k *keptResult, waits func(error) bool, log *slog.Logger) bool {
	note := ""
	if !k.IsNoted {
		note = fmt.Sprintf("The Station was started again after the step ended at %s; the result was kept and sent then.", hour(k.EndedAt))
	}
	err := stream.resume(ctx, note)
	if err != nil {
		log.Warn("the log of a kept result was not taken up", "error", err)
		if ctx.Err() != nil || waits(err) {
			return true
		}
		h.giveUpLog(k, nameless(err))
		return false
	}
	if !k.IsNoted {
		k.IsNoted = true
		h.keep(k)
	}
	return false
}

// giveUpLog marks the log of a step as not sent, so that its result says so, and writes why at the end of the log that stays on the disk.
func (h *StepHandler) giveUpLog(k *keptResult, why error) {
	k.Result.LogUnfinished, k.IsLogEnded = true, true
	h.keep(k)
	if err := addNote(h.logPath(k.Item), "the server does not keep this log: it could not be sent", why); err != nil && !errors.Is(err, os.ErrNotExist) {
		h.logger().Warn("the log of the step does not say why it was not sent", "item", k.Item.String(), "error", err)
	}
}

// sendKeptResult sends the result itself and removes what was kept once the server holds it, says for good that it takes none, or has
// not taken it for keptFor.
func (h *StepHandler) sendKeptResult(ctx context.Context, w agent.Work, c Caller, k *keptResult, gaveUp func() bool, log *slog.Logger) {
	// A server that cannot be reached, or answers that it is in trouble, is asked for the send limit or as long as the lease lasts; then the
	// result waits for the next call.
	err := reportStep(ctx, c, limited(w, h.SendLimit), k.Result)
	switch {
	case ctx.Err() != nil && err != nil:
		return // the program stops: it is sent at the next start
	case err != nil && !gaveUp() && !isRefused(ctx, w, k.Item, k.Fence, err):
		log.Warn("the server could not take the result of a step: it stays on this Station's disk and is tried again", "ended_at", k.EndedAt, "code", k.Result.Code, "error", err)
		return
	case err != nil:
		log.Warn("the server does not take the kept result of a step: the Station no longer holds it", "ended_at", k.EndedAt, "code", k.Result.Code, "error", err)
	default:
		log.Info("the kept result of a step was sent", "ended_at", k.EndedAt, "code", k.Result.Code)
	}
	if err = h.forget(k.Item, k.isLogTaken()); err != nil {
		log.Warn("what was kept of a step could not be removed", "error", err)
	}
}

// isTrouble says whether err is the server's, or the way's to it, at this moment, which a later try may not meet: it is not a final
// answer, and not a fault of this machine's files.
func isTrouble(err error) bool {
	var answered *client.Error
	if errors.As(err, &answered) {
		return client.MayTryAgain(err) || errors.Is(err, client.ErrSuspended)
	}
	var wire *net.OpError
	var asked *url.Error
	var away *client.Unreached // something on the way answered in the server's place
	return errors.Is(err, context.DeadlineExceeded) || errors.As(err, &wire) || errors.As(err, &asked) || errors.As(err, &away)
}

// sendRest ends the log and sends the artifacts that were not sent yet, and keeps after each step of it what was done. A failure of either is the
// loss of that log or that artifact, said in the Station's log, and never the step's outcome. hide makes an error fit to be written. A
// failure that waits says is left as not done, and it answers true.
func (h *StepHandler) sendRest(ctx context.Context, w agent.Work, stream *running, k *keptResult, hide func(error) error, waits func(error) bool) bool {
	if stream.logStream == nil {
		return false
	}
	stream.abandon(ctx)
	log := h.logger()
	if !k.IsLogEnded {
		if err := stream.finish(ctx); err != nil {
			if ctx.Err() != nil {
				return false
			}
			if waits(err) {
				log.Warn("the log of the step was not sent", "error", err)
				return true
			}
			log.Warn("the log of the step was not kept", "error", err)
			h.giveUpLog(k, hide(err))
		}
		if stream.refused != "" {
			k.Result.LogUnfinished, k.Result.LogRefused = true, stream.refused
			h.noteRefused(k)
		}
		k.Result.LogUnfinished = k.Result.LogUnfinished || stream.lost
		k.IsLogEnded = true
		h.keep(k)
	}
	if len(k.Artifacts) == 0 || stream.lost {
		return false
	}
	workspace := filepath.Join(h.Workspaces, k.Item.String())
	for i, a := range k.Artifacts {
		if slices.ContainsFunc(k.Result.Artifacts, func(r artifactResult) bool { return r.Name == a.Name }) {
			continue
		}
		m, err := packAndSend(ctx, stream.obj, limited(w, h.SendLimit), workspace, h.logDir, i, a, h.packLimits())
		if err != nil {
			log.Warn("an artifact of the step was not kept", "artifact", a.Name, "error", hide(err))
			if waits(err) {
				return true
			}
			continue
		}
		k.Result.Artifacts = append(k.Result.Artifacts, artifactResult{Name: a.Name, Manifest: m})
		h.keep(k)
	}
	return false
}

// sweepLeft removes the logs and the unfinished files that stayed for longer than leftFor. It leaves the log of a step that runs here; no file of a
// step that runs is there.
func (h *StepHandler) sweepLeft(w agent.Work) {
	entries, err := os.ReadDir(h.logDir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			h.logger().Warn("the directory of the logs could not be read", "error", err)
		}
		return
	}
	for _, e := range entries {
		info, ierr := e.Info()
		if ierr != nil || !info.Mode().IsRegular() || w.Clock.Now().Sub(info.ModTime()) < leftFor {
			continue
		}
		if name := e.Name(); strings.HasSuffix(name, logSuffix) && !h.isLive(strings.TrimSuffix(name, logSuffix)) || strings.Contains(name, keptSuffix+".tmp-") || strings.HasPrefix(name, "artifact-") {
			if rerr := removeFile(filepath.Join(h.logDir, name)); rerr != nil {
				h.logger().Warn("an old log could not be removed", "file", name, "error", rerr)
			}
		}
	}
}

func hour(t time.Time) string { return t.UTC().Format("15:04:05 UTC") }
