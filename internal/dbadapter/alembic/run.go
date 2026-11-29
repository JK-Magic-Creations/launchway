package alembic

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/jk-magic-creations/launchway/internal/dbadapter"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Defaults of a Runner.
const (
	DefaultCommandTimeout = 15 * time.Minute
	DefaultStdoutCap      = 8 << 20          // "history -v" of a large project, and preview SQL
	DefaultStderrCap      = 1 << 20          // logs of an upgrade
	DefaultGrace          = 10 * time.Second // between SIGTERM and SIGKILL
	DefaultURLVar         = "DATABASE_URL"
)

// Runner runs the Alembic command line as a child process.
//
// The database address is given to the child in one environment variable
// (URLVar) and nowhere else: not on the command line, not in a file. What the
// child prints is returned raw, because hiding a password inside text that is
// about to be parsed would change the text (a short password such as "head"
// would rewrite revision ids). Whatever is put into a result, an error, a log
// line or a file must go through Clean, or through Apply, which does.
//
// Limits to know: a program that calls setsid escapes the process group, so
// it is not stopped when the helper stops; text the child prints before its
// first "Rev: " line (an application that logs to standard output) is not
// something the parser can use and fails the read.
type Runner struct {
	Command string   // the program; "alembic" when empty
	Dir     string   // the project directory: the child's working directory and where revision files are looked up
	Config  string   // alembic.ini, passed as -c; the child's own default when empty
	URL     string   // the database address
	URLVar  string   // the variable the child reads it from; DATABASE_URL when empty
	Env     []string // where the child's environment is taken from, "NAME=value"; the parent's when nil
	// PassEnv lists the variables, besides the built-in allowlist (see
	// DefaultPassEnv), that the child may inherit. Nothing else is passed: the
	// helper's environment holds credentials of other things (the store's
	// values, LAUNCHWAY_* settings) that migration code must not see.
	PassEnv []string
	// Unset names variables removed from the child's environment, for example
	// the variable the address was read from, so a second copy of the secret
	// does not travel into the migration code.
	Unset []string

	CommandTimeout time.Duration // one command; DefaultCommandTimeout when zero
	StdoutCap      int           // bytes kept of standard output; the rest is discarded and Truncated is set
	StderrCap      int
	Grace          time.Duration // SIGTERM to SIGKILL
	RereadTimeout  time.Duration // the re-read of "current" after a failure; DefaultRereadTimeout when zero

	// Secrets lists text to hide in everything read from the child, besides
	// the address and the parts of it that are credentials.
	Secrets []string
}

// Output is what one command printed and how it ended.
type Output struct {
	Stdout          string // raw, at most StdoutCap bytes
	Stderr          string // raw, at most StderrCap bytes
	StdoutTruncated bool
	StderrTruncated bool
	ExitCode        int // -1 when the command did not run or was killed by a signal
	Duration        time.Duration
	// LineTimes holds the time each "Running upgrade" line of standard error
	// arrived; no other line is kept.
	LineTimes []LineTime
}

// LineTime is one line of standard error and when it arrived.
type LineTime struct {
	Line string // raw
	At   time.Time
}

// Run runs the command with args. It returns an error only when the command
// could not be started or was stopped (timeout or cancellation); a command
// that ran and exited non-zero is an Output with its ExitCode.
func (r *Runner) Run(ctx context.Context, args ...string) (Output, error) {
	timeout := r.CommandTimeout
	if timeout <= 0 {
		timeout = DefaultCommandTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	full := args
	if r.Config != "" {
		full = append([]string{"-c", r.Config}, args...)
	}
	command := r.Command
	if command == "" {
		command = "alembic"
	}
	cmd := exec.Command(command, full...)
	cmd.Dir = r.Dir
	cmd.Env = r.childEnv()
	stdout := &capBuffer{max: orDefault(r.StdoutCap, DefaultStdoutCap)}
	stderr := &capBuffer{max: orDefault(r.StderrCap, DefaultStderrCap), stamp: true}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	start := time.Now()
	out := Output{ExitCode: -1}
	cmd.WaitDelay = orDuration(r.Grace, DefaultGrace) // a grandchild that keeps the pipes open cannot hold Run
	err := runGroup(ctx, cmd, orDuration(r.Grace, DefaultGrace))
	out.Duration = time.Since(start)
	out.Stdout, out.StdoutTruncated = stdout.String(), stdout.truncated
	out.Stderr, out.StderrTruncated = stderr.String(), stderr.truncated
	out.LineTimes = stderr.lines()
	var exit *exec.ExitError
	switch {
	case err == nil:
		out.ExitCode = 0
	case errors.As(err, &exit) && ctx.Err() == nil:
		out.ExitCode = exit.ExitCode()
		err = nil
	case ctx.Err() != nil:
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return out, fmt.Errorf("%s did not finish within %s and was stopped", firstWord(args), timeout)
		}
		return out, fmt.Errorf("%s was stopped: %w", firstWord(args), ctx.Err())
	default:
		return out, fmt.Errorf("could not run %s: %s", command, r.CleanText(err.Error(), false))
	}
	return out, err
}

func firstWord(args []string) string {
	if len(args) == 0 {
		return "the command"
	}
	return "alembic " + args[0]
}

