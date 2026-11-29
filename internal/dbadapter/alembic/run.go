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
// (URLVar) and nowhere else: not on the command line, not in a file. Every
// byte read back from the child is scrubbed of the address, and of its
// password, before it leaves this package.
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

	// Secrets lists text to hide in everything read from the child, besides
	// the address and the parts of it that are credentials.
	Secrets []string
}

// Output is what one command printed and how it ended.
type Output struct {
	Stdout          string // scrubbed, at most StdoutCap bytes
	Stderr          string // scrubbed, at most StderrCap bytes
	StdoutTruncated bool
	StderrTruncated bool
	ExitCode        int // -1 when the command did not run or was killed by a signal
	Duration        time.Duration
	// Lines holds the time each line of standard error arrived, for commands
	// that log progress; only lines that start "INFO" or similar are of interest,
	// so only the first 10000 lines are kept.
	LineTimes []LineTime
}

// LineTime is one line of standard error and when it arrived.
type LineTime struct {
	Line string // scrubbed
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
	secrets := r.secrets()

	start := time.Now()
	out := Output{ExitCode: -1}
	cmd.WaitDelay = orDuration(r.Grace, DefaultGrace) // a grandchild that keeps the pipes open cannot hold Run
	err := runGroup(ctx, cmd, orDuration(r.Grace, DefaultGrace))
	out.Duration = time.Since(start)
	out.Stdout, out.StdoutTruncated = scrub(stdout.String(), secrets), stdout.truncated
	out.Stderr, out.StderrTruncated = scrub(stderr.String(), secrets), stderr.truncated
	for _, lt := range stderr.lines() {
		out.LineTimes = append(out.LineTimes, LineTime{Line: scrub(lt.Line, secrets), At: lt.At})
	}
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
		return out, fmt.Errorf("could not run %s: %s", command, scrub(err.Error(), secrets))
	}
	return out, err
}

func firstWord(args []string) string {
	if len(args) == 0 {
		return "the command"
	}
	return "alembic " + args[0]
}

func scrub(s string, secrets []string) string {
	for _, x := range secrets {
		s = strings.ReplaceAll(s, x, "[redacted]")
	}
	return s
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
		if never[k] || strings.HasPrefix(k, "LAUNCHWAY_") {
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

const maxStampedLines = 10000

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
			if len(c.ls) < maxStampedLines {
				c.ls = append(c.ls, LineTime{Line: strings.TrimRight(string(c.partial[:i]), "\r"), At: now})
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
