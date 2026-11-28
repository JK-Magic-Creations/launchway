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

  show     [--role R]                 your Home widgets, and the default of your role
  widgets                             the catalog: each widget's sizes, scopes and data source
  set      FILE [--role R]            replace your arrangement with a JSON document: {"widgets":[{"id":"needs","size":"m","scope":"mine"}]}
  reset    [--role R]                 go back to your role's default
  role     show|set|reset R [FILE]    the default of a role (developer, team-lead, approver, administrator); an administrator changes it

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
		rest, err := parseArgs(fs, args[1:])
		if err != nil {
			return err
		}
		q := ""
		if *role != "" {
			q = "?role=" + url.QueryEscape(*role)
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
