package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
)

const changeUsage = `Usage:
  launchway change list [--project P] [--repository R] [--environment E] [--state S] [--open] [--limit N] [--json]
  launchway change show ID [--json]

A change is the record a Launch to a protected Environment makes: what was launched, why, who made it, the evidence and how it went.
`

func cmdChange(args []string) error {
	return runClient(func() error {
		if len(args) == 0 {
			fmt.Fprint(os.Stderr, changeUsage)
			return cliErr{exitUsage, ""}
		}
		c, err := loadCredentials()
		if err != nil {
			return err
		}
		return newClient(c, os.Stdout).change(args)
	})
}

type changeRow struct {
	ID          string `json:"id"`
	Project     string `json:"project"`
	Repository  string `json:"repository"`
	Environment string `json:"environment"`
	Version     string `json:"version"`
	Type        string `json:"type"`
	State       string `json:"state"`
	Receipt     bool   `json:"receipt"`
	RiskScore   int    `json:"risk_score"`
	RiskLevel   string `json:"risk_level"`
	Starter     string `json:"starter"`
	Summary     string `json:"summary"`
	Why         string `json:"why"`
	Result      string `json:"result"`
	BackOut     string `json:"back_out"`
	CreatedAt   int64  `json:"created_at"`
	ClosedAt    int64  `json:"closed_at"`
	RiskReasons []struct {
		Rule   string `json:"rule"`
		Weight int    `json:"weight"`
	} `json:"risk_reasons"`
	Authors []string `json:"authors"`
}

func (cl *client) change(args []string) error {
	rest := args[1:]
	switch args[0] {
	case "list":
		return cl.changeList(rest)
	case "show":
		return cl.changeShow(rest)
	}
	return usageErr("unknown command change %s\n\n%s", args[0], changeUsage)
}

func (cl *client) changeList(args []string) error {
	fs := flag.NewFlagSet("change list", flag.ContinueOnError)
	project := fs.String("project", "", "only this Project's changes")
	repo := fs.String("repository", "", "only this Repository's")
	env := fs.String("environment", "", "only changes to this Environment")
	state := fs.String("state", "", "only changes in this state")
	open := fs.Bool("open", false, "only changes still going on")
	limit := fs.Int("limit", 0, "at most this many")
	asJSON := fs.Bool("json", false, "print JSON")
	if _, err := parseArgs(fs, args); err != nil {
		return err
	}
	q := url.Values{}
	for k, v := range map[string]string{"project": *project, "repository": *repo, "environment": *env, "state": *state} {
		if v != "" {
			q.Set(k, v)
		}
	}
	if *open {
		q.Set("open", "1")
	}
	if *limit > 0 {
		q.Set("limit", fmt.Sprint(*limit))
	}
	path := "/api/v1/changes"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var raw json.RawMessage
	if err := cl.call("GET", path, nil, &raw); err != nil {
		return err
	}
	var list []changeRow
	_ = json.Unmarshal(raw, &list)
	return cl.print(raw, *asJSON, func() {
		if len(list) == 0 {
			fmt.Fprintln(cl.out, "no changes")
		}
		for _, c := range list {
			fmt.Fprintf(cl.out, "%s  %-18s  %s  %s %s  %s\n", c.ID, strings.ReplaceAll(c.State, "_", " "), changeTime(c.CreatedAt), c.Repository, c.Version, changeWhere(c))
		}
	})
}

func changeWhere(c changeRow) string {
	s := "to " + c.Environment
	if c.Environment == "" {
		s = "(a link)"
	}
	if c.Receipt {
		s += " (receipt)"
	} else if c.RiskLevel != "" {
		s += fmt.Sprintf(" (%s %s risk %d)", c.Type, c.RiskLevel, c.RiskScore)
	}
	return s
}

func changeTime(ms int64) string {
	if ms == 0 {
		return "-"
	}
	return time.UnixMilli(ms).UTC().Format("2006-01-02 15:04")
}

func (cl *client) changeShow(args []string) error {
	fs := flag.NewFlagSet("change show", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usageErr("usage: launchway change show ID [--json]")
	}
	var raw json.RawMessage
	if err := cl.call("GET", "/api/v1/changes/"+url.PathEscape(pos[0]), nil, &raw); err != nil {
		return err
	}
	var v struct {
		Change changeRow `json:"change"`
		Events []struct {
			At     int64  `json:"at"`
			Kind   string `json:"kind"`
			Actor  string `json:"actor"`
			Detail string `json:"detail"`
		} `json:"events"`
	}
	_ = json.Unmarshal(raw, &v)
	return cl.print(raw, *asJSON, func() {
		c := v.Change
		fmt.Fprintf(cl.out, "%s  %s\n", c.ID, strings.ReplaceAll(c.State, "_", " "))
		fmt.Fprintf(cl.out, "  %s\n", c.Summary)
		if c.Why != "" {
			fmt.Fprintf(cl.out, "  why: %s\n", c.Why)
		}
		fmt.Fprintf(cl.out, "  %s, %s\n", c.Type, changeWhere(c))
		fmt.Fprintf(cl.out, "  started by %s; made by %s\n", c.Starter, strings.Join(c.Authors, ", "))
		for _, r := range c.RiskReasons {
			fmt.Fprintf(cl.out, "  risk +%d  %s\n", r.Weight, r.Rule)
		}
		if c.BackOut != "" {
			fmt.Fprintf(cl.out, "  back-out: %s\n", c.BackOut)
		}
		if c.Result != "" {
			fmt.Fprintf(cl.out, "  result: %s\n", strings.ReplaceAll(c.Result, "_", " "))
		}
		for _, e := range v.Events {
			fmt.Fprintf(cl.out, "  %s  %-12s %s %s\n", changeTime(e.At), e.Kind, e.Actor, e.Detail)
		}
	})
}
