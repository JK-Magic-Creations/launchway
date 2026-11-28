package api

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/store"
)

func (s *Server) pipelineHeadRoutes() []route {
	return []route{
		{"GET /api/v1/pipelines", signedIn, "", s.listPipelineHeads},
		{"GET /api/v1/runs/{id}/log-search", runRead, "", s.searchRunLogs},
	}
}

// PipelineRow is one pipeline (a pipeline file of a Repository) with its newest Flight, which is null for a pipeline that
// has never run.
type PipelineRow struct {
	Project      string             `json:"project"`
	PipelineFile string             `json:"pipeline_file"`
	Latest       *engine.RunSummary `json:"latest"`
}

type pipelinePage struct {
	Pipelines  []PipelineRow `json:"pipelines"`
	NextCursor string        `json:"next_cursor,omitempty"`
}

func encodeCursor(k store.PipelineKey) string {
	b, _ := json.Marshal(k)
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(c string) (*store.PipelineKey, error) {
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return nil, fmt.Errorf("cursor is not one this server gave")
	}
	var k store.PipelineKey
	if err := json.Unmarshal(b, &k); err != nil {
		return nil, fmt.Errorf("cursor is not one this server gave")
	}
	return &k, nil
}

// intersect keeps the names in both lists; nil means "any".
func intersect(a, b []string) []string {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	out := []string{}
	for _, x := range a {
		if slices.Contains(b, x) {
			out = append(out, x)
		}
	}
	return out
}

// GET /api/v1/pipelines: a page of pipelines, each with its newest Flight (status, ref, commit, steps, times, starter), in
// the order of Repository then file. ?project= limits it to a Project's pipelines (its Repositories', and pipelines of other
// Repositories assigned to it in the inventory), ?repository= to one Repository, ?limit= (50, at most 200) and ?cursor=
// page it. Only Repositories the caller may read. A Repository that has never run shows its default pipeline with a null
// Flight; a non-default file that has never run shows only once it has.
func (s *Server) listPipelineHeads(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 200)
	var after *store.PipelineKey
	if c := q.Get("cursor"); c != "" {
		k, err := decodeCursor(c)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		after = k
	}
	only, err := s.visibleProjects(identityFrom(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	scope := only // nil: every Repository
	var pairs []store.PipelineKey
	if unit := q.Get("project"); unit != "" {
		gone := func() { writeErr(w, http.StatusNotFound, fmt.Sprintf("There is no Project called %s.", unit)) }
		if !s.unitExists(unit) {
			gone()
			return
		}
		by, _, _, err := s.squadronData(r)
		if err != nil {
			s.fail(w, err)
			return
		}
		repos := []string{}
		for _, f := range by[unit] {
			repos = append(repos, f.Name)
		}
		if len(repos) == 0 && !s.mayManage(r) && !s.projectOwner(r, unit) {
			gone() // a Project none of whose Repositories the caller reads is, to them, a Project that is not there
			return
		}
		m := s.inventoryManager(r)
		comps, err := m.Store.Components(m.Scope, unit)
		if err != nil {
			s.fail(w, err)
			return
		}
		for _, c := range comps {
			i := strings.LastIndex(c.Ref, "/")
			if c.Kind == store.ComponentPipeline && i > 0 && !slices.Contains(repos, c.Ref[:i]) && (only == nil || slices.Contains(only, c.Ref[:i])) {
				pairs = append(pairs, store.PipelineKey{Project: c.Ref[:i], File: c.Ref[i+1:]})
			}
		}
		scope = intersect(only, repos)
	}
	if repo := q.Get("repository"); repo != "" {
		scope = intersect(scope, []string{repo})
		pairs = nil
	}
	if scope != nil && len(scope) == 0 && len(pairs) == 0 {
		writeJSON(w, http.StatusOK, pipelinePage{Pipelines: []PipelineRow{}})
		return
	}
	heads, err := s.Engine.PipelineHeads(scope, pairs, after, limit+1)
	if err != nil {
		s.fail(w, err)
		return
	}
	more := len(heads) > limit
	heads = heads[:min(len(heads), limit)]
	rows := make([]PipelineRow, 0, len(heads))
	for _, h := range heads {
		rows = append(rows, PipelineRow{Project: h.Project, PipelineFile: h.File, Latest: h.Run})
	}
	// A configured Repository that has never run has no row in the table: show its default pipeline, within this page's range.
	ran, names, err := s.pipelineRepositories()
	if err != nil {
		s.fail(w, err)
		return
	}
	for _, name := range names {
		p := struct{ Name string }{name}
		k := store.PipelineKey{Project: p.Name}
		if slices.Contains(ran, p.Name) || (scope != nil && !slices.Contains(scope, p.Name)) || (after != nil && !after.Less(k)) {
			continue
		}
		if more && len(rows) > 0 && (store.PipelineKey{Project: rows[len(rows)-1].Project, File: rows[len(rows)-1].PipelineFile}).Less(k) {
			continue
		}
		rows = append(rows, PipelineRow{Project: p.Name})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return store.PipelineKey{Project: rows[i].Project, File: rows[i].PipelineFile}.Less(store.PipelineKey{Project: rows[j].Project, File: rows[j].PipelineFile})
	})
	// A page holds at most limit rows, and whenever rows were cut off, or the table has more, it says where the next page starts.
	cut := len(rows) > limit
	if cut {
		rows = rows[:limit]
	}
	out := pipelinePage{Pipelines: rows}
	if (more || cut) && len(rows) > 0 {
		last := rows[len(rows)-1]
		out.NextCursor = encodeCursor(store.PipelineKey{Project: last.Project, File: last.PipelineFile})
	}
	writeJSON(w, http.StatusOK, out)
}

