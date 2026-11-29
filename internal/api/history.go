package api

// Run history over HTTP: searching runs, the archive of pruned runs, kept runs, searching logs across runs, the policy
// that says how long runs and audit entries are kept, and the audit trail's export and check (docs/guide/history.md).

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/store"
	"time"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/engine"
)

func (s *Server) historyRoutes() []route {
	return []route{
		{"GET /api/v1/archive", readAny, "", s.searchArchive},
		{"GET /api/v1/archive/{id}", readAny, "", s.getArchivedRun},
		{"GET /api/v1/archive/{id}/logs", readAny, "", s.archivedLogs},
		{"GET /api/v1/archive/{id}/bundle", readAny, "", s.archivedBundle},
		{"PUT /api/v1/runs/{id}/keep", runOperate, "run.keep", s.keepRun},
		{"GET /api/v1/log-search", readAny, "", s.searchLogs},
		{"GET /api/v1/history/preview", administer, "", s.previewHistory},
		{"GET /api/v1/history/policy", administer, "", s.getHistoryPolicy},
		{"PUT /api/v1/history/policy", administer, "history.policy.set", s.setHistoryPolicy},
		{"GET /api/v1/audit/export", administer, "", s.exportAudit},
		{"GET /api/v1/audit/verify", administer, "", s.verifyAudit},
	}
}

// parseWhen reads a time given as Unix milliseconds, an RFC 3339 time or a date (YYYY-MM-DD, UTC).
func parseHistoryTime(name, v string) (int64, error) {
	if v == "" {
		return 0, nil
	}
	if n, err := strconv.ParseInt(v, 10, 64); err == nil && n >= 0 {
		return n, nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, v); err == nil {
			return t.UnixMilli(), nil
		}
	}
	return 0, fmt.Errorf("%s is Unix milliseconds, an RFC 3339 time or a date such as 2026-11-01", name)
}

// runQuery is what the run list and the archive search both read from the query string.
type runQuery struct {
	f   engine.RunFilter
	arc engine.ArchiveFilter
}

func readRunQuery(q url.Values) (runQuery, error) {
	var rq runQuery
	limit, _ := strconv.Atoi(q.Get("limit"))
	from, err := parseHistoryTime("from", q.Get("from"))
	if err != nil {
		return rq, err
	}
	to, err := parseHistoryTime("to", q.Get("to"))
	if err != nil {
		return rq, err
	}
	if to > 0 && len(q.Get("to")) == 10 && !strings.ContainsAny(q.Get("to"), "T:") {
		to += 24 * 3600 * 1000 // a date as the end of the range names the whole day
	}
	rq.f = engine.RunFilter{Project: q.Get("project"), Status: q.Get("status"), Branch: q.Get("branch"), Lane: q.Get("lane"),
		Actor: q.Get("actor"), Tag: q.Get("tag"), PipelineFile: q.Get("pipeline_file"), Commit: q.Get("commit"), From: from, To: to, Limit: limit}
	rq.arc = engine.ArchiveFilter{Project: q.Get("project"), Status: q.Get("status"), Branch: q.Get("branch"), Tag: q.Get("tag"),
		PipelineFile: q.Get("pipeline_file"), Actor: q.Get("actor"), Commit: q.Get("commit"), From: from, To: to, Limit: limit}
	if v := q.Get("before"); v != "" {
		// The next page: after the run "<created_at>.<id>", as the last run of the previous page gives them.
		at, id, ok := strings.Cut(v, ".")
		ms, err := strconv.ParseInt(at, 10, 64)
		if !ok || err != nil || id == "" {
			return rq, errors.New("before is <created_at>.<id> of the last run of the previous page")
		}
		rq.f.Before = &engine.RunCursor{CreatedAt: ms, ID: id}
		rq.arc.BeforeAt, rq.arc.BeforeID = ms, id
	}
	return rq, nil
}

func (s *Server) listRuns(w http.ResponseWriter, r *http.Request) {
	f, ok := s.viewFilterPipeline(w, r, true)
	if !ok {
		return
	}
	rq, err := readRunQuery(r.URL.Query())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	// A Repository named by project= is the filter's, which has already checked it may be read.
	rq.f.OnlyProjects = f.Repos
	if f.Mine {
		rq.f.Cond, rq.f.CondArgs = store.WhereMadeBy("actor", "author", f.User, f.Names)
	}
	if f.Context.Pipeline != "" {
		rq.f.PipelineFile = f.Context.Pipeline
	}
	if f.None() {
		writeJSON(w, http.StatusOK, []*engine.RunSummary{})
		return
	}
	runs, err := s.Engine.ListRuns(rq.f)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, runs)
}

