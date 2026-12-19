package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
)

// session is who the program speaks as, and to which server.
type session struct {
	conn *conn
	org  string
}

// resolve finds the server, the Organization and the token to use: a token file with --server, or the profile named or current.
func (r *runner) resolve(g globals) (*session, int) {
	client, err := newClient()
	if err != nil {
		r.log.Error("the program could not make its client", slog.Any("error", err))
		return nil, exitFailure
	}
	c := &conn{client: client, version: r.env.Version}
	if g.debug {
		c.debug = r.log
	}
	if g.tokenFile != "" {
		server, serr := parseServer(g.server, g.allowHTTP)
		if serr != nil {
			r.log.Error("a token file needs --server with a usable address", slog.Any("error", serr))
			return nil, exitUsage
		}
		token, terr := readTokenFile(g.tokenFile)
		if terr != nil {
			r.log.Error("the token file cannot be used", slog.Any("error", terr))
			return nil, exitUsage
		}
		c.server, c.token = server, token
		return &session{conn: c, org: g.org}, exitOK
	}
	s, err := load(r.env.ConfigDir)
	if err != nil {
		r.log.Error("the credentials cannot be read", slog.Any("error", err))
		return nil, exitUsage
	}
	name := g.profile
	if name == "" {
		name = s.Current
	}
	p, ok := s.Profiles[name]
	if !ok || name == "" {
		r.log.Error("not signed in: run launchway auth login --server URL --org SLUG --token-stdin, or give --token-file with --server")
		return nil, exitUsage
	}
	if g.server != "" {
		r.log.Error("--server cannot go with a saved profile: the token would be sent to another server; use auth login, or --token-file")
		return nil, exitUsage
	}
	server, err := parseServer(p.Server, g.allowHTTP)
	if err != nil {
		r.log.Error("the saved server address is not usable", slog.Any("error", err))
		return nil, exitUsage
	}
	c.server, c.token = server, p.Token
	org := p.Organization
	if g.org != "" {
		org = g.org
	}
	return &session{conn: c, org: org}, exitOK
}

// catalog resolves the session and reads the server's contract. Without a session it returns no catalog and no code worth stopping for: help
// uses it to add the areas when it can.
func (r *runner) catalog(ctx context.Context, g globals) (*faces.Catalog, *session, int) {
	s, code := r.resolve(g)
	if code != exitOK {
		return nil, nil, code
	}
	got, err := s.conn.contractFor(ctx, r.env.CacheDir)
	if err != nil {
		r.log.Error("the server's contract cannot be used", slog.Any("error", err))
		return nil, nil, exitFailure
	}
	if got.stale {
		r.log.Warn("the server could not be reached, so the contract saved earlier is used")
	}
	if got.keepErr != nil {
		r.log.Warn("the contract could not be saved for the next run", slog.Any("error", got.keepErr))
	}
	return got.cat, s, exitOK
}

// command runs "area verb ...".
func (r *runner) command(ctx context.Context, area, verb string, rest []string) int {
	var g globals
	probe := newFlagSet()
	globalFlags(probe, &g)
	// The first look decides the session and finds the command; the flags of the command are read once it is known.
	if _, err := parse(probe, globalsOnly(rest), nil); err != nil {
		return r.usageError(err)
	}
	cat, s, code := r.catalog(ctx, g)
	if code != exitOK {
		return code
	}
	cmd, ok := cat.Lookup(area, verb)
	if !ok {
		r.log.Error("there is no such command on this server; try launchway "+area, slog.String("command", area+" "+verb))
		return exitUsage
	}
	g = globals{}
	given := map[string]string{}
	fs := newFlagSet()
	globalFlags(fs, &g)
	var bools []string
	for _, f := range cmd.Flags {
		fs.Var(flagValue{into: given, name: f.Name, isBool: f.Type == "boolean"}, f.Name, f.Description)
		if f.Type == "boolean" {
			bools = append(bools, f.Name)
		}
	}
	args, err := parse(fs, rest, bools)
	if err != nil {
		return r.usageError(err)
	}
	if g.help {
		return r.say(cmd.Help())
	}
	in := faces.Input{Organization: s.org, Args: args, Flags: given}
	if g.body != "" {
		if in.Body, err = r.readBody(g.body); err != nil {
			r.log.Error("the body cannot be read", slog.Any("error", err))
			return exitUsage
		}
	}
	return r.execute(ctx, s, cmd, in, g)
}

