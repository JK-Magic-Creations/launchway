package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"sort"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/api"
	"github.com/jk-magic-creations/launchway/internal/config"
	"github.com/jk-magic-creations/launchway/internal/engine"
	_ "github.com/jk-magic-creations/launchway/internal/eventsrc/brokers" // the adapters that use a client library; remove this line to build without them
	forgeegress "github.com/jk-magic-creations/launchway/internal/forge/egress"
	"github.com/jk-magic-creations/launchway/internal/source"
)

const eventSourcesUsage = `Usage:
  launchway event-sources list REPOSITORY [--json]
  launchway event-sources create REPOSITORY --name NAME [--map INPUT=EXPRESSION ...] [--filter EXPR] [--dedupe-key EXPR]
                                [--schema-file FILE] [--ref REF] [--debounce SECONDS | --batch SECONDS]
                                [--max-body BYTES] [--rate PER_MINUTE]     make a source; its signing secret is shown once
  launchway event-sources change REPOSITORY NAME [the same flags] [--enable=false] [--rotate-secret]
  launchway event-sources kinds                                   what can feed a source besides a call: brokers, streams, buckets, times
  launchway event-sources create REPOSITORY --name NAME --kind KIND [--setting NAME=VALUE ...] [--secret NAME=VALUE ...] [the flags above]
                                (administrators; see "event-sources kinds" for each kind's settings; a secret is sealed and never shown again)
  launchway event-sources delete REPOSITORY NAME
  launchway event-sources test REPOSITORY NAME --body FILE|-          judge a body as a call would be; nothing starts, nothing is recorded

An event source is an address other systems call to start a run. The caller signs the body with HMAC-SHA256
over "<timestamp>.<body>" (X-Launchway-Timestamp and X-Launchway-Signature: sha256=<hex>). Expressions are
written over body, headers and source, for example --map version=body.release.version
--map environment='default(body.env, "dev")' --filter 'body.action == "released"'.
Making a source needs the operator role and a root key (launchway encryption init).
`

func cmdEventSources(args []string) error {
	return runClient(func() error {
		if len(args) == 0 {
			fmt.Fprint(os.Stderr, eventSourcesUsage)
			return cliErr{exitUsage, ""}
		}
		c, err := loadCredentials()
		if err != nil {
			return err
		}
		cl := newClient(c, os.Stdout)
		switch args[0] {
		case "list":
			return cl.sourcesList(args[1:])
		case "create", "change":
			return cl.sourcesWrite(args[0], args[1:])
		case "kinds":
			return cl.sourcesKinds()
		case "delete":
			return cl.sourcesDelete(args[1:])
		case "test":
			return cl.sourcesTest(args[1:])
		}
		return usageErr("unknown command event-sources %s\n\n%s", args[0], eventSourcesUsage)
	})
}

type sourceRow struct {
	engine.EventSource
	URL    string `json:"url"`
	Kind   string `json:"kind"`
	Health *struct {
		State     string `json:"state"`
		LastError string `json:"last_error"`
		Received  int64  `json:"received"`
		Delivered int64  `json:"delivered"`
	} `json:"health"`
}

// sourcesKinds prints what can feed an event source.
func (cl *client) sourcesKinds() error {
	var out struct {
		Kinds []struct {
			Kind, Summary string
			Fields        []struct {
				Name, Help, Default string
				Required, Secret    bool
			}
		} `json:"kinds"`
	}
	if err := cl.call("GET", "/api/v1/event-source-kinds", nil, &out); err != nil {
		return err
	}
	for _, k := range out.Kinds {
		fmt.Fprintf(cl.out, "%s: %s\n", k.Kind, k.Summary)
		for _, f := range k.Fields {
			tag := ""
			switch {
			case f.Secret && f.Required:
				tag = " (secret, required)"
			case f.Secret:
				tag = " (secret)"
			case f.Required:
				tag = " (required)"
			}
			def := ""
			if f.Default != "" {
				def = " [" + f.Default + "]"
			}
			fmt.Fprintf(cl.out, "    %s%s%s  %s\n", f.Name, tag, def, f.Help)
		}
	}
	return nil
}

