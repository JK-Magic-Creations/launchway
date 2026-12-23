package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/forwarded"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
	gitpeer "github.com/jk-magic-creations/launchway-kernel/modules/git/peer"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// The Git transport is served on its own listener, apart from the API: a clone or a push can run for hours, and the API server's
// limits on a request would end it. It is off unless -git-listen names an address.

// errGitRoot: the transport is on and no directory holds its repositories.
var errGitRoot = errors.New("server: the Git transport needs -git-root, the directory its repositories are kept in")

// Each commit being put together holds a connection of the database while Git works. All of them together take fewer than half of the
// connections a server has, or this does not compile: the constant would be less than zero.
const _ = uint(data.DefaultMaxConns - 2*role.WritesAtOnce - 1)

// gitArgs say where the Git transport listens, where its repositories are kept and which Git program runs.
type gitArgs struct {
	listen, root, binary string
	// peerListen is where the server with the repositories answers the cell's other servers, and roleAddress where a server without
	// them finds it (see git_peer.go). peer is the client made from roleAddress.
	peerListen, roleAddress string
	peer                    *gitpeer.Client
	// disk is the link the Git module keeps its repositories on disk through; serve makes it when the transport is on, and the
	// transport gives it its storage.
	disk *gitmodule.DiskLink
	// retention is how long a removed repository is kept whole under .removed before it is erased; zero is role.DefaultRetention.
	retention time.Duration
	// trustClock says the operator has checked the clock, so a long gap since the storage last trusted it is accepted once.
	trustClock string
	// maxRepositoryMiB is the size a repository may reach on disk; 0 is no limit.
	maxRepositoryMiB uint
	// maxArchiveMiB is the most the files of a downloaded snapshot may come to; 0 is the default.
	maxArchiveMiB uint
	// prefixes are the extra address prefixes of the transport, as given to -git-address-prefix, each one word after a slash.
	prefixes prefixList
	// trusted are the proxies in front of the transport, the ones whose X-Forwarded-For and X-Forwarded-Proto are believed; serve sets it
	// from -trusted-proxies, so a request that a trusted proxy carried over TLS counts as secure and is not refused for its Basic credential.
	trusted [][]netip.Prefix
	// marks are the headers the furthest of them writes about who connected to it; serve sets them as it does trusted.
	marks forwarded.Marks
	// ssh is Git over SSH, which is served beside the transport in the same Git role.
	ssh sshArgs
	// publicURL is the address clients reach the server's own Git at, with its prefix if it has one (-git-public-url); a pipeline is linked
	// to a repository only by an address that begins with it.
	publicURL string
	// holder names who keeps this root: the identity under which the storage-root record is kept (default "platform"). A second server that
	// keeps its own root is given its own holder; servers that share one volume share the holder.
	holder string
	// pool is the database the storage-root record is kept in; serve sets it, and nil checks and records nothing (tests of the transport alone).
	pool *data.Pool
	// roots is the record of the Git roots as the module asks it; serve gives it the pool.
	roots *gitRootRecord
	// census is the walk of the records the presence check is made of; serve sets it, and nil leaves the check off (tests of the transport alone).
	census *gitCensus
	// verifyBudget is how long the presence check may run (-git-verify-budget); zero is defaultVerifyBudget.
	verifyBudget time.Duration
	// bundles is the schedule that copies the repositories into bundles for backups.
	bundles bundleArgs
}

// prefixList is a flag that may be given many times, once for each address prefix the transport answers at besides the bare form.
type prefixList []string

func (l *prefixList) String() string { return strings.Join(*l, ",") }

func (l *prefixList) Set(v string) error {
	*l = append(*l, v)
	return nil
}

// addressPrefixes are the prefixes the door accepts: the bare form always, and each prefix given.
func (g gitArgs) addressPrefixes() []string {
	return append([]string{""}, g.prefixes...)
}

// newDisk is the link to the disk of the transport: none when the transport is off, so the module keeps records only.
func (g gitArgs) newDisk() *gitmodule.DiskLink {
	if g.listen == "" {
		return nil
	}
	return gitmodule.NewDiskLink()
}

// makeLinks makes what the parts made before the transport reach it through: the module's disk and the probe port's view of the
// schedule of bundles.
func (g *gitArgs) makeLinks(log *slog.Logger) error {
	g.disk = g.newDisk()
	g.roots = &gitRootRecord{}
	g.bundles.link = g.bundles.newLink(g.listen)
	var err error
	g.peer, err = g.newPeer(log)
	return err
}

