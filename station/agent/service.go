package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// Service is a container that runs beside a step: a database for its tests, say. It is started before the step's commands and removed
// with the step, it shares the step's network, so the step reaches it on localhost, and it has nothing of the step's: not its workspace,
// not its environment and not its secrets.
type Service struct {
	Name string
	// Image is a full reference with a digest or a tag; the step handler resolves it to a digest before the executor sees it.
	Image string
	Env   []string
	// Command replaces the image's own command; empty runs that one.
	Command []string
	// Ready says when the service counts as started; nil is as soon as its container runs.
	Ready *Ready
	// CPUMillis and MemoryBytes are what the service asks for; zero is the executor's own.
	CPUMillis   int
	MemoryBytes int64
}

// Ready is when a service counts as started: exactly one of Run, TCP and HTTP is set.
type Ready struct {
	// Run is a command run in the service's container, which exits 0 when the service is ready.
	Run string
	// TCP is a port the service listens on.
	TCP int
	// HTTP is a port that answers a GET of Path with a status of 2xx.
	HTTP int
	Path string
	// Every is the pause between two checks, and Within the longest the service may take.
	Every, Within time.Duration
}

// The bounds of what is asked of a service.
const (
	// checkWithin is the longest one check of a service takes.
	checkWithin = 10 * time.Second
	// checkPause is the pause between two checks of a service whose Every is not set.
	checkPause = 2 * time.Second
	// ServiceTail is how many of a service's last lines the step's log is given when something went wrong.
	ServiceTail = 20
	// serviceTailBytes bounds them.
	serviceTailBytes = 16 << 10
)

// ErrService is matched by the error of a step whose service ended or was not ready in time: the step's commands did not run.
var ErrService = errors.New("agent: a service of the step did not start")

// ServiceError is an ErrService: which service it was, why in words for a person, and what went wrong below that, if anything did.
type ServiceError struct {
	Service, Why string
	Err          error
}

func (e *ServiceError) Error() string {
	if e.Err != nil {
		return ErrService.Error() + ": " + e.Service + " " + e.Why + ": " + e.Err.Error()
	}
	return ErrService.Error() + ": " + e.Service + " " + e.Why
}

// Is says that every ServiceError is an ErrService.
func (*ServiceError) Is(target error) bool { return target == ErrService }

func (e *ServiceError) Unwrap() error { return e.Err }

// Services is what an executor can do with the services of one step that it started.
type Services interface {
	// Check runs a command for a check of the service and returns its exit status and what it wrote. With inside it runs in the service's
	// container; without, it needs only the service's network, and may run in any container that shares it.
	Check(ctx context.Context, service string, inside bool, command []string) (exit int, said string, err error)
	// Ended says whether the service's container has ended, and how in a few words ("exit 1").
	Ended(ctx context.Context, service string) (over bool, how string, err error)
	// Tail is the last lines the service wrote.
	Tail(ctx context.Context, service string, lines int) (string, error)
}

// AwaitServices waits until every service of the step is ready, saying so in the step's log. A service that ends before that, or is not
// ready within its time, is an ErrService, and its last lines are written to the log. The times of the services run side by side, as the
// services were started together.
func AwaitServices(ctx context.Context, log io.Writer, services []Service, on Services) error {
	within, ends := make([]context.Context, len(services)), make([]context.CancelFunc, 0, len(services))
	defer func() {
		for _, end := range ends {
			end()
		}
	}()
	for i, s := range services {
		within[i] = ctx
		if s.Ready != nil {
			own, end := context.WithTimeout(ctx, s.Ready.Within)
			within[i], ends = own, append(ends, end)
		}
	}
	for i, s := range services {
		if err := awaitService(ctx, within[i], s, on); errors.Is(err, ErrService) {
			return errors.Join(err, writeTail(ctx, log, s.Name, on))
		} else if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(log, "service %s is ready (%s)\n", s.Name, s.Ready.String()); err != nil {
			return err
		}
	}
	return nil
}

// awaitService checks one service until it is ready or within, which is the time it may take, is over; a service is checked at least once.
// The error of one that will not be ready is a ServiceError.
func awaitService(ctx, within context.Context, s Service, on Services) error {
	for {
		over, how, err := on.Ended(ctx, s.Name)
		switch {
		case err != nil:
			return err
		case over:
			return &ServiceError{Service: s.Name, Why: "ended before it was ready (" + how + ")"}
		case s.Ready == nil:
			return nil
		}
		ok, said, cerr := s.Ready.check(ctx, s.Name, on)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if ok {
			return nil
		}
		pause := s.Ready.Every
		if pause <= 0 {
			pause = checkPause
		}
		if werr := wait.For(within, "the service "+s.Name, pause); werr != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return &ServiceError{Service: s.Name, Why: fmt.Sprintf("was not ready within %s (%s): the last check said: %s", s.Ready.Within, s.Ready, said), Err: cerr}
		}
	}
}

