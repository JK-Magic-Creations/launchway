package api

// The MCP tools of run history: searching runs (live and archived), reading an archived run, keeping a run, searching
// logs across runs, the retention policy and the audit chain check. Each calls the same routes as the API.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jk-magic-creations/launchway/internal/engine"
)

func addHistoryTools(srv *mcp.Server, c *mcpCall) {
	addPipelineTools(srv, c)
	addTool(srv, c, &mcp.Tool{Name: "search_runs", Annotations: readOnly("Search runs"),
		Description: "Find runs by Repository, status, branch, tag, actor, commit prefix, pipeline file and date range. With include_archived, runs that were pruned and kept as a bundle are listed too, marked archived."},
		mcpCallTimeout, searchRuns)
	addTool(srv, c, &mcp.Tool{Name: "get_archived_run", Annotations: readOnly("Get an archived run"),
		Description: "An archived run, read from its bundle: what it was, its steps' log sizes, test summaries and audit entries. With step, that step's log lines (optionally only those containing grep)."},
		mcpCallTimeout, getArchivedRun)
	addTool(srv, c, &mcp.Tool{Name: "search_logs", Annotations: readOnly("Search logs across runs"),
		Description: "Lines that contain the text in the logs of the newest runs you may read, within bounds (days, max_runs, max_matches). It says when it stopped at a bound."},
		mcpCallTimeout, searchLogs)
	if c.mayOperate {
		addTool(srv, c, &mcp.Tool{Name: "keep_run", Annotations: changes("Keep a Flight", false, true),
			Description: "Keep a run for good so that it is never pruned (kept false stops keeping it). Audited."},
			mcpCallTimeout, keepRun)
	}
	if !c.mayAdminister {
		return
	}
	addTool(srv, c, &mcp.Tool{Name: "preview_history_prune", Annotations: readOnly("Preview what pruning would remove"),
		Description: "Administrators only. What pruning would remove now, without removing anything: how many Flights past their retention (and when the oldest began), how many audit entries, and why nothing would be removed when so (pruning is off, as after an upgrade, or there is no copy to keep)."},
		mcpCallTimeout, previewHistoryPrune)
	addTool(srv, c, &mcp.Tool{Name: "get_history_policy", Annotations: readOnly("Get the history policy"),
		Description: "Administrators only. How many days finished Flights and audit entries are kept, whether Flights are archived first, and the Repositories that keep Flights longer."},
		mcpCallTimeout, getHistoryPolicy)
	addTool(srv, c, &mcp.Tool{Name: "set_history_policy", Annotations: changes("Set the history policy", false, true),
		Description: "Administrators only. Change run_days, archive (auto, on or off), audit_days and pruning; with a Repository, only run_days, as that Repository's own longer retention (0 removes it). Audited."},
		mcpCallTimeout, setHistoryPolicy)
	addTool(srv, c, &mcp.Tool{Name: "verify_audit", Annotations: readOnly("Verify the audit log"),
		Description: "Administrators only. Check the audit log's hash chain; reports the first entry that does not follow from the one before it."},
		mcpCallTimeout, verifyAuditTool)
}

type searchRunsIn struct {
	Project         string `json:"project,omitempty" jsonschema:"the Repository's name, as list_projects gives it"`
	Status          string `json:"status,omitempty" jsonschema:"running, succeeded, failed or canceled"`
	Branch          string `json:"branch,omitempty" jsonschema:"only Flights on this branch"`
	Tag             string `json:"tag,omitempty" jsonschema:"only Flights of this tag"`
	Actor           string `json:"actor,omitempty" jsonschema:"only Flights started by this person or service account"`
	Commit          string `json:"commit,omitempty" jsonschema:"the start of a commit hash"`
	PipelineFile    string `json:"pipeline_file,omitempty" jsonschema:"a pipeline file's key; default for the default one"`
	From            string `json:"from,omitempty" jsonschema:"runs created on or after this date (2026-11-01 or RFC 3339)"`
	To              string `json:"to,omitempty" jsonschema:"runs created on or before this date"`
	IncludeArchived bool   `json:"include_archived,omitempty" jsonschema:"also list Flights that were pruned and kept as a bundle"`
	Limit           int    `json:"limit,omitempty" jsonschema:"at most this many; default 20"`
	Cursor          string `json:"cursor,omitempty" jsonschema:"pass next_cursor of the last page for the next"`
}

type archivedBrief struct {
	ID        string `json:"id"`
	Number    int    `json:"number"`
	Project   string `json:"project"`
	Status    string `json:"status"`
	Ref       string `json:"ref,omitempty"`
	Commit    string `json:"commit,omitempty"`
	StartedBy string `json:"started_by,omitempty"`
	CreatedAt string `json:"created_at"`
}

type searchRunsOut struct {
	Runs       []runBrief      `json:"runs"`
	Archived   []archivedBrief `json:"archived,omitempty" jsonschema:"runs that were pruned and kept as a bundle; read them with get_archived_run"`
	NextCursor string          `json:"next_cursor,omitempty"`
}

