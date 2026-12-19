package cli

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
)

// auth runs "auth login", "auth status", "auth switch" and "auth logout".
func (r *runner) auth(ctx context.Context, words, rest []string) int {
	if len(words) == 0 {
		r.log.Error("auth takes login, status, switch or logout")
		return exitUsage
	}
	g := globals{}
	var tokenStdin bool
	fs := newFlagSet()
	globalFlags(fs, &g)
	fs.BoolVar(&tokenStdin, "token-stdin", false, "read the token from standard input")
	args, err := parse(fs, rest, nil)
	if err != nil {
		return r.usageError(err)
	}
	switch words[0] {
	case "login":
		if len(args) != 0 {
			r.log.Error("auth login takes no arguments: the server and the Organization are flags, and the token is read from standard input")
			return exitUsage
		}
		return r.login(ctx, g, tokenStdin)
	case "status":
		return r.status(g)
	case "switch":
		if len(args) != 1 {
			r.log.Error("auth switch takes the name of a profile (auth status lists them)")
			return exitUsage
		}
		return r.switchTo(args[0])
	case "logout":
		return r.logout(g)
	}
	r.log.Error("auth takes login, status, switch or logout")
	return exitUsage
}

// login checks a token against the server and keeps it as a profile.
func (r *runner) login(ctx context.Context, g globals, tokenStdin bool) int {
	server, err := parseServer(g.server, g.allowHTTP)
	if err != nil {
		r.log.Error("give the server's address with --server", slog.Any("error", err))
		return exitUsage
	}
	if g.org == "" {
		r.log.Error("give the Organization's slug with --org")
		return exitUsage
	}
	if !tokenStdin {
		r.log.Error("the token is never an argument: give --token-stdin and send it on standard input, as in: launchway auth login --server URL --org SLUG --token-stdin < token-file")
		return exitUsage
	}
	token, err := readToken(r.env.Stdin)
	if err != nil {
		r.log.Error("the token cannot be read from standard input", slog.Any("error", err))
		return exitUsage
	}
	client, err := newClient()
	if err != nil {
		r.log.Error("the program could not make its client", slog.Any("error", err))
		return exitFailure
	}
	c := &conn{server: server, token: token, version: r.env.Version, client: client}
	if g.debug {
		c.debug = r.log
	}
	cat, _, err := c.contractFor(ctx, r.env.CacheDir)
	if err != nil {
		r.log.Error("the server's contract cannot be used", slog.Any("error", err))
		return exitFailure
	}
	if code := r.verify(ctx, c, cat, g.org); code != exitOK {
		return code
	}
	s, err := load(r.env.ConfigDir)
	if err != nil {
		r.log.Error("the credentials cannot be read", slog.Any("error", err))
		return exitUsage
	}
	name := g.profile
	if name == "" {
		name = hostOf(server) + "/" + g.org
	}
	s.Profiles[name] = Profile{Server: server, Organization: g.org, Token: token}
	s.Current = name
	if err = save(r.env.ConfigDir, s); err != nil {
		r.log.Error("the credentials cannot be kept", slog.Any("error", err))
		return exitFailure
	}
	_, _ = fmt.Fprintf(r.env.Stdout, "signed in as profile %s: %s, Organization %s\n", name, addressOf(server), g.org)
	return exitOK
}

// verify asks the server who the token is, with the operation named whoami when the server has one. A server without it cannot be asked,
// and the token is kept unchecked.
func (r *runner) verify(ctx context.Context, c *conn, cat *faces.Catalog, org string) int {
	i := slices.IndexFunc(cat.Commands, func(cmd faces.Command) bool { return cmd.Operation.ID == "whoami" })
	if i < 0 {
		r.log.Warn("this server has no whoami operation, so the token was not checked")
		return exitOK
	}
	req, err := cat.Commands[i].Request(faces.Input{Organization: org})
	if err != nil {
		return r.usageError(err)
	}
	res, err := c.send(ctx, req)
	if err != nil {
		r.log.Error("the server could not be asked who the token is", slog.Any("error", err))
		return exitFailure
	}
	if res.status < 200 || res.status > 299 {
		return r.refusal(res)
	}
	return exitOK
}

// status lists the profiles and marks the current one. It prints no token.
func (r *runner) status(g globals) int {
	s, err := load(r.env.ConfigDir)
	if err != nil {
		r.log.Error("the credentials cannot be read", slog.Any("error", err))
		return exitUsage
	}
	if len(s.Profiles) == 0 {
		_, _ = io.WriteString(r.env.Stdout, "not signed in\n")
		return exitOK
	}
	names := make([]string, 0, len(s.Profiles))
	for n := range s.Profiles {
		names = append(names, n)
	}
	slices.Sort(names)
	var b strings.Builder
	for _, n := range names {
		mark := " "
		if n == s.Current {
			mark = "*"
		}
		p := s.Profiles[n]
		fmt.Fprintf(&b, "%s %s  %s  Organization %s\n", mark, n, addressOf(p.Server), p.Organization)
	}
	_, _ = io.WriteString(r.env.Stdout, scrubbed(b.String()))
	return exitOK
}

// switchTo makes a profile the current one.
func (r *runner) switchTo(name string) int {
	s, err := load(r.env.ConfigDir)
	if err != nil {
		r.log.Error("the credentials cannot be read", slog.Any("error", err))
		return exitUsage
	}
	if _, ok := s.Profiles[name]; !ok {
		r.log.Error("there is no such profile: auth status lists them")
		return exitUsage
	}
	s.Current = name
	if err = save(r.env.ConfigDir, s); err != nil {
		r.log.Error("the credentials cannot be kept", slog.Any("error", err))
		return exitFailure
	}
	return exitOK
}

// logout forgets a profile (the current one unless --profile names another). It does not revoke the token at the server: the token stays valid
// until it ends or is revoked there.
func (r *runner) logout(g globals) int {
	s, err := load(r.env.ConfigDir)
	if err != nil {
		r.log.Error("the credentials cannot be read", slog.Any("error", err))
		return exitUsage
	}
	name := g.profile
	if name == "" {
		name = s.Current
	}
	if _, ok := s.Profiles[name]; !ok {
		r.log.Error("there is no such profile to sign out of")
		return exitUsage
	}
	delete(s.Profiles, name)
	if s.Current == name {
		s.Current = ""
	}
	if err = save(r.env.ConfigDir, s); err != nil {
		r.log.Error("the credentials cannot be kept", slog.Any("error", err))
		return exitFailure
	}
	_, _ = io.WriteString(r.env.Stdout, "signed out of profile "+name+"; the token still works at the server until it is revoked there\n")
	return exitOK
}
