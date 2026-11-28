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

const inventoryUsage = `Usage:
  launchway inventory list [--json]                       the Projects with owner, support group, business application and health
  launchway inventory show PROJECT [--json]               one Project: facts, components, what is launched where, changes and incidents
  launchway inventory set PROJECT [--owner P] [--support-group G] [--business-application B] [--cmdb-id ID] [--pci on|off] [--organization O]
  launchway inventory components [--project P] [--unassigned] [--pending] [--json]
  launchway inventory component set ID [--cmdb-id ID] [--allow ENV,ENV...]   the environments a component may launch to (none: no limit)
  launchway inventory confirm ID PROJECT                  count a link a repository's file or a rule proposed (they wait until then)
  launchway inventory assign ID PROJECT [--home]          put a component under a Project
  launchway inventory unassign ID PROJECT                 take it out, and keep rules from putting it back
  launchway inventory suggest ID [--json]                 the Projects a component might belong to, best first
  launchway inventory rules list [--json]
  launchway inventory rules add --kind cmdb|topic|name --pattern P --project PROJECT
  launchway inventory rules delete ID
  launchway inventory connection get [--json]
  launchway inventory connection set --provider builtin|servicenow|rest|code [--config FILE] [--secret-file FILE]
  launchway inventory sync [--json]                       refresh the built-in inventory and read the CMDB in charge
  launchway inventory services                            the application services the CMDB holds
  launchway inventory import CMDB_ID [--name PROJECT]     make a Project from an application service
  launchway inventory differences [--all] [--json]        what a sync found different and left alone
  launchway inventory differences resolve ID
  launchway inventory change add PROJECT [--number N] [--summary TEXT] [--component ID] [--run ID] [--file]
  launchway inventory incident add PROJECT --title TEXT [--number N] [--severity S] [--component ID] [--caused-by CHANGE] [--file]
  launchway inventory incident close ID
  launchway inventory evidence PROJECT [--from DATE] [--to DATE] [--format zip|ndjson] [--out FILE]   an evidence pack (administrators and the Project's owner)

Credentials are read from a file (--secret-file) or from standard input when it is -, never from an argument. A Project is
an application service; --file opens the change record or incident in the CMDB in charge.
`

func cmdInventory(args []string) error {
	return runClient(func() error {
		if len(args) == 0 {
			fmt.Fprint(os.Stderr, inventoryUsage)
			return cliErr{exitUsage, ""}
		}
		c, err := loadCredentials()
		if err != nil {
			return err
		}
		return newClient(c, os.Stdout).inventory(args)
	})
}

func (cl *client) inventory(args []string) error {
	rest := args[1:]
	switch args[0] {
	case "list":
		return cl.invList(rest)
	case "show":
		return cl.invShow(rest)
	case "set":
		return cl.invSet(rest)
	case "components":
		return cl.invComponents(rest)
	case "component":
		return cl.invComponentSet(rest)
	case "assign", "unassign", "confirm":
		return cl.invAssign(args[0], rest)
	case "suggest":
		return cl.invSimpleGet("inventory suggest ID", rest, func(id string) string { return "/api/v1/inventory/components/" + url.PathEscape(id) + "/suggestions" })
	case "rules":
		return cl.invRules(rest)
	case "connection":
		return cl.invConnection(rest)
	case "sync":
		return cl.invSimplePost("inventory sync", "/api/v1/inventory/sync", rest)
	case "services":
		return cl.invSimpleGet("inventory services", nil, func(string) string { return "/api/v1/inventory/services" })
	case "import":
		return cl.invImport(rest)
	case "differences":
		return cl.invDifferences(rest)
	case "change", "incident":
		return cl.invRecord(args[0], rest)
	case "evidence":
		return cl.invEvidence(rest)
	}
	return usageErr("unknown command inventory %s\n\n%s", args[0], inventoryUsage)
}

func (cl *client) invShowJSON(v any) error {
	b, _ := json.MarshalIndent(v, "", "  ")
	fmt.Fprintln(cl.out, string(b))
	return nil
}