// Clean hides the address, its password in every form, and everything in
// Secrets from s. truncated says that s was cut at a size cap: a secret that
// was cut in the middle leaves its first half at the end of s, and that tail
// is hidden too.
func (r *Runner) Clean(s string, truncated bool) string {
	secrets := r.secrets()
	s = dbadapter.Scrub(s, secrets...)
	if truncated {
		for _, x := range secrets {
			for k := len(x) - 1; k >= 1; k-- {
				if strings.HasSuffix(s, x[:k]) {
					s = s[:len(s)-k] + dbadapter.Redacted
					break
				}
			}
		}
	}
	return s
}

// CleanText is Clean for a message that goes into a result or a log: it also
// hides the database's host name and the user name (as whole words). Do not use
// it on SQL, where the user name is real content, or on names that must stay
// exact (see FinishResult).
func (r *Runner) CleanText(s string, truncated bool) string {
	host, user := dbadapter.URLIdentity(r.URL)
	return dbadapter.ScrubIdentity(r.Clean(s, truncated), host, user)
}

func orDefault(v, d int) int {
	if v <= 0 {
		return d
	}
	return v
}

func orDuration(v, d time.Duration) time.Duration {
	if v <= 0 {
		return d
	}
	return v
}

// DefaultPassEnv names the variables every child inherits, and the prefixes
// of names (LC_ locale settings) it inherits. They are settings, not secrets.
var DefaultPassEnv = []string{
	"PATH", "HOME", "LANG", "TZ", "TMPDIR", "VIRTUAL_ENV", "PYTHONPATH",
	"SSL_CERT_FILE", "SSL_CERT_DIR", "PGSSLMODE", "PGSSLROOTCERT", "PGAPPNAME",
}

// childEnv is the child's environment, built from nothing: the names in
// DefaultPassEnv, LC_*, and PassEnv, with their values from Env (or the
// parent's environment), and then the address. Never passed, even when listed:
// LAUNCHWAY_*, the URL variable and the Unset names.
func (r *Runner) childEnv() []string {
	base := r.Env
	if base == nil {
		base = os.Environ()
	}
	name := r.URLVar
	if name == "" {
		name = DefaultURLVar
	}
	never := map[string]bool{name: true}
	for _, u := range r.Unset {
		never[u] = true
	}
	allow := map[string]bool{}
	for _, n := range DefaultPassEnv {
		allow[n] = true
	}
	for _, n := range r.PassEnv {
		allow[n] = true
	}
	env := make([]string, 0, 16)
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if never[k] || strings.HasPrefix(k, "LAUNCHWAY_") || droppedPG(k) {
			continue
		}
		if allow[k] || strings.HasPrefix(k, "LC_") {
			env = append(env, kv)
		}
	}
	if r.URL != "" {
		env = append(env, name+"="+r.URL)
	}
	return env
}

// droppedPG says whether k is a PG* variable the child must not get, whatever the caller listed: the driver
// reads them (PGOPTIONS, PGSERVICE, PGHOST, ...) and they could change the timeouts or the role the helper's
// own session checks saw (for the read verbs there is no session, so nothing else checks). Only the three
// the driver may read for the helper are passed.
func droppedPG(k string) bool {
	switch k {
	case "PGSSLMODE", "PGSSLROOTCERT", "PGAPPNAME":
		return false
	}
	return strings.HasPrefix(k, "PG")
}

// secrets is everything to hide: longest first.
func (r *Runner) secrets() []string {
	all := append(dbadapter.URLSecrets(r.URL), r.Secrets...)
	var out []string
	for _, s := range all {
		if s != "" {
			out = append(out, s)
		}
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && len(out[j]) > len(out[j-1]); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// capBuffer keeps the first max bytes written to it and counts the rest as
// truncated. It never blocks the child: a full buffer discards.
type capBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	max       int
	truncated bool
	stamp     bool
	partial   []byte
	ls        []LineTime
}

const (
	maxStampedLines = 10000
	maxLineKept     = 1024 // an upgrade line is short; a longer one is cut
)

func (c *capBuffer) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := len(p)
	if room := c.max - c.buf.Len(); room < len(p) {
		c.truncated = true
		if room > 0 {
			c.buf.Write(p[:room])
		}
	} else {
		c.buf.Write(p)
	}
	if c.stamp {
		now := time.Now()
		c.partial = append(c.partial, p...)
		for {
			i := bytes.IndexByte(c.partial, '\n')
			if i < 0 {
				break
			}
			if line := string(c.partial[:i]); len(c.ls) < maxStampedLines && strings.Contains(line, "Running upgrade ") {
				c.ls = append(c.ls, LineTime{Line: cut(strings.TrimRight(line, "\r"), maxLineKept), At: now})
			}
			c.partial = c.partial[i+1:]
		}
		if len(c.partial) > 64<<10 { // a line with no end: stop collecting it
			c.partial = nil
		}
	}
	return n, nil
}

func (c *capBuffer) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.String()
}

func (c *capBuffer) lines() []LineTime {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]LineTime(nil), c.ls...)
}

// FinishResult is what every result passes through last: secrets are hidden
// in every text field, and the host and user names in the messages only.
func (r *Runner) FinishResult(res dbadapter.Result) dbadapter.Result {
	res = dbadapter.MapText(res, func(s string) string { return r.Clean(s, false) })
	host, user := dbadapter.URLIdentity(r.URL)
	return dbadapter.MapMessages(res, func(s string) string { return dbadapter.ScrubIdentity(s, host, user) })
}
