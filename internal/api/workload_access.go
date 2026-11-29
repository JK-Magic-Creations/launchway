package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/deploy/inspect"
	"github.com/jk-magic-creations/launchway/internal/engine"
)

// Access to running workloads: logs, events and describe of the pods of a
// delivery; a port opened in the browser or on a laptop; a shell; a debug
// container. Everything is off until a grant (workload_access in the
// server's configuration) turns it on for an Airfield; on a production
// Airfield forward, shell and debug need a grant that names it. Every
// session is in the Logbook (who, which pod, why, how long) and a shell or
// debug session is recorded unless recording is switched off. The server
// reaches nothing: a deploy runner in the cluster's network takes the
// session over its outbound channel (see engine/access_sessions.go).

// AccessView says what the caller may do with the pods of a delivery.
type AccessView struct {
	View       bool `json:"view"`
	Forward    bool `json:"forward"`
	Shell      bool `json:"shell"`
	Debug      bool `json:"debug"`
	Production bool `json:"production"`
	// ShellReadOnly says a shell the caller may open is watch-only.
	ShellReadOnly bool `json:"shell_read_only,omitempty"`
	// ReasonNeeded says a session on this Airfield asks why.
	ReasonNeeded bool `json:"reason_needed"`
	Record       bool `json:"record"`
	// Why says, for each permission the caller lacks, what they would need.
	Why         map[string]string `json:"why,omitempty"`
	IdleSeconds int               `json:"idle_seconds"`
	MaxSeconds  int               `json:"max_seconds"`
}

func (s *Server) envProtected(name string) bool {
	for _, env := range s.Engine.Environments() {
		if env.Name == name {
			return env.Protected
		}
	}
	return false
}

// canView says whether someone may read the logs, events and description
// of a delivery's pods: an operator of the project on that Airfield (as
// logs always were), or someone a grant gives access.view.
func (s *Server) canView(id *identity, t engine.InspectTarget) (bool, string) {
	ok, why := s.canOperate(id, t)
	if ok {
		return true, ""
	}
	if s.Auth == nil || id == nil || id.User == "" || id.agent != nil || !s.authorize(id, auth.Read, t.Project) {
		return false, why
	}
	d := s.cur().Workload.Allow(id.User, id.Groups, t.Project, t.Target, s.envProtected(t.Environment), auth.AccessView)
	if d.Allowed {
		return true, ""
	}
	return false, why
}

// workloadCan decides forward, shell and debug: sign-in must be on and the
// caller a person (not an agent), an operator of the project on the
// Airfield, and a grant must give the permission there.
func (s *Server) workloadCan(id *identity, t engine.InspectTarget, perm string) auth.WorkloadDecision {
	if s.Auth == nil {
		return auth.WorkloadDecision{Why: "sign-in is off, so nobody can be named in the record: turn sign-in on to open sessions in workloads"}
	}
	if id == nil || id.User == "" || id.agent != nil {
		return auth.WorkloadDecision{Why: "only a signed-in person may open a session in a workload"}
	}
	if ok, why := s.canOperate(id, t); !ok {
		return auth.WorkloadDecision{Why: why}
	}
	return s.cur().Workload.Allow(id.User, id.Groups, t.Project, t.Target, s.envProtected(t.Environment), perm)
}

func (s *Server) accessView(id *identity, t engine.InspectTarget) AccessView {
	prot := s.envProtected(t.Environment)
	lim := s.cur().Workload.LimitsOrDefault()
	v := AccessView{Production: auth.IsProduction(t.Target, prot), ReasonNeeded: auth.IsProduction(t.Target, prot), Record: lim.Record,
		Why: map[string]string{}, IdleSeconds: int(lim.Idle / time.Second), MaxSeconds: int(lim.Max / time.Second)}
	v.View, _ = s.canView(id, t)
	if !v.View {
		_, v.Why[auth.AccessView] = s.canView(id, t)
	}
	for perm, flag := range map[string]*bool{auth.AccessForward: &v.Forward, auth.AccessShell: &v.Shell, auth.AccessDebug: &v.Debug} {
		d := s.workloadCan(id, t, perm)
		*flag = d.Allowed
		if !d.Allowed {
			v.Why[perm] = d.Why
		}
		if perm == auth.AccessShell && d.Allowed {
			v.ShellReadOnly = d.ReadOnly
		}
	}
	return v
}

func (s *Server) accessH(w http.ResponseWriter, r *http.Request) {
	t, err := s.inspectTarget(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.accessView(identityFrom(r), t))
}

