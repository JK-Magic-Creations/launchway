package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const historyUsage = `Usage:
  launchway history archive list [filters]           runs that were pruned and kept as a bundle, newest first
  launchway history archive show RUN [--json]        one archived run: its steps, events, tests and audit entries
  launchway history archive logs RUN STEP [--attempt N] [--grep TEXT] [--limit N]   a step's log from the bundle
  launchway history archive fetch RUN [--raw] [--out FILE]   the bundle itself: NDJSON lines, or --raw the gzip file
  launchway history search-logs TEXT [--flight F] [--branch B] [--days N] [--max-runs N] [--max-matches N]
                                                      lines in the logs of recent Flights that contain TEXT
  launchway history keep RUN [--off]                  keep a run for good (never pruned), or stop keeping it
  launchway history preview [--json]                  what pruning would remove now, without removing anything
  launchway history policy get [--json]               how long runs and audit entries are kept, and whether they are archived
  launchway history policy set [--run-days N] [--archive auto|on|off] [--audit-days N] [--pruning on|off]   change it (administrators)
  launchway history policy set --flight F --run-days N   let a Repository keep its Flights longer (0 removes it)

Filters: --flight, --status, --branch, --tag, --actor, --commit PREFIX, --pipeline-file, --from DATE, --to DATE,
--limit N. A date is 2026-11-01 or an RFC 3339 time. Searching the logs reads only the Repositories you may read and stops at
its bounds (7 days by default, 50 Flights, 200 matches).
`

const auditUsage = `Usage:
  launchway audit export [--from DATE] [--to DATE] [--out FILE]   the audit log as NDJSON, oldest first (administrators)
  launchway audit verify [--json]                                   check the trail's hash chain; names the first entry that breaks it

Each exported entry carries the hash of the entry before it and its own. A trail that was changed, or had an entry
removed, fails the check at the first entry that no longer follows.
`

func cmdHistory(args []string) error {
	return runClient(func() error {
		if len(args) == 0 {
			fmt.Fprint(os.Stderr, historyUsage)
			return cliErr{exitUsage, ""}
		}
		c, err := loadCredentials()
		if err != nil {
			return err
		}
		cl := newClient(c, os.Stdout)
		switch args[0] {
		case "archive":
			return cl.historyArchive(args[1:])
		case "search-logs":
			return cl.historySearchLogs(args[1:])
		case "keep":
			return cl.historyKeep(args[1:])
		case "preview":
			return cl.historyPreview(args[1:])
		case "policy":
			return cl.historyPolicy(args[1:])
		}
		return usageErr("unknown command history %s\n\n%s", args[0], historyUsage)
	})
}

func cmdAudit(args []string) error {
	return runClient(func() error {
		if len(args) == 0 {
			fmt.Fprint(os.Stderr, auditUsage)
			return cliErr{exitUsage, ""}
		}
		c, err := loadCredentials()
		if err != nil {
			return err
		}
		cl := newClient(c, os.Stdout)
		switch args[0] {
		case "export":
			return cl.auditExport(args[1:])
		case "verify":
			return cl.auditVerify(args[1:])
		}
		return usageErr("unknown command audit %s\n\n%s", args[0], auditUsage)
	})
}