func (cl *client) sourcesList(args []string) error {
	fs := flag.NewFlagSet("event-sources list", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usageErr("say which Repository: launchway event-sources list REPOSITORY")
	}
	var list []sourceRow
	if err := cl.call("GET", "/api/v1/projects/"+url.PathEscape(pos[0])+"/event-sources", nil, &list); err != nil {
		return err
	}
	return cl.print(list, *asJSON, func() {
		if len(list) == 0 {
			fmt.Fprintln(cl.out, "No event sources.")
		}
		for _, s := range list {
			state := ""
			if !s.Enabled {
				state = " (off)"
			}
			if s.Kind != "" && s.Kind != "webhook" {
				health := "not started"
				if s.Health != nil {
					health = fmt.Sprintf("%s, %d received, %d delivered", s.Health.State, s.Health.Received, s.Health.Delivered)
					if s.Health.LastError != "" {
						health += "; last error: " + s.Health.LastError
					}
				}
				fmt.Fprintf(cl.out, "%s%s  fed by %s: %s\n", s.Name, state, s.Kind, health)
			} else {
				fmt.Fprintf(cl.out, "%s%s  %s\n", s.Name, state, s.URL)
			}
			keys := make([]string, 0, len(s.Mapping))
			for k := range s.Mapping {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				fmt.Fprintf(cl.out, "    %s = %s\n", k, s.Mapping[k])
			}
			if s.Filter != "" {
				fmt.Fprintf(cl.out, "    filter: %s\n", s.Filter)
			}
			if s.DedupeKey != "" {
				fmt.Fprintf(cl.out, "    dedupe key: %s\n", s.DedupeKey)
			}
		}
	})
}

func (cl *client) sourcesWrite(verb string, args []string) error {
	fs := flag.NewFlagSet("event-sources "+verb, flag.ContinueOnError)
	name := fs.String("name", "", "the source's name")
	filter := fs.String("filter", "", "an expression that must be true")
	dedupe := fs.String("dedupe-key", "", "an expression: events with the same key are duplicates")
	schemaFile := fs.String("schema-file", "", "a JSON Schema the body must match")
	ref := fs.String("ref", "", "the branch or tag whose pipeline runs (default: the default branch)")
	debounce := fs.Int("debounce", 0, "start once, this many seconds after the calls stop")
	batch := fs.Int("batch", 0, "start once, this many seconds after the first call")
	maxBody := fs.Int("max-body", 0, "the largest body in bytes")
	rate := fs.Int("rate", 0, "calls a minute")
	enable := fs.Bool("enable", true, "false turns the source off")
	rotate := fs.Bool("rotate-secret", false, "make a new signing secret (shown once)")
	var maps, settings, secrets stringList
	fs.Var(&maps, "map", "INPUT=EXPRESSION (repeat for each input)")
	kind := fs.String("kind", "", "feed the source from an adapter (event-sources kinds) instead of a call to its address")
	fs.Var(&settings, "setting", "NAME=VALUE of the adapter (repeat for each)")
	fs.Var(&secrets, "secret", "NAME=VALUE of an adapter credential, sealed and never shown again (repeat for each)")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	in := map[string]any{}
	path := ""
	switch verb {
	case "create":
		if len(pos) != 1 || *name == "" {
			return usageErr("say the Repository and --name\n\n%s", eventSourcesUsage)
		}
		in["name"] = *name
		path = "/api/v1/projects/" + url.PathEscape(pos[0]) + "/event-sources"
	default:
		if len(pos) != 2 {
			return usageErr("say the Repository and the source: launchway event-sources change REPOSITORY NAME [flags]")
		}
		path = "/api/v1/projects/" + url.PathEscape(pos[0]) + "/event-sources/" + url.PathEscape(pos[1])
		if *rotate {
			in["rotate_secret"] = true
		}
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	if len(maps) > 0 {
		m := map[string]string{}
		for _, kv := range maps {
			k, v, ok := strings.Cut(kv, "=")
			if !ok || k == "" || v == "" {
				return usageErr("--map takes INPUT=EXPRESSION, not %q", kv)
			}
			m[k] = v
		}
		in["mapping"] = m
	}
	for flagName, key := range map[string]string{"filter": "filter", "dedupe-key": "dedupe_key", "ref": "ref"} {
		if set[flagName] {
			in[key] = map[string]string{"filter": *filter, "dedupe-key": *dedupe, "ref": *ref}[flagName]
		}
	}
	for flagName, key := range map[string]string{"debounce": "debounce_seconds", "batch": "batch_seconds", "max-body": "max_body", "rate": "rate_per_minute"} {
		if set[flagName] {
			in[key] = map[string]int{"debounce": *debounce, "batch": *batch, "max-body": *maxBody, "rate": *rate}[flagName]
		}
	}
	if set["enable"] {
		in["enabled"] = *enable
	}
	if *kind != "" {
		in["kind"] = *kind
	}
	for key, list := range map[string]stringList{"settings": settings, "secrets": secrets} {
		if len(list) == 0 {
			continue
		}
		m := map[string]string{}
		for _, kv := range list {
			k, v, ok := strings.Cut(kv, "=")
			if !ok || k == "" {
				return usageErr("--%s takes NAME=VALUE, not %q", strings.TrimSuffix(key, "s"), kv)
			}
			m[k] = v
		}
		in[key] = m
	}
	if *schemaFile != "" {
		b, err := os.ReadFile(*schemaFile) //nolint:gosec // G703: the person's own flag, read as the person
		if err != nil {
			return err
		}
		in["schema"] = string(b)
	}
	var out struct {
		Source sourceRow `json:"source"`
		Secret string    `json:"secret"`
	}
	if err := cl.call("POST", path, in, &out); err != nil {
		return err
	}
	fmt.Fprintf(cl.out, "Event source %s: %s\n", out.Source.Name, out.Source.URL)
	if out.Secret != "" {
		fmt.Fprintf(cl.out, "\nSigning secret (shown only now; keep it in your secret store):\n  %s\n\nSign each call: HMAC-SHA256 of \"<timestamp>.<body>\" with the secret, sent as\n  X-Launchway-Timestamp: <Unix seconds>\n  X-Launchway-Signature: sha256=<hex>\n", out.Secret)
	}
	return nil
}

func (cl *client) sourcesDelete(args []string) error {
	fs := flag.NewFlagSet("event-sources delete", flag.ContinueOnError)
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return usageErr("say the Repository and the source: launchway event-sources delete REPOSITORY NAME")
	}
	if err := cl.call("DELETE", "/api/v1/projects/"+url.PathEscape(pos[0])+"/event-sources/"+url.PathEscape(pos[1]), nil, nil); err != nil {
		return err
	}
	fmt.Fprintf(cl.out, "Deleted the event source %s.\n", pos[1])
	return nil
}