// bindDisk gives the Git module the transport's storage. It first erases what a crash left behind in it (the repositories waiting
// to be erased, the unfinished ones and the held pushes), which is safe because nothing has used the storage yet: the module's jobs
// get the disk only after this, and the listener serves after both.
func bindDisk(log *slog.Logger, storage *role.Storage, disk *gitmodule.DiskLink, pool *data.Pool, holder string) error {
	if disk == nil {
		return nil
	}
	err := storage.Sweep()
	if errors.Is(err, role.ErrClock) {
		// A clock that cannot be trusted keeps the removed repositories; it does not keep the server from starting.
		log.Warn("the removed repositories are not erased: the clock cannot be trusted to age them", "error", err)
		err = nil
	}
	if err != nil {
		return fmt.Errorf("erase what a crash left in the storage: %w", err)
	}
	if pool != nil {
		return disk.Set(&markedDisk{Disk: importingDisk{storage}, pool: pool, holder: holder})
	}
	return disk.Set(importingDisk{storage})
}

func (g *gitArgs) register(fs *flag.FlagSet) {
	fs.StringVar(&g.listen, "git-listen", "", "the address of the Git transport (clone and fetch of public repositories); empty leaves it off")
	fs.StringVar(&g.peerListen, "git-peer-listen", "", "the address this server, which keeps the repositories, answers the cell's other servers on; with -git-listen only, and never to be reachable by anyone else")
	fs.StringVar(&g.roleAddress, "git-role-address", "", "the host and port of the server that keeps the repositories (its -git-peer-listen), for a server that keeps none")
	fs.StringVar(&g.root, "git-root", "", "the absolute directory the Git repositories are kept in; required with -git-listen")
	fs.StringVar(&g.binary, "git-binary", "/usr/bin/git", "the absolute path of the git program; it must be 2.55.1 or newer")
	fs.StringVar(&g.trustClock, "git-removed-trust-clock", "", "YYYY-MM-DD (UTC, today): the clock is right, so removed repositories are erased by it even when it is more than a day ahead of the last time the storage trusted it, or the mark is lost; on any other day it is ignored")
	fs.StringVar(&g.holder, "git-holder", "", "who keeps the Git storage root, the name its storage-root record is kept under (default platform); servers that share one volume share the name, and a server with a root of its own gives it another")
	fs.Var(&g.prefixes, "git-address-prefix", "an extra address prefix of the transport besides the bare form /{organization}/{repository}.git, such as /git for deployments whose addresses are written with it; repeatable; the word must be one no Organization can hold")
	fs.UintVar(&g.maxArchiveMiB, "git-max-archive-mib", 0, "the most the files of a zip or tar.gz of a ref may come to, in MiB before compression; 0 is 512")
	fs.UintVar(&g.maxRepositoryMiB, "git-max-repository-mib", 0, "the size in MiB a repository may reach on disk: a push to one that is there, or that would pass it, is refused; 0 is no limit")
	g.ssh.register(fs)
	g.bundles.register(fs)
	fs.StringVar(&g.publicURL, "git-public-url", "", "the address clients reach this server's Git at, with the address prefix if it has one, such as https://git.example.com or https://example.com/git; a pipeline is linked to a repository only by the address this makes of it, and a Station reads a repository to push a mirror at the same address; it is https with no user part, query or fragment and a clean prefix")
	fs.DurationVar(&g.verifyBudget, "git-verify-budget", defaultVerifyBudget, "how long the start's check that every repository the database lists is on the root may run; the transport serves nothing until it ends")
	fs.DurationVar(&g.retention, "git-removed-retention", role.DefaultRetention, "how long a removed repository is kept whole under .removed before it is erased (at least 24h)")
}

// validate refuses a transport that is on without a directory for its repositories.
func (g gitArgs) validate() error {
	if g.listen != "" && g.root == "" {
		return errGitRoot
	}
	if err := g.checkPeer(); err != nil {
		return err
	}
	if err := g.ssh.validate(g); err != nil {
		return err
	}
	if err := g.bundles.validate(g.listen); err != nil {
		return err
	}
	if _, err := time.Parse(time.DateOnly, g.trustClock); g.trustClock != "" && err != nil {
		return fmt.Errorf("server: -git-removed-trust-clock is a date as YYYY-MM-DD, not %q", g.trustClock)
	}
	if g.publicURL != "" {
		if err := gitmodule.CheckGitAddress(g.publicURL); err != nil {
			return fmt.Errorf("server: -git-public-url %w", err)
		}
	}
	if err := g.checkHolder(); err != nil {
		return err
	}
	if g.listen != "" && g.retention != 0 && g.retention < role.MinRetention {
		return fmt.Errorf("server: -git-removed-retention is at least %s, not %s", role.MinRetention, g.retention)
	}
	return nil
}

