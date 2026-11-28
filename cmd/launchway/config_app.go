package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// launchway config app ...: the configuration of an application (one service of
// a Repository) in each environment, kept under the same safeguards as feature
// toggles. See docs/guide/configuration-and-toggles.md.

const configAppUsage = `Application configuration (the same as the web page's Configuration tab):
  launchway config app list      REPOSITORY SERVICE [--env E] [--zone Z] [--json]   settings, with values and why when --env is given
  launchway config app define    REPOSITORY SERVICE NAME --type string|number|bool|json|duration|secret [--mode static|live]
                                 [--safe VALUE] [--min N] [--max N] [--regex RE] [--enum A,B] [--description D] [--reason R]
  launchway config app set       REPOSITORY SERVICE NAME --env E [--zone Z] [--owner application|repository] (--value V | --unset) --reason R
  launchway config app retreat   REPOSITORY SERVICE NAME --env E [--zone Z] [--reason R]   back to the safe value, or the one before; never held
  launchway config app explain   REPOSITORY SERVICE NAME --env E [--zone Z]                why a setting has its value
  launchway config app compare   REPOSITORY SERVICE --from E1 --to E2 [--json]            what differs between two environments
  launchway config app history   REPOSITORY SERVICE [--setting N] [--env E] [--json]
  launchway config app import    REPOSITORY SERVICE --env E --format env|configmap -f FILE [--apply] [--live] [--reason R]
  launchway config app render    REPOSITORY SERVICE --env E [--zone Z] [--format env|properties|json|yaml] [--step]   the static settings as a file
  launchway config app delivery  REPOSITORY SERVICE [--json]                              how settings are delivered, and drift
  launchway config app delivery-set REPOSITORY SERVICE --env E [--zone Z] -f SPEC.json    say how an environment receives them
  launchway config app waiting   REPOSITORY                                               changes that wait for an approval
  launchway config app approve|reject|withdraw|revert REPOSITORY CHANGE [--comment C]
  launchway config app keys list REPOSITORY SERVICE [--env E] | create REPOSITORY SERVICE --env E [--name N] [--kind server|client]
                              | rotate REPOSITORY SERVICE ID [--overlap-hours N] | revoke REPOSITORY SERVICE ID
`

func appPath(repo, service, tail string) string {
	return "/api/v1/projects/" + url.PathEscape(repo) + "/applications/" + url.PathEscape(service) + "/config" + tail
}

func (cl *client) configApp(args []string) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, configAppUsage)
		return cliErr{exitUsage, ""}
	}
	rest := args[1:]
	switch args[0] {
	case "list":
		return cl.appList(rest)
	case "define":
		return cl.appDefine(rest)
	case "set":
		return cl.appSet(rest)
	case "retreat":
		return cl.appRetreat(rest)
	case "explain":
		return cl.appGET(rest, "explain", true)
	case "compare":
		return cl.appCompare(rest)
	case "history":
		return cl.appHistory(rest)
	case "import":
		return cl.appImport(rest)
	case "render":
		return cl.appRender(rest)
	case "delivery":
		return cl.appDelivery(rest)
	case "delivery-set":
		return cl.appDeliverySet(rest)
	case "waiting":
		return cl.appWaiting(rest)
	case "approve", "reject", "withdraw", "revert":
		return cl.appChange(rest, args[0])
	case "keys":
		return cl.appKeys(rest)
	}
	fmt.Fprint(os.Stderr, configAppUsage)
	return cliErr{exitUsage, ""}
}

