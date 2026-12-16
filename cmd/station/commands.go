package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
	"github.com/jk-magic-creations/launchway-kernel/station/state"
)

// common are the flags every command takes.
type common struct {
	stateDir, caFile, logFormat string
}

// addCommon registers the flags every command shares on fs.
func addCommon(fs *flag.FlagSet, c *common) {
	fs.StringVar(&c.stateDir, "state-dir", "", "the directory the Station keeps its identity in (required)")
	fs.StringVar(&c.caFile, "ca-file", "", "a PEM file of a private certificate authority, for a server whose certificate it signed")
	fs.StringVar(&c.logFormat, "log-format", "text", "the format of the log: text or json")
}

// parse reads a command's flags. It writes the usage of the command to stderr when the flags are wrong.
func parse(name string, fs *flag.FlagSet, args []string, stderr io.Writer) bool {
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		return false
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "station %s: no argument is taken: %s\n", name, strings.Join(fs.Args(), " "))
		return false
	}
	return true
}

// logger writes the log to stderr in the format the flags name.
func (c common) logger(stderr io.Writer) (*slog.Logger, error) {
	switch c.logFormat {
	case "text":
		return slog.New(slog.NewTextHandler(stderr, nil)), nil
	case "json":
		return slog.New(slog.NewJSONHandler(stderr, nil)), nil
	default:
		return nil, fmt.Errorf("--log-format is text or json, not %q", c.logFormat)
	}
}

// caPEM reads the private authority's certificates, or nothing when no file is named.
func (c common) caPEM() ([]byte, error) {
	if c.caFile == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(c.caFile)
	if err != nil {
		return nil, fmt.Errorf("read --ca-file: %w", err)
	}
	return raw, nil
}

// openState opens the state directory the flags name. The flag is required, so the directory is never a default.
func (c common) openState() (*state.Dir, error) {
	return state.Open(c.stateDir)
}

// needState says whether the state directory flag was given; without it a command is a usage error.
func (c common) needState(stderr io.Writer) bool {
	if c.stateDir == "" {
		fmt.Fprintln(stderr, "station: --state-dir is required: the directory the Station keeps its identity in")
		return false
	}
	return true
}

// signalled is a context that ends when the program is asked to stop: the commands that make one call stop with it.
func signalled() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// errJoinCodeOpen is the refusal of a join code file that others can read.
var errJoinCodeOpen = errors.New("the join code file is readable by others: make it readable only by its owner (mode 0600)")

// failed writes one line for an error, through the structured logger, and returns the exit code for it.
func failed(stderr io.Writer, err error) int {
	slog.New(slog.NewTextHandler(stderr, nil)).Error("the command failed", "error", err)
	return exitFailed
}

// refused writes the one line a refused Station gets and returns the exit code for a refusal.
func refused(stderr io.Writer) int {
	fmt.Fprintln(stderr, "station: the server no longer accepts this Station: it was revoked or its key was moved. Join again with a new join code.")
	return exitRefused
}

// join makes the Station's key, joins a pool with a join code and keeps the identity the server gave.
func join(args []string, stdin io.Reader, stderr io.Writer, clk clock.Clock) int {
	var c common
	var server, organization, codeFile string
	fs := flag.NewFlagSet("join", flag.ContinueOnError)
	addCommon(fs, &c)
	fs.StringVar(&server, "server", "", "the server's address, https (or http for a loopback host)")
	fs.StringVar(&organization, "organization", "", "the slug of the Organization to join")
	fs.StringVar(&codeFile, "join-code-file", "", "a file that holds the join code, readable only by its owner; - reads it from standard input")
	if !parse("join", fs, args, stderr) {
		return exitUsage
	}
	if server == "" || organization == "" || codeFile == "" {
		fmt.Fprintln(stderr, "station join: --server, --organization and --join-code-file are required")
		return exitUsage
	}
	if !c.needState(stderr) {
		return exitUsage
	}
	log, err := c.logger(stderr)
	if err != nil {
		return failed(stderr, err)
	}
	dir, err := c.openState()
	if err != nil {
		return failed(stderr, err)
	}
	if _, _, err := dir.Load(); err == nil {
		return failed(stderr, errors.New("the Station has already joined: its identity is in the state directory"))
	} else if !errors.Is(err, state.ErrNotJoined) {
		return failed(stderr, err)
	}
	code, err := readJoinCode(codeFile, stdin)
	if err != nil {
		return failed(stderr, err)
	}
	ca, err := c.caPEM()
	if err != nil {
		return failed(stderr, err)
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return failed(stderr, fmt.Errorf("make the key: %w", err))
	}
	cl, err := client.New(client.Config{Server: server, Organization: organization, CA: ca, Clock: clk})
	if err != nil {
		return failed(stderr, err)
	}
	ctx, stop := signalled()
	defer stop()
	j, err := cl.Join(ctx, code, key)
	if err != nil {
		if isAnswer(err) {
			return failed(stderr, errors.New("the server refused the join: the code is wrong, used up, voided or expired"))
		}
		return failed(stderr, fmt.Errorf("the join did not reach the server: %w", err))
	}
	id := state.Identity{
		Server: server, Organization: organization, OrganizationID: j.OrganizationID, Station: j.Station, Pool: j.Pool,
		KeyVersion: j.KeyVersion, Labels: j.Labels,
	}
	if err := dir.Save(id, key); err != nil {
		return failed(stderr, err)
	}
	log.Info("joined", "station", j.Station.String(), "pool", j.Pool.String(), "organization", organization)
	fmt.Fprintf(stderr, "station: joined %s, in pool %s\n", organization, j.Pool)
	return exitOK
}

