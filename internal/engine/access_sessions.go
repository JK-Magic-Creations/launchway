package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/jk-magic-creations/launchway/internal/blobstore"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// Interactive sessions in running workloads: a shell (exec), a debug
// container, a port-forward. They ride the inspect channel: a session is an
// inspect request of kind exec, debug or forward that a deploy runner takes
// and keeps for the life of the session. The runner's output reaches the
// viewer as chunks (the same as a followed log); what the person types
// travels the other way as input frames, stored under the request's id with
// ".in" and taken by the runner's long poll. The server never connects into
// a cluster, and the person never connects to the runner: both sides
// connect out to the server.

// Kinds of interactive session.
const (
	InspectExec    = "exec"
	InspectDebug   = "debug"
	InspectForward = "forward"
)

// Limits on sessions.
const (
	// MaxAirfieldSessions bounds the sessions one Airfield has open.
	MaxAirfieldSessions = 12
	// MaxInputBytes bounds one input frame.
	MaxInputBytes = 64 << 10
	// MaxInputFrames bounds the frames one session may be sent.
	MaxInputFrames = 200_000
	// SessionCeiling is the longest a session may be taken for, whatever it asks.
	SessionCeiling = 8 * time.Hour
	// RecordingPrefix is where recordings are kept in the blob store; the
	// artifact pruner never touches it.
	RecordingPrefix = "access-recordings/"
	// MaxRecordingBytes bounds a recording; later output is dropped and says so.
	MaxRecordingBytes = 16 << 20
)

// IsSessionKind says whether an inspect request is an interactive session.
func IsSessionKind(k string) bool {
	return k == InspectExec || k == InspectDebug || k == InspectForward
}

// SessionParams are the limits a session's params carry to the runner:
// the runner enforces them as well as the server.
type SessionParams struct {
	MaxSeconds  int   `json:"max_seconds"`
	IdleSeconds int   `json:"idle_seconds"`
	MaxBytes    int64 `json:"max_bytes,omitempty"`
}

func sessionLife(raw json.RawMessage) time.Duration {
	var p SessionParams
	_ = json.Unmarshal(raw, &p)
	d := time.Duration(p.MaxSeconds) * time.Second
	if d <= 0 || d > SessionCeiling {
		d = time.Hour
	}
	return d + 5*time.Second
}

func (e *Engine) checkSessionLimits(rq InspectRequest, now int64) error {
	if !IsSessionKind(rq.Kind) {
		return nil
	}
	mine, onTarget, err := store.AccessSessionsOpen(accessDB{e.db}, rq.Actor, rq.Target.Target, now-int64(SessionCeiling/time.Millisecond))
	if err != nil {
		return err
	}
	if rq.SessionLimit > 0 && mine >= rq.SessionLimit {
		return fmt.Errorf("%w: you already have %d sessions open; close one first", ErrConflict, mine)
	}
	if onTarget >= MaxAirfieldSessions {
		return fmt.Errorf("%w: this Airfield already has %d sessions open", ErrConflict, onTarget)
	}
	return nil
}

// SessionInfo is an interactive session as the server shows it.
type SessionInfo struct {
	ID         string          `json:"id"`
	Kind       string          `json:"kind"`
	Actor      string          `json:"actor"`
	Project    string          `json:"project"`
	Airfield   string          `json:"airfield"` // the target the runner serves
	RunID      string          `json:"run_id"`
	Deployment string          `json:"deployment"`
	Params     json.RawMessage `json:"params"`
	State      string          `json:"state"`
	Error      string          `json:"error,omitempty"`
	StartedAt  int64           `json:"started_at"` // Unix ms
	EndedAt    int64           `json:"ended_at,omitempty"`
}

func sessionInfo(r store.AccessSessionRow) SessionInfo {
	return SessionInfo{ID: r.ID, Kind: r.Kind, Actor: r.Actor, Project: r.Project, Airfield: r.Target, RunID: r.RunID, Deployment: r.Deployment,
		Params: json.RawMessage(r.Params), State: r.State, Error: r.Error, StartedAt: r.CreatedAt, EndedAt: r.DoneAt}
}

// SessionOf returns one session.
func (e *Engine) SessionOf(id string) (*SessionInfo, error) {
	r, err := store.AccessSessionByID(accessDB{e.db}, id)
	if isNoRows(err) {
		return nil, fmt.Errorf("%w: session %s", ErrNotFound, id)
	}
	if err != nil {
		return nil, err
	}
	s := sessionInfo(r)
	return &s, nil
}

// Sessions lists recent sessions (the inspect rows are kept a day; the
// Logbook keeps the record). actor "" lists everyone's.
func (e *Engine) Sessions(actor string, limit int) ([]SessionInfo, error) {
	rows, err := store.AccessSessionList(accessDB{e.db}, actor, min(max(limit, 1), 200))
	if err != nil {
		return nil, err
	}
	out := []SessionInfo{}
	for _, r := range rows {
		out = append(out, sessionInfo(r))
	}
	return out, nil
}

