package cli

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
)

// A local command does its work on the person's own machine and calls the server's operations as it goes: it is not one operation of
// the contract, so the program that wires the command line hands it in.

// Local is one such command, "launchway <Area> <Verb> <args>". It takes the global flags and positional arguments.
type Local struct {
	Area, Verb, Summary string
	// Usage is what --help prints.
	Usage string
	// Run does the work and returns the exit code.
	Run func(ctx context.Context, s *Session, args []string) int
}

// The exit codes of a local command, those of every command.
const (
	ExitOK      = exitOK
	ExitRefused = exitRefused
	ExitUsage   = exitUsage
	ExitFailure = exitFailure
)

// Session is the signed-in server as a local command sees it.
type Session struct {
	r    *runner
	s    *session
	cat  *faces.Catalog
	area string
}

// Answer is what the server answered.
type Answer struct {
	Status int
	Header http.Header
	Body   []byte
}

// Server is the address of the server, without a trailing slash.
func (s *Session) Server() string { return strings.TrimSuffix(s.s.conn.server, "/") }

// Organization is the slug of the Organization.
func (s *Session) Organization() string { return s.s.org }

// Token is the token of the session, for a program the command starts that signs in to the server itself. It goes in that program's
// environment and nowhere else: not in an argument, an address or a message.
func (s *Session) Token() string { return s.s.conn.token }

// Log is where the command says what it does.
func (s *Session) Log() *slog.Logger { return s.r.log }

// Say writes the result of the command and returns the exit code.
func (s *Session) Say(text string) int { return s.r.say(text) }

// Call runs the operation of a command of the command's own area.
func (s *Session) Call(ctx context.Context, verb string, in faces.Input) (Answer, error) {
	cmd, ok := s.cat.Lookup(s.area, verb)
	if !ok {
		return Answer{}, errNoOperation
	}
	in.Organization = s.s.org
	req, err := cmd.Request(in)
	if err != nil {
		return Answer{}, err
	}
	if cmd.IdempotencyRequired && req.Header.Get("Idempotency-Key") == "" {
		key, kerr := freshKey()
		if kerr != nil {
			return Answer{}, kerr
		}
		req.Header.Set("Idempotency-Key", key)
	}
	res, err := s.s.conn.send(ctx, req)
	return Answer{Status: res.status, Header: res.header, Body: res.body}, err
}

// Refused says why the server refused a call and returns the exit code for it.
func (s *Session) Refused(a Answer) int {
	return s.r.refusal(answer{status: a.Status, header: a.Header, body: a.Body})
}

var errNoOperation = errors.New("cli: the server has no such operation")

// local finds the local command of the words.
func (r *runner) local(area, verb string) (Local, bool) {
	for _, l := range r.env.Local {
		if l.Area == area && l.Verb == verb {
			return l, true
		}
	}
	return Local{}, false
}

// runLocal signs in as any command does and runs the local command.
func (r *runner) runLocal(ctx context.Context, l Local, rest []string) int {
	var g globals
	fs := newFlagSet()
	globalFlags(fs, &g)
	args, err := parse(fs, rest, nil)
	if err != nil {
		return r.usageError(err)
	}
	if g.help {
		return r.say(l.Usage)
	}
	cat, s, code := r.catalog(ctx, g)
	if code != exitOK {
		return code
	}
	return l.Run(ctx, &Session{r: r, s: s, cat: cat, area: l.Area}, args)
}
