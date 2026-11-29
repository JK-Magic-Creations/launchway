package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
)

const dashboardUsage = `usage: launchway dashboard <command>

  show     [--role R] [--level L --id X]
                                      your Home widgets, and the default of your role; with --level project|application|environment|repository|pipeline and --id, the layout at that level (set, reset and widgets take the same flags)
  widgets                             the catalog: each widget's question, sizes, levels and whether it follows the viewing
  set      FILE [--role R]            replace your arrangement with a JSON document: {"widgets":[{"id":"needs","size":"m"}],"viewing":"team","period":30}
  reset    [--role R]                 go back to your role's default
  role     show|set|reset R [FILE]    the default of a role (developer, team-lead, approver, administrator); an administrator changes it
  shared   show|share|unshare P [FILE] [--name N]
                                      the layout shared with a Project: show it, share yours (or FILE) with it, stop sharing (the lead of the Project)
  use      P [--follow]               take the layout a Project shares: a copy of your own, or with --follow kept in sync until you arrange your own
  unfollow                            stop following; what you see stays as your own
  widget   list|create|update|delete|data [ID] [FILE]
                                      custom widgets: a definition (title, view, sizes, audience, source: a query, an Insights measure or a lookup step)

Your own arrangement affects nobody else. A role's default is what a person sees until they arrange their own.
`

func cmdDashboard(args []string) error {
	return runClient(func() error {
		if len(args) == 0 {
			fmt.Fprint(os.Stderr, dashboardUsage)
			return cliErr{exitUsage, ""}
		}
		c, err := loadCredentials()
		if err != nil {
			return err
		}
		cl := newClient(c, os.Stdout)
		fs := flag.NewFlagSet("dashboard "+args[0], flag.ContinueOnError)
		role := fs.String("role", "", "developer, team-lead, approver or administrator")
		level := fs.String("level", "", "a level below Home: project, application, environment, repository or pipeline")
		levelID := fs.String("id", "", "with --level: what the layout is for, such as web or web/prod")
		follow := fs.Bool("follow", false, "use: keep the shared layout in sync instead of copying it")
		name := fs.String("name", "", "shared share: what the shared layout is called")
		rest, err := parseArgs(fs, args[1:])
		if err != nil {
			return err
		}
		q := ""
		if *role != "" {
			q = "?role=" + url.QueryEscape(*role)
		}
		if *level != "" {
			sep := "?"
			if q != "" {
				sep = "&"
			}
			q += sep + "level=" + url.QueryEscape(*level) + "&id=" + url.QueryEscape(*levelID)
		}
		var out json.RawMessage
		call := func(method, path string, body any) error {
			if err := cl.call(method, path, body, &out); err != nil {
				return err
			}
			return cl.print(out, true, func() {})
		}
		readDoc := func(name string) (json.RawMessage, error) {
			f, err := os.Open(name)
			if err != nil {
				return nil, err
			}
			defer f.Close()
			b, err := io.ReadAll(io.LimitReader(f, 1<<20))
			return b, err
		}
		usage := func() error { fmt.Fprint(os.Stderr, dashboardUsage); return cliErr{exitUsage, ""} }
		switch args[0] {
		case "show":
			return call("GET", "/api/v1/me/dashboard"+q, nil)
		case "widgets":
			if *level != "" {
				return call("GET", "/api/v1/dashboard/widgets?level="+url.QueryEscape(*level), nil)
			}
			return call("GET", "/api/v1/dashboard/widgets", nil)
		case "reset":
			return call("DELETE", "/api/v1/me/dashboard"+q, nil)
		case "set":
			if len(rest) != 1 {
				return usage()
			}
			doc, err := readDoc(rest[0])
			if err != nil {
				return err
			}
			return call("PUT", "/api/v1/me/dashboard"+q, doc)
		case "use":
			if len(rest) != 1 {
				return usage()
			}
			mode := "adopt"
			if *follow {
				mode = "follow"
			}
			return call("POST", "/api/v1/me/dashboard/shared"+q, map[string]string{"project": rest[0], "mode": mode})
		case "unfollow":
			return call("DELETE", "/api/v1/me/dashboard/shared"+q, nil)
		case "shared":
			if len(rest) < 2 {
				return usage()
			}
			p := "/api/v1/projects/" + url.PathEscape(rest[1]) + "/dashboard"
			switch {
			case rest[0] == "show" && len(rest) == 2:
				return call("GET", p, nil)
			case rest[0] == "unshare" && len(rest) == 2:
				return call("DELETE", p, nil)
			case rest[0] == "share" && len(rest) <= 3:
				b := map[string]any{"name": *name}
				if len(rest) == 3 {
					doc, err := readDoc(rest[2])
					if err != nil {
						return err
					}
					b["layout"] = doc
				}
				return call("PUT", p, b)
			}
		case "widget":
			if len(rest) < 1 {
				return usage()
			}
			const base = "/api/v1/dashboard/custom-widgets"
			switch {
			case rest[0] == "list" && len(rest) == 1:
				return call("GET", base, nil)
			case rest[0] == "data" && len(rest) == 2:
				return call("GET", base+"/"+url.PathEscape(rest[1])+"/data", nil)
			case rest[0] == "delete" && len(rest) == 2:
				return call("DELETE", base+"/"+url.PathEscape(rest[1]), nil)
			case rest[0] == "create" && len(rest) == 2:
				doc, err := readDoc(rest[1])
				if err != nil {
					return err
				}
				return call("POST", base, doc)
			case rest[0] == "update" && len(rest) == 3:
				doc, err := readDoc(rest[2])
				if err != nil {
					return err
				}
				return call("PUT", base+"/"+url.PathEscape(rest[1]), doc)
			}
		case "role":
			if len(rest) < 2 {
				return usage()
			}
			p := "/api/v1/dashboards/roles/" + url.PathEscape(rest[1])
			switch {
			case rest[0] == "show" && len(rest) == 2:
				return call("GET", p, nil)
			case rest[0] == "reset" && len(rest) == 2:
				return call("DELETE", p, nil)
			case rest[0] == "set" && len(rest) == 3:
				doc, err := readDoc(rest[2])
				if err != nil {
					return err
				}
				return call("PUT", p, doc)
			}
		}
		return usage()
	})
}
