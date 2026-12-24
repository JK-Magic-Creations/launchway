package flight

import (
	"errors"

	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// A server that answers a part of a log with a refusal of the values (client.ErrRejected) takes no more of that log: the storage of the
// Organization is used up, the log is larger than the Organization allows, or it has as many parts as an object may have. The same part would be
// refused again, and the parts after it have no place without it, so each of these is final for the log. Only a part that was damaged on the way
// is sent again, once. What the server did not take stays in the Station's file, and the result says why, in one of these words.
const (
	refusedQuota    = "quota"
	refusedSize     = "size"
	refusedParts    = "parts"
	refusedChecksum = "checksum"
	refusedOther    = "other"
)

// refusalOf is the word for a refusal of a part, by the code of the server's problem. A server from before the codes were made has one for all.
func refusalOf(err error) string {
	var answered *client.Error
	if !errors.As(err, &answered) {
		return refusedOther
	}
	switch answered.Code {
	case client.CodeStorageFull:
		return refusedQuota
	case client.CodeObjectTooLarge:
		return refusedSize
	case client.CodeObjectTooManyParts:
		return refusedParts
	case client.CodeDigestMismatch:
		return refusedChecksum
	}
	return refusedOther
}

// refusalText says a refusal to the Station's operator.
func refusalText(refused string) string {
	switch refused {
	case refusedQuota:
		return "the storage of the Organization is used up"
	case refusedSize:
		return "the log is larger than the Organization allows (pipelines.log_max_bytes)"
	case refusedParts:
		return "the log has the most parts an object may have"
	case refusedChecksum:
		return "a part of it did not arrive as it was sent, twice"
	}
	return "the server refused it"
}

// refuse ends the stream for a server that takes no more of the log. What was sent is not ended: the server would show it as the whole log.
func (l *logStream) refuse(err error) {
	l.stopped, l.refused = true, refusalOf(err)
	l.log.Warn("the server takes no more of the log of this step; all of it stays on this Station", "because", refusalText(l.refused), "file", l.path, "error", err)
}

// noteRefused writes at the end of the file of a log why the server does not have all of it.
func (h *StepHandler) noteRefused(k *keptResult) {
	why := errors.New(refusalText(k.Result.LogRefused))
	if err := addNote(h.logPath(k.Item), "the server took no more of this log", why); err != nil {
		h.logger().Warn("the log of the step does not say why the server took no more of it", "item", k.Item.String(), "error", err)
	}
}