func (cl *client) invList(args []string) error {
	fs := flag.NewFlagSet("inventory list", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	if _, err := parseArgs(fs, args); err != nil {
		return err
	}
	var v struct {
		Projects []struct {
			Name                string `json:"name"`
			Owner               string `json:"owner"`
			BusinessApplication string `json:"business_application"`
			CMDBID              string `json:"cmdb_id"`
			Health              string `json:"health"`
			PCIScope            bool   `json:"pci_scope"`
			Flights             int    `json:"flights"`
			Components          int    `json:"components"`
		} `json:"projects"`
		Unassigned int `json:"unassigned"`
		Conflicts  int `json:"conflicts"`
	}
	var raw json.RawMessage
	if err := cl.call("GET", "/api/v1/inventory", nil, &raw); err != nil {
		return err
	}
	_ = json.Unmarshal(raw, &v)
	return cl.print(json.RawMessage(raw), *asJSON, func() {
		for _, p := range v.Projects {
			pci := ""
			if p.PCIScope {
				pci = " PCI"
			}
			fmt.Fprintf(cl.out, "%-24s owner %-14s %-12s %-18s %3d Repositories %3d components %s%s\n", p.Name, orDash(p.Owner), p.Health, orDash(p.BusinessApplication), p.Flights, p.Components, p.CMDBID, pci)
		}
		fmt.Fprintf(cl.out, "%d components under no Project; %d differences from the CMDB waiting.\n", v.Unassigned, v.Conflicts)
	})
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func (cl *client) invShow(args []string) error {
	fs := flag.NewFlagSet("inventory show", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	pos, err := parseArgs(fs, args)
	if err != nil || len(pos) != 1 {
		return usageErr("launchway inventory show PROJECT [--json]")
	}
	var v map[string]any
	if err := cl.call("GET", "/api/v1/units/"+url.PathEscape(pos[0])+"/inventory", nil, &v); err != nil {
		return err
	}
	return cl.print(v, *asJSON, func() {
		svc, _ := v["service"].(map[string]any)
		fmt.Fprintf(cl.out, "%s: owner %v, support group %v, business application %v, CMDB id %v, PCI %v\n", pos[0], dashAny(svc["owner"]), dashAny(svc["support_group"]),
			dashAny(svc["business_application"]), dashAny(svc["cmdb_id"]), svc["pci_scope"])
		comps, _ := v["components"].([]any)
		for _, c := range comps {
			m, _ := c.(map[string]any)
			fmt.Fprintf(cl.out, "  %-10s %-32s %-22s home %-14v may launch to %v\n", m["kind"], m["name"], m["id"], dashAny(m["home_project"]), dashAny(m["allowed_environments"]))
		}
	})
}

func dashAny(v any) any {
	switch x := v.(type) {
	case nil:
		return "-"
	case string:
		return orDash(x)
	case []any:
		if len(x) == 0 {
			return "anywhere"
		}
	}
	return v
}

func (cl *client) invSet(args []string) error {
	fs := flag.NewFlagSet("inventory set", flag.ContinueOnError)
	owner := fs.String("owner", "", "the person accountable (the ATC)")
	group := fs.String("support-group", "", "the support group")
	biz := fs.String("business-application", "", "the business application")
	cmdb := fs.String("cmdb-id", "", "the application service's id in the CMDB")
	pci := fs.String("pci", "", "on or off: whether it is in the scope of card-data rules")
	org := fs.String("organization", "", "the business unit")
	pos, err := parseArgs(fs, args)
	if err != nil || len(pos) != 1 {
		return usageErr("launchway inventory set PROJECT [flags]")
	}
	body := map[string]any{}
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "owner":
			body["owner"] = *owner
		case "support-group":
			body["support_group"] = *group
		case "business-application":
			body["business_application"] = *biz
		case "cmdb-id":
			body["cmdb_id"] = *cmdb
		case "organization":
			body["organization"] = *org
		case "pci":
			body["pci_scope"] = *pci == "on"
		}
	})
	if *pci != "" && *pci != "on" && *pci != "off" {
		return usageErr("--pci is on or off")
	}
	var out map[string]any
	if err := cl.call("PUT", "/api/v1/units/"+url.PathEscape(pos[0])+"/service", body, &out); err != nil {
		return err
	}
	fmt.Fprintf(cl.out, "Saved the facts of %s.\n", pos[0])
	return nil
}

