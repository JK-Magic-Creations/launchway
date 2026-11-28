package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

// pipelineRow is one pipeline of GET /api/v1/pipelines.
type pipelineRow struct {
	Project      string   `json:"project"`
	PipelineFile string   `json:"pipeline_file"`
	Latest       *runView `json:"latest"`
}

// pipelines prints a page of pipelines, each with its newest Flight.
func (cl *client) pipelines(args []string) error {
	fs := flag.NewFlagSet("runs pipelines", flag.ContinueOnError)
	project := fs.String("project", "", "only the pipelines of this Project (its Repositories' and those assigned to it)")
	repo := fs.String("repository", "", "only the pipelines of this Repository")
	limit := fs.Int("limit", 50, "how many, at most 200")
	cursor := fs.String("cursor", "", "next_cursor of the previous page")
	asJSON := fs.Bool("json", false, "print JSON")
	if _, err := parseArgs(fs, args); err != nil {
		return err
	}
	q := url.Values{"limit": {strconv.Itoa(*limit)}}
	for k, v := range map[string]string{"project": *project, "repository": *repo, "cursor": *cursor} {
		if v != "" {
			q.Set(k, v)
		}
	}
	var page struct {
		Pipelines  []pipelineRow `json:"pipelines"`
		NextCursor string        `json:"next_cursor"`
	}
	if err := cl.call("GET", "/api/v1/pipelines?"+q.Encode(), nil, &page); err != nil {
		return err
	}
	return cl.print(page, *asJSON, func() {
		for _, p := range page.Pipelines {
			file := p.PipelineFile
			if file == "" {
				file = "(default)"
			}
			if p.Latest == nil {
				fmt.Fprintf(cl.out, "%-24s %-20s never run\n", p.Project, file)
				continue
			}
			r := p.Latest
			fmt.Fprintf(cl.out, "%-24s %-20s #%-5d %-10s %-14s %s\n", p.Project, file, r.Number, r.Status, runRef(*r), time.UnixMilli(r.CreatedAt).Format(time.DateTime))
		}
		if page.NextCursor != "" {
			fmt.Fprintf(cl.out, "more: --cursor %s\n", page.NextCursor)
		}
	})
}

// grepLogs prints the lines of every step's log of a Flight that contain the text.
func (cl *client) grepLogs(id, text string, asJSON bool) error {
	var raw []byte
	if err := cl.call("GET", "/api/v1/runs/"+url.PathEscape(id)+"/log-search?q="+url.QueryEscape(text), nil, &raw); err != nil {
		return err
	}
	if asJSON {
		_, err := cl.out.Write(raw)
		return err
	}
	for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
		var h struct {
			Step      string `json:"step"`
			Seq       int    `json:"seq"`
			Text      string `json:"text"`
			Done      bool   `json:"done"`
			Truncated bool   `json:"truncated"`
			Reason    string `json:"reason"`
		}
		if json.Unmarshal(line, &h) != nil {
			continue
		}
		if h.Done {
			if h.Truncated {
				fmt.Fprintf(cl.out, "(stopped early: %s limit; narrow the text)\n", h.Reason)
			}
			continue
		}
		fmt.Fprintf(cl.out, "%s:%d: %s\n", h.Step, h.Seq, h.Text)
	}
	return nil
}
