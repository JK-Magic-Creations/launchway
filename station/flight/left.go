package flight

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

// A log the server did not take is in no result that is kept, so nothing sends it again and nothing but the sweep removes it. The sweep runs when
// a step ends and when what is kept was sent. While an Organization has no room for its logs every step leaves one, so their age alone would not
// keep them from filling the disk, which ends the steps that run: together they hold no more than leftMax.

// leftLog is a log that stays for the operator, by the name of its item.
type leftLog struct {
	item string
	at   time.Time
	size int64
}

// sweepLeft removes the logs and the unfinished files that stayed for longer than leftFor, and then the oldest logs until the rest hold no more
// than leftMax. The log of a step that runs here and the log of a result that is kept stay, and are not counted.
func (h *StepHandler) sweepLeft(w agent.Work) {
	entries, err := os.ReadDir(h.logDir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			h.logger().Warn("the directory of the logs could not be read", "error", err)
		}
		return
	}
	var logs []leftLog
	for _, e := range entries {
		info, ierr := e.Info()
		if ierr != nil || !info.Mode().IsRegular() {
			continue
		}
		isOld := w.Clock != nil && w.Clock.Now().Sub(info.ModTime()) >= leftFor
		item, isLog := strings.CutSuffix(e.Name(), logSuffix)
		switch {
		case isOld:
			h.dropOld(e.Name())
		case isLog && !h.isLive(item) && !h.isKeptAs(item):
			logs = append(logs, leftLog{item: item, at: info.ModTime(), size: info.Size()})
		}
	}
	h.boundLeft(logs)
}

// dropOld removes a file that stayed for longer than leftFor, if it is one the sweep removes.
func (h *StepHandler) dropOld(name string) {
	if item, isLog := strings.CutSuffix(name, logSuffix); isLog {
		h.dropLeft(item)
		return
	}
	if !isUnfinished(name) {
		return
	}
	if err := removeFile(filepath.Join(h.logDir, name)); err != nil {
		h.logger().Warn("an old file could not be removed", "file", name, "error", err)
	}
}

// boundLeft removes the oldest of the logs until the rest hold no more than leftMax.
func (h *StepHandler) boundLeft(logs []leftLog) {
	var total int64
	for _, l := range logs {
		total += l.size
	}
	slices.SortFunc(logs, func(a, b leftLog) int { return a.at.Compare(b.at) })
	for _, l := range logs {
		if total <= leftMax {
			return
		}
		if h.dropLeft(l.item) {
			total -= l.size
			h.logger().Warn("a log the server did not take was removed before its time: the logs of this kind held too much of this Station's disk",
				"item", l.item, "last_written", l.at, "bytes", l.size, "most_bytes", int64(leftMax))
		}
	}
}

// isUnfinished says whether a file was being written when an earlier run of the program was killed: a result, or an artifact.
func isUnfinished(name string) bool {
	return strings.Contains(name, keptSuffix+".tmp-") || strings.HasPrefix(name, "artifact-")
}

// dropLeft removes the log of an item, and says whether it did. The item is marked as sent meanwhile, so that no step of it begins and
// writes to the file; one that runs or whose result is kept has its log left.
func (h *StepHandler) dropLeft(item string) bool {
	done, ok := h.sending(item)
	if !ok {
		return false
	}
	defer done()
	if h.isKeptAs(item) {
		return false
	}
	err := os.Remove(filepath.Join(h.logDir, item+logSuffix))
	if err != nil && !errors.Is(err, fs.ErrNotExist) { // another step that ended may have removed it
		h.logger().Warn("a log the server did not take could not be removed", "item", item, "error", err)
	}
	return err == nil
}
