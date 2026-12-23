package flight

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// Objects is the part of the Station's client that writes the objects of an item it holds: a log that grows in parts and an object that is
// sent whole. *client.Client is one. A handler given none keeps the log in the Station's own file only.
type Objects interface {
	AppendObject(ctx context.Context, item uuid.UUID, name string, fence, offset int64, data []byte) (int64, error)
	StartObject(ctx context.Context, item uuid.UUID, name string, fence, size int64) (partSize int64, parts int, err error)
	UploadObjectPart(ctx context.Context, item uuid.UUID, name string, fence int64, n int, data []byte) error
	CommitObject(ctx context.Context, item uuid.UUID, name string, fence, size int64, sha256hex string) (int64, error)
}

// ObjectsOf says which Objects an item's writes go to. The default is the client the agent hands the item in its Work.
type ObjectsOf func(w agent.Work) Objects

// The bounds of what a Station sends of a step's log.
const (
	// logName is the name of the object the module declares for a step's log.
	logName = "log"
	// LogChunk is the most bytes in one part of a log: a part is sent as soon as there are so many, or at the next beat.
	LogChunk = 1 << 20
	// DefaultLogMax is the most of a log a Station sends unless it is told otherwise: the module's default setting. The server holds its own
	// bound, the Organization's setting, and refuses a part past it.
	DefaultLogMax = 100 << 20
	// logBeat is how often the log of a running step is looked at for new bytes to send.
	logBeat = 2 * time.Second
)

// sendLimit is how long one call that sends a step's log, an artifact or its result is tried again while the server does not take it. Past it
// the step ends, and what could not be sent is kept with its result and sent later. A step that outlives a longer outage waits
// for as long as its lease.
const sendLimit = 5 * time.Minute

// limited gives each call made through the retry a limit of its own: a part of a log or an artifact, not the whole of an upload.
func limited(w agent.Work, limit time.Duration) agent.Work {
	retry := w.Retry
	if retry == nil {
		return w
	}
	if limit <= 0 {
		limit = sendLimit
	}
	if w.Lease != nil {
		limit = max(limit, w.Lease())
	}
	w.Retry = func(ctx context.Context, what string, call func(context.Context) error) error {
		ctx, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		return retry(ctx, what, call)
	}
	return w
}

// logMarker is the last line of a log that passed its limit: what follows it was not kept, and the step went on.
const logMarker = "\n[the rest of the log was not kept: it passed the limit of this Organization]\n"

// logStream sends the masked log file of a step to the server while the step runs. The file is the spool: the step's output reaches it only
// through the masker, so nothing that leaves the Station was not masked, and a part the server did not take is read from the file again
// at the same place, which the server keeps once however often it is sent. It never fails the step: a log that cannot be sent is the
// log's loss, said in the Station's own log.
type logStream struct {
	obj   Objects
	item  uuid.UUID
	fence int64
	path  string
	limit int64
	retry func(ctx context.Context, what string, call func(context.Context) error) error
	log   *slog.Logger
	// clock times the outages the log tells of; nil for a Work with none.
	clock clock.Clock

	mu        sync.Mutex
	sent      int64
	sum       hash.Hash
	stopped   bool
	truncated bool
	// lost says the hold of the item was lost (or the server refused the Station): nothing of the log is ended, since nothing of it is read.
	lost bool
	// refused is why the server takes no more of the log, a word of refusalOf, empty while it does: what it holds is not ended either.
	refused string
	// unsure is how long the part was whose sending ended without an answer: the server may hold it. It is sent again as it was, not with what
	// the step wrote since, because the server knows a part it holds by its place and its length.
	unsure int
	// awayFrom is since when the server takes nothing, zero while it does, and gaps are the outages that ended and that the log does not tell yet.
	awayFrom time.Time
	gaps     []gap
}

// gap is a time in which the server took nothing of the log.
type gap struct{ from, to time.Time }

func newLogStream(obj Objects, w agent.Work, path string, limit int64, log *slog.Logger) *logStream {
	if limit <= 0 {
		limit = DefaultLogMax
	}
	return &logStream{obj: obj, item: w.Item, fence: w.Fence, path: path, limit: limit, retry: w.Retry, log: log, clock: w.Clock, sum: sha256.New()}
}