func (cl *client) appList(args []string) error {
	fs := flag.NewFlagSet("config app list", flag.ContinueOnError)
	env, zone := fs.String("env", "", "environment"), fs.String("zone", "", "zone")
	asJSON := fs.Bool("json", false, "print as JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return usageErr("launchway config app list REPOSITORY SERVICE [--env E] [--zone Z] [--json]")
	}
	var out struct {
		Settings []struct {
			Name, Type, Mode string
			Safe             any
		}
		Values []struct {
			Name  string
			Set   bool
			Value any
			Mode  string
			Why   struct{ Rule string }
		}
		Waiting []struct {
			ID                               int64
			Name, Environment, Actor, Reason string
		}
	}
	if err := cl.call("GET", appPath(pos[0], pos[1], "?"+url.Values{"environment": {*env}, "zone": {*zone}}.Encode()), nil, &out); err != nil {
		return err
	}
	return cl.print(out, *asJSON, func() {
		if len(out.Settings) == 0 {
			fmt.Fprintln(cl.out, "No settings yet. Make one with: launchway config app define REPOSITORY SERVICE NAME --type string")
		}
		vals := map[string]int{}
		for i, v := range out.Values {
			vals[v.Name] = i
		}
		for _, s := range out.Settings {
			line := fmt.Sprintf("%-28s %-8s %-6s", s.Name, s.Type, s.Mode)
			if i, ok := vals[s.Name]; ok {
				if out.Values[i].Set {
					line += fmt.Sprintf(" = %v   (%s)", out.Values[i].Value, out.Values[i].Why.Rule)
				} else {
					line += " (no value here)"
				}
			}
			fmt.Fprintln(cl.out, line)
		}
		for _, w := range out.Waiting {
			fmt.Fprintf(cl.out, "waiting: change %d, %s in %s, asked by %s: %s\n", w.ID, w.Name, w.Environment, w.Actor, w.Reason)
		}
	})
}

func (cl *client) appDefine(args []string) error {
	fs := flag.NewFlagSet("config app define", flag.ContinueOnError)
	typ, mode := fs.String("type", "", "string, number, bool, json, duration or secret"), fs.String("mode", "", "static or live")
	safe, desc, reason := fs.String("safe", "", "the safe value"), fs.String("description", "", "what it is for"), fs.String("reason", "", "why")
	min, max := fs.String("min", "", "the smallest number"), fs.String("max", "", "the largest number")
	regex, enum := fs.String("regex", "", "a pattern the text must match"), fs.String("enum", "", "the allowed values, comma separated")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 3 || *typ == "" {
		return usageErr("launchway config app define REPOSITORY SERVICE NAME --type T [--mode M] [--safe V] [--min N] [--max N] [--regex RE] [--enum A,B] [--reason R]")
	}
	rules := map[string]any{}
	if *min != "" {
		f, err := strconv.ParseFloat(*min, 64)
		if err != nil {
			return usageErr("--min is a number")
		}
		rules["min"] = f
	}
	if *max != "" {
		f, err := strconv.ParseFloat(*max, 64)
		if err != nil {
			return usageErr("--max is a number")
		}
		rules["max"] = f
	}
	if *regex != "" {
		rules["regex"] = *regex
	}
	if *enum != "" {
		rules["enum"] = strings.Split(*enum, ",")
	}
	body := map[string]any{"type": *typ, "mode": *mode, "description": *desc, "rules": rules, "reason": *reason}
	if *safe != "" {
		body["safe"] = *safe
	}
	if err := cl.call("PUT", appPath(pos[0], pos[1], "/settings/"+url.PathEscape(pos[2])), body, new(any)); err != nil {
		return err
	}
	fmt.Fprintf(cl.out, "Defined %s of %s.\n", pos[2], pos[1])
	return nil
}