func (s *Server) searchArchive(w http.ResponseWriter, r *http.Request) {
	only, err := s.visibleProjects(identityFrom(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	rq, err := readRunQuery(r.URL.Query())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	rq.arc.OnlyProjects = only
	rows, err := s.Engine.SearchArchive(r.Context(), rq.arc)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

// archivedEntry finds the archived run in the path, and says no unless the caller may read its Flight.
func (s *Server) archivedEntry(w http.ResponseWriter, r *http.Request) (engine.ArchiveRow, bool) {
	row, err := s.Engine.ArchiveEntry(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return row, false
	}
	if !s.authorize(identityFrom(r), auth.Read, row.Project) {
		writeErr(w, http.StatusNotFound, "no archived run "+row.RunID)
		return row, false
	}
	return row, true
}

// archiveSlots bounds how many archived runs are being read at once: each read is a request for a part of a bundle
// held in memory.
var archiveSlots = make(chan struct{}, 4)

// readSlot takes a place to read an archive, or answers that there is none.
func readSlot(w http.ResponseWriter) (release func(), ok bool) {
	select {
	case archiveSlots <- struct{}{}:
		return func() { <-archiveSlots }, true
	default:
		w.Header().Set("Retry-After", "2")
		writeErr(w, http.StatusTooManyRequests, "several archived runs are being read; try again in a moment")
		return nil, false
	}
}

// mayReadLogbook says whether the caller reads the whole audit trail (an administrator), so sees the entries about an
// archived run and not only their place in the chain.
func (s *Server) mayReadLogbook(r *http.Request) bool {
	return s.authorize(identityFrom(r), auth.Administer, "")
}

func (s *Server) getArchivedRun(w http.ResponseWriter, r *http.Request) {
	row, ok := s.archivedEntry(w, r)
	if !ok {
		return
	}
	release, ok := readSlot(w)
	if !ok {
		return
	}
	defer release()
	v, err := s.Engine.OpenArchivedRun(r.Context(), row.RunID, s.mayReadLogbook(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) archivedLogs(w http.ResponseWriter, r *http.Request) {
	row, ok := s.archivedEntry(w, r)
	if !ok {
		return
	}
	release, ok := readSlot(w)
	if !ok {
		return
	}
	defer release()
	q := r.URL.Query()
	step := q.Get("step")
	if step == "" {
		writeErr(w, http.StatusBadRequest, "say which step: ?step=")
		return
	}
	attempt, _ := strconv.Atoi(q.Get("attempt"))
	after, _ := strconv.Atoi(q.Get("after"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if len(q.Get("q")) > 200 {
		writeErr(w, http.StatusBadRequest, "the search text is longer than 200 bytes")
		return
	}
	lines, att, err := s.Engine.ArchivedLogs(r.Context(), row.RunID, step, attempt, after, limit, q.Get("q"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"attempt": att, "lines": lines})
}

// archivedBundle streams the bundle: the NDJSON lines, or with ?raw=1 the compressed object as stored.
func (s *Server) archivedBundle(w http.ResponseWriter, r *http.Request) {
	row, ok := s.archivedEntry(w, r)
	if !ok {
		return
	}
	release, ok := readSlot(w)
	if !ok {
		return
	}
	defer release()
	raw := r.URL.Query().Get("raw") == "1"
	started := false
	err := s.Engine.CopyBundle(r.Context(), row.RunID, raw, s.mayReadLogbook(r), func(row engine.ArchiveRow) (io.Writer, error) {
		started = true
		if raw {
			w.Header().Set("Content-Type", "application/gzip")
			w.Header().Set("Content-Disposition", `attachment; filename="`+row.RunID+`.ndjson.gz"`)
		} else {
			w.Header().Set("Content-Type", "application/x-ndjson")
		}
		w.Header().Set("X-Bundle-Digest", "sha256:"+row.BundleDigest)
		return w, nil
	})
	if err != nil && !started {
		s.fail(w, err)
	}
}

func (s *Server) keepRun(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kept *bool `json:"kept"`
	}
	if !decode(w, r, &in) {
		return
	}
	kept := in.Kept == nil || *in.Kept
	setAudit(r, r.PathValue("id"), fmt.Sprintf("kept=%v", kept))
	if err := s.Engine.KeepRun(r.Context(), r.PathValue("id"), kept); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run_id": r.PathValue("id"), "kept": kept})
}

// searchLogs streams the matching lines of the logs of recent runs as NDJSON, then a last line with the totals.
func (s *Server) searchLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	only, err := s.visibleProjects(identityFrom(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	atoi := func(k string) int { n, _ := strconv.Atoi(q.Get(k)); return n }
	ls := engine.LogSearch{Query: q.Get("q"), Project: q.Get("project"), Branch: q.Get("branch"), Window: time.Duration(atoi("days")) * 24 * time.Hour,
		MaxRuns: atoi("max_runs"), MaxMatches: atoi("max_matches"), OnlyProjects: only}
	ctx, cancel := s.longLived(r)
	defer cancel()
	enc := json.NewEncoder(w)
	flusher, _ := w.(http.Flusher)
	started := false
	begin := func() {
		if !started {
			started = true
			w.Header().Set("Content-Type", "application/x-ndjson")
		}
	}
	res, err := s.Engine.SearchLogs(ctx, ls, func(h engine.LogHit) error {
		begin()
		if err := enc.Encode(map[string]any{"hit": h}); err != nil {
			return err
		}
		if flusher != nil {
			flusher.Flush()
		}
		return nil
	})
	if err != nil && !started {
		s.fail(w, err)
		return
	}
	begin()
	if err != nil {
		_ = enc.Encode(map[string]any{"error": err.Error()})
		return
	}
	_ = enc.Encode(map[string]any{"done": res})
}

func (s *Server) getHistoryPolicy(w http.ResponseWriter, r *http.Request) {
	p, err := s.Engine.HistoryPolicy(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) setHistoryPolicy(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Project   string  `json:"project"`
		RunDays   *int    `json:"run_days"`
		Archive   *string `json:"archive"`
		AuditDays *int    `json:"audit_days"`
		Pruning   *bool   `json:"pruning"`
	}
	if !decode(w, r, &in) {
		return
	}
	setAudit(r, in.Project, historyChangeText(in.RunDays, in.Archive, in.AuditDays, in.Pruning))
	p, err := s.Engine.SetHistoryPolicy(r.Context(), engine.HistoryChange{Project: in.Project, RunDays: in.RunDays, Archive: in.Archive,
		AuditDays: in.AuditDays, Pruning: in.Pruning}, identityFrom(r).User)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func historyChangeText(runDays *int, archive *string, auditDays *int, pruning *bool) string {
	var parts []string
	if runDays != nil {
		parts = append(parts, "run_days="+strconv.Itoa(*runDays))
	}
	if archive != nil {
		parts = append(parts, "archive="+*archive)
	}
	if auditDays != nil {
		parts = append(parts, "audit_days="+strconv.Itoa(*auditDays))
	}
	if pruning != nil {
		parts = append(parts, "pruning="+strconv.FormatBool(*pruning))
	}
	return strings.Join(parts, " ")
}

// previewHistory says what pruning would remove now, and removes nothing.
func (s *Server) previewHistory(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.longLived(r)
	defer cancel()
	p, err := s.Engine.PreviewHistory(ctx)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// exportAudit streams the audit entries of a date range as NDJSON, oldest first, each with its place in the chain.
func (s *Server) exportAudit(w http.ResponseWriter, r *http.Request) {
	from, err := parseHistoryTime("from", r.URL.Query().Get("from"))
	if err == nil {
		var to int64
		if to, err = parseHistoryTime("to", r.URL.Query().Get("to")); err == nil {
			if v := r.URL.Query().Get("to"); to > 0 && len(v) == 10 && !strings.ContainsAny(v, "T:") {
				to += 24 * 3600 * 1000
			}
			s.streamAudit(w, r, from, to)
			return
		}
	}
	writeErr(w, http.StatusBadRequest, err.Error())
}

func (s *Server) streamAudit(w http.ResponseWriter, r *http.Request, from, to int64) {
	ctx, cancel := s.longLived(r)
	defer cancel()
	bw := bufio.NewWriterSize(w, 64<<10)
	enc := json.NewEncoder(bw)
	started := false
	err := s.Engine.ExportAudit(ctx, from, to, func(a engine.AuditRow) error {
		if !started {
			started = true
			w.Header().Set("Content-Type", "application/x-ndjson")
			w.Header().Set("Content-Disposition", `attachment; filename="audit.ndjson"`)
		}
		return enc.Encode(a)
	})
	if err != nil && !started {
		s.fail(w, err)
		return
	}
	if !started {
		w.Header().Set("Content-Type", "application/x-ndjson")
	}
	_ = bw.Flush()
}

func (s *Server) verifyAudit(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.longLived(r)
	defer cancel()
	chk, err := s.Engine.VerifyAudit(ctx)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, chk)
}
