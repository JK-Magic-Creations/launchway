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
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/awsauth"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/observe"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
	"github.com/jk-magic-creations/launchway-kernel/station/git"
	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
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

// parse reads a command's flags, and returns exitOK when they are right, or the exit code of the usage error they are.
func parse(name string, fs *flag.FlagSet, args []string, stderr io.Writer) int {
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if fs.NArg() != 0 {
		return say(stderr, exitUsage, "station %s: no argument is taken: %s\n", name, strings.Join(fs.Args(), " "))
	}
	return exitOK
}

// logger writes the log to stderr in the format the flags name.
func (c common) logger(stderr io.Writer) (*slog.Logger, error) {
	switch c.logFormat {
	case "text":
		return slog.New(observe.Scrub(slog.NewTextHandler(stderr, nil))), nil
	case "json":
		return slog.New(observe.Scrub(slog.NewJSONHandler(stderr, nil))), nil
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

// needState says whether the state directory flag was given: without it a command is a usage error, and the result is that code.
func (c common) needState(stderr io.Writer) int {
	if c.stateDir == "" {
		return say(stderr, exitUsage, "station: --state-dir is required: the directory the Station keeps its identity in\n")
	}
	return exitOK
}

// signalled is a context that ends when the program is asked to stop: the commands that make one call stop with it.
func signalled() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// errJoinCodeOpen is the refusal of a join code file that others can read.
var errJoinCodeOpen = errors.New("the join code file is readable by others: make it readable only by its owner (mode 0600)")

// failed writes one line for an error, through the structured logger, and returns the exit code for it.
func failed(stderr io.Writer, err error) int {
	slog.New(observe.Scrub(slog.NewTextHandler(stderr, nil))).Error("the command failed", "error", err)
	return exitFailed
}

// refused writes the one line a refused Station gets and returns the exit code for a refusal.
func refused(stderr io.Writer) int {
	return say(stderr, exitRefused, "station: the server no longer accepts this Station: it was revoked or its key was moved. Join again with a new join code.\n")
}

// lockWait is how long a command waits for another that holds the state directory: a join or a key rotation in progress.
const lockWait = 30 * time.Second

// lockState takes the lock of the state directory, waiting up to lockWait for another command to let it go, and says in one line what
// it was waiting for when it gives up. exclusive is for the commands that write the identity; run takes it shared, only while it
// reads the identity, so it waits for a join in progress and does not start on a half-made identity.
func lockState(dir *state.Dir, exclusive bool) (unlock func() error, err error) {
	ctx, stop := signalled()
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, lockWait)
	defer cancel()
	unlock, err = dir.Lock(ctx, !exclusive)
	if err != nil {
		return nil, errors.New("another station command (a join or a key rotation) holds the state directory: try again when it ends")
	}
	return unlock, nil
}

// join makes the Station's key, joins a pool with a join code and keeps the identity the server gave. It is safe to run again: a
// Station that has already joined this server and Organization does nothing and succeeds, without reading the join code or reaching
// the server, so a start script or an init container may run it at every start, on every replica (each with a state directory of its
// own). A Station that joined another server or Organization refuses, and --rejoin joins again with a new join code and a new key: the
// way back for a Station the server revoked.
func join(args []string, stdin io.Reader, stderr io.Writer, clk clock.Clock) int {
	var c common
	var server, organization, codeFile string
	var rejoin bool
	fs := flag.NewFlagSet("join", flag.ContinueOnError)
	addCommon(fs, &c)
	fs.StringVar(&server, "server", "", "the server's address, https (or http for a loopback host)")
	fs.StringVar(&organization, "organization", "", "the slug of the Organization to join")
	fs.StringVar(&codeFile, "join-code-file", "", "a file that holds the join code, readable only by its owner; - reads it from standard input")
	fs.BoolVar(&rejoin, "rejoin", false, "join again with a new join code and a new key, though the Station has joined: for a Station the server revoked")
	if code := parse("join", fs, args, stderr); code != exitOK {
		return code
	}
	if server == "" || organization == "" || codeFile == "" {
		return say(stderr, exitUsage, "station join: --server, --organization and --join-code-file are required\n")
	}
	if code := c.needState(stderr); code != exitOK {
		return code
	}
	log, err := c.logger(stderr)
	if err != nil {
		return failed(stderr, err)
	}
	dir, err := c.openState()
	if err != nil {
		return failed(stderr, err)
	}
	unlock, err := lockState(dir, true)
	if err != nil {
		return failed(stderr, err)
	}
	defer func() {
		if uerr := unlock(); uerr != nil {
			log.Warn("the state directory's lock was not released cleanly", "error", uerr)
		}
	}()
	if done, code := alreadyJoined(dir, log, stderr, server, organization, rejoin); done {
		return code
	}
	code, err := readJoinCode(codeFile, stdin)
	if err != nil {
		return failed(stderr, err)
	}
	ca, err := c.caPEM()
	if err != nil {
		return failed(stderr, err)
	}
	j, key, err := joinPool(clk, server, organization, ca, code)
	if err != nil {
		return joinFailed(stderr, err)
	}
	id := state.Identity{
		Server: server, Organization: organization, OrganizationID: j.OrganizationID, Station: j.Station, Pool: j.Pool,
		KeyVersion: j.KeyVersion, Labels: j.Labels,
	}
	if err := dir.Save(id, key); err != nil {
		return failed(stderr, err)
	}
	log.Info("joined", "station", j.Station.String(), "pool", j.Pool.String(), "organization", organization)
	return say(stderr, exitOK, "station: joined %s, in pool %s\n", organization, j.Pool)
}

// alreadyJoined decides a join of a state directory that may hold an identity. It says done, with the exit code, when there is nothing
// more to do: the identity is this server's and Organization's (success), it is another's (refused), or the directory cannot be read.
// With --rejoin, or with no identity, it says not done: the join goes on.
func alreadyJoined(dir *state.Dir, log *slog.Logger, stderr io.Writer, server, organization string, rejoin bool) (done bool, code int) {
	had, _, err := dir.Load()
	switch {
	case errors.Is(err, state.ErrNotJoined):
		return false, exitOK
	case err != nil:
		return true, failed(stderr, err)
	case rejoin:
		return false, exitOK
	case strings.TrimRight(had.Server, "/") == strings.TrimRight(server, "/") && had.Organization == organization:
		log.Info("already joined", "station", had.Station.String(), "pool", had.Pool.String(), "organization", organization)
		return true, say(stderr, exitOK, "station: already joined %s, in pool %s; nothing to do\n", organization, had.Pool)
	}
	return true, failed(stderr, errors.New("the Station has already joined another server or Organization: its identity is in the state directory (--rejoin joins again with a new join code)"))
}

// joinPool makes the Station's key and joins the pool with the code. The key is returned for the caller to keep when the join is answered.
func joinPool(clk clock.Clock, server, organization string, ca []byte, code string) (client.Joined, ed25519.PrivateKey, error) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return client.Joined{}, nil, fmt.Errorf("make the key: %w", err)
	}
	cl, err := client.New(client.Config{Server: server, Organization: organization, CA: ca, Clock: clk})
	if err != nil {
		return client.Joined{}, nil, err
	}
	ctx, stop := signalled()
	defer stop()
	j, err := cl.Join(ctx, code, key)
	return j, key, err
}