// run sends what the step has written at every beat, until ctx ends.
func (l *logStream) run(ctx context.Context, pacer wait.Pacer) {
	if err := wait.EveryOn(ctx, pacer, logBeat, func(ctx context.Context) {
		if err := l.pump(ctx, false); err != nil && ctx.Err() == nil {
			l.log.Warn("the log of the step was not sent this time; it is tried again", "error", err)
		}
	}); err != nil && !errors.Is(err, context.Canceled) {
		l.log.Warn("the log of the step is no longer sent while it runs", "error", err)
	}
}

// pump sends the bytes of the file past what was sent, a part at a time, until it has none. With final it sends what is left however the
// server answers the first time, through the item's retry, and notes the marker when the limit cut the log.
func (l *logStream) pump(ctx context.Context, final bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopped {
		return nil
	}
	f, err := os.Open(l.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil // the step has not made its log yet
	}
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); cerr != nil {
			l.log.Warn("the log file did not close", "error", cerr)
		}
	}()
	buf := make([]byte, LogChunk)
	for {
		room := l.limit - l.sent
		if room <= int64(len(logMarker)) {
			return l.truncate(ctx, final)
		}
		size := min(int64(len(buf)), room-int64(len(logMarker)))
		if l.unsure > 0 {
			size = int64(l.unsure)
		}
		n, rerr := f.ReadAt(buf[:size], l.sent)
		if n > 0 {
			if err = l.send(ctx, buf[:n], final); err != nil || l.stopped {
				return err // a part that is refused for good is not read and sent again
			}
		}
		if errors.Is(rerr, io.EOF) || (rerr == nil && n == 0) {
			return nil
		}
		if rerr != nil {
			return rerr
		}
	}
}

// truncate ends the log at its limit: if the step wrote more, one line says so, and nothing more is sent.
func (l *logStream) truncate(ctx context.Context, final bool) error {
	info, err := os.Stat(l.path)
	if err != nil {
		return err
	}
	if info.Size() <= l.sent {
		l.stopped = true
		return nil
	}
	if err = l.send(ctx, []byte(logMarker), final); err != nil || l.stopped {
		return err
	}
	l.stopped, l.truncated = true, true
	return nil
}

// send sends one part at the next offset. A refusal that is final (the fence is lost, the server will take no more of the log) stops the
// stream: what was sent stays, and no byte goes after it.
func (l *logStream) send(ctx context.Context, part []byte, final bool) error {
	call := func(ctx context.Context) error {
		_, err := l.obj.AppendObject(ctx, l.item, logName, l.fence, l.sent, part)
		l.noteAnswer(err)
		return err
	}
	try := func() error {
		if final {
			return retriedBy(ctx, l.retry, "the end of the log to reach the server", call)
		}
		return call(ctx)
	}
	err := try()
	if errors.Is(err, client.ErrRejected) && refusalOf(err) == refusedChecksum {
		err = try() // it was damaged on the way: the bytes are here, and are sent once more
	}
	switch {
	case err == nil:
		l.sent, l.unsure = l.sent+int64(len(part)), 0
		l.sum.Write(part)
		return nil
	case errors.Is(err, client.ErrConflict), errors.Is(err, client.ErrNotFound), errors.Is(err, client.ErrRefused):
		l.stopped, l.lost = true, true
		l.log.Warn("the server takes no more of the log of this step: the Station no longer holds it", "error", err)
		return nil
	case errors.Is(err, client.ErrRejected):
		l.refuse(err)
		return nil
	}
	l.unsure = len(part)
	return err
}

// finish sends what is left of the log once the step has ended and its file is closed, and ends the object, so the result that follows may
// name it. A log the server took no more of is not ended. The file is not touched: it is removed once the server has all of it, and
// otherwise stays for leftFor (forget and sweepLeft). An error is the log's, never the step's.
func (l *logStream) finish(ctx context.Context) error {
	if err := l.pump(ctx, true); err != nil {
		return err
	}
	if err := l.tellGaps(); err != nil {
		l.log.Warn("the log of the step does not say that the server was away", "error", err)
	}
	if err := l.pump(ctx, true); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.lost || l.refused != "" {
		return nil
	}
	if l.sent == 0 {
		return nil // nothing was sent, so there is no object to end: the step made no log, or an empty one
	}
	commit := func(ctx context.Context) error {
		_, err := l.obj.CommitObject(ctx, l.item, logName, l.fence, l.sent, hex.EncodeToString(l.sum.Sum(nil)))
		return err
	}
	err := retriedBy(ctx, l.retry, "the end of the log to be kept", commit)
	if errors.Is(err, client.ErrRejected) {
		l.refuse(err)
		return nil
	}
	return err
}