// PushSessionInput stores a frame a person sent to a session. Only the
// session's own person may; frames to a finished session are refused.
func (e *Engine) PushSessionInput(id, actor, body string) error {
	if len(body) > MaxInputBytes {
		return fmt.Errorf("%w: an input frame is larger than %d bytes", ErrInvalid, MaxInputBytes)
	}
	s, err := e.SessionOf(id)
	if err != nil {
		return err
	}
	if s.Actor != actor {
		return fmt.Errorf("%w: this is another person's session", ErrForbidden)
	}
	if s.State != InspectPending && s.State != InspectTaken {
		return fmt.Errorf("%w: the session has ended", ErrConflict)
	}
	key := id + ".in"
	unlock := e.writeLock()
	defer unlock()
	next, err := store.ChunkNextSeq(accessDB{e.db}, key)
	if err != nil {
		return err
	}
	if next > MaxInputFrames {
		return fmt.Errorf("%w: the session has been sent its limit of input", ErrConflict)
	}
	now := e.now().UnixMilli()
	err = store.ChunkInsert(accessDB{e.db}, key, next, body, now)
	if err == nil {
		store.RequestSeen(accessDB{e.db}, id, now) // someone is there: the runner keeps the session open
		e.notify()
	}
	return err
}

// TakeSessionInput gives a deploy runner the input frames after seq,
// waiting up to wait for one. stop says to end the session.
func (e *Engine) TakeSessionInput(ctx context.Context, targets []string, id string, after int64, wait time.Duration) (frames []InspectChunkRow, stop bool, err error) {
	deadline := time.Now().Add(wait)
	for {
		state, _, err := e.inspectRow(id, targets)
		if err != nil {
			return nil, true, err
		}
		if state != InspectTaken {
			return nil, true, nil
		}
		ch := e.waitChan()
		rows, err := store.ChunksAfter(accessDB{e.db}, id+".in", after, 100)
		if err != nil {
			return nil, false, err
		}
		for _, c := range rows {
			frames = append(frames, InspectChunkRow{Seq: c.Seq, Body: c.Body})
		}
		if len(frames) > 0 {
			return frames, false, nil
		}
		left := time.Until(deadline)
		if left <= 0 {
			return nil, false, nil
		}
		t := time.NewTimer(min(left, 200*time.Millisecond)) // another server's input is found by looking
		select {
		case <-ch:
			t.Stop()
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return nil, false, ctx.Err()
		case <-e.stop:
			t.Stop()
			return nil, true, ErrClosed
		}
	}
}

// RecordingKey is where a session's recording is kept: by the month the
// session started.
func RecordingKey(sessionID string, startedAt int64) string {
	return RecordingPrefix + time.UnixMilli(startedAt).UTC().Format("2006-01") + "/" + sessionID + ".cast"
}

// ClaimSessionEnd says whether this caller is the one to write down a
// session's end: of all servers and watchers that notice it, one wins.
func (e *Engine) ClaimSessionEnd(id string) bool {
	unlock := e.writeLock()
	defer unlock()
	return store.ChunkInsert(accessDB{e.db}, id+".end", 1, "", e.now().UnixMilli()) == nil
}

// SessionChunk is a piece of a session's output with the time it arrived.
type SessionChunk struct {
	At   int64 // Unix ms
	Body string
}

// SessionOutput reads a session's output back, oldest first, for its
// recording.
func (e *Engine) SessionOutput(id string, limit int) ([]SessionChunk, error) {
	rows, err := store.ChunksAfter(accessDB{e.db}, id, 0, limit)
	if err != nil {
		return nil, err
	}
	out := make([]SessionChunk, 0, len(rows))
	for _, c := range rows {
		out = append(out, SessionChunk{At: c.At, Body: c.Body})
	}
	return out, nil
}

// SessionOutputSeq is the sequence number of the latest output chunk.
func (e *Engine) SessionOutputSeq(id string) (int64, error) {
	return store.ChunkLastSeq(accessDB{e.db}, id)
}

// RecordingAvailable says whether this server can keep recordings.
func (e *Engine) RecordingAvailable() bool { return e.arts.Store != nil }

// PutAccessRecording keeps a session's recording in the blob store and
// returns its key. It fails when this server keeps no artifacts.
func (e *Engine) PutAccessRecording(ctx context.Context, sessionID string, startedAt int64, data []byte) (string, error) {
	store, err := e.storeOrErr()
	if err != nil {
		return "", err
	}
	key := RecordingKey(sessionID, startedAt)
	if err := blobstore.ValidateKey(key); err != nil {
		return "", err
	}
	up, err := store.CreateUpload(ctx, key)
	if err != nil {
		return "", err
	}
	etag, err := store.UploadPart(ctx, key, up, 1, data)
	if err != nil {
		_ = store.AbortUpload(ctx, key, up)
		return "", err
	}
	if err := store.CompleteUpload(ctx, key, up, []blobstore.Part{{Number: 1, ETag: etag}}); err != nil {
		return "", err
	}
	return key, nil
}

// OpenAccessRecording reads a recording back. Only keys under
// RecordingPrefix can be read through it.
func (e *Engine) OpenAccessRecording(ctx context.Context, key string) (io.ReadCloser, error) {
	if len(key) <= len(RecordingPrefix) || key[:len(RecordingPrefix)] != RecordingPrefix {
		return nil, fmt.Errorf("%w: not a recording", ErrNotFound)
	}
	store, err := e.storeOrErr()
	if err != nil {
		return nil, err
	}
	return store.Open(ctx, key, 0, -1)
}