func (cl *client) sourcesTest(args []string) error {
	fs := flag.NewFlagSet("event-sources test", flag.ContinueOnError)
	bodyFile := fs.String("body", "", "a file with the JSON body, or - for standard input")
	asJSON := fs.Bool("json", false, "print JSON")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 2 || *bodyFile == "" {
		return usageErr("say the Repository, the source and --body\n\n%s", eventSourcesUsage)
	}
	var b []byte
	if *bodyFile == "-" {
		b, err = io.ReadAll(os.Stdin)
	} else {
		b, err = os.ReadFile(*bodyFile)
	}
	if err != nil {
		return err
	}
	if !json.Valid(b) {
		return usageErr("the body is not JSON")
	}
	var res struct {
		Status   string            `json:"status"`
		Reason   string            `json:"reason"`
		Problems []string          `json:"problems"`
		Inputs   map[string]string `json:"inputs"`
		Key      string            `json:"dedupe_key"`
	}
	if err := cl.call("POST", "/api/v1/projects/"+url.PathEscape(pos[0])+"/event-sources/"+url.PathEscape(pos[1])+"/test", map[string]any{"body": json.RawMessage(b)}, &res); err != nil {
		return err
	}
	return cl.print(res, *asJSON, func() {
		fmt.Fprintf(cl.out, "%s: %s\n", res.Status, res.Reason)
		for _, p := range res.Problems {
			fmt.Fprintf(cl.out, "  problem: %s\n", p)
		}
		keys := make([]string, 0, len(res.Inputs))
		for k := range res.Inputs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(cl.out, "  input %s = %s\n", k, res.Inputs[k])
		}
		if res.Key != "" {
			fmt.Fprintf(cl.out, "  dedupe key: %s\n", res.Key)
		}
	})
}

// startSources starts the project manager and, with it, the event sources that an adapter feeds.
func startSources(ctx context.Context, cfg *config.Config, mgr *source.Manager, srv *api.Server) {
	mgr.Start(ctx)
	g, err := forgeegress.New(cfg.Forge.AdapterAllow)
	if err == nil {
		srv.AdapterGuard = g
	}
	srv.AdaptersOff = cfg.MultiBase
	mgr.SetAdaptersOff(cfg.MultiBase)
	srv.StartEventAdapters(ctx)
	srv.StartInventorySync(ctx)
}