// inspectEventsH returns the events of a delivery's pods, merged in time order.
func (s *Server) inspectEventsH(w http.ResponseWriter, r *http.Request) {
	t, ok := s.viewTarget(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	p := inspect.EventsParams{Pod: q.Get("pod"), ReplicaSet: q.Get("replica_set"), Role: q.Get("role"), Job: q.Get("job"), Warnings: q.Get("warnings") == "true"}
	setAudit(r, t.RunID+"/"+t.Deployment+"/"+logTargetName(inspect.LogParams{Pod: p.Pod, ReplicaSet: p.ReplicaSet, Job: p.Job, Role: p.Role}), "read events")
	if ok, why := s.canView(identityFrom(r), t); !ok {
		writeErr(w, http.StatusForbidden, why)
		return
	}
	raw, ok := s.askAnswer(w, r, t, engine.InspectEvents, p)
	if !ok {
		return
	}
	if raw.Events == nil {
		raw.Events = []inspect.PodEvent{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": raw.Events, "notes": raw.Notes})
}

// inspectDescribeH describes one pod: status, containers, events, manifest.
func (s *Server) inspectDescribeH(w http.ResponseWriter, r *http.Request) {
	t, ok := s.viewTarget(w, r)
	if !ok {
		return
	}
	pod := r.URL.Query().Get("pod")
	setAudit(r, t.RunID+"/"+t.Deployment+"/"+pod, "described a pod")
	if pod == "" {
		writeErr(w, http.StatusBadRequest, "say which pod: ?pod=NAME")
		return
	}
	if ok, why := s.canView(identityFrom(r), t); !ok {
		writeErr(w, http.StatusForbidden, why)
		return
	}
	ans, ok := s.askAnswer(w, r, t, engine.InspectDescribe, inspect.DescribeParams{Pod: pod})
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"pod": pod, "text": ans.Text})
}

// askAnswer asks the Station and reads its answer, writing the failure.
func (s *Server) askAnswer(w http.ResponseWriter, r *http.Request, t engine.InspectTarget, kind string, params any) (*inspect.Answer, bool) {
	ctx, cancel := context.WithTimeout(r.Context(), askTimeout+5*time.Second)
	defer cancel()
	raw, err := s.inspectAsk(ctx, t, kind, params, identityFrom(r).User, 0)
	if err != nil {
		s.failInspect(w, err)
		return nil, false
	}
	var ans inspect.Answer
	if err := json.Unmarshal(raw, &ans); err != nil {
		writeErr(w, http.StatusBadGateway, "the launch runner's answer could not be read")
		return nil, false
	}
	return &ans, true
}

// sessionIn is a request to open a session.
type sessionIn struct {
	Kind      string   `json:"kind"` // exec, debug or forward
	Pod       string   `json:"pod"`
	Container string   `json:"container"`
	Command   []string `json:"command"`
	TTY       bool     `json:"tty"`
	Cols      uint16   `json:"cols"`
	Rows      uint16   `json:"rows"`
	ReadOnly  bool     `json:"read_only"`
	Reason    string   `json:"reason"`
	Image     string   `json:"image"` // debug
	Port      int      `json:"port"`  // forward
	Mode      string   `json:"mode"`  // forward: http (the browser) or tcp (a laptop)
}

// SessionOut is what opening a session returns.
type SessionOut struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	ExpiresAt int64  `json:"expires_at"` // Unix ms: the session ends by then
	ReadOnly  bool   `json:"read_only"`
	Recorded  bool   `json:"recorded"`
	// URL, for a forward to the browser, is the short-lived signed address
	// of the pod's port.
	URL string `json:"url,omitempty"`
}

var sessionPerm = map[string]string{engine.InspectExec: auth.AccessShell, engine.InspectDebug: auth.AccessDebug, engine.InspectForward: auth.AccessForward}

