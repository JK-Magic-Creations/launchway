package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jk-magic-creations/launchway/internal/deploy/inspect"
	"github.com/jk-magic-creations/launchway/internal/engine"
)

// The person's side of a session: output as server-sent events, input as
// posted frames, and the end. Only the person who opened the session may
// use them.

// ownSession finds a session and checks it is the caller's.
func (s *Server) ownSession(w http.ResponseWriter, r *http.Request) (*engine.SessionInfo, bool) {
	info, err := s.Engine.SessionOf(r.PathValue("sid"))
	if err != nil {
		s.fail(w, err)
		return nil, false
	}
	id := identityFrom(r)
	if id == nil || id.User == "" || id.User != info.Actor {
		writeErr(w, http.StatusForbidden, "this is another person's session")
		return nil, false
	}
	return info, true
}

// stillAllowed re-checks, as a session runs, that the person may keep it:
// a grant taken away ends it.
func (s *Server) stillAllowed(r *http.Request, info *engine.SessionInfo) bool {
	if s.Auth == nil {
		return false
	}
	again, err := s.identify(r, false)
	if err != nil || again == nil {
		return false
	}
	t, err := s.Engine.InspectTargetOf(info.RunID, info.Deployment)
	if err != nil {
		return false
	}
	return s.workloadCan(again, t, sessionPerm[info.Kind]).Allowed
}

// sessionStreamH carries a session's output to the person. When the person
// leaves, the session ends.
func (s *Server) sessionStreamH(w http.ResponseWriter, r *http.Request) {
	info, ok := s.ownSession(w, r)
	if !ok {
		return
	}
	setAudit(r, info.RunID+"/"+info.Deployment, "session "+info.ID)
	rc := http.NewResponseController(w)
	ctx, cancel := s.longLived(r)
	defer cancel()
	defer func() { s.finishSession(info, "the person left") }()
	record := info.Kind != engine.InspectForward && s.cur().Workload.LimitsOrDefault().Record
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	fmt.Fprint(w, "retry: 5000\n: connected\n\n")
	_ = rc.Flush()
	var after int64
	poll := time.NewTicker(80 * time.Millisecond)
	defer poll.Stop()
	lastCheck := time.Now()
	for {
		chunks, state, why, _, err := s.Engine.InspectChunks(info.ID, after)
		if err != nil {
			return
		}
		for _, c := range chunks {
			after = c.Seq
			fmt.Fprintf(w, "event: frame\ndata: %s\n\n", c.Body)
		}
		if len(chunks) > 0 {
			_ = rc.Flush()
			if !record {
				s.Engine.TrimSessionOutput(info.ID, after) // nothing records it, so what was shown is not kept
			}
		}
		if len(chunks) == 0 && (state == engine.InspectDone || state == engine.InspectFailed || state == engine.InspectCanceled) {
			end, _ := json.Marshal(map[string]any{"state": state, "error": why})
			fmt.Fprintf(w, "event: end\ndata: %s\n\n", end)
			_ = rc.Flush()
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-poll.C:
		}
		if time.Since(lastCheck) > 15*time.Second {
			lastCheck = time.Now()
			if !s.stillAllowed(r, info) {
				fmt.Fprint(w, "event: end\ndata: {\"state\":\"canceled\",\"error\":\"your access to this was withdrawn\"}\n\n")
				_ = rc.Flush()
				return
			}
			fmt.Fprint(w, ": ping\n\n")
			_ = rc.Flush()
		}
	}
}