// storageOptions are the options the storage of the transport is opened with.
func (g gitArgs) storageOptions(clk clock.Clock) []role.StorageOption {
	opts := []role.StorageOption{role.WithRetention(clk, g.retentionOrDefault())}
	if g.trustClock != "" {
		opts = append(opts, role.WithTrustedClock(g.trustClock))
	}
	if g.bundles.timeout > 0 {
		opts = append(opts, role.WithBundleTimeout(g.bundles.timeout))
	}
	return opts
}

// retentionOrDefault is the retention of removed repositories the storage is opened with.
func (g gitArgs) retentionOrDefault() time.Duration {
	if g.retention == 0 {
		return role.DefaultRetention
	}
	return g.retention
}

// openGitStorage opens the storage root, says what it warns of, checks that it is the root the database recorded and binds the
// Git module's disk to it. A storage it opened is closed again when a step after it fails.
func openGitStorage(ctx context.Context, log *slog.Logger, clk clock.Clock, g gitArgs, runner role.Runner) (*role.Storage, error) {
	storage, err := role.NewStorage(ctx, g.root, g.binary, runner, g.storageOptions(clk)...)
	if err != nil {
		return nil, err
	}
	for _, w := range storage.Warnings() {
		log.Warn("the storage of the Git repositories", "warning", w)
	}
	if err = storage.CheckRestored(); err != nil {
		return nil, errors.Join(err, storage.Close())
	}
	if g.pool != nil {
		if err = verifyGitRoot(ctx, g.pool, storage, g.holderOrDefault(), clk, g.presenceOf(storage)); err != nil {
			return nil, errors.Join(err, storage.Close())
		}
	}
	return storage, nil
}

// presenceOf is the presence check for a storage, or none when the server gave no census.
func (g gitArgs) presenceOf(storage *role.Storage) data.StoragePresence {
	if g.census == nil {
		return nil
	}
	c := *g.census
	if c.budget = g.verifyBudget; c.budget == 0 {
		c.budget = defaultVerifyBudget
	}
	return c.presence(storage.Exists)
}

// completeStorage is what stands between a storage whose root was recognized and a transport that serves it: the check that every
// repository the database lists is on the root, and then the binding of the disk to the Git module. The disk is bound only after the
// check, so a job of the module cannot make a missing repository's directory and so make the check pass. A failure here leaves the
// transport answering 503 until the server is started again.
func completeStorage(ctx context.Context, log *slog.Logger, g gitArgs, storage *role.Storage) error {
	if g.pool != nil {
		if err := data.CheckStoragePresence(ctx, g.presenceOf(storage)); err != nil {
			return err
		}
	}
	return bindDisk(log, storage, g.disk, g.pool, g.holderOrDefault())
}

// prepareGate makes the gate of the transport. With a census the check is a walk of every Organization's records and takes as long as
// the installation is large, so the gate starts closed and startVerification opens it; without one the check ends here, before
// anything listens, and the gate is open.
func prepareGate(ctx context.Context, log *slog.Logger, g gitArgs, storage *role.Storage) (*verifyGate, error) {
	if g.census != nil && g.pool != nil {
		return newVerifyGate(false), nil
	}
	if err := completeStorage(ctx, log, g, storage); err != nil {
		return nil, err
	}
	return newVerifyGate(true), nil
}

// startVerification runs the check that prepareGate left for later, when there is one: it opens the gate when the storage is verified
// and fails it, for good, when it is not. It returns the task to wait for, or nil when the gate was open from the start.
func startVerification(life context.Context, log *slog.Logger, g gitArgs, storage *role.Storage, gate *verifyGate) *spawn.Task {
	if g.census == nil || g.pool == nil {
		return nil
	}
	return spawn.Go(life, "git storage verification", func(ctx context.Context) error {
		if err := completeStorage(ctx, log, g, storage); err != nil {
			gate.fail()
			log.LogAttrs(ctx, slog.LevelError, "the Git storage failed its check and the transport serves nothing", slog.Any("error", err))
			return nil
		}
		gate.open()
		log.LogAttrs(ctx, slog.LevelInfo, "the Git storage is verified and the transport serves")
		if err := g.census.leftovers(ctx, storage); err != nil && ctx.Err() == nil {
			log.LogAttrs(ctx, slog.LevelError, "the Git storage could not be searched for repositories that no record names", slog.Any("error", err))
		}
		return nil
	})
}