// joinFailed writes the one line a failed join gets: a refusal of the server, or a join that did not reach it.
func joinFailed(stderr io.Writer, err error) int {
	if isAnswer(err) {
		return failed(stderr, errors.New("the server refused the join: the code is wrong, used up, voided or expired"))
	}
	return failed(stderr, fmt.Errorf("the join did not reach the server: %w", err))
}

// stationClient is the client of a Station with its identity and key.
func stationClient(id state.Identity, key ed25519.PrivateKey, ca []byte, clk clock.Clock) (*client.Client, error) {
	start, err := uuid.NewV7()
	if err != nil {
		return nil, fmt.Errorf("name this run of the program: %w", err)
	}
	return client.New(client.Config{
		Server: id.Server, Organization: id.Organization, CA: ca, Clock: clk,
		Key: key, OrganizationID: id.OrganizationID, Station: id.Station, KeyVersion: id.KeyVersion, Start: start,
	})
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
		raw, err = os.ReadFile(filepath.Clean(path))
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
// runFlags are the flags of the run command that are its own: the others belong to the Flights and the mirrors it serves.
type runFlags struct {
	maxItems                int
	grace                   time.Duration
	storesFile, ceilingFile string
	noSecrets               bool
	gitCA                   string
}

func addRunFlags(fs *flag.FlagSet, r *runFlags) {
	fs.StringVar(&r.gitCA, "git-ca-file", "", "a PEM file of certificate authorities, added to the system's, that the Station's Git trusts over HTTPS (for this server and for hosts with a private authority); readable only by its owner; verification cannot be turned off")
	fs.IntVar(&r.maxItems, "max-items", 1, "how many items run at once, from 1 to 32")
	fs.DurationVar(&r.grace, "grace", 30*time.Second, "how long running handlers may go on after the program is asked to stop")
	fs.StringVar(&r.storesFile, "secret-stores", "", "a JSON file that names the stores this Station reads secrets from, readable only by its owner")
	fs.StringVar(&r.ceilingFile, "ceiling", "", "a JSON file that limits which stores, keys and destinations this Station will ever read, whatever the server allows; needs --secret-stores")
	fs.BoolVar(&r.noSecrets, "no-secrets", false, "say that this Station reads no secrets for its steps: without it, --secret-stores and --ceiling are required")
}

func runCommand(args []string, stderr io.Writer, clk clock.Clock) int {
	var c common
	var r runFlags
	var ff flightFlags
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	addCommon(fs, &c)
	addFlightFlags(fs, &ff)
	mf := addMirrorFlags(fs)
	addRunFlags(fs, &r)
	if code := parse("run", fs, args, stderr); code != exitOK {
		return code
	}
	if code := c.needState(stderr); code != exitOK {
		return code
	}
	if fault := firstFault(runFlagFault(r.maxItems, r.storesFile, r.ceilingFile, r.noSecrets), ff.fault(), mf.fault()); fault != "" {
		return say(stderr, exitUsage, "station run: %s\n", fault)
	}
	log, err := c.logger(stderr)
	if err != nil {
		return failed(stderr, err)
	}
	root, cancelRoot := context.WithCancel(context.Background())
	defer cancelRoot()
	layer, err := openSecrets(root, r.storesFile, r.ceilingFile, log, clk)
	if err != nil {
		return failed(stderr, err)
	}
	a, id, err := c.newAgent(layer, r.maxItems, r.grace, log, clk)
	if err != nil {
		return failed(stderr, err)
	}
	if err = c.gitTrust(r.gitCA, &ff, mf); err != nil {
		return failed(stderr, err)
	}
	if err = registerFlight(root, a, ff, id.Station.String(), log, clk, layer); err != nil {
		return failed(stderr, err)
	}
	if err = registerMirror(a, *mf, layer, log); err != nil {
		return failed(stderr, err)
	}
	log.Info("running", "station", id.Station.String(), "max_items", r.maxItems, "executor", ff.executor)
	if err := runUntilStopped(a, log); err != nil {
		if errors.Is(err, client.ErrRefused) {
			return refused(stderr)
		}
		return failed(stderr, err)
	}
	log.Info("stopped")
	return exitOK
}

// newAgent opens the Station's identity and makes the agent that runs under it.
func (c common) newAgent(layer *secrets.Layer, maxItems int, grace time.Duration, log *slog.Logger, clk clock.Clock) (*agent.Agent, state.Identity, error) {
	dir, err := c.openState()
	if err != nil {
		return nil, state.Identity{}, err
	}
	id, key, err := loadIdentity(dir)
	if err != nil {
		return nil, state.Identity{}, err
	}
	ca, err := c.caPEM()
	if err != nil {
		return nil, state.Identity{}, err
	}
	cl, err := stationClient(id, key, ca, clk)
	if err != nil {
		return nil, state.Identity{}, err
	}
	a, err := agent.New(agent.Config{
		Server: cl, Client: cl, Secrets: layer, Clock: clk, Slots: maxItems, Grace: grace, Pacer: wait.Real(), Log: log,
	})
	return a, id, err
}

// firstFault is the first of the faults of the flags that is not empty, or "" when none is.
func firstFault(faults ...string) string {
	for _, f := range faults {
		if f != "" {
			return f
		}
	}
	return ""
}

// runFlagFault says what is wrong with the flags of run, or "" when nothing is.
func runFlagFault(maxItems int, storesFile, ceilingFile string, noSecrets bool) string {
	switch {
	case noSecrets && (storesFile != "" || ceilingFile != ""):
		return "--no-secrets cannot be given with --secret-stores or --ceiling"
	case !noSecrets && storesFile == "" && ceilingFile == "":
		return "a Station that runs steps needs --secret-stores and --ceiling, or --no-secrets to say that its steps read no secrets"
	case maxItems < 1 || maxItems > 32:
		return "--max-items is from 1 to 32"
	case ceilingFile != "" && storesFile == "":
		return "--ceiling needs --secret-stores"
	case storesFile != "" && ceilingFile == "":
		return "--secret-stores needs --ceiling: a Station with stores and no ceiling would read whatever the server asks for"
	}
	return ""
}

// openSecrets reads the store file and the ceiling file once, at start, and makes the Station's store layer. Neither file is read
// again: a change needs a restart. With no store file there is no layer. A store file needs a ceiling file: the ceiling is the
// Station's own limit, so a server that is wrong or hostile cannot widen what the Station reads or where a credential goes. The log
// names how many stores were read, never a name of a key or a value.
func openSecrets(ctx context.Context, storesFile, ceilingFile string, log *slog.Logger, clk clock.Clock) (*secrets.Layer, error) {
	if storesFile == "" {
		return nil, nil
	}
	stores, err := secrets.LoadStores(storesFile, secrets.StoreOptions{Lookup: lookupEnv, Clock: clk, AWS: awsRole(ctx, log, clk)})
	if err != nil {
		return nil, err
	}
	ceiling, err := secrets.LoadCeiling(ceilingFile)
	if err != nil {
		return nil, err
	}
	log.Info("secret stores and ceiling read", "stores", len(stores))
	return secrets.NewLayer(stores, ceiling), nil
}

// runUntilStopped runs the agent until a signal asks the program to stop, or until the agent ends by itself. A signal stops the agent
// through Stop: the root of its calls is the program's own, so a signal never cuts a write short.
func runUntilStopped(a *agent.Agent, log *slog.Logger) error {
	root, cancelRoot := context.WithCancel(context.Background())
	defer cancelRoot()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	done := make(chan struct{})
	task := spawn.Go(root, "run the Station", func(c context.Context) error {
		defer close(done)
		return a.Run(c)
	})
	select {
	case <-signals:
		log.Info("stopping: running work gets the grace period")
		a.Stop()
	case <-done:
	}
	return task.Wait(root)
}

// loadIdentity reads the identity under the shared lock of the state directory, so it waits for a join in progress (up to lockWait) and
// never reads a half-made identity. The lock is let go as soon as the identity is read: a Station that runs does not hold it.
func loadIdentity(dir *state.Dir) (state.Identity, ed25519.PrivateKey, error) {
	unlock, err := lockState(dir, false)
	if err != nil {
		return state.Identity{}, nil, err
	}
	id, key, lerr := dir.Load()
	return id, key, errors.Join(lerr, unlock())
}

// rotateKey moves the Station to a new key, and keeps the new key and the version the server answered.
func rotateKey(args []string, stderr io.Writer, clk clock.Clock) int {
	var c common
	fs := flag.NewFlagSet("rotate-key", flag.ContinueOnError)
	addCommon(fs, &c)
	if code := parse("rotate-key", fs, args, stderr); code != exitOK {
		return code
	}
	if code := c.needState(stderr); code != exitOK {
		return code
	}
	dir, err := c.openState()
	if err != nil {
		return failed(stderr, err)
	}
	unlock, err := lockState(dir, true)
	if err != nil {
		return failed(stderr, err)
	}
	defer func() {
		if uerr := unlock(); uerr != nil {
			slog.New(observe.Scrub(slog.NewTextHandler(stderr, nil))).Warn("the state directory's lock was not released cleanly", "error", uerr)
		}
	}()
	id, key, err := dir.Load()
	if err != nil {
		return failed(stderr, err)
	}
	ca, err := c.caPEM()
	if err != nil {
		return failed(stderr, err)
	}
	cl, err := stationClient(id, key, ca, clk)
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
	return say(stderr, exitOK, "station: moved to key version %d\n", ver)
}

// gitTrust makes the bundle of certificate authorities the Station's Git verifies HTTPS servers with from the file --git-ca-file names, in
// the Station's state directory, and gives its path to both Git clients (the steps' and the mirrors'). With no file the clients keep the
// system's authorities.
func (c common) gitTrust(file string, ff *flightFlags, mf *mirrorFlags) error {
	if file == "" {
		return nil
	}
	path, err := git.TrustBundle(file, c.stateDir)
	if err != nil {
		return err
	}
	ff.caFile, mf.caFile = path, path
	return nil
}

// awsRole gives the credentials of the AWS role the Station runs as, from what AWS hands its pod or machine (awsauth.Env names the
// variables, read through lookupEnv). Asks are made under ctx, the program's.
func awsRole(ctx context.Context, log *slog.Logger, clk clock.Clock) func(bool) (secrets.AWSCredentials, error) {
	return func(instanceProfile bool) (secrets.AWSCredentials, error) {
		cfg := awsauth.Env(func(name string) string { v, _ := lookupEnv(name); return v }, clk)
		cfg.Instance = instanceProfile
		source, err := awsauth.New(ctx, cfg)
		if err != nil {
			return nil, err
		}
		log.Info("using an AWS role for a secret store", "identity", source.Kind())
		return source.Credentials, nil
	}
}