func (cl *client) appSet(args []string) error {
	fs := flag.NewFlagSet("config app set", flag.ContinueOnError)
	env, zone, owner := fs.String("env", "", "environment"), fs.String("zone", "", "zone"), fs.String("owner", "", "application or repository")
	value, reason := fs.String("value", "", "the value"), fs.String("reason", "", "why")
	unset := fs.Bool("unset", false, "remove the value of this place")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	given := false
	fs.Visit(func(f *flag.Flag) { given = given || f.Name == "value" })
	if len(pos) != 3 || (!given && !*unset) {
		return usageErr("launchway config app set REPOSITORY SERVICE NAME --env E (--value V | --unset) --reason R")
	}
	var out struct {
		Waiting bool
		Needs   string
		Change  struct{ ID int64 }
	}
	body := map[string]any{"environment": *env, "zone": *zone, "owner": *owner, "unset": *unset, "reason": *reason}
	if given {
		body["value"] = *value
	}
	if err := cl.call("PUT", appPath(pos[0], pos[1], "/values/"+url.PathEscape(pos[2])), body, &out); err != nil {
		return err
	}
	if out.Waiting {
		fmt.Fprintf(cl.out, "Waiting: change %d needs %s. Approve with: launchway config app approve %s %d\n", out.Change.ID, out.Needs, pos[0], out.Change.ID)
		return nil
	}
	fmt.Fprintf(cl.out, "Done: %s is changed (change %d).\n", pos[2], out.Change.ID)
	return nil
}

func (cl *client) appRetreat(args []string) error {
	fs := flag.NewFlagSet("config app retreat", flag.ContinueOnError)
	env, zone, reason := fs.String("env", "", "environment"), fs.String("zone", "", "zone"), fs.String("reason", "", "why")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 3 {
		return usageErr("launchway config app retreat REPOSITORY SERVICE NAME --env E [--reason R]")
	}
	var out struct{ Change struct{ ID int64 } }
	if err := cl.call("POST", appPath(pos[0], pos[1], "/retreat/"+url.PathEscape(pos[2])), map[string]any{"environment": *env, "zone": *zone, "reason": *reason}, &out); err != nil {
		return err
	}
	fmt.Fprintf(cl.out, "Done: %s went back (change %d, recorded; a retreat is never held for approval).\n", pos[2], out.Change.ID)
	return nil
}

func (cl *client) appGET(args []string, what string, withName bool) error {
	fs := flag.NewFlagSet("config app "+what, flag.ContinueOnError)
	env, zone := fs.String("env", "", "environment"), fs.String("zone", "", "zone")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 3 {
		return usageErr("launchway config app %s REPOSITORY SERVICE NAME --env E [--zone Z]", what)
	}
	var out struct {
		Name  string
		Set   bool
		Value any
		Why   struct {
			Rule     string
			Shadowed []struct {
				Layer struct{ Owner, Environment, Zone string }
				Why   string
			}
		}
	}
	if err := cl.call("GET", appPath(pos[0], pos[1], "/"+what+"/"+url.PathEscape(pos[2])+"?"+url.Values{"environment": {*env}, "zone": {*zone}}.Encode()), nil, &out); err != nil {
		return err
	}
	if !out.Set {
		fmt.Fprintf(cl.out, "%s has no value in %s: %s.\n", out.Name, *env, out.Why.Rule)
		return nil
	}
	fmt.Fprintf(cl.out, "%s = %v in %s\n%s.\n", out.Name, out.Value, *env, out.Why.Rule)
	for _, s := range out.Why.Shadowed {
		fmt.Fprintf(cl.out, "  shadowed: %s layer (env %q, zone %q): %s\n", s.Layer.Owner, s.Layer.Environment, s.Layer.Zone, s.Why)
	}
	return nil
}