func (cl *client) invComponents(args []string) error {
	fs := flag.NewFlagSet("inventory components", flag.ContinueOnError)
	project := fs.String("project", "", "only this Project's components")
	un := fs.Bool("unassigned", false, "only components no Project holds")
	pend := fs.Bool("pending", false, "the links that wait for confirmation")
	asJSON := fs.Bool("json", false, "print JSON")
	if _, err := parseArgs(fs, args); err != nil {
		return err
	}
	q := url.Values{}
	if *project != "" {
		q.Set("project", *project)
	}
	if *un {
		q.Set("unassigned", "1")
	}
	if *pend {
		q.Set("pending", "1")
	}
	if *pend {
		var waiting any
		if err := cl.call("GET", "/api/v1/inventory/components?"+q.Encode(), nil, &waiting); err != nil {
			return err
		}
		return cl.invShowJSON(waiting)
	}
	var v struct {
		Components []struct {
			ID, Kind, Name, Source string
			CMDBID                 string   `json:"cmdb_id"`
			Home                   string   `json:"home_project"`
			Projects               []string `json:"projects"`
			Allowed                []string `json:"allowed_environments"`
		} `json:"components"`
	}
	if err := cl.call("GET", "/api/v1/inventory/components?"+q.Encode(), nil, &v); err != nil {
		return err
	}
	return cl.print(v, *asJSON, func() {
		for _, c := range v.Components {
			fmt.Fprintf(cl.out, "%-22s %-10s %-32s home %-14s in %v  CMDB %s\n", c.ID, c.Kind, c.Name, orDash(c.Home), c.Projects, orDash(c.CMDBID))
		}
		if len(v.Components) == 0 {
			fmt.Fprintln(cl.out, "No components.")
		}
	})
}

func (cl *client) invComponentSet(args []string) error {
	if len(args) == 0 || args[0] != "set" {
		return usageErr("launchway inventory component set ID [--cmdb-id ID] [--allow ENV,ENV]")
	}
	fs := flag.NewFlagSet("inventory component set", flag.ContinueOnError)
	cmdb := fs.String("cmdb-id", "", "the component's id in the CMDB")
	allow := fs.String("allow", "", "the environments it may launch to, comma separated; empty removes the limit")
	pos, err := parseArgs(fs, args[1:])
	if err != nil || len(pos) != 1 {
		return usageErr("launchway inventory component set ID [--cmdb-id ID] [--allow ENV,ENV]")
	}
	body := map[string]any{}
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "cmdb-id":
			body["cmdb_id"] = *cmdb
		case "allow":
			list := []string{}
			for _, e := range strings.Split(*allow, ",") {
				if e = strings.TrimSpace(e); e != "" {
					list = append(list, e)
				}
			}
			body["allowed_environments"] = list
		}
	})
	var out map[string]any
	if err := cl.call("PUT", "/api/v1/inventory/components/"+url.PathEscape(pos[0]), body, &out); err != nil {
		return err
	}
	fmt.Fprintf(cl.out, "Saved %s.\n", pos[0])
	return nil
}

func (cl *client) invAssign(verb string, args []string) error {
	fs := flag.NewFlagSet("inventory "+verb, flag.ContinueOnError)
	home := fs.Bool("home", false, "make this Project the component's home")
	pos, err := parseArgs(fs, args)
	if err != nil || len(pos) != 2 {
		return usageErr("launchway inventory %s ID PROJECT", verb)
	}
	var out map[string]any
	if err := cl.call("POST", "/api/v1/inventory/components/"+url.PathEscape(pos[0])+"/"+verb, map[string]any{"project": pos[1], "home": *home}, &out); err != nil {
		return err
	}
	fmt.Fprintf(cl.out, "Done: %s %s %s.\n", verb, pos[0], pos[1])
	return nil
}

func (cl *client) invSimpleGet(use string, args []string, path func(id string) string) error {
	fs := flag.NewFlagSet(use, flag.ContinueOnError)
	asJSON := fs.Bool("json", true, "print JSON")
	pos, err := parseArgs(fs, args)
	if err != nil || (strings.Contains(use, "ID") && len(pos) != 1) {
		return usageErr("launchway %s", use)
	}
	id := ""
	if len(pos) > 0 {
		id = pos[0]
	}
	var v any
	if err := cl.call("GET", path(id), nil, &v); err != nil {
		return err
	}
	_ = asJSON
	return cl.invShowJSON(v)
}

