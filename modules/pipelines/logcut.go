package pipelines

import (
	"context"
	"io"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// logEnd says how the log of an attempt ended when its Station did not end it: isCut that the server ends it as far as it was received, and
// cause why it took no more of it, nil for a Station that was lost.
type logEnd struct {
	isCut bool
	cause *string
}

// checkLog checks why the server took no more of the log: one of the words of refusedBecause, of a log that is unfinished.
func (r StepResult) checkLog() error {
	if r.LogRefused != "" && (!r.LogUnfinished || refusedBecause(r.LogRefused) == "") {
		return refuse(ErrInvalid, "log_refused is quota, size, parts, checksum or other, of a log that is unfinished")
	}
	return nil
}

// endOf is the end of the log of a step whose Station reported it.
func endOf(in StepResult) logEnd {
	if in.LogRefused == "" {
		return logEnd{}
	}
	return logEnd{isCut: true, cause: &in.LogRefused}
}

// refusedBecause says in words why the server took no more of a log, by the word the Station reports it with, and is empty for any other word.
func refusedBecause(refused string) string {
	switch refused {
	case "quota":
		return "the storage of the Organization is used up"
	case "size":
		return "it is larger than the Organization allows (the setting pipelines.log_max_bytes)"
	case "parts":
		return "it has as many parts as an object may have"
	case "checksum":
		return "a part of it did not arrive as it was sent, twice"
	case "other":
		return "the server refused a part of it"
	}
	return ""
}

// lostNote is the end of a log that the server ended because its Station was lost. It begins a line of its own: the line before may be cut.
const lostNote = "\n[the Station was lost here: the log may be incomplete, and the line before this one may be cut]\n"

// cutNoteOf is the end of the log of an attempt that the server ended: why the rest is missing.
func cutNoteOf(a pipelinesdb.PipelinesStepAttempt) string {
	if a.LogCutCause == nil {
		return lostNote
	}
	return "\n[the rest of the log was not kept: " + refusedBecause(*a.LogCutCause) + "; the Station that ran the step has all of it in its work directory, for up to seven days]\n"
}

// cutLog is a log that the server ended: what was received, and then the note.
type cutLog struct {
	objectRead
	note string
}

func (c cutLog) State() blob.Growing { return c.withNote(c.objectRead.State()) }

func (c cutLog) Wait(ctx context.Context, after int64) (blob.Growing, error) {
	g, err := c.objectRead.Wait(ctx, after)
	return c.withNote(g), err
}

func (c cutLog) withNote(g blob.Growing) blob.Growing {
	g.Size, g.Final = g.Size+int64(len(c.note)), true
	return g
}

func (c cutLog) Open(ctx context.Context, offset, length int64) (io.ReadCloser, blob.Growing, error) {
	held, all := c.objectRead.State().Size, c.State()
	if length < 0 {
		length = all.Size - offset
	}
	end := min(offset+length, all.Size)
	note := strings.NewReader(c.note[max(offset-held, 0):max(end-held, 0)])
	if offset >= held {
		return io.NopCloser(note), all, nil
	}
	body, _, err := c.objectRead.Open(ctx, offset, min(length, held-offset))
	if err != nil {
		return nil, blob.Growing{}, err
	}
	return struct {
		io.Reader
		io.Closer
	}{io.MultiReader(body, note), body}, all, nil
}