// globalsOnly keeps the global flags of a command line and the values they take, for the first look, which cannot know the flags of a
// command it has not found yet.
func globalsOnly(args []string) []string {
	names := append(valued(), "debug", "allow-http", "help", "h")
	var out []string
	for i := 0; i < len(args); i++ {
		if !strings.HasPrefix(args[i], "-") || args[i] == "-" {
			continue
		}
		name, _, hasValue := strings.Cut(strings.TrimLeft(args[i], "-"), "=")
		if !slices.Contains(names, name) {
			continue
		}
		out = append(out, args[i])
		if !hasValue && slices.Contains(valued(), name) && i+1 < len(args) {
			i++
			out = append(out, args[i])
		}
	}
	return out
}

// execute makes the request of a command, sends it and prints the answer.
func (r *runner) execute(ctx context.Context, s *session, cmd faces.Command, in faces.Input, g globals) int {
	format := g.output
	if g.outputShort != "" {
		format = g.outputShort
	}
	switch format {
	case "table", "json", "yaml":
	case "":
		format = "json"
		if r.env.Terminal {
			format = "table"
		}
	default:
		r.log.Error("--output takes table, json or yaml")
		return exitUsage
	}
	req, err := cmd.Request(in)
	if err != nil {
		return r.usageError(err)
	}
	if cmd.IdempotencyRequired && req.Header.Get("Idempotency-Key") == "" {
		key, kerr := freshKey()
		if kerr != nil {
			r.log.Error("no key could be made", slog.Any("error", kerr))
			return exitFailure
		}
		req.Header.Set("Idempotency-Key", key)
		r.log.Info("this operation needs an idempotency key; to send it again after a lost answer, give", slog.String("--idempotency-key", key))
	}
	res, err := s.conn.send(ctx, req)
	if err != nil {
		r.log.Error("the request failed", slog.Any("error", err))
		return exitFailure
	}
	if res.status < 200 || res.status > 299 {
		return r.refusal(res)
	}
	return r.print(cmd, res, format, g.columns)
}

// refusal prints the server's problem: its code, its title and its request id, and returns the exit code of its status.
func (r *runner) refusal(res answer) int {
	var p struct {
		Title     string `json:"title"`
		Code      string `json:"code"`
		Detail    string `json:"detail"`
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(res.body, &p); err != nil || p.Code == "" {
		p.Title, p.Code = http.StatusText(res.status), ""
		p.RequestID = res.header.Get("X-Request-Id")
	}
	if p.Title == "" {
		p.Title = http.StatusText(res.status)
	}
	attrs := []any{slog.Int("status", res.status), slog.String("code", p.Code), slog.String("request_id", p.RequestID)}
	if p.Detail != "" {
		attrs = append(attrs, slog.String("detail", p.Detail))
	}
	r.log.Error(p.Title, attrs...)
	if res.status == http.StatusUnauthorized {
		r.log.Info("the token may have expired or been revoked: make a new one and sign in again with auth login")
	}
	switch {
	case res.status == http.StatusNotFound:
		return exitNotFound
	case res.status >= 400 && res.status < 500:
		return exitRefused
	}
	return exitFailure
}

// print writes the answer in the format asked for.
func (r *runner) print(cmd faces.Command, res answer, format, columns string) int {
	if len(strings.TrimSpace(string(res.body))) == 0 {
		return exitOK
	}
	var out string
	switch format {
	case "json":
		out = string(res.body)
	case "yaml":
		y, err := faces.YAML(res.body)
		if err != nil {
			r.log.Error("the answer cannot be written as YAML", slog.Any("error", err))
			return exitFailure
		}
		out = string(y)
	default:
		var chosen []string
		if columns != "" {
			chosen = strings.Split(columns, ",")
		}
		text, next, err := cmd.Table(res.body, chosen)
		switch {
		case errors.Is(err, faces.ErrColumn):
			r.log.Error("--columns names a column the answer does not have", slog.Any("error", err))
			return exitUsage
		case err != nil:
			r.log.Error("the answer cannot be written as a table", slog.Any("error", err))
			return exitFailure
		}
		out = text
		if next != "" {
			defer r.log.Info("there are more: give --cursor to read the next page", slog.String("--cursor", next))
		}
	}
	if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	if _, err := fmt.Fprint(r.env.Stdout, scrubbed(out)); err != nil {
		return exitFailure
	}
	return exitOK
}