// The bounds of a search through a Flight's logs: matches returned, bytes of line text, time spent and lines read in a step.
const (
	logSearchMatches  = 200
	logSearchBytes    = 256 << 10
	logSearchLine     = 300
	logSearchTime     = 8 * time.Second
	logSearchPerStep  = 2000
	logSearchParallel = 2
)

// LogHit is one line of a step's log that holds the searched text.
type LogHit struct {
	Step    string `json:"step"`
	Attempt int    `json:"attempt"`
	Seq     int    `json:"seq"`
	Text    string `json:"text"`
}

// GET /api/v1/runs/{id}/log-search?q=TEXT[&limit=N]: the lines of every step's newest attempt that contain the text (ignoring
// case), as lines of JSON streamed step by step: one object for each match (step, attempt, seq, text cut at 300 bytes) and,
// last, {"done":true,"truncated":bool,"reason":...}. It stops at 200 matches (or limit), 256 KiB of text, 8 seconds, or 2000
// matching lines in one step, and says which.
func (s *Server) searchRunLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	text := strings.TrimSpace(q.Get("q"))
	if text == "" || len(text) > 200 {
		writeErr(w, http.StatusBadRequest, "q is the text to look for: 1 to 200 bytes")
		return
	}
	max := logSearchMatches
	if n, _ := strconv.Atoi(q.Get("limit")); n > 0 {
		max = min(n, logSearchMatches)
	}
	// At most two searches at a time for one caller: each reads logs.
	who := identityFrom(r).User
	if who == "" {
		who = r.RemoteAddr
	}
	v, _ := logSearchSlots.LoadOrStore(who, make(chan struct{}, logSearchParallel))
	slot := v.(chan struct{})
	select {
	case slot <- struct{}{}:
		defer func() { <-slot }()
	default:
		w.Header().Set("Retry-After", "2")
		writeErr(w, http.StatusTooManyRequests, "two searches of logs are already running for you: wait for one to finish")
		return
	}
	d, err := s.Engine.GetRun(r.PathValue("id"))
	if errors.Is(err, engine.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "There is no such Flight here. One pruned by the history policy may be kept in the archive: archived Flights are listed with include_archived, and their logs open from the archive bundle.")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	flush := func() {
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}
	deadline := time.Now().Add(logSearchTime)
	n, size, reason := 0, 0, ""
steps:
	for _, st := range d.StepList {
		if st.Attempt == 0 {
			continue
		}
		if r.Context().Err() != nil {
			return
		}
		if time.Now().After(deadline) {
			reason = "time"
			break
		}
		lines, att, err := s.Engine.QueryLogs(d.ID, st.ID, engine.LogQuery{Search: text, Limit: min(logSearchPerStep, max-n+1)})
		if err != nil {
			continue
		}
		for _, l := range lines {
			if r.Context().Err() != nil {
				return
			}
			if time.Now().After(deadline) {
				reason = "time"
				break steps
			}
			t := l.Text
			if len(t) > logSearchLine {
				t = strings.ToValidUTF8(t[:logSearchLine], "") + "…"
			}
			if n >= max {
				reason = "matches"
				break steps
			}
			if size+len(t) > logSearchBytes {
				reason = "bytes"
				break steps
			}
			size += len(t)
			n++
			_ = enc.Encode(LogHit{Step: st.ID, Attempt: att, Seq: l.Seq, Text: t})
		}
		if len(lines) >= logSearchPerStep && reason == "" {
			reason = "step"
		}
		flush()
	}
	_ = enc.Encode(map[string]any{"done": true, "truncated": reason != "", "reason": reason, "matches": n})
	flush()
}

// pipelineNames is what each page of the list needs besides the table: which Repositories have run and which are configured.
// Both change rarely, so a request within a few seconds of another reuses the answer.
var pipelineNames struct {
	sync.Mutex
	owner    *Server
	at       time.Time
	ran, all []string
}

func (s *Server) pipelineRepositories() (ran, all []string, err error) {
	n := &pipelineNames
	n.Lock()
	defer n.Unlock()
	if n.owner == s && time.Since(n.at) < 5*time.Second && n.all != nil {
		return n.ran, n.all, nil
	}
	if ran, err = s.Engine.ProjectsWithRuns(); err != nil {
		return nil, nil, err
	}
	all = []string{}
	for _, p := range s.projects() {
		all = append(all, p.Name)
	}
	n.owner, n.at, n.ran, n.all = s, time.Now(), ran, all
	return ran, all, nil
}

// logSearchSlots holds, for each caller, the room for searches in progress.
var logSearchSlots sync.Map
