package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"os"
	"strings"
)

const incidentUsage = `Usage:
  launchway incident list [--project P] [--repository R] [--state S] [--open] [--drafts] [--limit N] [--json]
  launchway incident show ID [--json]                     the timeline, the changes suggested as its cause, and what rolling back would do
  launchway incident declare --title TEXT [--project P] [--repository R] [--environment E] [--severity P1|P2|P3|P4] [--detail TEXT]
  launchway incident confirm ID                           make a draft incident (opened by a failed check) real
  launchway incident link ID --change CHG                 confirm a change as the likely cause
  launchway incident mitigate ID                          the harm has stopped
  launchway incident resolve ID [--note TEXT]             end it; the time to restore is counted from its opening
  launchway incident rollback ID                          roll back to before the change that caused it (one tap; never automatic)

An incident opened by a failed verification or a fault found after a Launch is a draft until a person confirms it or a second
signal agrees. Its likely cause is a suggestion a person confirms.
`

func cmdIncident(args []string) error {
	return runClient(func() error {
		if len(args) == 0 {
			fmt.Fprint(os.Stderr, incidentUsage)
			return cliErr{exitUsage, ""}
		}
		c, err := loadCredentials()
		if err != nil {
			return err
		}
		return newClient(c, os.Stdout).incident(args)
	})
}

type incidentRow struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Severity    string `json:"severity"`
	State       string `json:"state"`
	Draft       bool   `json:"draft"`
	Project     string `json:"project"`
	Repository  string `json:"repository"`
	Environment string `json:"environment"`
	ChangeID    string `json:"change_id"`
	Source      string `json:"source"`
	OpenedAt    int64  `json:"opened_at"`
	ResolvedAt  int64  `json:"resolved_at"`
}

func (cl *client) incident(args []string) error {
	rest := args[1:]
	switch args[0] {
	case "list":
		return cl.incidentList(rest)
	case "show":
		return cl.incidentShow(rest)
	case "declare":
		return cl.incidentDeclare(rest)
	case "confirm", "mitigate", "resolve", "rollback", "link":
		return cl.incidentAct(args[0], rest)
	}
	return usageErr("unknown command incident %s\n\n%s", args[0], incidentUsage)
}

func (cl *client) incidentList(args []string) error {
	fs := flag.NewFlagSet("incident list", flag.ContinueOnError)
	project := fs.String("project", "", "only this Project's incidents")
	repo := fs.String("repository", "", "only this Repository's")
	state := fs.String("state", "", "open, mitigated or resolved")
	open := fs.Bool("open", false, "only incidents not resolved")
	drafts := fs.Bool("drafts", false, "only drafts")
	limit := fs.Int("limit", 0, "at most this many")
	asJSON := fs.Bool("json", false, "print JSON")
	if _, err := parseArgs(fs, args); err != nil {
		return err
	}
	q := url.Values{}
	for k, v := range map[string]string{"project": *project, "repository": *repo, "state": *state} {
		if v != "" {
			q.Set(k, v)
		}
	}
	if *open {
		q.Set("open", "1")
	}
	if *drafts {
		q.Set("drafts", "1")
	}
	if *limit > 0 {
		q.Set("limit", fmt.Sprint(*limit))
	}
	path := "/api/v1/incidents"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var raw json.RawMessage
	if err := cl.call("GET", path, nil, &raw); err != nil {
		return err
	}
	var list []incidentRow
	_ = json.Unmarshal(raw, &list)
	return cl.print(raw, *asJSON, func() {
		if len(list) == 0 {
			fmt.Fprintln(cl.out, "no incidents")
		}
		for _, n := range list {
			fmt.Fprintf(cl.out, "%s  %-9s %-3s %s  %s\n", n.ID, n.State, n.Severity, changeTime(n.OpenedAt), incidentTitle(n))
		}
	})
}

func incidentTitle(n incidentRow) string {
	t := n.Title
	if n.Draft {
		t += " (draft: not confirmed yet)"
	}
	return t
}