func (s *Server) openSessionH(w http.ResponseWriter, r *http.Request) {
	var in sessionIn
	if !decode(w, r, &in) {
		return
	}
	t, err := s.inspectTarget(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	perm, known := sessionPerm[in.Kind]
	setAudit(r, t.RunID+"/"+t.Deployment+"/"+in.Pod, clip("open "+in.Kind+" session", 100))
	if !known {
		writeErr(w, http.StatusBadRequest, "kind must be exec, debug or forward")
		return
	}
	id := identityFrom(r)
	d := s.workloadCan(id, t, perm)
	if !d.Allowed {
		writeErr(w, http.StatusForbidden, d.Why)
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if auth.IsProduction(t.Target, s.envProtected(t.Environment)) && in.Reason == "" {
		writeErr(w, http.StatusBadRequest, "say why: a session on a production environment needs a reason, which is kept in the audit log")
		return
	}
	if in.Pod == "" {
		writeErr(w, http.StatusBadRequest, "say which pod")
		return
	}
	if (d.ReadOnly || in.ReadOnly) && (len(in.Command) > 0 || in.Kind == engine.InspectDebug) {
		writeErr(w, http.StatusBadRequest, "a read-only session runs the default shell only: ask for no command, and not for a debug container")
		return
	}
	if in.Kind == engine.InspectForward && in.Mode != "tcp" && id.session == "" {
		writeErr(w, http.StatusBadRequest, "a pod's port in the browser needs a signed-in browser session, so that the grant can be checked again while it is open")
		return
	}
	lim := s.cur().Workload.LimitsOrDefault()
	record := lim.Record && in.Kind != engine.InspectForward
	if record && !s.Engine.RecordingAvailable() {
		writeErr(w, http.StatusConflict, "recording is on, and this server keeps no blob store to record to: fix the store, or set workload_access.record: false")
		return
	}
	req, max := s.sessionRequest(in, d.ReadOnly, lim)
	raw, _ := json.Marshal(req)
	sid, err := s.Engine.EnqueueInspect(engine.InspectRequest{Target: t, Kind: in.Kind, Params: raw, Actor: id.User, Follow: true, SessionLimit: lim.SessionsPerUser})
	if err != nil {
		s.fail(w, err)
		return
	}
	now := s.Now()
	if id.session != "" {
		s.Engine.SetSessionAuth(sid, id.session)
	} else if id.Via == viaToken && id.tokenID != "" {
		s.Engine.SetSessionAuth(sid, tokenAuth+id.tokenID) // checked again like a browser's sign-in, so a port opened with a token ends with it
	}
	s.record(&engine.AuditEntry{At: now.UnixMilli(), User: id.User, Source: s.clientAddr(r), RequestID: reqID(r), Action: "access.session_start",
		Project: t.Project, Target: t.RunID + "/" + t.Deployment + "/" + in.Pod,
		Detail: clip(startDetail(sid, in, req, t.Target, record), 600), Outcome: "ok"})
	go s.watchSession(sid)
	out := SessionOut{ID: sid, Kind: in.Kind, ExpiresAt: now.Add(max).UnixMilli(), ReadOnly: req.ReadOnly, Recorded: record}
	if in.Kind == engine.InspectForward && req.Mode == "http" {
		u, err := s.forwardURL(r.Context(), sid, now)
		if err != nil {
			s.Engine.CancelInspect(sid, "could not sign the address")
			s.fail(w, err)
			return
		}
		out.URL = u
	}
	writeJSON(w, http.StatusCreated, out)
}

// sessionRequest is what the runner is sent, with the limits the server
// puts on it (the runner holds to them as well).
func (s *Server) sessionRequest(in sessionIn, readOnly bool, lim auth.WorkloadLimits) (inspect.SessionRequest, time.Duration) {
	max := lim.Max
	req := inspect.SessionRequest{Pod: in.Pod, Container: in.Container, Command: in.Command, TTY: in.TTY, Cols: in.Cols, Rows: in.Rows,
		ReadOnly: readOnly || in.ReadOnly, Image: in.Image, Port: in.Port, Mode: in.Mode, IdleSeconds: int(lim.Idle / time.Second)}
	if in.Kind != engine.InspectForward {
		req.MaxBytes = engine.SessionOutputCap // what a shell prints is kept until it ends: bounded
	}
	if in.Kind == engine.InspectForward {
		max = lim.ForwardWindow
		req.MaxBytes = lim.ForwardBytes
		if req.Mode == "" {
			req.Mode = "http"
		}
	}
	req.MaxSeconds = int(max / time.Second)
	return req, max
}

// watchSession writes down a session's end when it comes, whoever ends it.
func (s *Server) watchSession(sid string) {
	stopped := s.stopping()
	lastGrant := time.Now()
	for {
		select {
		case <-stopped:
			return
		case <-time.After(2 * time.Second):
		}
		info, err := s.Engine.SessionOf(sid)
		if err != nil {
			return
		}
		switch info.State {
		case engine.InspectDone, engine.InspectFailed, engine.InspectCanceled:
			s.finishSession(info, "")
			return
		}
		if time.Since(lastGrant) >= forwardRecheck && s.Engine.SessionAuth(sid) != "" {
			// A shell, a debug container or a port ends within a minute of the person losing the grant or the sign-in.
			lastGrant = time.Now()
			if !s.sessionGrantHolds(info) {
				s.finishSession(info, "the person's access ended")
				return
			}
		}
		if s.Now().UnixMilli()-info.StartedAt > int64(engine.SessionCeiling/time.Millisecond)+60_000 {
			s.finishSession(info, "the session outlived its limit")
			return
		}
	}
}

// startDetail is the Logbook's account of what a session was asked to do.
func startDetail(sid string, in sessionIn, req inspect.SessionRequest, airfield string, record bool) string {
	what := fmt.Sprintf("%s on %s", in.Kind, in.Pod)
	if req.Container != "" {
		what += " container " + req.Container
	}
	switch in.Kind {
	case engine.InspectDebug:
		what += " image " + req.Image
	case engine.InspectForward:
		what += fmt.Sprintf(" port %d (%s)", req.Port, req.Mode)
	}
	if len(req.Command) > 0 {
		what += " command " + strings.Join(req.Command, " ")
	}
	return fmt.Sprintf("session %s: %s in environment %s; read-only %t; recorded %t; reason: %s", sid, what, airfield, req.ReadOnly, record, in.Reason)
}

// finishSession ends a session if it has not ended, and writes its end in
// the Logbook once (and its recording): who, what, how long, how much.
func (s *Server) finishSession(info *engine.SessionInfo, why string) {
	switch info.State {
	case engine.InspectPending, engine.InspectTaken:
		s.Engine.CancelInspect(info.ID, nonEmptyStr(why, "the session was closed"))
		if fresh, err := s.Engine.SessionOf(info.ID); err == nil {
			info = fresh
		}
	}
	s.Engine.SessionDone(info.ID) // what was typed is not kept past the end
	if !s.Engine.ClaimSessionEnd(info.ID) {
		return
	}
	var p inspect.SessionRequest
	_ = json.Unmarshal(info.Params, &p)
	var res inspect.SessionEnd
	_ = json.Unmarshal(info.Result, &res)
	end := info.EndedAt
	if end == 0 {
		end = s.Now().UnixMilli()
	}
	detail := fmt.Sprintf("session %s: %s on %s, %ds; %s; bytes in %d, out %d", info.ID, info.Kind, p.Pod, max(end-info.StartedAt, 0)/1000, nonEmptyStr(info.Error, nonEmptyStr(res.Reason, info.State)), res.BytesIn, res.BytesOut)
	if res.ExitCode != nil {
		detail += fmt.Sprintf("; exit code %d", *res.ExitCode)
	}
	outcome := "ok"
	if info.Kind != engine.InspectForward && s.cur().Workload.LimitsOrDefault().Record {
		if key, err := s.recordSession(info); err != nil {
			detail += "; the recording could not be kept: " + err.Error()
			outcome = "failed"
		} else if key != "" {
			detail += "; recording " + key
		}
	}
	s.record(&engine.AuditEntry{At: s.Now().UnixMilli(), User: info.Actor, Source: "runner", Action: "access.session_end", Project: info.Project,
		Target: info.RunID + "/" + info.Deployment + "/" + p.Pod, Detail: clip(detail, 600), Outcome: outcome})
	s.pruneRecordings()
}

var lastRecordingPrune atomic.Int64

var recordingPruners sync.Map // the servers whose recordings are being pruned on a timer

// recordingPruner deletes recordings past their retention on a timer, for
// as long as the server runs.
func (s *Server) recordingPruner() {
	stopped := s.stopping()
	for {
		select {
		case <-stopped:
			return
		case <-time.After(time.Hour):
			s.pruneRecordingsNow()
		}
	}
}

// pruneRecordings deletes recordings past their retention, at most once an hour.
func (s *Server) pruneRecordings() {
	now := s.Now().Unix()
	last := lastRecordingPrune.Load()
	if now-last < 3600 || !lastRecordingPrune.CompareAndSwap(last, now) {
		return
	}
	s.pruneRecordingsNow()
}

func (s *Server) pruneRecordingsNow() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if n, err := s.Engine.PruneRecordings(ctx, s.cur().Workload.LimitsOrDefault().RecordingRetention); err != nil {
		s.Log.Warn("deleting old recordings of sessions", "err", err)
	} else if n > 0 {
		s.Log.Info("deleted old recordings of sessions", "count", n)
	}
}

func nonEmptyStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (s *Server) listSessionsH(w http.ResponseWriter, r *http.Request) {
	id := identityFrom(r)
	actor := id.User
	if s.authorize(id, auth.Administer, "") {
		actor = ""
	}
	list, err := s.Engine.Sessions(actor, 100)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": list})
}

// GrantRow is one grant of workload_access, as an administrator reads it.
type GrantRow struct {
	Group       string   `json:"group,omitempty"`
	User        string   `json:"user,omitempty"`
	Permissions []string `json:"permissions"`
	Airfields   []string `json:"environments"`
	Projects    []string `json:"projects,omitempty"`
	ReadOnly    bool     `json:"read_only,omitempty"`
	// ProductionExact are the environments the grant names without a pattern: the only ones of them a production environment accepts.
	ProductionExact []string `json:"production_exact"`
}

// grantsH lists the grants and limits the server was configured with. They are set in the server's configuration, not here.
func (s *Server) grantsH(w http.ResponseWriter, r *http.Request) {
	rows := []GrantRow{}
	for _, g := range s.cur().Workload.Grants() {
		row := GrantRow{Group: g.Group, User: g.User, Permissions: g.Permissions, Airfields: g.Airfields, Projects: g.Projects, ReadOnly: g.ReadOnly, ProductionExact: []string{}}
		for _, a := range g.Airfields {
			if !auth.IsPattern(a) {
				row.ProductionExact = append(row.ProductionExact, a)
			}
		}
		rows = append(rows, row)
	}
	lim := s.cur().Workload.LimitsOrDefault()
	writeJSON(w, http.StatusOK, GrantsOut{Grants: rows, Limits: LimitsOut{IdleSeconds: int(lim.Idle / time.Second), MaxSeconds: int(lim.Max / time.Second), SessionsPerUser: lim.SessionsPerUser,
		Record: lim.Record, RecordingRetentionDays: int(lim.RecordingRetention / (24 * time.Hour)), ForwardWindowSeconds: int(lim.ForwardWindow / time.Second)}})
}

// GrantsOut is the answer of the grants list.
type GrantsOut struct {
	Grants []GrantRow `json:"grants"`
	Limits LimitsOut  `json:"limits"`
}

// LimitsOut are the limits a session is held to.
type LimitsOut struct {
	IdleSeconds            int  `json:"idle_seconds"`
	MaxSeconds             int  `json:"max_seconds"`
	SessionsPerUser        int  `json:"sessions_per_user"`
	Record                 bool `json:"record"`
	RecordingRetentionDays int  `json:"recording_retention_days"`
	ForwardWindowSeconds   int  `json:"forward_window_seconds"`
}

// workloadRoutes are the routes of access to running workloads.
func (s *Server) workloadRoutes() []route {
	if _, started := recordingPruners.LoadOrStore(s, true); !started {
		go s.recordingPruner() // one timer per server, for as long as it runs
	}
	d := "/api/v1/runs/{id}/deployments/{dep}"
	rs := []route{
		{"GET " + d + "/inspect/events", runRead, "deployment.events", s.inspectEventsH},
		{"GET " + d + "/inspect/describe", runRead, "deployment.describe", s.inspectDescribeH},
		{"GET " + d + "/access", runRead, "", s.accessH},
		{"POST " + d + "/access/sessions", runOperate, "access.session_open", s.openSessionH},
		{"GET /api/v1/access/grants", administer, "", s.grantsH},
		{"GET /api/v1/access/sessions", signedIn, "", s.listSessionsH},
		{"GET /api/v1/access/sessions/{sid}/stream", signedIn, "", s.sessionStreamH},
		{"POST /api/v1/access/sessions/{sid}/input", signedIn, "", s.sessionInputH},
		{"DELETE /api/v1/access/sessions/{sid}", signedIn, "access.session_close", s.sessionCloseH},
		{"GET /api/v1/access/sessions/{sid}/recording", administer, "access.recording_read", s.sessionRecordingH},
		{"POST /api/runner/v1/deploy/access-input", runnerOnly, "", s.deployAccessInput},
	}
	return append(rs, s.forwardRoutes()...)
}

// viewTarget finds the delivery for a read of its pods. A person who could
// not have read it anyway is told so before they are told it is not there.
func (s *Server) viewTarget(w http.ResponseWriter, r *http.Request) (engine.InspectTarget, bool) {
	t, err := s.inspectTarget(r)
	if err == nil {
		return t, true
	}
	id := identityFrom(r)
	if project, perr := s.Engine.RunProject(r.PathValue("id")); perr == nil && s.Auth != nil && id != nil &&
		!s.authorize(id, auth.Operate, project) && !s.cur().Workload.AnyGrant(id.User, id.Groups) {
		writeErr(w, http.StatusForbidden, fmt.Sprintf("you need the operator role on %s, or a grant of access.view, to do this", project))
		return t, false
	}
	s.fail(w, err)
	return t, false
}