func (cl *client) invSimplePost(use, path string, args []string) error {
	fs := flag.NewFlagSet(use, flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	if _, err := parseArgs(fs, args); err != nil {
		return err
	}
	var v map[string]any
	if err := cl.call("POST", path, nil, &v); err != nil {
		return err
	}
	return cl.print(v, *asJSON, func() {
		fmt.Fprintf(cl.out, "Synced with %v: %v services, %v components, %v created here, %v made in the CMDB, %v differences left alone.\n",
			v["provider"], v["services"], v["components"], v["created"], v["pushed"], v["conflicts"])
		if notes, _ := v["notes"].([]any); len(notes) > 0 {
			for _, n := range notes {
				fmt.Fprintf(cl.out, "  note: %v\n", n)
			}
		}
	})
}

func (cl *client) invRules(args []string) error {
	if len(args) == 0 {
		return usageErr("%s", inventoryUsage)
	}
	switch args[0] {
	case "list":
		return cl.invSimpleGet("inventory rules list", args[1:], func(string) string { return "/api/v1/inventory/rules" })
	case "add":
		fs := flag.NewFlagSet("inventory rules add", flag.ContinueOnError)
		kind := fs.String("kind", "", "cmdb, topic or name")
		pattern := fs.String("pattern", "", "what to match; * and ? work")
		project := fs.String("project", "", "the Project to put the matching repositories under")
		if _, err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		var out map[string]any
		if err := cl.call("POST", "/api/v1/inventory/rules", map[string]any{"kind": *kind, "pattern": *pattern, "project": *project}, &out); err != nil {
			return err
		}
		fmt.Fprintln(cl.out, "Added the rule and refreshed the inventory.")
		return nil
	case "delete":
		if len(args) != 2 {
			return usageErr("launchway inventory rules delete ID")
		}
		return cl.call("DELETE", "/api/v1/inventory/rules/"+url.PathEscape(args[1]), nil, nil)
	}
	return usageErr("unknown command inventory rules %s\n\n%s", args[0], inventoryUsage)
}

// readSecretFile reads a file, or standard input for -.
func readSecretFile(path string) (json.RawMessage, error) {
	var b []byte
	var err error
	if path == "-" {
		b, err = io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
	} else {
		b, err = os.ReadFile(path) //nolint:gosec // G304: the person's own file
	}
	if err != nil {
		return nil, usageErr("%v", err)
	}
	if !json.Valid(b) {
		return nil, usageErr("%s is not JSON", path)
	}
	return b, nil
}

func (cl *client) invConnection(args []string) error {
	if len(args) == 0 {
		return usageErr("%s", inventoryUsage)
	}
	switch args[0] {
	case "get":
		return cl.invSimpleGet("inventory connection get", args[1:], func(string) string { return "/api/v1/inventory/connection" })
	case "set":
		fs := flag.NewFlagSet("inventory connection set", flag.ContinueOnError)
		provider := fs.String("provider", "", "builtin, servicenow, rest or code")
		config := fs.String("config", "", "a JSON file with the connection's settings")
		secret := fs.String("secret-file", "", "a JSON file with the credentials, or - for standard input")
		if _, err := parseArgs(fs, args[1:]); err != nil {
			return err
		}
		body := map[string]any{"provider": *provider}
		if *config != "" {
			c, err := readSecretFile(*config)
			if err != nil {
				return err
			}
			body["config"] = c
		}
		if *secret != "" {
			s, err := readSecretFile(*secret)
			if err != nil {
				return err
			}
			body["secret"] = s
		}
		var out map[string]any
		if err := cl.call("PUT", "/api/v1/inventory/connection", body, &out); err != nil {
			return err
		}
		fmt.Fprintf(cl.out, "%s is in charge of the inventory.\n", *provider)
		return nil
	}
	return usageErr("unknown command inventory connection %s\n\n%s", args[0], inventoryUsage)
}

func (cl *client) invImport(args []string) error {
	fs := flag.NewFlagSet("inventory import", flag.ContinueOnError)
	name := fs.String("name", "", "the new Project's name; by default made from the service's name")
	pos, err := parseArgs(fs, args)
	if err != nil || len(pos) != 1 {
		return usageErr("launchway inventory import CMDB_ID [--name PROJECT]")
	}
	var out struct {
		Project string `json:"project"`
	}
	if err := cl.call("POST", "/api/v1/inventory/import", map[string]any{"cmdb_id": pos[0], "name": *name}, &out); err != nil {
		return err
	}
	fmt.Fprintf(cl.out, "Made the Project %s from the application service %s.\n", out.Project, pos[0])
	return nil
}

func (cl *client) invDifferences(args []string) error {
	if len(args) > 0 && args[0] == "resolve" {
		if len(args) != 2 {
			return usageErr("launchway inventory differences resolve ID")
		}
		return cl.call("POST", "/api/v1/inventory/conflicts/"+url.PathEscape(args[1])+"/resolve", nil, nil)
	}
	fs := flag.NewFlagSet("inventory differences", flag.ContinueOnError)
	all := fs.Bool("all", false, "include the ones dealt with")
	asJSON := fs.Bool("json", false, "print JSON")
	if _, err := parseArgs(fs, args); err != nil {
		return err
	}
	q := ""
	if *all {
		q = "?all=1"
	}
	var v struct {
		Conflicts []struct {
			ID, Entity, Key, Field, Ours, Theirs string
			FoundAt                              int64 `json:"found_at"`
		} `json:"conflicts"`
	}
	if err := cl.call("GET", "/api/v1/inventory/conflicts"+q, nil, &v); err != nil {
		return err
	}
	return cl.print(v, *asJSON, func() {
		for _, c := range v.Conflicts {
			fmt.Fprintf(cl.out, "%-20s %s %s %s: here %q, there %q (%s)\n", c.ID, c.Entity, c.Key, c.Field, c.Ours, c.Theirs, time.UnixMilli(c.FoundAt).Format(time.DateTime))
		}
		if len(v.Conflicts) == 0 {
			fmt.Fprintln(cl.out, "No differences waiting.")
		}
	})
}

func (cl *client) invRecord(kind string, args []string) error {
	if kind == "incident" && len(args) > 0 && args[0] == "close" {
		if len(args) != 2 {
			return usageErr("launchway inventory incident close ID")
		}
		return cl.call("POST", "/api/v1/inventory/incidents/"+url.PathEscape(args[1])+"/close", nil, nil)
	}
	if len(args) == 0 || args[0] != "add" {
		return usageErr("launchway inventory %s add PROJECT [flags]", kind)
	}
	fs := flag.NewFlagSet("inventory "+kind+" add", flag.ContinueOnError)
	number := fs.String("number", "", "the number it was given elsewhere")
	summary := fs.String("summary", "", "what is changing")
	title := fs.String("title", "", "what happened")
	severity := fs.String("severity", "", "the incident's severity")
	component := fs.String("component", "", "the component it is about")
	run := fs.String("run", "", "the Flight a change covered")
	cause := fs.String("caused-by", "", "the change likely to have caused the incident")
	file := fs.Bool("file", false, "open it in the CMDB in charge and keep its number")
	pos, err := parseArgs(fs, args[1:])
	if err != nil || len(pos) != 1 {
		return usageErr("launchway inventory %s add PROJECT [flags]", kind)
	}
	var body map[string]any
	path := "/api/v1/units/" + url.PathEscape(pos[0])
	if kind == "change" {
		body = map[string]any{"external_id": *number, "summary": *summary, "component_id": *component, "run_id": *run, "file": *file}
		path += "/changes"
	} else {
		body = map[string]any{"external_id": *number, "title": *title, "severity": *severity, "component_id": *component, "caused_by": *cause, "file": *file}
		path += "/incidents"
	}
	var out map[string]any
	if err := cl.call("POST", path, body, &out); err != nil {
		return err
	}
	fmt.Fprintf(cl.out, "Recorded %s %v (%v).\n", kind, out["id"], dashAny(out["external_id"]))
	return nil
}

func (cl *client) invEvidence(args []string) error {
	fs := flag.NewFlagSet("inventory evidence", flag.ContinueOnError)
	from := fs.String("from", "", "the start of the period (a date); default 90 days ago")
	to := fs.String("to", "", "the end of the period (a date, whole day included); default now")
	format := fs.String("format", "zip", "zip or ndjson")
	out := fs.String("out", "", "write to this file; default evidence-PROJECT.zip, or standard output for ndjson")
	pos, err := parseArgs(fs, args)
	if err != nil || len(pos) != 1 {
		return usageErr("launchway inventory evidence PROJECT [--from DATE] [--to DATE] [--format zip|ndjson] [--out FILE]")
	}
	q := url.Values{"format": {*format}}
	if *from != "" {
		q.Set("from", *from)
	}
	if *to != "" {
		q.Set("to", *to)
	}
	var w io.Writer = cl.out
	path := *out
	if path == "" && *format == "zip" {
		path = "evidence-" + pos[0] + ".zip"
	}
	if path != "" {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // G304: the person's own path
		if err != nil {
			return usageErr("%v", err)
		}
		defer f.Close()
		w = f
	}
	if err := cl.stream("/api/v1/units/"+url.PathEscape(pos[0])+"/evidence?"+q.Encode(), w); err != nil {
		return err
	}
	if path != "" {
		fmt.Fprintf(os.Stderr, "Wrote %s.\n", path)
	}
	return nil
}