func searchRuns(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in searchRunsIn) (searchRunsOut, error) {
	n := limit(in.Limit, defaultListLimit, maxListLimit)
	q := url.Values{"limit": {strconv.Itoa(n)}}
	for k, v := range map[string]string{"project": in.Project, "status": in.Status, "branch": in.Branch, "tag": in.Tag, "actor": in.Actor,
		"commit": in.Commit, "pipeline_file": in.PipelineFile, "from": in.From, "to": in.To, "before": in.Cursor} {
		if v != "" {
			q.Set(k, v)
		}
	}
	var runs []*engine.RunSummary
	if err := c.apiJSON(ctx, "search_runs", http.MethodGet, "/api/v1/runs?"+q.Encode(), nil, &runs); err != nil {
		return searchRunsOut{}, err
	}
	out := searchRunsOut{Runs: []runBrief{}}
	for _, r := range runs {
		out.Runs = append(out.Runs, c.brief(r))
	}
	if len(runs) == n {
		last := runs[len(runs)-1]
		out.NextCursor = fmt.Sprintf("%d.%s", last.CreatedAt, last.ID)
	}
	if in.IncludeArchived {
		var rows []engine.ArchiveRow
		if err := c.apiJSON(ctx, "search_runs", http.MethodGet, "/api/v1/archive?"+q.Encode(), nil, &rows); err != nil {
			return out, err
		}
		for _, r := range rows {
			ref := r.Branch
			if r.Tag != "" {
				ref = r.Tag
			}
			out.Archived = append(out.Archived, archivedBrief{ID: r.RunID, Number: r.Number, Project: r.Project, Status: r.Status, Ref: untrusted(ref, 200),
				Commit: shortSHA(r.SHA), StartedBy: untrusted(r.Actor, 100), CreatedAt: ts(r.CreatedAt)})
		}
	}
	return out, nil
}

type archivedRunIn struct {
	RunID   string `json:"run_id" jsonschema:"the archived Flight's ID (run_...)"`
	Step    string `json:"step,omitempty" jsonschema:"read this step's log lines"`
	Attempt int    `json:"attempt,omitempty" jsonschema:"the attempt of the step; default the last"`
	Grep    string `json:"grep,omitempty" jsonschema:"only lines that contain this, ignoring case"`
	Limit   int    `json:"limit,omitempty" jsonschema:"at most this many log lines; default 500"`
}

type archivedRunOut struct {
	Index     engine.ArchiveRow         `json:"index,omitempty"`
	Events    int                       `json:"events,omitempty"`
	Tests     []any                     `json:"tests,omitempty"`
	Audit     []any                     `json:"audit,omitempty"`
	LogLines  map[string]map[string]int `json:"log_lines,omitempty" jsonschema:"step, attempt, number of lines"`
	Truncated bool                      `json:"logs_truncated,omitempty"`
	Attempt   int                       `json:"attempt,omitempty"`
	Lines     []string                  `json:"lines,omitempty"`
}

func getArchivedRun(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in archivedRunIn) (archivedRunOut, error) {
	if in.RunID == "" {
		return archivedRunOut{}, errors.New("say which run")
	}
	if in.Step != "" {
		q := url.Values{"step": {in.Step}, "attempt": {strconv.Itoa(in.Attempt)}, "limit": {strconv.Itoa(limit(in.Limit, 500, 2000))}}
		if in.Grep != "" {
			q.Set("q", in.Grep)
		}
		var l struct {
			Attempt int `json:"attempt"`
			Lines   []struct {
				Text string `json:"text"`
			} `json:"lines"`
		}
		if err := c.apiJSON(ctx, "get_archived_run", http.MethodGet, apiPath("/api/v1/archive/%s/logs", in.RunID)+"?"+q.Encode(), nil, &l); err != nil {
			return archivedRunOut{}, err
		}
		out := archivedRunOut{Attempt: l.Attempt}
		for _, x := range l.Lines {
			out.Lines = append(out.Lines, untrusted(x.Text, 2000))
		}
		return out, nil
	}
	var v struct {
		Index     engine.ArchiveRow         `json:"index"`
		Events    []any                     `json:"events"`
		Tests     []any                     `json:"tests"`
		Audit     []any                     `json:"audit"`
		LogLines  map[string]map[string]int `json:"log_lines"`
		Truncated bool                      `json:"logs_truncated"`
	}
	if err := c.apiJSON(ctx, "get_archived_run", http.MethodGet, apiPath("/api/v1/archive/%s", in.RunID), nil, &v); err != nil {
		return archivedRunOut{}, err
	}
	return archivedRunOut{Index: v.Index, Events: len(v.Events), Tests: v.Tests, Audit: v.Audit, LogLines: v.LogLines, Truncated: v.Truncated}, nil
}

type keepRunIn struct {
	RunID string `json:"run_id" jsonschema:"the Flight's ID (run_...)"`
	Kept  *bool  `json:"kept,omitempty" jsonschema:"false stops keeping the Flight; default true"`
}