func (cl *client) incidentShow(args []string) error {
	fs := flag.NewFlagSet("incident show", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usageErr("usage: launchway incident show ID [--json]")
	}
	var raw json.RawMessage
	if err := cl.call("GET", "/api/v1/incidents/"+url.PathEscape(pos[0]), nil, &raw); err != nil {
		return err
	}
	var v struct {
		Incident incidentRow `json:"incident"`
		Events   []struct {
			At     int64  `json:"at"`
			Kind   string `json:"kind"`
			Actor  string `json:"actor"`
			Detail string `json:"detail"`
		} `json:"events"`
		Causes []struct {
			ChangeID string `json:"change_id"`
			Score    int    `json:"score"`
			Strong   bool   `json:"strong"`
			Reason   string `json:"reason"`
			State    string `json:"state"`
		} `json:"causes"`
		Rollback *struct {
			Available   bool   `json:"available"`
			Why         string `json:"why"`
			FromVersion string `json:"from_version"`
			ToVersion   string `json:"to_version"`
			Risk        string `json:"risk"`
		} `json:"rollback"`
		Minutes *float64 `json:"minutes_to_restore"`
	}
	_ = json.Unmarshal(raw, &v)
	return cl.print(raw, *asJSON, func() {
		n := v.Incident
		fmt.Fprintf(cl.out, "%s  %s  %s\n  %s\n", n.ID, n.State, n.Severity, incidentTitle(n))
		for _, c := range v.Causes {
			mark := "suggested"
			if c.State == "confirmed" {
				mark = "confirmed"
			} else if c.Strong {
				mark = "likely cause"
			}
			fmt.Fprintf(cl.out, "  %s %s (score %d): %s\n", mark, c.ChangeID, c.Score, c.Reason)
		}
		if r := v.Rollback; r != nil {
			if r.Available {
				fmt.Fprintf(cl.out, "  roll back from %s to %s: launchway incident rollback %s\n    %s\n", r.FromVersion, r.ToVersion, n.ID, r.Risk)
			} else if r.Why != "" {
				fmt.Fprintf(cl.out, "  no rollback offered: %s\n", r.Why)
			}
		}
		if v.Minutes != nil {
			fmt.Fprintf(cl.out, "  time to restore: %.0f minutes\n", *v.Minutes)
		}
		for _, e := range v.Events {
			fmt.Fprintf(cl.out, "  %s  %-18s %s %s\n", changeTime(e.At), e.Kind, e.Actor, e.Detail)
		}
	})
}

func (cl *client) incidentDeclare(args []string) error {
	fs := flag.NewFlagSet("incident declare", flag.ContinueOnError)
	title := fs.String("title", "", "what is wrong, in a line")
	project := fs.String("project", "", "the Project it is about")
	repo := fs.String("repository", "", "the Repository it is about")
	env := fs.String("environment", "", "where it is happening")
	sev := fs.String("severity", "", "P1 to P4 (P3)")
	detail := fs.String("detail", "", "more")
	asJSON := fs.Bool("json", false, "print JSON")
	if _, err := parseArgs(fs, args); err != nil {
		return err
	}
	if strings.TrimSpace(*title) == "" || (*project == "" && *repo == "") {
		return usageErr("usage: launchway incident declare --title TEXT (--project P | --repository R) [--environment E] [--severity P3]")
	}
	var raw json.RawMessage
	if err := cl.call("POST", "/api/v1/incidents", map[string]string{"title": *title, "project": *project, "repository": *repo, "environment": *env, "severity": *sev, "detail": *detail}, &raw); err != nil {
		return err
	}
	var n incidentRow
	_ = json.Unmarshal(raw, &n)
	return cl.print(raw, *asJSON, func() {
		fmt.Fprintf(cl.out, "%s declared; launchway incident show %s says what probably caused it\n", n.ID, n.ID)
	})
}

func (cl *client) incidentAct(action string, args []string) error {
	fs := flag.NewFlagSet("incident "+action, flag.ContinueOnError)
	change := fs.String("change", "", "the change that likely caused it")
	note := fs.String("note", "", "what ended it")
	asJSON := fs.Bool("json", false, "print JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 || (action == "link" && *change == "") {
		return usageErr("usage: launchway incident %s ID%s", action, map[bool]string{true: " --change CHG", false: ""}[action == "link"])
	}
	var raw json.RawMessage
	if err := cl.call("POST", "/api/v1/incidents/"+url.PathEscape(pos[0])+"/"+action, map[string]string{"change": *change, "note": *note}, &raw); err != nil {
		return err
	}
	return cl.print(raw, *asJSON, func() {
		var v struct {
			State  string `json:"state"`
			ID     string `json:"id"`
			Number int    `json:"number"`
		}
		_ = json.Unmarshal(raw, &v)
		if action == "rollback" {
			fmt.Fprintf(cl.out, "rolling back: run #%d %s\n", v.Number, v.ID)
			return
		}
		fmt.Fprintf(cl.out, "%s: %s\n", pos[0], v.State)
	})
}