// sessionInputH takes what the person typed (or the terminal's new size).
func (s *Server) sessionInputH(w http.ResponseWriter, r *http.Request) {
	info, ok := s.ownSession(w, r)
	if !ok {
		return
	}
	var in inspect.InFrame
	if !decode(w, r, &in) {
		return
	}
	var p inspect.SessionRequest
	_ = json.Unmarshal(info.Params, &p)
	in.Q = nil // an HTTP request comes only through the signed address
	if p.ReadOnly && info.Kind != engine.InspectForward {
		in.I = "" // watching only: what is typed is dropped here as well as on the Station
	}
	b, _ := json.Marshal(in)
	if err := s.Engine.PushSessionInput(info.ID, info.Actor, string(b)); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sessionCloseH ends a session.
func (s *Server) sessionCloseH(w http.ResponseWriter, r *http.Request) {
	info, ok := s.ownSession(w, r)
	if !ok {
		return
	}
	setAudit(r, info.RunID+"/"+info.Deployment, "closed session "+info.ID)
	s.finishSession(info, "the person closed it")
	w.WriteHeader(http.StatusNoContent)
}

// sessionRecordingH returns a session's recording (asciicast v2). Only an
// administrator may; the person's own session is not enough, because what
// a shell showed can be what the Airfield protects. It is found by the
// session's id, so it is there after the session's own record is gone.
func (s *Server) sessionRecordingH(w http.ResponseWriter, r *http.Request) {
	sid := r.PathValue("sid")
	setAudit(r, sid, "read the recording of session "+sid)
	key, err := s.Engine.RecordingOf(sid)
	if err != nil {
		s.fail(w, err)
		return
	}
	rd, err := s.Engine.OpenAccessRecording(r.Context(), key)
	if err != nil {
		if errors.Is(err, engine.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "this recording is no longer kept")
			return
		}
		s.fail(w, err)
		return
	}
	defer rd.Close()
	w.Header().Set("Content-Type", "application/x-asciicast")
	w.Header().Set("Content-Disposition", `attachment; filename="`+sid+`.cast"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.Copy(w, rd)
}

// recordSession writes a finished shell's output as an asciicast and keeps
// it in the blob store. Output only: what was typed is not kept, so a
// password typed with the echo off is not in it.
func (s *Server) recordSession(info *engine.SessionInfo) (string, error) {
	chunks, err := s.Engine.SessionOutput(info.ID, 100_000)
	if err != nil {
		return "", err
	}
	var p inspect.SessionRequest
	_ = json.Unmarshal(info.Params, &p)
	data := buildCast(info, p, chunks)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	key, err := s.Engine.PutAccessRecording(ctx, info.ID, info.StartedAt, data)
	if err != nil {
		return "", err
	}
	return key, s.Engine.KeepRecording(info.ID, key)
}

// buildCast makes the asciicast v2 text of a session's output.
func buildCast(info *engine.SessionInfo, p inspect.SessionRequest, chunks []engine.SessionChunk) []byte {
	w, h := int(p.Cols), int(p.Rows)
	if w == 0 || h == 0 {
		w, h = 80, 24
	}
	head, _ := json.Marshal(map[string]any{"version": 2, "width": w, "height": h, "timestamp": info.StartedAt / 1000,
		"title": info.Kind + " " + p.Pod, "env": map[string]string{"TERM": "xterm-256color"}})
	var b strings.Builder
	b.Write(head)
	b.WriteByte('\n')
	truncated := false
	for _, c := range chunks {
		var f inspect.OutFrame
		if json.Unmarshal([]byte(c.Body), &f) != nil || f.O == "" {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(f.O)
		if err != nil {
			continue
		}
		line, _ := json.Marshal([]any{float64(max(c.At-info.StartedAt, 0)) / 1000, "o", strings.ToValidUTF8(string(raw), "�")})
		if b.Len()+len(line) > engine.MaxRecordingBytes {
			truncated = true
			break
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	if truncated {
		line, _ := json.Marshal([]any{float64(0), "o", "\r\n[the recording was cut: it reached its size limit]\r\n"})
		b.Write(line)
		b.WriteByte('\n')
	}
	if !utf8.ValidString(b.String()) {
		return []byte(strings.ToValidUTF8(b.String(), "�"))
	}
	return []byte(b.String())
}

// deployAccessInput is the Station's long poll for what a person typed.
func (s *Server) deployAccessInput(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Runner      engine.RunnerInfo `json:"runner"`
		ID          string            `json:"id"`
		After       int64             `json:"after"`
		WaitSeconds int               `json:"wait_seconds"`
	}
	if !decode(w, r, &in) {
		return
	}
	targets, ok := s.deployRunner(w, r, &in.Runner)
	if !ok {
		return
	}
	// A runner holds a bounded number of these at once: one that opens more
	// than its sessions need is refused rather than holding the server's connections.
	sem := runnerPollSlot(in.Runner.ID)
	select {
	case sem <- struct{}{}:
		defer func() { <-sem }()
	default:
		writeErr(w, http.StatusTooManyRequests, "this Station already has as many input polls open as it may")
		return
	}
	ctx, cancel := s.longLived(r)
	defer cancel()
	wait := time.Duration(min(max(in.WaitSeconds, 0), 25)) * time.Second
	frames, stop, err := s.Engine.TakeSessionInput(ctx, targets, in.ID, in.After, wait) //nolint:contextcheck // the engine's database calls own their contexts
	if err != nil && ctx.Err() != nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil && !errors.Is(err, engine.ErrNotFound) {
		s.fail(w, err)
		return
	}
	if frames == nil {
		frames = []engine.InspectChunkRow{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"frames": frames, "stop": stop})
}

// maxInputPolls bounds the input long polls one Station holds open (a
// session holds one).
const maxInputPolls = engine.MaxAirfieldSessions * 2

var inputPolls sync.Map // runner id -> chan struct{}

func runnerPollSlot(runner string) chan struct{} {
	v, _ := inputPolls.LoadOrStore(runner, make(chan struct{}, maxInputPolls))
	return v.(chan struct{})
}