// String is what is waited for, in a few words.
func (r *Ready) String() string {
	switch {
	case r == nil:
		return "it runs"
	case r.Run != "":
		return "its check exits 0"
	case r.TCP > 0:
		return "it listens on port " + strconv.Itoa(r.TCP)
	default:
		return "GET " + r.Path + " on port " + strconv.Itoa(r.HTTP) + " answers 2xx"
	}
}

// httpCheck asks an address with what the image has. Its status is 4 when it has neither program, which no later check changes.
const httpCheck = `if command -v curl >/dev/null 2>&1; then
	code=$(curl -s -o /dev/null -m 8 -w '%{http_code}' "$1"); case "$code" in 2??) exit 0;; esac; echo "status $code"; exit 1
elif command -v wget >/dev/null 2>&1; then exec wget -q -T 8 -O /dev/null "$1"
fi
echo "the image has neither curl nor wget: use ready: { tcp: PORT } or ready: { run: COMMAND }"; exit 4`

// check makes one check of a service. said is what a check that failed said, on one line; err is why it could not be made.
func (r *Ready) check(ctx context.Context, service string, on Services) (ok bool, said string, err error) {
	cctx, cancel := context.WithTimeout(ctx, checkWithin)
	defer cancel()
	command := []string{"sh", "-c", r.Run}
	switch {
	case r.TCP > 0:
		// The kernel's own table of sockets: it needs no program that connects, and a check leaves no connection in the service's log.
		command = []string{"cat", "/proc/net/tcp", "/proc/net/tcp6"}
	case r.HTTP > 0:
		command = []string{"sh", "-c", httpCheck, "sh", "http://127.0.0.1:" + strconv.Itoa(r.HTTP) + r.Path}
	}
	exit, out, err := on.Check(cctx, service, r.Run != "", command)
	switch {
	case err != nil:
		return false, "it could not be made", err
	case r.TCP > 0 && listens(out, r.TCP): // cat fails when there is no IPv6, having written the other table
		return true, "", nil
	case r.TCP > 0 && strings.Contains(out, "local_address"):
		return false, "nothing listens on port " + strconv.Itoa(r.TCP), nil
	case r.TCP == 0 && exit == 0:
		return true, "", nil
	}
	return false, oneLine(fmt.Sprintf("exit %d %s", exit, out)), nil
}

// listens says whether a table of sockets as /proc/net/tcp has it holds one that listens on the port, on any address.
func listens(table string, port int) bool {
	const listening = "0A"
	want := fmt.Sprintf(":%04X", port)
	for line := range strings.Lines(table) {
		f := strings.Fields(line)
		if len(f) > 3 && f[3] == listening && strings.HasSuffix(f[1], want) {
			return true
		}
	}
	return false
}

// SayAfter is SayServices for a step whose commands failed by themselves, and nothing for another. What could not be read or written is output lost
// (ErrOutput): it does not change how the step ended.
func SayAfter(ctx context.Context, log io.Writer, services []Service, on Services, out Outcome) error {
	if out.Exit == 0 || out.Canceled {
		return nil
	}
	if err := SayServices(ctx, log, services, on); err != nil {
		return fmt.Errorf("%w: %w", ErrOutput, err)
	}
	return nil
}

// SayServices writes to the log of a step that failed what its services were doing: whether each still runs, and its last lines. What it
// cannot read is said there in a few words, and the error says why.
func SayServices(ctx context.Context, log io.Writer, services []Service, on Services) error {
	var unread error
	for _, s := range services {
		state := "still ran"
		switch over, how, err := on.Ended(ctx, s.Name); {
		case err != nil:
			state, unread = "was in a state that could not be read", errors.Join(unread, err)
		case over:
			state = "had ended (" + how + ")"
		}
		if _, err := fmt.Fprintf(log, "service %s %s when the step failed\n", s.Name, state); err != nil {
			return err
		}
		unread = errors.Join(unread, writeTail(ctx, log, s.Name, on))
	}
	return unread
}

// writeTail writes the last lines of a service to the log, each with the service's name. That they could not be read is said there, and why is
// the error.
func writeTail(ctx context.Context, log io.Writer, service string, on Services) error {
	tail, unread := on.Tail(ctx, service, ServiceTail)
	if unread != nil {
		tail = "its output could not be read"
	}
	if len(tail) > serviceTailBytes {
		tail = tail[len(tail)-serviceTailBytes:]
	}
	if strings.TrimSpace(tail) == "" {
		tail = "it wrote nothing"
	}
	for line := range strings.Lines(strings.TrimRight(tail, "\r\n") + "\n") {
		if _, err := fmt.Fprintf(log, "%s | %s\n", service, strings.TrimRight(line, "\r\n")); err != nil {
			return err
		}
	}
	return unread
}

// oneLine is a text on one line, cut short.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 300 {
		s = strings.ToValidUTF8(s[:300], "") + "…"
	}
	return s
}
