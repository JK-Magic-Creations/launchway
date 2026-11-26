package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/jk-magic-creations/launchway/internal/blobstore"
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
	var mine, onTarget int
	live := `state IN ('pending','taken') AND kind IN ('exec','debug','forward') AND created_at > ?`
	horizon := now - int64(SessionCeiling/time.Millisecond)
	if err := e.db.QueryRow(`SELECT count(*) FROM inspect_requests WHERE actor = ? AND `+live, rq.Actor, horizon).Scan(&mine); err != nil {
		return err
	}
	if err := e.db.QueryRow(`SELECT count(*) FROM inspect_requests WHERE target = ? AND `+live, rq.Target.Target, horizon).Scan(&onTarget); err != nil {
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

// SessionOf returns one session.
func (e *Engine) SessionOf(id string) (*SessionInfo, error) {
	var s SessionInfo
	var params string
	err := e.db.QueryRow(`SELECT id, kind, actor, project, target, run_id, deployment_id, params, state, error, created_at, done_at
		FROM inspect_requests WHERE id = ? AND kind IN ('exec','debug','forward')`, id).
		Scan(&s.ID, &s.Kind, &s.Actor, &s.Project, &s.Airfield, &s.RunID, &s.Deployment, &params, &s.State, &s.Error, &s.StartedAt, &s.EndedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: session %s", ErrNotFound, id)
	}
	s.Params = json.RawMessage(params)
	return &s, err
}

// Sessions lists recent sessions (the inspect rows are kept a day; the
// Logbook keeps the record). actor "" lists everyone's.
func (e *Engine) Sessions(actor string, limit int) ([]SessionInfo, error) {
	q := `SELECT id, kind, actor, project, target, run_id, deployment_id, params, state, error, created_at, done_at
		FROM inspect_requests WHERE kind IN ('exec','debug','forward')`
	var args []any
	if actor != "" {
		q += ` AND actor = ?`
		args = append(args, actor)
	}
	q += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, min(max(limit, 1), 200))
	rows, err := e.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SessionInfo{}
	for rows.Next() {
		var s SessionInfo
		var params string
		if err := rows.Scan(&s.ID, &s.Kind, &s.Actor, &s.Project, &s.Airfield, &s.RunID, &s.Deployment, &params, &s.State, &s.Error, &s.StartedAt, &s.EndedAt); err != nil {
			return nil, err
		}
		s.Params = json.RawMessage(params)
		out = append(out, s)
	}
	return out, rows.Err()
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
	var next int64
	unlock := e.writeLock()
	defer unlock()
	if err := e.db.QueryRow(`SELECT COALESCE(MAX(seq), 0) + 1 FROM inspect_chunks WHERE request_id = ?`, key).Scan(&next); err != nil {
		return err
	}
	if next > MaxInputFrames {
		return fmt.Errorf("%w: the session has been sent its limit of input", ErrConflict)
	}
	_, err = e.db.Exec(`INSERT INTO inspect_chunks(request_id, seq, body, created_at) VALUES(?,?,?,?)`, key, next, body, e.now().UnixMilli())
	if err == nil {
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
		rows, err := e.db.Query(`SELECT seq, body FROM inspect_chunks WHERE request_id = ? AND seq > ? ORDER BY seq LIMIT 100`, id+".in", after)
		if err != nil {
			return nil, false, err
		}
		for rows.Next() {
			var c InspectChunkRow
			if err := rows.Scan(&c.Seq, &c.Body); err != nil {
				_ = rows.Close()
				return nil, false, err
			}
			frames = append(frames, c)
		}
		_ = rows.Close()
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

// PutAccessRecording keeps a session's recording in the blob store and
// returns its key. It fails when this server keeps no artifacts.
func (e *Engine) PutAccessRecording(ctx context.Context, sessionID string, data []byte) (string, error) {
	store, err := e.storeOrErr()
	if err != nil {
		return "", err
	}
	key := RecordingPrefix + e.now().UTC().Format("2006-01") + "/" + sessionID + ".cast"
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
