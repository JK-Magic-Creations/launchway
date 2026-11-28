package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"
)

const changeUsage = `Usage:
  launchway change list [--project P] [--repository R] [--environment E] [--state S] [--open] [--limit N] [--json]
  launchway change show ID [--json]
  launchway change approve ID [--comment TEXT]       give a Clearance (not the person who made it; a high risk needs the board's quorum)
  launchway change reject ID [--comment TEXT]        refuse it: the Launch ends
  launchway change cancel ID [--reason TEXT]         withdraw a change that waits for a Clearance: the Launch ends
  launchway change emergency ID --reason TEXT        make it an emergency (administrators): it goes on at once, and must be reviewed afterwards
  launchway change review ID [--note TEXT]           review an emergency change (not the person who made it)
  launchway change overdue                           emergency changes nobody has reviewed in time
  launchway change policy show [--json]              the risk rules, thresholds and who clears
  launchway change policy set --file FILE            replace the policy (JSON; every rule's condition is CEL)
  launchway change templates [--json]                the standard changes, as last read from Git
  launchway change calendar [--from DATE] [--to DATE] [--environment E] [--project P] [--json]   changes by day, with the windows and the freezes
  launchway change freezes list [--json]             the freezes that have not ended
  launchway change freezes add --from DATE --to DATE --reason TEXT [--environment E]   hold Launches (administrators)
  launchway change freezes remove ID                 lift a freeze: the Launches it held go on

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
	Authors  []string `json:"authors"`
	Evidence struct {
		Unmapped []string `json:"unmapped_authors"`
	} `json:"evidence"`
}

func (cl *client) change(args []string) error {
	rest := args[1:]
	switch args[0] {
	case "list":
		return cl.changeList(rest)
	case "show":
		return cl.changeShow(rest)
	case "approve", "reject":
		return cl.changeAct(args[0], "comment", rest)
	case "cancel", "emergency":
		return cl.changeAct(args[0], "reason", rest)
	case "review":
		return cl.changeAct("review", "note", rest)
	case "overdue":
		return cl.changeList(append([]string{"--overdue-review"}, rest...))
	case "policy":
		return cl.changePolicy(rest)
	case "templates":
		return cl.changeTemplates(rest)
	case "calendar":
		return cl.changeCalendar(rest)
	case "freezes":
		return cl.changeFreezes(rest)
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
	overdue := fs.Bool("overdue-review", false, "only emergency changes nobody has reviewed in time")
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
	if *overdue {
		q.Set("overdue_review", "1")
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
		if len(c.Evidence.Unmapped) > 0 {
			fmt.Fprintf(cl.out, "  commit authors not known as people: %s\n", strings.Join(c.Evidence.Unmapped, ", "))
		}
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

// changeAct posts one of the actions on a change; the text flag is named for what the action takes.
func (cl *client) changeAct(action, field string, args []string) error {
	fs := flag.NewFlagSet("change "+action, flag.ContinueOnError)
	text := fs.String(field, "", "words for the record")
	asJSON := fs.Bool("json", false, "print JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usageErr("usage: launchway change %s ID --%s TEXT", action, field)
	}
	if action == "emergency" && strings.TrimSpace(*text) == "" {
		return usageErr("an emergency change needs a reason: launchway change emergency ID --reason TEXT")
	}
	var raw json.RawMessage
	if err := cl.call("POST", "/api/v1/changes/"+url.PathEscape(pos[0])+"/"+action, map[string]string{field: *text}, &raw); err != nil {
		return err
	}
	return cl.print(raw, *asJSON, func() {
		var v struct {
			State  string `json:"state"`
			Change struct {
				State string `json:"state"`
			} `json:"change"`
			Done      bool       `json:"done"`
			Needed    int        `json:"approvals_needed"`
			Approvals []struct{} `json:"approvals"`
		}
		_ = json.Unmarshal(raw, &v)
		state := nonEmptyText(v.State, v.Change.State)
		switch {
		case action == "approve" && !v.Done:
			fmt.Fprintf(cl.out, "%s: %d of %d Clearances given\n", pos[0], len(v.Approvals), v.Needed)
		default:
			fmt.Fprintf(cl.out, "%s: %s\n", pos[0], strings.ReplaceAll(state, "_", " "))
		}
	})
}

func (cl *client) changePolicy(args []string) error {
	if len(args) == 0 {
		return usageErr("usage: launchway change policy show|set\n\n%s", changeUsage)
	}
	switch args[0] {
	case "show":
		fs := flag.NewFlagSet("change policy show", flag.ContinueOnError)
		asJSON := fs.Bool("json", false, "print JSON")
		if _, err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		var raw json.RawMessage
		if err := cl.call("GET", "/api/v1/change-policy", nil, &raw); err != nil {
			return err
		}
		var v struct {
			Policy struct {
				Rules []struct {
					Name   string `json:"name"`
					Weight int    `json:"weight"`
					When   string `json:"when"`
				} `json:"rules"`
				MediumAt int `json:"medium_at"`
				HighAt   int `json:"high_at"`
			} `json:"policy"`
			Default bool `json:"default"`
		}
		_ = json.Unmarshal(raw, &v)
		return cl.print(raw, *asJSON, func() {
			src := "set by the Organization"
			if v.Default {
				src = "the defaults"
			}
			fmt.Fprintf(cl.out, "change policy (%s): medium from %d, high from %d\n", src, v.Policy.MediumAt, v.Policy.HighAt)
			for _, r := range v.Policy.Rules {
				fmt.Fprintf(cl.out, "  +%-3d %s: %s\n", r.Weight, r.Name, r.When)
			}
		})
	case "set":
		fs := flag.NewFlagSet("change policy set", flag.ContinueOnError)
		file := fs.String("file", "", "the policy, as a JSON file (- for standard input)")
		if _, err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if *file == "" {
			return usageErr("usage: launchway change policy set --file FILE")
		}
		var data []byte
		var err error
		if *file == "-" {
			data, err = io.ReadAll(os.Stdin)
		} else {
			data, err = os.ReadFile(*file)
		}
		if err != nil {
			return err
		}
		var body json.RawMessage = data
		if !json.Valid(body) {
			return usageErr("%s is not JSON", *file)
		}
		if err := cl.call("PUT", "/api/v1/change-policy", body, nil); err != nil {
			return err
		}
		fmt.Fprintln(cl.out, "change policy saved")
		return nil
	}
	return usageErr("unknown command change policy %s\n\n%s", args[0], changeUsage)
}

func (cl *client) changeTemplates(args []string) error {
	fs := flag.NewFlagSet("change templates", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	if _, err := parseArgs(fs, args); err != nil {
		return err
	}
	var raw json.RawMessage
	if err := cl.call("GET", "/api/v1/change-templates", nil, &raw); err != nil {
		return err
	}
	var list []struct {
		Name         string   `json:"name"`
		When         string   `json:"when"`
		Repositories []string `json:"repositories"`
		Version      string   `json:"version"`
	}
	_ = json.Unmarshal(raw, &list)
	return cl.print(raw, *asJSON, func() {
		if len(list) == 0 {
			fmt.Fprintln(cl.out, "no standard changes")
		}
		for _, t := range list {
			fmt.Fprintf(cl.out, "%s (%s): %s\n", t.Name, t.Version, t.When)
		}
	})
}

func (cl *client) changeCalendar(args []string) error {
	fs := flag.NewFlagSet("change calendar", flag.ContinueOnError)
	from := fs.String("from", "", "the start: a date such as 2026-12-01 (default a week ago)")
	to := fs.String("to", "", "the end (default 30 days ahead)")
	env := fs.String("environment", "", "only this Environment")
	project := fs.String("project", "", "only this Project's changes")
	asJSON := fs.Bool("json", false, "print JSON")
	if _, err := parseArgs(fs, args); err != nil {
		return err
	}
	q := url.Values{}
	for k, v := range map[string]string{"from": *from, "to": *to, "environment": *env, "project": *project} {
		if v != "" {
			q.Set(k, v)
		}
	}
	path := "/api/v1/change-calendar"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var raw json.RawMessage
	if err := cl.call("GET", path, nil, &raw); err != nil {
		return err
	}
	var v struct {
		Environments []struct {
			Name   string `json:"name"`
			Tier   string `json:"tier"`
			Change string `json:"change"`
			Window *struct {
				Words string `json:"words"`
			} `json:"window"`
			Hold *struct {
				Why string `json:"why"`
			} `json:"hold"`
		} `json:"environments"`
		Freezes []struct {
			ID, Environment, Reason string
			StartsAt                int64 `json:"starts_at"`
			EndsAt                  int64 `json:"ends_at"`
		} `json:"freezes"`
		Changes []changeRow `json:"changes"`
	}
	_ = json.Unmarshal(raw, &v)
	return cl.print(raw, *asJSON, func() {
		for _, e := range v.Environments {
			line := fmt.Sprintf("%s (%s, change %s)", e.Name, e.Tier, e.Change)
			if e.Window != nil {
				line += ": " + e.Window.Words
			}
			if e.Hold != nil {
				line += "; held now: " + e.Hold.Why
			}
			fmt.Fprintln(cl.out, line)
		}
		for _, f := range v.Freezes {
			fmt.Fprintf(cl.out, "freeze %s %s to %s on %s: %s\n", f.ID, changeTime(f.StartsAt), changeTime(f.EndsAt), nonEmptyText(f.Environment, "every Environment"), f.Reason)
		}
		for _, c := range v.Changes {
			fmt.Fprintf(cl.out, "%s  %s  %-18s %s %s %s\n", changeTime(c.CreatedAt), c.ID, strings.ReplaceAll(c.State, "_", " "), c.Repository, c.Version, changeWhere(c))
		}
	})
}

func (cl *client) changeFreezes(args []string) error {
	if len(args) == 0 {
		return usageErr("usage: launchway change freezes list|add|remove\n\n%s", changeUsage)
	}
	switch args[0] {
	case "list":
		fs := flag.NewFlagSet("change freezes list", flag.ContinueOnError)
		asJSON := fs.Bool("json", false, "print JSON")
		if _, err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		var raw json.RawMessage
		if err := cl.call("GET", "/api/v1/change-freezes", nil, &raw); err != nil {
			return err
		}
		var list []struct {
			ID          string `json:"id"`
			Environment string `json:"environment"`
			Reason      string `json:"reason"`
			StartsAt    int64  `json:"starts_at"`
			EndsAt      int64  `json:"ends_at"`
		}
		_ = json.Unmarshal(raw, &list)
		return cl.print(raw, *asJSON, func() {
			if len(list) == 0 {
				fmt.Fprintln(cl.out, "no freezes")
			}
			for _, f := range list {
				fmt.Fprintf(cl.out, "%s  %s to %s  %s: %s\n", f.ID, changeTime(f.StartsAt), changeTime(f.EndsAt), nonEmptyText(f.Environment, "every Environment"), f.Reason)
			}
		})
	case "add":
		fs := flag.NewFlagSet("change freezes add", flag.ContinueOnError)
		from := fs.String("from", "", "when it starts: a date such as 2026-12-20, or a time")
		to := fs.String("to", "", "when it ends")
		reason := fs.String("reason", "", "why")
		env := fs.String("environment", "", "the Environment it holds (default every one)")
		if _, err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		if *from == "" || *to == "" || strings.TrimSpace(*reason) == "" {
			return usageErr("usage: launchway change freezes add --from DATE --to DATE --reason TEXT [--environment E]")
		}
		var f struct {
			ID string `json:"id"`
		}
		if err := cl.call("POST", "/api/v1/change-freezes", map[string]string{"starts_at": *from, "ends_at": *to, "reason": *reason, "environment": *env}, &f); err != nil {
			return err
		}
		fmt.Fprintf(cl.out, "%s: Launches are held from %s to %s\n", f.ID, *from, *to)
		return nil
	case "remove":
		if len(args) != 2 {
			return usageErr("usage: launchway change freezes remove ID")
		}
		if err := cl.call("DELETE", "/api/v1/change-freezes/"+url.PathEscape(args[1]), nil, nil); err != nil {
			return err
		}
		fmt.Fprintf(cl.out, "%s lifted; the Launches it held go on\n", args[1])
		return nil
	}
	return usageErr("unknown command change freezes %s\n\n%s", args[0], changeUsage)
}