// isAnswer says whether an error is an answer of the server, rather than a failure to reach it.
func isAnswer(err error) bool {
	return err != nil && !client.IsNetwork(err)
}

// readJoinCode reads the join code from a file the owner alone can read, or from standard input for "-". The code is trimmed and
// never printed.
func readJoinCode(path string, stdin io.Reader) (string, error) {
	var raw []byte
	var err error
	if path == "-" {
		raw, err = io.ReadAll(stdin)
		if err != nil {
			return "", fmt.Errorf("read the join code from standard input: %w", err)
		}
	} else {
		info, serr := os.Stat(path)
		if serr != nil {
			return "", fmt.Errorf("read --join-code-file: %w", serr)
		}
		if info.Mode().Perm()&0o077 != 0 {
			return "", errJoinCodeOpen
		}
		raw, err = os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("read --join-code-file: %w", err)
		}
	}
	code := strings.TrimSpace(string(raw))
	if code == "" {
		return "", errors.New("the join code is empty")
	}
	return code, nil
}

// runCommand takes work from the server and runs the handlers registered for it, until the program is asked to stop.
func runCommand(args []string, stderr io.Writer, clk clock.Clock) int {
	var c common
	var maxItems int
	var grace time.Duration
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	addCommon(fs, &c)
	fs.IntVar(&maxItems, "max-items", 1, "how many items run at once, from 1 to 32")
	fs.DurationVar(&grace, "grace", 30*time.Second, "how long running handlers may go on after the program is asked to stop")
	if !parse("run", fs, args, stderr) {
		return exitUsage
	}
	if maxItems < 1 || maxItems > 32 {
		fmt.Fprintln(stderr, "station run: --max-items is from 1 to 32")
		return exitUsage
	}
	if !c.needState(stderr) {
		return exitUsage
	}
	log, err := c.logger(stderr)
	if err != nil {
		return failed(stderr, err)
	}
	dir, err := c.openState()
	if err != nil {
		return failed(stderr, err)
	}
	id, key, err := dir.Load()
	if err != nil {
		return failed(stderr, err)
	}
	ca, err := c.caPEM()
	if err != nil {
		return failed(stderr, err)
	}
	cl, err := client.New(client.Config{
		Server: id.Server, Organization: id.Organization, CA: ca, Clock: clk,
		Key: key, OrganizationID: id.OrganizationID, Station: id.Station, KeyVersion: id.KeyVersion,
	})
	if err != nil {
		return failed(stderr, err)
	}
	a, err := agent.New(agent.Config{
		Server: cl, Client: cl, Clock: clk, Slots: maxItems, Grace: grace, Pacer: wait.Real(), Log: log,
	})
	if err != nil {
		return failed(stderr, err)
	}
	// The root is the program's own: a signal stops the agent through Stop, and the calls it is making are not cut short by it.
	root, cancelRoot := context.WithCancel(context.Background())
	defer cancelRoot()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	stopper := spawn.Go(root, "stop on a signal", func(c context.Context) error {
		select {
		case <-signals:
			log.Info("stopping: running work gets the grace period")
			a.Stop()
		case <-c.Done():
		}
		return nil
	})
	log.Info("running", "station", id.Station.String(), "max_items", maxItems)
	runErr := spawn.Go(root, "run", func(c context.Context) error { return a.Run(c) }).Wait(root)
	cancelRoot()
	_ = stopper.Wait(context.Background())
	if runErr != nil {
		if errors.Is(runErr, client.ErrRefused) {
			return refused(stderr)
		}
		return failed(stderr, runErr)
	}
	log.Info("stopped")
	return exitOK
}

// rotateKey moves the Station to a new key, and keeps the new key and the version the server answered.
func rotateKey(args []string, stderr io.Writer, clk clock.Clock) int {
	var c common
	fs := flag.NewFlagSet("rotate-key", flag.ContinueOnError)
	addCommon(fs, &c)
	if !parse("rotate-key", fs, args, stderr) || !c.needState(stderr) {
		return exitUsage
	}
	dir, err := c.openState()
	if err != nil {
		return failed(stderr, err)
	}
	id, key, err := dir.Load()
	if err != nil {
		return failed(stderr, err)
	}
	ca, err := c.caPEM()
	if err != nil {
		return failed(stderr, err)
	}
	cl, err := client.New(client.Config{
		Server: id.Server, Organization: id.Organization, CA: ca, Clock: clk,
		Key: key, OrganizationID: id.OrganizationID, Station: id.Station, KeyVersion: id.KeyVersion,
	})
	if err != nil {
		return failed(stderr, err)
	}
	_, next, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return failed(stderr, fmt.Errorf("make the key: %w", err))
	}
	ctx, stop := signalled()
	defer stop()
	ver, err := cl.RotateKey(ctx, next)
	if err != nil {
		if errors.Is(err, client.ErrRefused) {
			return refused(stderr)
		}
		return failed(stderr, fmt.Errorf("the rotation did not complete: %w", err))
	}
	id.KeyVersion = ver
	if err := dir.Save(id, next); err != nil {
		return failed(stderr, fmt.Errorf("the server moved the Station to a new key, but the new key could not be saved: join again with a new join code: %w", err))
	}
	fmt.Fprintf(stderr, "station: moved to key version %d\n", ver)
	return exitOK
}