// stream sends a request and copies the answer to w as it arrives, however long it is.
func (cl *client) stream(path string, w io.Writer) error {
	req, err := http.NewRequest(http.MethodGet, cl.c.Server+path, nil) //nolint:gosec // G704: the user's own configured server
	if err != nil {
		return usageErr("%v", err)
	}
	req.Header.Set("Authorization", "Bearer "+cl.c.Token)
	req.Header.Set("User-Agent", "launchway-cli/"+version)
	req.Header.Set("X-Launchway-CSRF", "1")
	resp, err := cl.http.Do(req) //nolint:gosec // G704: as call
	if err != nil {
		return apiErr("cannot reach %s: %v", cl.c.Server, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		var e struct {
			Error string `json:"error"`
			Next  string `json:"next"`
		}
		_ = json.Unmarshal(data, &e)
		if e.Error == "" {
			e.Error = strings.TrimSpace(string(data))
		}
		if e.Next != "" {
			e.Error += "\nWhat to do: " + e.Next
		}
		return apiErr("%s", e.Error)
	}
	_, err = io.Copy(w, resp.Body)
	return err
}

// runFilters are the flags that narrow a list of runs, live or archived.
type runFilters struct {
	flight, status, branch, tag, actor, commit, file, from, to *string
	limit                                                      *int
}

func addRunFilters(fs *flag.FlagSet, limit int) runFilters {
	return runFilters{
		flight: fs.String("flight", "", "only this Repository's runs"), status: fs.String("status", "", "only runs with this status"),
		branch: fs.String("branch", "", "only runs on this branch"), tag: fs.String("tag", "", "only runs of this tag"),
		actor:  fs.String("actor", "", "only runs started by this person or service account"),
		commit: fs.String("commit", "", "only runs of a commit that begins with this"),
		file:   fs.String("pipeline-file", "", "only runs of this pipeline file (default for the default one)"),
		from:   fs.String("from", "", "only runs created on or after this date"), to: fs.String("to", "", "only runs created on or before this date"),
		limit: fs.Int("limit", limit, "at most this many"),
	}
}

func (f runFilters) values() url.Values {
	q := url.Values{}
	for k, v := range map[string]string{"project": *f.flight, "status": *f.status, "branch": *f.branch, "tag": *f.tag, "actor": *f.actor,
		"commit": *f.commit, "pipeline_file": *f.file, "from": *f.from, "to": *f.to} {
		if v != "" {
			q.Set(k, v)
		}
	}
	q.Set("limit", strconv.Itoa(*f.limit))
	return q
}

// list is "runs list": the newest runs, narrowed by the filters.
func (cl *client) list(args []string) error {
	fs := flag.NewFlagSet("runs list", flag.ContinueOnError)
	f := addRunFilters(fs, 20)
	project := fs.String("project", "", "the same as --flight")
	lane := fs.String("lane", "", "only runs in the lane of this name")
	needs := fs.Bool("needs-attention", false, "only the Flights that need a person (the home's rule)")
	running := fs.Bool("running", false, "only Flights in progress")
	asJSON := fs.Bool("json", false, "print JSON")
	if _, err := parseArgs(fs, args); err != nil {
		return err
	}
	if *project != "" {
		*f.flight = *project
	}
	q := f.values()
	if *needs {
		q.Set("attention", "needs")
	} else if *running {
		q.Set("attention", "running")
	}
	if *lane != "" {
		q.Set("lane", *lane)
	}
	var runs []runView
	if err := cl.call("GET", "/api/v1/runs?"+q.Encode(), nil, &runs); err != nil {
		return err
	}
	return cl.print(runs, *asJSON, func() {
		for _, r := range runs {
			line := fmt.Sprintf("%-24s %-16s #%-5d %-10s %-12s %-14s %s", r.ID, r.Project, r.Number, r.Status, r.Event, runRef(r),
				time.UnixMilli(r.CreatedAt).Format(time.DateTime))
			if note := allowedNote(r.AllowedFailures, r.AllowedFailureSteps); note != "" {
				line += "  (" + note + ")"
			}
			if note := notRunNote(r.CouldNotRun, r.CouldNotRunSteps); note != "" {
				line += "  (" + note + ")"
			}
			fmt.Fprintln(cl.out, line)
		}
	})
}

type archivedRow struct {
	RunID        string `json:"run_id"`
	Project      string `json:"project"`
	Number       int    `json:"number"`
	PipelineFile string `json:"pipeline_file"`
	Branch       string `json:"branch"`
	Tag          string `json:"tag"`
	SHA          string `json:"sha"`
	Actor        string `json:"actor"`
	Status       string `json:"status"`
	CreatedAt    int64  `json:"created_at"`
	BundleDigest string `json:"bundle_digest"`
	BundleBytes  int64  `json:"bundle_bytes"`
}

func shortSHA(s string) string {
	if len(s) > 10 {
		return s[:10]
	}
	return s
}

func (cl *client) historyArchive(args []string) error {
	if len(args) == 0 {
		return usageErr("%s", historyUsage)
	}
	switch args[0] {
	case "list":
		fs := flag.NewFlagSet("history archive list", flag.ContinueOnError)
		f := addRunFilters(fs, 20)
		asJSON := fs.Bool("json", false, "print JSON")
		if _, err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		var rows []archivedRow
		if err := cl.call("GET", "/api/v1/archive?"+f.values().Encode(), nil, &rows); err != nil {
			return err
		}
		return cl.print(rows, *asJSON, func() {
			for _, r := range rows {
				fmt.Fprintf(cl.out, "%-24s %-16s #%-5d %-10s %-14s %-10s %-12s %s  %s\n", r.RunID, r.Project, r.Number, r.Status, r.Branch+r.Tag,
					shortSHA(r.SHA), r.Actor, time.UnixMilli(r.CreatedAt).Format(time.DateTime), byteText(r.BundleBytes))
			}
			if len(rows) == 0 {
				fmt.Fprintln(cl.out, "No archived runs match.")
			}
		})
	case "show":
		fs := flag.NewFlagSet("history archive show", flag.ContinueOnError)
		asJSON := fs.Bool("json", false, "print JSON")
		pos, err := parseArgs(fs, args[1:])
		if err != nil || len(pos) != 1 {
			return usageErr("launchway history archive show RUN [--json]")
		}
		var v struct {
			Index     archivedRow            `json:"index"`
			Events    []json.RawMessage      `json:"events"`
			Tests     []json.RawMessage      `json:"tests"`
			Audit     []json.RawMessage      `json:"audit"`
			LogLines  map[string]map[int]int `json:"log_lines"`
			Truncated bool                   `json:"logs_truncated"`
		}
		if err := cl.call("GET", "/api/v1/archive/"+url.PathEscape(pos[0]), nil, &v); err != nil {
			return err
		}
		return cl.print(v, *asJSON, func() {
			r := v.Index
			fmt.Fprintf(cl.out, "%s  %s #%d  %s\n  branch %s  tag %s  commit %s  by %s\n  created %s; bundle %s, sha256:%s\n", r.RunID, r.Project, r.Number, r.Status,
				r.Branch, r.Tag, shortSHA(r.SHA), r.Actor, time.UnixMilli(r.CreatedAt).Format(time.DateTime), byteText(r.BundleBytes), r.BundleDigest)
			fmt.Fprintf(cl.out, "  %d events, %d test summaries, %d audit entries\n", len(v.Events), len(v.Tests), len(v.Audit))
			for step, attempts := range v.LogLines {
				for a, n := range attempts {
					fmt.Fprintf(cl.out, "  step %s attempt %d: %d log lines\n", step, a, n)
				}
			}
			if v.Truncated {
				fmt.Fprintln(cl.out, "  the logs were cut at the bundle's size limit")
			}
		})
	case "logs":
		fs := flag.NewFlagSet("history archive logs", flag.ContinueOnError)
		attempt := fs.Int("attempt", 0, "the attempt; default the last")
		grep := fs.String("grep", "", "only lines that contain this, ignoring case")
		limit := fs.Int("limit", 1000, "at most this many lines")
		pos, err := parseArgs(fs, args[1:])
		if err != nil || len(pos) != 2 {
			return usageErr("launchway history archive logs RUN STEP [--attempt N] [--grep TEXT] [--limit N]")
		}
		q := url.Values{"step": {pos[1]}, "attempt": {strconv.Itoa(*attempt)}, "limit": {strconv.Itoa(*limit)}}
		if *grep != "" {
			q.Set("q", *grep)
		}
		var out struct {
			Lines []struct {
				Stream string `json:"stream"`
				Text   string `json:"text"`
			} `json:"lines"`
		}
		if err := cl.call("GET", "/api/v1/archive/"+url.PathEscape(pos[0])+"/logs?"+q.Encode(), nil, &out); err != nil {
			return err
		}
		for _, l := range out.Lines {
			fmt.Fprintln(cl.out, l.Text)
		}
		return nil
	case "fetch":
		fs := flag.NewFlagSet("history archive fetch", flag.ContinueOnError)
		raw := fs.Bool("raw", false, "the compressed file as stored")
		file := fs.String("out", "", "write to this file instead of the screen")
		pos, err := parseArgs(fs, args[1:])
		if err != nil || len(pos) != 1 {
			return usageErr("launchway history archive fetch RUN [--raw] [--out FILE]")
		}
		path := "/api/v1/archive/" + url.PathEscape(pos[0]) + "/bundle"
		if *raw {
			path += "?raw=1"
		}
		return cl.streamTo(path, *file)
	}
	return usageErr("unknown command history archive %s\n\n%s", args[0], historyUsage)
}

// streamTo copies an answer to a file, or to the screen when file is empty.
func (cl *client) streamTo(path, file string) error {
	if file == "" {
		return cl.stream(path, cl.out)
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) //nolint:gosec // the path the person named
	if err != nil {
		return usageErr("%v", err)
	}
	bw := bufio.NewWriter(f)
	err = cl.stream(path, bw)
	if ferr := bw.Flush(); err == nil {
		err = ferr
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func (cl *client) historySearchLogs(args []string) error {
	fs := flag.NewFlagSet("history search-logs", flag.ContinueOnError)
	flight := fs.String("flight", "", "only this Repository's runs")
	branch := fs.String("branch", "", "only runs on this branch")
	days := fs.Int("days", 0, "how far back to look (default 7, at most 30)")
	maxRuns := fs.Int("max-runs", 0, "how many runs to search (default 50, at most 200)")
	maxMatches := fs.Int("max-matches", 0, "how many lines to stop at (default 200, at most 1000)")
	pos, err := parseArgs(fs, args)
	if err != nil || len(pos) != 1 {
		return usageErr("launchway history search-logs TEXT [--flight F] [--branch B] [--days N] [--max-runs N] [--max-matches N]")
	}
	q := url.Values{"q": {pos[0]}}
	for k, v := range map[string]string{"project": *flight, "branch": *branch} {
		if v != "" {
			q.Set(k, v)
		}
	}
	for k, v := range map[string]int{"days": *days, "max_runs": *maxRuns, "max_matches": *maxMatches} {
		if v > 0 {
			q.Set(k, strconv.Itoa(v))
		}
	}
	pr, pw := io.Pipe()
	go func() { pw.CloseWithError(cl.stream("/api/v1/log-search?"+q.Encode(), pw)) }()
	sc := bufio.NewScanner(pr)
	sc.Buffer(make([]byte, 1<<20), 8<<20)
	for sc.Scan() {
		var l struct {
			Hit *struct {
				Run, Project, Step, Text string
				Number                   int
			} `json:"hit"`
			Done *struct {
				Runs      int  `json:"runs_searched"`
				Matches   int  `json:"matches"`
				Truncated bool `json:"truncated"`
			} `json:"done"`
			Error string `json:"error"`
		}
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue
		}
		switch {
		case l.Hit != nil:
			fmt.Fprintf(cl.out, "%s #%d %s: %s\n", l.Hit.Project, l.Hit.Number, l.Hit.Step, l.Hit.Text)
		case l.Done != nil:
			note := ""
			if l.Done.Truncated {
				note = " (stopped at a bound: narrow the search or raise it to see more)"
			}
			fmt.Fprintf(os.Stderr, "%d matches in %d runs%s\n", l.Done.Matches, l.Done.Runs, note)
		case l.Error != "":
			return apiErr("%s", l.Error)
		}
	}
	return sc.Err()
}

func (cl *client) historyKeep(args []string) error {
	fs := flag.NewFlagSet("history keep", flag.ContinueOnError)
	off := fs.Bool("off", false, "stop keeping the Flight")
	pos, err := parseArgs(fs, args)
	if err != nil || len(pos) != 1 {
		return usageErr("launchway history keep RUN [--off]")
	}
	if err := cl.call("PUT", "/api/v1/runs/"+url.PathEscape(pos[0])+"/keep", map[string]bool{"kept": !*off}, nil); err != nil {
		return err
	}
	if *off {
		fmt.Fprintln(cl.out, "The run is no longer kept for good; it is pruned with the others.")
	} else {
		fmt.Fprintln(cl.out, "The run is kept for good and is never pruned.")
	}
	return nil
}

type historyPolicyView struct {
	RunDays       int    `json:"run_days"`
	Archive       string `json:"archive"`
	ArchiveActive bool   `json:"archive_active"`
	AuditDays     int    `json:"audit_days"`
	Pruning       bool   `json:"pruning"`
	Overrides     []struct {
		Project string `json:"project"`
		RunDays int    `json:"run_days"`
	} `json:"overrides"`
}

func (cl *client) historyPolicy(args []string) error {
	if len(args) == 0 {
		return usageErr("%s", historyUsage)
	}
	switch args[0] {
	case "get":
		fs := flag.NewFlagSet("history policy get", flag.ContinueOnError)
		asJSON := fs.Bool("json", false, "print JSON")
		if _, err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		var p historyPolicyView
		if err := cl.call("GET", "/api/v1/history/policy", nil, &p); err != nil {
			return err
		}
		return cl.print(p, *asJSON, func() { cl.printHistoryPolicy(p) })
	case "set":
		fs := flag.NewFlagSet("history policy set", flag.ContinueOnError)
		flight := fs.String("flight", "", "a Repository to give its own, longer retention")
		runDays := fs.Int("run-days", -1, "days a finished run is kept")
		auditDays := fs.Int("audit-days", -1, "days audit entries are kept")
		archive := fs.String("archive", "", "auto, on or off")
		pruning := fs.String("pruning", "", "on or off: whether anything is removed (an upgraded installation starts with it off)")
		if _, err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		body := map[string]any{}
		if *flight != "" {
			body["project"] = *flight
		}
		if *runDays >= 0 {
			body["run_days"] = *runDays
		}
		if *auditDays >= 0 {
			body["audit_days"] = *auditDays
		}
		if *archive != "" {
			body["archive"] = *archive
		}
		switch *pruning {
		case "":
		case "on", "off":
			body["pruning"] = *pruning == "on"
		default:
			return usageErr("--pruning is on or off")
		}
		if len(body) == 0 || (*flight != "" && len(body) != 2) {
			return usageErr("launchway history policy set [--run-days N] [--archive auto|on|off] [--audit-days N], or --flight F --run-days N")
		}
		var p historyPolicyView
		if err := cl.call("PUT", "/api/v1/history/policy", body, &p); err != nil {
			return err
		}
		cl.printHistoryPolicy(p)
		return nil
	}
	return usageErr("unknown command history policy %s\n\n%s", args[0], historyUsage)
}

func (cl *client) printHistoryPolicy(p historyPolicyView) {
	on := "off"
	if p.ArchiveActive {
		on = "on"
	}
	fmt.Fprintf(cl.out, "Finished Flights are kept %d days; archive %s (%s now); audit entries are kept %d days.\n", p.RunDays, p.Archive, on, p.AuditDays)
	if !p.Pruning {
		fmt.Fprintln(cl.out, "Pruning is OFF: nothing is removed. See launchway history preview, then turn it on with --pruning on.")
	}
	for _, o := range p.Overrides {
		fmt.Fprintf(cl.out, "  %s keeps its Flights %d days\n", o.Project, o.RunDays)
	}
}

func (cl *client) auditExport(args []string) error {
	fs := flag.NewFlagSet("audit export", flag.ContinueOnError)
	from := fs.String("from", "", "entries written on or after this date")
	to := fs.String("to", "", "entries written on or before this date")
	file := fs.String("out", "", "write to this file instead of the screen")
	if _, err := parseArgs(fs, args); err != nil {
		return err
	}
	q := url.Values{}
	if *from != "" {
		q.Set("from", *from)
	}
	if *to != "" {
		q.Set("to", *to)
	}
	return cl.streamTo("/api/v1/audit/export?"+q.Encode(), *file)
}

func (cl *client) auditVerify(args []string) error {
	fs := flag.NewFlagSet("audit verify", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	if _, err := parseArgs(fs, args); err != nil {
		return err
	}
	var chk struct {
		OK      bool  `json:"ok"`
		Entries int64 `json:"entries"`
		Chained int64 `json:"chained"`
		Pending int64 `json:"pending"`
		Head    *struct {
			ID   int64  `json:"id"`
			Hash string `json:"hash"`
		} `json:"head"`
		Break *struct {
			ID     int64  `json:"id"`
			Reason string `json:"reason"`
		} `json:"break"`
	}
	if err := cl.call("GET", "/api/v1/audit/verify", nil, &chk); err != nil {
		return err
	}
	err := cl.print(chk, *asJSON, func() {
		if chk.OK {
			fmt.Fprintf(cl.out, "The audit log is whole: %d entries, %d chained, %d not chained yet.\n", chk.Entries, chk.Chained, chk.Pending)
			if chk.Head != nil {
				fmt.Fprintf(cl.out, "Head: entry %d, %s (write it down somewhere else to notice a trail that was cut short)\n", chk.Head.ID, chk.Head.Hash)
			}
			return
		}
		fmt.Fprintf(cl.out, "The audit log is broken at entry %d: %s\n", chk.Break.ID, chk.Break.Reason)
	})
	if err == nil && !chk.OK {
		return apiErr("the audit log does not verify")
	}
	return err
}

func (cl *client) historyPreview(args []string) error {
	fs := flag.NewFlagSet("history preview", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	if _, err := parseArgs(fs, args); err != nil {
		return err
	}
	var p struct {
		Pruning bool   `json:"pruning"`
		Blocked string `json:"blocked"`
		Runs    struct {
			Count   int   `json:"count"`
			Oldest  int64 `json:"oldest_created_at"`
			Archive bool  `json:"would_archive"`
			AtLeast bool  `json:"at_least"`
			RunDays int   `json:"run_days"`
		} `json:"sorties"`
		Audit struct {
			Count  int64 `json:"count"`
			Oldest int64 `json:"oldest_at"`
			Days   int   `json:"audit_days"`
		} `json:"audit"`
	}
	if err := cl.call("GET", "/api/v1/history/preview", nil, &p); err != nil {
		return err
	}
	return cl.print(p, *asJSON, func() {
		more := ""
		if p.Runs.AtLeast {
			more = " or more"
		}
		fmt.Fprintf(cl.out, "Flights older than %d days that nothing protects: %d%s", p.Runs.RunDays, p.Runs.Count, more)
		if p.Runs.Count > 0 {
			fmt.Fprintf(cl.out, ", the oldest from %s; archived first: %v", time.UnixMilli(p.Runs.Oldest).Format(time.DateOnly), p.Runs.Archive)
		}
		fmt.Fprintf(cl.out, "\nAudit entries older than %d days: %d", p.Audit.Days, p.Audit.Count)
		if p.Audit.Count > 0 {
			fmt.Fprintf(cl.out, ", the oldest from %s", time.UnixMilli(p.Audit.Oldest).Format(time.DateOnly))
		}
		fmt.Fprintln(cl.out)
		if p.Blocked != "" {
			fmt.Fprintln(cl.out, "Nothing would be removed now: "+p.Blocked)
		}
	})
}