func (cl *client) appCompare(args []string) error {
	fs := flag.NewFlagSet("config app compare", flag.ContinueOnError)
	from, to, zone := fs.String("from", "", "first environment"), fs.String("to", "", "second environment"), fs.String("zone", "", "zone")
	asJSON := fs.Bool("json", false, "print as JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 2 || *from == "" || *to == "" {
		return usageErr("launchway config app compare REPOSITORY SERVICE --from E1 --to E2")
	}
	var out struct {
		Changes []struct {
			Name, Kind string
			From, To   any
		}
		Same int
	}
	if err := cl.call("GET", appPath(pos[0], pos[1], "/compare?"+url.Values{"from": {*from}, "to": {*to}, "zone": {*zone}}.Encode()), nil, &out); err != nil {
		return err
	}
	return cl.print(out, *asJSON, func() {
		for _, c := range out.Changes {
			switch c.Kind {
			case "changed":
				fmt.Fprintf(cl.out, "~ %-28s %v -> %v\n", c.Name, c.From, c.To)
			case "added":
				fmt.Fprintf(cl.out, "+ %-28s only in %s: %v\n", c.Name, *to, c.To)
			default:
				fmt.Fprintf(cl.out, "- %-28s only in %s: %v\n", c.Name, *from, c.From)
			}
		}
		fmt.Fprintf(cl.out, "%d differ, %d the same.\n", len(out.Changes), out.Same)
	})
}

func (cl *client) appHistory(args []string) error {
	fs := flag.NewFlagSet("config app history", flag.ContinueOnError)
	setting, env := fs.String("setting", "", "only this setting"), fs.String("env", "", "only this environment")
	asJSON := fs.Bool("json", false, "print as JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return usageErr("launchway config app history REPOSITORY SERVICE [--setting N] [--env E]")
	}
	var out struct {
		Changes []struct {
			ID                                               int64
			At                                               int64
			Name, Environment, Action, Actor, Reason, Status string
			Old, New                                         any
			Retreat                                          bool
			ChangeRecord                                     string `json:"change_record"`
		}
	}
	if err := cl.call("GET", appPath(pos[0], pos[1], "/history?"+url.Values{"setting": {*setting}, "environment": {*env}}.Encode()), nil, &out); err != nil {
		return err
	}
	return cl.print(out, *asJSON, func() {
		for _, c := range out.Changes {
			extra := ""
			if c.Retreat {
				extra += " retreat"
			}
			if c.ChangeRecord != "" {
				extra += " record " + c.ChangeRecord
			}
			fmt.Fprintf(cl.out, "%d  %s %s in %s: %v -> %v  by %s (%s)%s  %s\n", c.ID, c.Action, c.Name, c.Environment, c.Old, c.New, c.Actor, c.Status, extra, c.Reason)
		}
	})
}

func (cl *client) appImport(args []string) error {
	fs := flag.NewFlagSet("config app import", flag.ContinueOnError)
	env, format, file, reason := fs.String("env", "", "environment"), fs.String("format", "env", "env or configmap"), fs.String("f", "", "the file"), fs.String("reason", "", "why")
	apply, live := fs.Bool("apply", false, "make the changes (otherwise only plan)"), fs.Bool("live", false, "make the settings live")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 2 || *env == "" || *file == "" {
		return usageErr("launchway config app import REPOSITORY SERVICE --env E --format env|configmap -f FILE [--apply] [--live] [--reason R]")
	}
	text, err := readFileOrStdin(*file)
	if err != nil {
		return err
	}
	var out struct {
		Items []struct {
			Name, Type, Result, Detail string
		}
	}
	if err := cl.call("POST", appPath(pos[0], pos[1], "/import"), map[string]any{"environment": *env, "format": *format, "text": text, "apply": *apply, "live": *live, "reason": *reason}, &out); err != nil {
		return err
	}
	for _, i := range out.Items {
		fmt.Fprintf(cl.out, "%-9s %-28s %-8s %s\n", i.Result, i.Name, i.Type, i.Detail)
	}
	if !*apply {
		fmt.Fprintln(cl.out, "Planned only: add --apply to make these changes.")
	}
	return nil
}

func readFileOrStdin(name string) (string, error) {
	var b []byte
	var err error
	if name == "-" {
		b, err = io.ReadAll(os.Stdin)
	} else {
		b, err = os.ReadFile(name)
	}
	if err != nil {
		return "", usageErr("%v", err)
	}
	return string(b), nil
}