// noteAnswer notes when the server stopped taking parts and when it took one again. A final answer is neither.
func (l *logStream) noteAnswer(err error) {
	switch {
	case l.clock == nil:
	case err == nil && !l.awayFrom.IsZero():
		l.gaps, l.awayFrom = append(l.gaps, gap{l.awayFrom, l.clock.Now()}), time.Time{}
	case err != nil && l.awayFrom.IsZero() && !isFinal(err):
		l.awayFrom = l.clock.Now()
	}
}

// isFinal says whether the server answered, and would answer the same again.
func isFinal(err error) bool {
	for _, e := range []error{client.ErrConflict, client.ErrNotFound, client.ErrRefused, client.ErrSuspended, client.ErrRejected} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// tellGaps writes a line for each outage at the end of the log, whose step has ended.
func (l *logStream) tellGaps() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopped || len(l.gaps) == 0 {
		return nil // a log that was cut did lose lines, and takes no more
	}
	var lines []string
	for _, g := range l.gaps {
		lines = append(lines, fmt.Sprintf("The server could not be reached from %s to %s; nothing of this log was lost.", hour(g.from), hour(g.to)))
	}
	l.gaps = nil
	return addLines(l.path, lines...)
}

// addLines adds whole lines at the end of a log file no step writes any more.
func addLines(path string, lines ...string) (err error) {
	dir, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	f, err := dir.OpenFile(filepath.Base(path), os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	size, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	text := strings.Join(lines, "\n") + "\n"
	last := []byte{'\n'}
	if size > 0 {
		if _, err = f.ReadAt(last, size-1); err != nil {
			return err
		}
	}
	if last[0] != '\n' {
		text = "\n" + text // the step did not end its last line
	}
	_, err = f.WriteString(text)
	return err
}

// resume takes up the log an earlier run of the program was sending: it asks the server how much it has, and goes on from there with note as the
// last line, or with no line when note is empty. A log the server has whole is only
// ended.
func (l *logStream) resume(ctx context.Context, note string) error {
	info, err := os.Stat(l.path)
	if errors.Is(err, os.ErrNotExist) || (err == nil && info.Size() == 0) {
		return nil
	}
	if err != nil {
		return err
	}
	have := int64(0)
	ask := func(ctx context.Context) (aerr error) {
		have, aerr = l.obj.AppendObject(ctx, l.item, logName, l.fence, 0, nil) // a part of nothing is answered with what is there
		return aerr
	}
	switch err = retriedBy(ctx, l.retry, "the server to say how much of the log it has", ask); {
	case errors.Is(err, client.ErrConflict):
		have = info.Size() // it was ended already, or the item is lost: the end of the log says which
		l.stopped = true
	case errors.Is(err, client.ErrRejected):
		l.refuse(err)
		return nil
	case err != nil:
		return err
	}
	return errors.Join(l.takeUp(min(have, l.limit)), l.noteStart(note))
}

func (l *logStream) noteStart(note string) error {
	if l.stopped || note == "" {
		return nil
	}
	return addLines(l.path, note)
}

// takeUp counts the first have bytes of the log as sent.
func (l *logStream) takeUp(have int64) (err error) {
	f, err := os.Open(l.path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	most := l.limit - int64(len(logMarker))
	if _, err = io.CopyN(l.sum, f, min(have, most)); err != nil {
		return err
	}
	if l.sent = have; have > most { // the log was cut, and the server has the line that says so
		l.sum.Write([]byte(logMarker))
		l.sent, l.stopped, l.truncated = l.limit, true, true
	}
	return nil
}

// retriedBy makes a call through a retry, or once when there is none.
func retriedBy(ctx context.Context, retry func(context.Context, string, func(context.Context) error) error, what string, call func(context.Context) error) error {
	if retry == nil {
		return call(ctx)
	}
	return retry(ctx, what, call)
}