// limits are the bounds the flags set.
func (g gitArgs) limits() role.Limits {
	return role.Limits{MaxRepositoryBytes: int64(min(g.maxRepositoryMiB, 1<<40)) << 20,
		Browse: role.BrowseLimits{MaxArchive: int64(min(g.maxArchiveMiB, 1<<20)) << 20}}
}

// startGit serves the Git transport on the listener named by g, until the stop it returns is called. Off, it does nothing and
// returns a stop that does nothing. wrap puts the role behind the kernel's transport door before the listener serves anything.
func startGit(base context.Context, log *slog.Logger, clk clock.Clock, g gitArgs, runner role.Runner,
	wrap func(*role.Server) (http.Handler, error),
) (func(context.Context) error, error) {
	if g.listen == "" {
		return func(context.Context) error { return nil }, nil
	}
	network, err := forwarded.New(g.trusted)
	if err != nil {
		return nil, fmt.Errorf("the Git transport: %w", err)
	}
	// The transport's own life ends when it is stopped: the role's Wait returns once that context ends and its work has exited.
	life, endLife := context.WithCancel(base)
	storage, err := openGitStorage(life, log, clk, g, runner)
	if err != nil {
		endLife()
		return nil, fmt.Errorf("the Git transport: %w", err)
	}
	audit, endAudit := context.WithCancel(base)
	// The storage root is held by this process until the transport has stopped; a second process on the volume is refused at open.
	srv, err := role.NewServer(role.Config{Storage: storage, Authorizer: gitAuthorizer{}, Gate: role.NewNameGate(storage),
		Context: life, AuditContext: audit, Clock: clk, Logger: log, Network: network.With(g.marks), Observer: gitObserver{log: log},
		Limits: g.limits()})
	if err != nil {
		endLife()
		endAudit()
		return nil, fmt.Errorf("the Git transport: %w", errors.Join(err, storage.Close()))
	}
	rollback := func(err error) error {
		endLife()
		endAudit()
		grace, cancel := context.WithTimeout(base, shutdownGrace)
		defer cancel()
		return errors.Join(err, srv.Wait(grace), storage.Close())
	}
	handler, err := wrap(srv)
	if err != nil {
		return nil, rollback(fmt.Errorf("the Git transport door: %w", err))
	}
	gate, err := prepareGate(life, log, g, storage)
	if err != nil {
		return nil, rollback(fmt.Errorf("the Git transport: %w", err))
	}
	hs := &http.Server{Handler: gate.wrap(gitRoutes(handler, clk, log, network)), ReadHeaderTimeout: gitHeaderTimeout, ErrorLog: serverErrorLog(log)}
	// Made before anything listens, so a schedule that cannot be made stops the transport from starting.
	bundling, err := g.bundles.start(life, log, clk, storage, gate)
	if err != nil {
		return nil, rollback(fmt.Errorf("the Git transport: %w", err))
	}
	stopSSH, err := startSSH(base, log, clk, g.ssh, srv, handler, gate)
	if err != nil {
		return nil, rollback(fmt.Errorf("the Git transport: %w", err))
	}
	srv.ConfigureHTTP(hs)
	task, err := listenGit(life, log, hs, g.listen, gate)
	if err != nil {
		return nil, rollback(errors.Join(err, stopSSH(base)))
	}
	verified := startVerification(life, log, g, storage, gate)
	return func(ctx context.Context) error {
		// The order is the point. The listener first stops taking connections and lets the requests in flight finish, until ctx ends;
		// what is left is then cut. Only after that does the transport's life end, so no fetch or push is canceled inside its grace.
		// Wait then drains the pushes Git acknowledged, and the audit life, which outlives the transport's, ends last, so the record
		// of an acknowledged push is not canceled by the same shutdown that ended its request. If the grace ran out first, the audit has a
		// window of its own (auditGrace) before it ends.
		sshStopped := stopSSH(ctx)
		shut := hs.Shutdown(ctx)
		if shut != nil {
			shut = errors.Join(shut, hs.Close())
		}
		endLife()
		// A run that is going on leaves Git before the storage is closed.
		bundled := bundling.Wait(ctx)
		waited := drainGit(ctx, base, srv)
		endAudit()
		var checked error
		if verified != nil {
			checked = verified.Wait(ctx)
		}
		return errors.Join(sshStopped, shut, bundled, waited, task.Wait(ctx), checked, storage.Close())
	}, nil
}