func (cl *client) appRender(args []string) error {
	fs := flag.NewFlagSet("config app render", flag.ContinueOnError)
	env, zone, format := fs.String("env", "", "environment"), fs.String("zone", "", "zone"), fs.String("format", "", "env, properties, json or yaml")
	step := fs.Bool("step", false, "print the step template instead of the file")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 2 || *env == "" {
		return usageErr("launchway config app render REPOSITORY SERVICE --env E [--zone Z] [--format F] [--step]")
	}
	var out struct{ Body, Step string }
	if err := cl.call("GET", appPath(pos[0], pos[1], "/render?"+url.Values{"environment": {*env}, "zone": {*zone}, "format": {*format}}.Encode()), nil, &out); err != nil {
		return err
	}
	if *step {
		fmt.Fprint(cl.out, out.Step)
		return nil
	}
	fmt.Fprint(cl.out, out.Body)
	return nil
}

func (cl *client) appDelivery(args []string) error {
	fs := flag.NewFlagSet("config app delivery", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print as JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return usageErr("launchway config app delivery REPOSITORY SERVICE [--json]")
	}
	var out struct {
		Deliveries []struct {
			Environment, Zone, State, Result, Channel string
			Behind, Drifted                           bool
			Spec                                      struct{ Runtime string }
			Drift                                     []struct{ Name, Kind, Held, Observed string }
		}
	}
	if err := cl.call("GET", appPath(pos[0], pos[1], "/delivery"), nil, &out); err != nil {
		return err
	}
	return cl.print(out, *asJSON, func() {
		if len(out.Deliveries) == 0 {
			fmt.Fprintln(cl.out, "Nothing is delivered yet. Say how with: launchway config app delivery-set")
		}
		for _, d := range out.Deliveries {
			status := d.State
			switch {
			case d.Drifted:
				status = "DRIFTED"
			case d.Behind:
				status = "behind (" + d.State + ")"
			}
			fmt.Fprintf(cl.out, "%-14s %-10s %-10s via %-6s %s\n", d.Environment+"/"+d.Zone, d.Spec.Runtime, status, d.Channel, d.Result)
			for _, x := range d.Drift {
				fmt.Fprintf(cl.out, "    %s %s: held %q, found %q\n", x.Kind, x.Name, x.Held, x.Observed)
			}
		}
	})
}

func (cl *client) appDeliverySet(args []string) error {
	fs := flag.NewFlagSet("config app delivery-set", flag.ContinueOnError)
	env, zone, file := fs.String("env", "", "environment"), fs.String("zone", "", "zone"), fs.String("f", "", "the spec, as JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 2 || *env == "" || *file == "" {
		return usageErr("launchway config app delivery-set REPOSITORY SERVICE --env E [--zone Z] -f SPEC.json")
	}
	text, err := readFileOrStdin(*file)
	if err != nil {
		return err
	}
	var spec map[string]any
	if err := json.Unmarshal([]byte(text), &spec); err != nil {
		return usageErr("the spec is JSON: %v", err)
	}
	if err := cl.call("PUT", appPath(pos[0], pos[1], "/delivery"), map[string]any{"environment": *env, "zone": *zone, "spec": spec}, new(any)); err != nil {
		return err
	}
	fmt.Fprintf(cl.out, "Done: %s in %s is delivered as the spec says.\n", pos[1], *env)
	return nil
}

func (cl *client) appWaiting(args []string) error {
	fs := flag.NewFlagSet("config app waiting", flag.ContinueOnError)
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usageErr("launchway config app waiting REPOSITORY")
	}
	var out struct {
		Changes []struct {
			ID                                        int64
			Service, Name, Environment, Actor, Reason string
			New                                       any
		}
	}
	if err := cl.call("GET", "/api/v1/projects/"+url.PathEscape(pos[0])+"/config-changes", nil, &out); err != nil {
		return err
	}
	if len(out.Changes) == 0 {
		fmt.Fprintln(cl.out, "Nothing waits.")
	}
	for _, c := range out.Changes {
		fmt.Fprintf(cl.out, "%d  %s/%s in %s -> %v  asked by %s: %s\n", c.ID, c.Service, c.Name, c.Environment, c.New, c.Actor, c.Reason)
	}
	return nil
}