func keepRun(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in keepRunIn) (map[string]any, error) {
	var out map[string]any
	err := c.apiJSON(ctx, "keep_run", http.MethodPut, apiPath("/api/v1/runs/%s/keep", in.RunID), map[string]any{"kept": in.Kept == nil || *in.Kept}, &out)
	return out, err
}

type searchLogsIn struct {
	Query      string `json:"query" jsonschema:"text to find, 2 to 200 characters"`
	Project    string `json:"project,omitempty" jsonschema:"only this Repository's Flights"`
	Branch     string `json:"branch,omitempty" jsonschema:"only Flights on this branch"`
	Days       int    `json:"days,omitempty" jsonschema:"how far back; default 7, at most 30"`
	MaxRuns    int    `json:"max_runs,omitempty" jsonschema:"how many of the newest Flights to search; default 50, at most 200"`
	MaxMatches int    `json:"max_matches,omitempty" jsonschema:"stop after this many lines; default 200, at most 1000"`
}

type logHitOut struct {
	Run    string `json:"run"`
	Flight string `json:"project"`
	Number int    `json:"number"`
	Step   string `json:"step"`
	Text   string `json:"text"`
}

type searchLogsOut struct {
	Hits      []logHitOut `json:"hits"`
	Runs      int         `json:"runs_searched"`
	Truncated bool        `json:"truncated" jsonschema:"it stopped at a bound; narrow the search or raise the bound to see more"`
}

func searchLogs(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in searchLogsIn) (searchLogsOut, error) {
	q := url.Values{"q": {in.Query}}
	for k, v := range map[string]string{"project": in.Project, "branch": in.Branch} {
		if v != "" {
			q.Set(k, v)
		}
	}
	for k, v := range map[string]int{"days": in.Days, "max_runs": in.MaxRuns, "max_matches": in.MaxMatches} {
		if v > 0 {
			q.Set(k, strconv.Itoa(v))
		}
	}
	ans, err := c.api(ctx, "search_logs", http.MethodGet, "/api/v1/log-search?"+q.Encode(), nil, 8<<20)
	if err != nil {
		return searchLogsOut{}, err
	}
	if ans.Status >= 400 {
		return searchLogsOut{}, answerError(ans)
	}
	out := searchLogsOut{Hits: []logHitOut{}, Truncated: ans.Truncated}
	sc := bufio.NewScanner(bytes.NewReader(ans.Body))
	sc.Buffer(make([]byte, 1<<20), 8<<20)
	for sc.Scan() {
		var l struct {
			Hit  *engine.LogHit          `json:"hit"`
			Done *engine.LogSearchResult `json:"done"`
		}
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue
		}
		if l.Hit != nil {
			out.Hits = append(out.Hits, logHitOut{Run: l.Hit.Run, Flight: l.Hit.Project, Number: l.Hit.Number, Step: l.Hit.Step, Text: untrusted(l.Hit.Text, 2000)})
		}
		if l.Done != nil {
			out.Runs, out.Truncated = l.Done.Runs, out.Truncated || l.Done.Truncated
		}
	}
	return out, nil
}

func getHistoryPolicy(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, _ noIn) (engine.HistoryPolicy, error) {
	var p engine.HistoryPolicy
	err := c.apiJSON(ctx, "get_history_policy", http.MethodGet, "/api/v1/history/policy", nil, &p)
	return p, err
}

type setHistoryPolicyIn struct {
	Project   string  `json:"project,omitempty" jsonschema:"a Repository to keep its Flights longer"`
	RunDays   *int    `json:"run_days,omitempty" jsonschema:"days a finished Flight is kept (7 to 3650); 0 is the default 90"`
	Archive   *string `json:"archive,omitempty" jsonschema:"auto, on or off"`
	AuditDays *int    `json:"audit_days,omitempty" jsonschema:"days audit entries are kept (30 to 3650); 0 is the default 400"`
	Pruning   *bool   `json:"pruning,omitempty" jsonschema:"true turns removal on (an upgraded installation starts with it off until you have read preview_history_prune)"`
}

func setHistoryPolicy(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, in setHistoryPolicyIn) (engine.HistoryPolicy, error) {
	var p engine.HistoryPolicy
	err := c.apiJSON(ctx, "set_history_policy", http.MethodPut, "/api/v1/history/policy", in, &p)
	return p, err
}

func verifyAuditTool(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, _ noIn) (engine.AuditCheck, error) {
	var chk engine.AuditCheck
	err := c.apiJSON(ctx, "verify_audit", http.MethodGet, "/api/v1/audit/verify", nil, &chk)
	return chk, err
}

func previewHistoryPrune(ctx context.Context, c *mcpCall, _ *mcp.CallToolRequest, _ noIn) (engine.HistoryPreview, error) {
	var p engine.HistoryPreview
	err := c.apiJSON(ctx, "preview_history_prune", http.MethodGet, "/api/v1/history/preview", nil, &p)
	return p, err
}