// listenGit binds the address of the transport and serves it, and says where and whether the storage is verified yet.
func listenGit(life context.Context, log *slog.Logger, hs *http.Server, address string, gate *verifyGate) (*spawn.Task, error) {
	var lc net.ListenConfig
	ln, err := lc.Listen(life, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("the Git transport: listen on %s: %w", address, err)
	}
	task := serveGitHTTP(life, hs, ln)
	log.LogAttrs(life, slog.LevelInfo, "the Git transport listens", slog.String("address", ln.Addr().String()), slog.Bool("verified", gate.isOpen()))
	return task, nil
}

// drainGit waits for the pushes Git acknowledged. If the grace is over with a push or its notice still running, the audit has a window of
// its own, from the server's life and not from the expired grace, to finish what Git acknowledged; what is left after it is canceled.
func drainGit(ctx, base context.Context, srv *role.Server) error {
	waited := srv.Wait(ctx)
	if waited != nil {
		window, endWindow := context.WithTimeout(base, auditGrace)
		waited = errors.Join(waited, srv.Wait(window))
		endWindow()
	}
	return waited
}

// gitHeaderTimeout bounds how long a client may take to send its headers; it is the role's default, which ConfigureHTTP applies too.
const gitHeaderTimeout = 20 * time.Second

// gitRoutes serves the door-wrapped transport at the bare address /{organization}/{repository}.git, as the whole of the Git host: the
// door answers a path that is not an address, and no path is redirected, so an address that is not the one the server writes is
// answered as it is, never sent somewhere else. Basic credentials are refused
// when the request did not come over TLS, itself or through a trusted proxy that ended it (forwarded.Network), because the
// transport's server does not terminate TLS itself.
func gitRoutes(transport http.Handler, clk clock.Clock, log *slog.Logger, network role.Network) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refuse := func(status int, message string) {
			w.Header().Set("Connection", "close")
			if err := http.NewResponseController(w).SetReadDeadline(clk.Now()); err != nil {
				log.Debug("could not end the Git wrapper's final body-drain read", "error", err)
			}
			http.Error(w, message, status)
		}
		// Validate the escaped path before the decoded prefix is read or anything is rewritten. In particular, an escaped slash
		// cannot turn another mount into this one, and double encoding is never cleaned into an address the role would serve.
		if raw := r.URL.EscapedPath(); strings.ContainsAny(raw, "%\\") || strings.Contains(r.URL.Path, "\\") {
			refuse(http.StatusBadRequest, "The Git transport address is not canonical; no character needs escaping.")
			return
		}
		if !network.Secure(r) && slices.ContainsFunc(r.Header.Values("Authorization"), hasBasic) {
			refuse(http.StatusBadRequest, "Basic credentials are refused over plain HTTP. Send the request over HTTPS.")
			return
		}
		transport.ServeHTTP(w, r)
	})
}

// serveGitHTTP runs the HTTP server of the Git transport on its listener, until the server is shut down.
func serveGitHTTP(life context.Context, hs *http.Server, ln net.Listener) *spawn.Task {
	return spawn.Go(life, "git transport listener", func(context.Context) error {
		if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})
}

// hasBasic says an Authorization header is a Basic credential.
func hasBasic(header string) bool {
	scheme, _, _ := strings.Cut(header, " ")
	return strings.EqualFold(scheme, "Basic")
}

// gitObserver reports each request the transport answered to the log: a push and every refusal at Info, the reads that went well at
// Debug, so a busy host is not drowned in them. The kernel has no metrics facility yet; the same Observation is what one would count.
type gitObserver struct{ log *slog.Logger }

func (o gitObserver) Observe(ob role.Observation) {
	say := o.log.Debug
	if ob.Service == "receive-pack" || ob.Status >= http.StatusBadRequest {
		say = o.log.Info
	}
	say("git request", "transport", ob.Transport, "service", ob.Service, "advertise", ob.Advertise,
		"outcome", string(ob.Outcome), "status", ob.Status, "duration", ob.Duration, "bytes_in", ob.BytesIn, "bytes_out", ob.BytesOut,
		"organization", ob.Organization, "repository", ob.Repository, "verdict", int(ob.Verdict), "client", ob.Client.String())
}