func (cl *client) appChange(args []string, what string) error {
	fs := flag.NewFlagSet("config app "+what, flag.ContinueOnError)
	comment := fs.String("comment", "", "a comment (the reason, for a revert)")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return usageErr("launchway config app %s REPOSITORY CHANGE [--comment C]", what)
	}
	if err := cl.call("POST", "/api/v1/projects/"+url.PathEscape(pos[0])+"/config-changes/"+url.PathEscape(pos[1])+"/"+what, map[string]any{"comment": *comment}, new(any)); err != nil {
		return err
	}
	fmt.Fprintf(cl.out, "Done: change %s %s.\n", pos[1], map[string]string{"revert": "reverted", "approve": "approved", "reject": "rejected", "withdraw": "withdrawn"}[what])
	return nil
}

func (cl *client) appKeys(args []string) error {
	if len(args) == 0 {
		return usageErr("launchway config app keys list|create|rotate|revoke ...")
	}
	fs := flag.NewFlagSet("config app keys", flag.ContinueOnError)
	env, name := fs.String("env", "", "environment"), fs.String("name", "", "a name for the key")
	kind := fs.String("kind", "server", "server (the application's secret) or client (public, for a web page: only client-visible toggles)")
	hours := fs.Int("overlap-hours", 0, "how long the old key keeps working after a rotation")
	pos, err := parseArgs(fs, args[1:])
	if err != nil {
		return err
	}
	switch args[0] {
	case "list":
		if len(pos) != 2 {
			return usageErr("launchway config app keys list REPOSITORY SERVICE [--env E]")
		}
		var out struct {
			Keys []struct {
				ID, Environment, Name, Prefix string
				RevokedAt, ExpiresAt          int64
			}
		}
		if err := cl.call("GET", appPath(pos[0], pos[1], "/keys?"+url.Values{"environment": {*env}}.Encode()), nil, &out); err != nil {
			return err
		}
		for _, k := range out.Keys {
			state := "active"
			if k.RevokedAt != 0 {
				state = "revoked"
			} else if k.ExpiresAt != 0 {
				state = "retiring"
			}
			fmt.Fprintf(cl.out, "%s  %-12s %-10s %s  %s\n", k.ID, k.Environment, state, k.Prefix, k.Name)
		}
	case "create", "rotate":
		var out struct{ Key string }
		var err error
		if args[0] == "create" {
			if len(pos) != 2 || *env == "" {
				return usageErr("launchway config app keys create REPOSITORY SERVICE --env E [--name N]")
			}
			err = cl.call("POST", appPath(pos[0], pos[1], "/keys"), map[string]any{"environment": *env, "name": *name, "kind": *kind}, &out)
		} else {
			if len(pos) != 3 {
				return usageErr("launchway config app keys rotate REPOSITORY SERVICE ID [--overlap-hours N]")
			}
			err = cl.call("POST", appPath(pos[0], pos[1], "/keys/"+url.PathEscape(pos[2])+"/rotate"), map[string]any{"overlap_hours": *hours}, &out)
		}
		if err != nil {
			return err
		}
		fmt.Fprintf(cl.out, "%s\nThis is the only time the key is shown. Put it where the application reads secrets; it is kept as a hash.\n", out.Key)
	case "revoke":
		if len(pos) != 3 {
			return usageErr("launchway config app keys revoke REPOSITORY SERVICE ID")
		}
		if err := cl.call("DELETE", appPath(pos[0], pos[1], "/keys/"+url.PathEscape(pos[2])), nil, new(any)); err != nil {
			return err
		}
		fmt.Fprintln(cl.out, "Revoked.")
	default:
		return usageErr("launchway config app keys list|create|rotate|revoke ...")
	}
	return nil
}
