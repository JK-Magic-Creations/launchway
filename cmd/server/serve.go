package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	stdlog "log"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/awsauth"
	"github.com/jk-magic-creations/launchway-kernel/kernel/forwarded"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/mcp"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/observe"
	"github.com/jk-magic-creations/launchway-kernel/kernel/orgs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/profile"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/trail"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery"
	"github.com/jk-magic-creations/launchway-kernel/modules/devices"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory"
	"github.com/jk-magic-creations/launchway-kernel/modules/ping"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles"
	"github.com/jk-magic-creations/launchway-kernel/modules/vault"
)

const (
	// shutdownGrace is how long the requests in flight have to finish after the server is told to stop.
	shutdownGrace = 20 * time.Second
	// jobsGrace is how long the running jobs then have to finish before they are cancelled and their leases handed back. The two,
	// and the closing of the pools, fit, with the rest of the stop (stopBudget), in the time an orchestrator gives a stopping process
	// (75 seconds in deploy/chart, the wait before the signal included).
	jobsGrace = 25 * time.Second
	// auditGrace is the window the Git transport's audit has to finish its writes once the grace for requests and pushes in flight is
	// over: a record of a push Git acknowledged is not cut off at that instant. It is no longer than the role's own bound on one
	// notice (30 seconds), and the largest the pod's grace allows: stopBudget plus the wait before the signal (5) is 74 of 75.
	auditGrace = 4 * time.Second
	// identityGrace bounds the stop of the identity part's loop, after the jobs.
	identityGrace = 5 * time.Second
	// readyCacheFor is how long the server keeps an answer of its readiness check (api.Config.ReadyCacheFor).
	readyCacheFor = 2 * time.Second
	// drainDefault is how long the server keeps serving, not ready, after it is told to stop (-drain): longer than the readiness
	// probe of deploy/chart takes to see it (its period times its failure threshold) plus the time an answer is kept, so the
	// load balancer has stopped sending it requests before it closes its listener.
	drainDefault = 10 * time.Second
	// handBackGrace is the job queue's own bound on what its stop does after the jobs' grace (operate.Running.Stop).
	handBackGrace = 5 * time.Second
	// horizonEvery is how often the months ahead of the ledger are checked again while the cell runs.
	horizonEvery = 24 * time.Hour
)

// The configuration the server cannot start without. Each names what is missing, so the operator knows what to provide.
var (
	// errNoDatabase: no file holds the address of the database as the application login.
	errNoDatabase = errors.New("server: no database: -database-url-file is required")
	// errNoErase: no file holds the address of the database as the erase login, or the erase login is not named. Without it the
	// deletion of an Organization could never remove its ledger, so the server does not start.
	errNoErase = errors.New("server: no erase login: -erase-database-url-file and -erase-login are required")
	// errNoCursorKey: no file holds the key that signs cursors.
	errNoCursorKey = errors.New("server: no cursor key: -cursor-key-file is required")
	// errNoKeyService: nothing wraps the keys of the Organizations. The only key provider built in is a keyring file the operator
	// protects (-keyring-file, with the reference of the key that wraps new keys, -key-ref); no key service is built in yet.
	errNoKeyService = errors.New("server: no key service: -keyring-file and -key-ref are required (no key service is built in yet)")
	// errNoOrigin: the installation's public origin is not given. Every passkey is bound to it, and a request that changes
	// something must come from it, so there is no default.
	errNoOrigin = errors.New("server: no public origin: -public-origin is required (https://host, as browsers reach the installation)")
	// errUsage: the command line is not one the server reads.
	// errNoKeyParticipant: the parts that take part in the deletion of an Organization do not start with the one that destroys
	// its keys. The cell accepts a list without it; this server does not, because its key service keeps every Organization's keys.
	errNoKeyParticipant = errors.New("server: the deletion of an Organization must begin with the destruction of its keys")
	errUsage            = errors.New("usage: server [-listen addr] [-cell name] [-trusted-proxies cidr,...]... [-check] [-probe-listen addr] [-drain duration] -database-url-file file " +
		"-erase-database-url-file file -erase-login name -cursor-key-file file -keyring-file file -key-ref ref -public-origin url -web-dir dir " +
		"-web-headers-file file (-blob-dir dir | -blob-s3-endpoint url -blob-s3-bucket name -blob-s3-credentials-file file) | server migrate ... | " +
		"server database-script ... | server backup-mac -key-file file -file file | server git-restore -git-root dir (-git-bundle-dir dir | -give-up) [-git-binary path] | server contract | server setup-code [host flags] | server rotate-peer-key [host flags] | server rewrap-keys [host flags] | server recovery-code -operator id -reason text [host flags] | server owner-token [host flags] | server create-organization [host flags]")
)

// wiring is what a test puts in place of the defaults: the identity part authenticates and authorizes unless it says otherwise.
type wiring struct {
	// aws is the AWS identity the environment gives, for -blob-s3-role.
	aws           awsauth.Config
	authenticator api.Authenticator
	authorizer    api.UnitAuthorizer
	// ready, when set, receives the address the server listens on, once it does.
	ready chan<- string
	// clock, when set, replaces the real clock.
	clock clock.Clock
	// round, when set, is told each trip the job queue makes to the database on its own account (operate.Observer.Round).
	round func(name string)
	// sweepEvery, when set, replaces how often deleted Organizations are swept (sweepEvery).
	sweepEvery time.Duration
	// itemsEvery, when set, replaces how often the lost station items are handed on and the finished ones swept (access.DefaultItemsEvery).
	itemsEvery time.Duration
	// jobs, when set, registers more work with the job queue (a test's).
	jobs func(*operate.Registry) error
	// jobsGrace, when set, replaces jobsGrace.
	jobsGrace time.Duration
	// pause, when set, replaces the real wait of the drain.
	pause func(ctx context.Context, d time.Duration) error
	// probe, when set, is told the address of the probe port once it listens.
	probe func(string)
	// stage, when set, is told each step of the stop as it begins ("jobs").
	stage func(string)
	// leftoverBudget, when set, replaces leftoverBudget.
	leftoverBudget time.Duration
	// pacer, when set, replaces the real rhythm of the reading of the trails' indexes.
	pacer wait.Pacer
	// hooksOf, when set, gives the authenticator and the authorizer from the identity part the server made, which a test composes
	// with its own: it replaces authenticator and authorizer.
	hooksOf func(*access.Service) (api.Authenticator, api.UnitAuthorizer)
	// composed, when set, is given the parts the server made, once they are made (a test's way to queue station items).
	composed func(*parts)
	// extraModules, when set, are served besides the server's own (a test's: a module that declares what the test needs of the part
	// it tests). They have no migrations here.
	extraModules []module.Module
	// providerOptions, when set, are more options of the HTTP clients that reach the identity providers: a test's certificate authority,
	// and this machine's addresses, which no flag opens.
	providerOptions []httpclient.Option
	// memoryOff, when set, has the identity part answer every question from the database (access.Config.MemoryOff), as it does while its
	// feed is stale: a test's.
	memoryOff bool
	// stationLimits, when set, replaces the settings of the Stations' identity (access.DefaultStationLimits): a test's.
	stationLimits access.StationLimits
	// gitRunner runs Git for the Git transport; main supplies it (gitRunner), a test a fake one.
	gitRunner role.Runner
}

func (w wiring) leftoverBudgetOr() time.Duration {
	if w.leftoverBudget > 0 {
		return w.leftoverBudget
	}
	return leftoverBudget
}

func (w wiring) pacerOr() wait.Pacer {
	if w.pacer != nil {
		return w.pacer
	}
	return wait.Real()
}

func (w wiring) sweepInterval() time.Duration {
	if w.sweepEvery > 0 {
		return w.sweepEvery
	}
	return sweepEvery
}

// itemsInterval is how often the queue of station items runs its two jobs (access.RegisterItemJobs), zero for the default.
func (w wiring) itemsInterval() time.Duration { return w.itemsEvery }

func (w wiring) moreJobs(reg *operate.Registry) error {
	if w.jobs == nil {
		return nil
	}
	return w.jobs(reg)
}

// pauseFor waits for d: the wiring's pause, else the real wait.
func (w wiring) pauseFor(ctx context.Context, d time.Duration) error {
	if w.pause != nil {
		return w.pause(ctx, d)
	}
	// The first beat of a fixed period: a wait for an event, not a retry.
	inner, done := context.WithCancel(ctx)
	defer done()
	fired := false
	err := wait.Every(inner, d, func(context.Context) {
		fired = true
		done()
	})
	if fired {
		return nil
	}
	return fmt.Errorf("the drain of %s ended early: %w", d, err)
}

func (w wiring) step(name string) {
	if w.stage != nil {
		w.stage(name)
	}
}

// hooks are the authenticator and the authorizer: the identity part's, unless the wiring gives others.
func (w wiring) hooks(ids *access.Service) (api.Authenticator, api.UnitAuthorizer) {
	if w.hooksOf != nil {
		authn, authz := w.hooksOf(ids)
		return authn, api.RefuseAgentDecisions(authz)
	}
	authn, authz := api.Authenticator(ids), api.UnitAuthorizer(ids)
	if w.authenticator != nil {
		authn = w.authenticator
	}
	if w.authorizer != nil {
		authz = w.authorizer
	}
	return authn, api.RefuseAgentDecisions(authz)
}

// modules are the modules the server serves. The kernel's own parts served through the API (the trail, the operators'
// Organizations) are not modules: they are added to the server's Config beside them.
//
// disk is the link to the disk of the Git transport, which the Git module is made with when the transport is on and the server
// serves; nil for every other use of the set, which keeps no repositories on disk. cloneBase and sshAddress are where people reach the
// server's Git over HTTPS and over SSH, empty when the server was not told.
func modules(disk *git.DiskLink, cloneBase, sshAddress string) []module.Module {
	return []module.Module{delivery.Module{}, devices.Module{}, git.Module{Disk: disk, SecretsReach: pipelines.SecretsReach, Config: git.Config{CloneBase: cloneBase, MirrorSourceURL: cloneBase, SSHAddress: sshAddress}}, inventory.Module{}, ping.Module{}, pipelines.Module{}, registry.Module{}, toggles.Module{}, vault.Module{}}
}

// sourcesOf are the modules' migrations as the data layer's runner takes them: one source for each module that has tables, named
// after the module, which is the one schema it owns. The runner and the check of the schema put them in their own order (the
// kernel's first, then by name), so the order of the set does not matter here. The same function feeds `server migrate`, the
// check of the schema at start and in readiness, and the host's code commands, so all four see the same migrations.
func sourcesOf(set *module.Set) []data.Source {
	var out []data.Source
	for _, m := range set.Manifests() {
		if m.Migrations != nil {
			out = append(out, data.Source{Name: m.Name, FS: m.Migrations.FS, Dir: m.Migrations.Dir})
		}
	}
	return out
}

// servedSources loads the modules the server serves and returns their migration sources.
func servedSources() ([]data.Source, error) {
	set, err := module.Load(modules(nil, "", "")...)
	if err != nil {
		return nil, fmt.Errorf("the modules: %w", err)
	}
	return sourcesOf(set), nil
}

// run is the whole program; it returns the exit code. ctx ends when the server is told to stop; base outlives it, and the
// shutdown (which must run after ctx has ended) is bounded from base.
func run(ctx, base context.Context, args []string, out, errOut io.Writer, w wiring) int {
	if code, ok := hostCommand(ctx, args, out, errOut, w); ok {
		return code
	}
	a, err := configure(args)
	if err != nil {
		return fail(errOut, "server: will not start", err)
	}
	a.more.extra = w.extraModules
	a.more.store.identity = w.aws
	log := slog.New(observe.Scrub(slog.NewJSONHandler(errOut, nil)))
	if err = serve(ctx, base, log, a, w, out); err != nil {
		return fail(errOut, "server: stopped", err)
	}
	return 0
}

// hostCommand runs the command the first argument names, when it is one of the host's commands and not the server itself.
func hostCommand(ctx context.Context, args []string, out, errOut io.Writer, w wiring) (int, bool) {
	if len(args) == 0 {
		return 0, false
	}
	switch args[0] {
	case "contract":
		if len(args) == 1 {
			return printContract(out, errOut), true
		}
	case "migrate", "database-script":
		return command(ctx, args[0], args[1:], out, errOut), true
	case "git-restore":
		return gitRestore(ctx, args[1:], out, errOut), true
	case "backup-mac":
		return backupMac(args[1:], out, errOut), true
	case "storage-adopt":
		return storageAdopt(ctx, args[1:], out, errOut, w), true
	case "rewrap-keys":
		return rewrapKeys(ctx, args[1:], out, errOut, w), true
	case "rotate-peer-key":
		return rotatePeerKey(ctx, args[1:], out, errOut, w), true
	case "setup-code", "recovery-code":
		return hostCode(ctx, args[0], args[1:], out, errOut, w), true
	case "owner-token":
		return ownerToken(ctx, args[1:], out, errOut, w), true
	case "branch-rights-report":
		return branchRightsReport(ctx, args[1:], out, errOut, w), true
	case "create-organization":
		return createOrganization(ctx, args[1:], out, errOut, w), true
	}
	return 0, false
}

// The bounds of the pool's size: Git's writes hold two connections each and leave one.
const (
	minDBConns = 2*role.WritesAtOnce + 2
	maxDBConns = 1000
)

// The memory for the parts of uploads that arrive: what it is unless -upload-memory-mib says otherwise, and the least it may be,
// which holds one part and its sealed copy.
const (
	defaultUploadMiB = 128
	minUploadMiB     = 64
)

func (a serveArgs) checkPool() error {
	if a.uploadMiB < minUploadMiB || a.uploadMiB > 1<<20 {
		return fmt.Errorf("%w: -upload-memory-mib is %d to %d", errUsage, minUploadMiB, 1<<20)
	}
	if a.dbConns != 0 && (a.dbConns < minDBConns || a.dbConns > maxDBConns) {
		return fmt.Errorf("%w: -database-max-connections is %d to %d", errUsage, minDBConns, maxDBConns)
	}
	return nil
}

// poolSize is the size asked of the pool; zero leaves it at the default.
func (a serveArgs) poolSize() int32 {
	if a.dbConns > 0 && a.dbConns <= maxDBConns {
		return int32(a.dbConns)
	}
	return 0
}

// anonymousAtOnce is how many requests that need no credential are served at once: below the pool, which they would else fill.
func (a serveArgs) anonymousAtOnce() int { return max(4, a.connections()*6/10) }

// readPlaces is how many reads of one kind of credential run at once: three tenths of the pool, so that sessions, tokens and
// Stations together leave a connection free.
func (a serveArgs) readPlaces() int { return max(2, a.connections()*3/10) }

// connections is the size of the pool of the application login.
func (a serveArgs) connections() int {
	if a.dbConns == 0 {
		return int(data.DefaultMaxConns)
	}
	return a.dbConns
}

// serveArgs are what the command line says.
type serveArgs struct {
	listen, cell                  string
	dbFile, eraseFile, eraseLogin string
	keyFile, keyringFile, keyRef  string
	origin                        string
	// trusted are the proxies in front of the server, in order, the one that connects to it first.
	trusted [][]netip.Prefix
	// marks are the headers the furthest of them writes about who connected to it.
	marks forwarded.Marks
	// dbConns is the most connections the server's own pool opens; zero is the default.
	dbConns int
	// uploadMiB is the memory the parts of uploads that arrive may take at once, in MiB, their sealed copies counted.
	uploadMiB int64
	providers []access.PrivateProvider
	more      moreArgs
}

// configure reads the command line, and refuses one that leaves out what the server cannot run without, naming it.
func configure(args []string) (serveArgs, error) {
	fs := flag.NewFlagSet("server", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var a serveArgs
	fs.StringVar(&a.listen, "listen", "127.0.0.1:8080", "the address to listen on")
	fs.StringVar(&a.cell, "cell", "main", "the name of this cell")
	fs.StringVar(&a.dbFile, "database-url-file", "", "a file that holds the database address (the application login)")
	fs.StringVar(&a.eraseFile, "erase-database-url-file", "", "a file that holds the database address as the erase login")
	fs.StringVar(&a.eraseLogin, "erase-login", "", "the name of the erase login")
	fs.StringVar(&a.keyFile, "cursor-key-file", "", "a file that holds the key that signs cursors, at least 32 bytes")
	fs.StringVar(&a.keyringFile, "keyring-file", "", "a keyring file (readable by its owner only) that holds the key-encryption keys")
	fs.StringVar(&a.keyRef, "key-ref", "", "the reference of the key-encryption key that wraps new keys")
	fs.StringVar(&a.origin, "public-origin", "", "the installation's public origin, https://host[:port], as browsers reach it")
	var proxies []string
	fs.Func("trusted-proxies", "the networks (CIDR, separated by commas) of one proxy whose X-Forwarded-For is believed; give it once for each proxy a request passes, the one that connects to this server first; none believes none", func(v string) error {
		proxies = append(proxies, v)
		return nil
	})
	fs.StringVar(&a.marks.Client, "proxy-client-header", "", "a header in which the public proxy, the furthest one named with -trusted-proxies, writes the address of who connected to it; a request where it differs from the address read is counted under one shared address")
	fs.StringVar(&a.marks.Relayed, "proxy-relayed-header", "", "a header the public proxy puts on a request made by a program on its own platform; a request that carries it is counted under one shared address")
	providers := fs.String("identity-provider-networks", "", "hosts inside your network that an Organization's OpenID Connect provider may be on, each with its port and the network its address is in, host:port=cidr, separated by commas; @ and the ids of Organizations joined by + after one lets only those use it; empty allows public addresses only")
	fs.Int64Var(&a.uploadMiB, "upload-memory-mib", defaultUploadMiB, fmt.Sprintf("the memory the parts of uploads that arrive may take at once, in MiB; at least %d", minUploadMiB))
	fs.IntVar(&a.dbConns, "database-max-connections", 0, fmt.Sprintf("the most connections the server opens to the database as the application login, at least %d; 0 is %d", minDBConns, data.DefaultMaxConns))
	a.more.register(fs)
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		return serveArgs{}, errUsage
	}
	switch {
	case a.dbFile == "":
		return serveArgs{}, errNoDatabase
	case a.eraseFile == "" || a.eraseLogin == "":
		return serveArgs{}, errNoErase
	case a.keyFile == "":
		return serveArgs{}, errNoCursorKey
	case a.keyringFile == "" || a.keyRef == "":
		return serveArgs{}, errNoKeyService
	case a.origin == "":
		return serveArgs{}, errNoOrigin
	}
	if err := a.more.validate(); err != nil {
		return serveArgs{}, err
	}
	if err := a.checkPool(); err != nil {
		return serveArgs{}, err
	}
	var err error
	if a.trusted, err = parseProxyChain(proxies); err != nil {
		return serveArgs{}, fmt.Errorf("the trusted proxies: %w", err)
	}
	if a.providers, err = parseProviderNetworks(*providers); err != nil {
		return serveArgs{}, err
	}
	return a, nil
}

func fail(errOut io.Writer, msg string, err error) int {
	slog.New(observe.Scrub(slog.NewTextHandler(errOut, nil))).Error(msg, slog.Any("error", err))
	return 1
}

// fragments are the contract's fragments besides the core: the modules', the identity part's and the operators' Organizations.
func fragments(set *module.Set) []contract.Fragment {
	return append(set.Fragments(), trail.Module{}.Contract(), access.Fragment(), orgs.Fragment(), projects.Fragment())
}

// servedContract is the contract the server serves: the core and the fragments.
func servedContract(set *module.Set) (*contract.Document, error) {
	return contract.Merge(api.CoreContract(), fragments(set)...)
}

// permissionsServed are the permissions of the contract with the roles that hold each, the tools endpoint's own included.
func permissionsServed(set *module.Set) ([]contract.Permission, error) {
	doc, err := contract.Merge(api.CoreContract(), append(fragments(set), api.MCPContract())...)
	if err != nil {
		return nil, err
	}
	return doc.Permissions(), nil
}

func printContract(out, errOut io.Writer) int {
	set, err := module.Load(modules(nil, "", "")...)
	if err != nil {
		return fail(errOut, "server: modules", err)
	}
	doc, err := servedContract(set)
	if err != nil {
		return fail(errOut, "server: contract", err)
	}
	text, err := doc.YAML()
	if err != nil {
		return fail(errOut, "server: contract", err)
	}
	if _, err = out.Write(text); err != nil {
		return 1
	}
	return 0
}

func readSecret(path string) ([]byte, error) {
	info, err := os.Stat(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%w: %s", errSecretFile, path)
	}
	text, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return []byte(strings.TrimSpace(string(text))), nil
}

// parseProxyChain reads each proxy's networks, in the order they were given.
func parseProxyChain(lists []string) ([][]netip.Prefix, error) {
	var out [][]netip.Prefix
	for _, list := range lists {
		networks, err := parseProxies(list)
		if err != nil {
			return nil, err
		}
		if len(networks) > 0 {
			out = append(out, networks)
		}
	}
	return out, nil
}

// parseProxies reads the list of networks whose forwarded-for header is believed.
func parseProxies(list string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, part := range strings.Split(list, ",") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		p, err := netip.ParsePrefix(strings.TrimSpace(part))
		if err != nil {
			return nil, fmt.Errorf("%q is not a network in CIDR form: %w", part, err)
		}
		if err = forwarded.Check(p); err != nil {
			return nil, fmt.Errorf("%q: %w", strings.TrimSpace(part), err)
		}
		out = append(out, p.Masked())
	}
	return out, nil
}

// participants are the parts that take part in the deletion of an Organization, in the order they erase: the key service first,
// because destroying an Organization's keys is what makes the rest of what it kept unreadable, then the blob store's bytes, then the identity part's people. The
// ledger's rows go last, with the Organization's rows, through the erase login (admin.Config.ErasePool). The cell refuses a list
// that does not start with the key service (admin.ErrBadParticipant), and so does compose (errNoKeyParticipant).
func participants(keys *crypt.Service, store tenancy.Participant) []tenancy.Participant {
	return []tenancy.Participant{keys.Participant(), store, access.Participant(clock.Real())}
}

// parts are the pieces of the server that serve builds from the configuration, before it listens.
type parts struct {
	// authz is the Authorizer as the modules were given it; the server sets it once the door has one.
	authz *module.LateAuthorizer
	// pool is the application's database pool, for the parts that check what the database says before they serve.
	pool    *data.Pool
	cell    *admin.Cell
	keys    *crypt.Service
	ring    crypt.KeyProvider
	keyRef  crypt.KeyRef
	rec     *records.Recorder
	reg     *entry.Registry
	queue   *operate.Queue
	blob    *blob.Service
	units   *work.Checker
	set     *module.Set
	started *module.Started
	access  *access.Service
	orgs    *orgs.Service
	// stations is the queue of station items of this server, its waiting Stations and the notifier that tells the other servers of
	// work queued.
	stations stationParts
	places   *projects.Service
	// graph is the software graph, whose records of refused writes are waited for at shutdown (Graph.Drain).
	graph *graph.Graph
}

// ledger builds the registry of kinds and the ledger with the kinds of every part and module (refused when fewer than three months of it are left ahead,
// warned when few are) and the end check of units of work, read from the cell's catalogue.
func ledger(ctx context.Context, log *slog.Logger, clk clock.Clock, cell *admin.Cell, set *module.Set) (*entry.Registry, *records.Recorder, *work.Checker, error) {
	reg, err := declaredKinds(set)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("the kinds of the ledger: %w", err)
	}
	rec, err := records.New(ctx, reg, func(ctx context.Context, fn func(context.Context, tenancy.Tx) error) error {
		return admin.Housekeep(ctx, cell, fn)
	}, entry.WithClock(clk))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("the ledger: %w", err)
	}
	if h := rec.Horizon(); h.Warn {
		log.LogAttrs(ctx, slog.LevelWarn, "the ledger has few months left ahead", slog.Any("horizon", h))
	}
	var units *work.Checker
	if err = admin.Housekeep(ctx, cell, func(ctx context.Context, tx tenancy.Tx) error {
		units, err = work.NewChecker(ctx, tx, set.Bookkeeping())
		return err
	}); err != nil {
		return nil, nil, nil, fmt.Errorf("the end check of units of work: %w", err)
	}
	return reg, rec, units, nil
}

// declaredKinds is the registry of the kinds of the Organizations' ledger: those of every part and of every module.
func declaredKinds(set *module.Set) (*entry.Registry, error) {
	reg := entry.NewRegistry()
	err := errors.Join(api.DeclareKinds(reg), blob.DeclareKinds(reg), access.DeclareKinds(reg), orgs.DeclareKinds(reg), projects.DeclareKinds(reg), graph.DeclareKinds(reg), set.DeclareKinds(reg))
	return reg, err
}

// participantsFunc lists the participants of deletion from the key service and the blob store's participant.
type participantsFunc func(keys *crypt.Service, store tenancy.Participant) []tenancy.Participant

// compose builds the parts in the order each needs the one before: the key service (checked by wrapping and unwrapping a key), the
// cell with its participants and its erase login, the ledger (refused when fewer than three months of it are left ahead), the blob
// part, and the job queue with the jobs of the API part and the blob part, the sweep of deleted Organizations and the daily check of
// the ledger's months. Last, every blob store is checked by doing; a store that fails refuses the start.
func compose(ctx, base context.Context, log *slog.Logger, clk clock.Clock, a serveArgs, pool, erase *data.Pool, participantsOf participantsFunc,
	stores *blob.Stores, set *module.Set, w wiring) (*parts, error) {
	ring, keys, err := loadKeys(log, clk, a)
	if err != nil {
		return nil, err
	}
	if err = checkKeys(ctx, ring, crypt.KeyRef(a.keyRef)); err != nil {
		return nil, err
	}
	late := &lateBlob{}
	list := participantsOf(keys, late)
	if len(list) == 0 || list[0].Name() != tenancy.FirstName {
		return nil, errNoKeyParticipant
	}
	list = append(list, set.Participants(clk)...)
	cell, err := admin.New(admin.Config{Name: a.cell, Pool: pool, Clock: clk, Participants: list, ErasePool: erase, Settings: set})
	if err != nil {
		return nil, fmt.Errorf("the cell: %w", err)
	}
	reg, rec, units, err := ledger(ctx, log, clk, cell, set)
	if err != nil {
		return nil, err
	}
	fwd := &forward{late: &jobs.Late{}}
	svc, err := blob.New(&blob.Config{Stores: stores, DefaultStore: storeID, Cell: cell, Keys: keys, Recorder: rec, Logger: log, Queue: fwd, Clock: clk,
		Kinds: append(blob.DefaultKinds(), set.BlobKinds()...),
		// A part is held twice while it is written: as it arrived and sealed.
		MaxUploadBufferBytes: a.uploadMiB << 20 / 2})
	if err != nil {
		return nil, fmt.Errorf("the blob part: %w", err)
	}
	sp, err := newStationParts(pool, clk, log, rec, svc, set, keys, stations.Limits{RenewEvery: a.more.renewEvery})
	if err != nil {
		return nil, err
	}
	jobReg, err := jobRegistry(cell, clk, log, rec, svc, w, stationItemJobs{queue: sp.queue, enqueue: fwd, lost: set.LostHandlers(), every: w.itemsInterval()})
	if err != nil {
		return nil, err
	}
	places, softwareGraph, err := registerParts(base, a, log, rec, api.RecordApart(cell, rec), clk, set, jobReg, cell, fwd)
	if err != nil {
		return nil, err
	}
	askable := &module.LateAuthorizer{}
	started, err := set.Start(ctx, module.Deps{Graph: softwareGraph, Jobs: jobs.RegistryOf(jobReg), Queue: fwd.late.Units(), Clock: clk, Logger: log, Projects: places.Units(), Stations: sp.units, Blobs: module.NewBlobs(svc.Units(), svc.UploadUnits(), sp.objects.Units()), Crypt: keys, Authorizer: askable, Organizations: api.CellOrganizations(cell)})
	if err != nil {
		return nil, err
	}
	queue, err := operate.NewQueue(operate.Config{Cell: cell, Registry: jobReg, Crypt: keys, Clock: clk, Observer: jobsLog{log: log, round: w.round, missing: &missingNeeds{clock: clk}}, Recorder: rec, Units: units,
		Has: map[string]func() bool{git.NeedsRepositories: a.more.git.disk.Serves}})
	if err != nil {
		return nil, fmt.Errorf("the job queue: %w", err)
	}
	places.UseQueue(jobs.QueueOf(queue))
	if err = queueUp(ctx, log, fwd, late, jobs.QueueOf(queue), svc); err != nil {
		return nil, err
	}
	ids, ops, err := people(ctx, log, clk, a, set, cell, keys, rec, sp, jobs.QueueOf(queue), w)
	if err != nil {
		return nil, err
	}
	return &parts{cell: cell, keys: keys, ring: ring, keyRef: crypt.KeyRef(a.keyRef), rec: rec, reg: reg, queue: queue, blob: svc, units: units, set: set,
		started: started, access: ids, orgs: ops, stations: sp, places: places, authz: askable, graph: softwareGraph}, nil
}

// jobRegistry makes the registry of the jobs the queue runs: those of registerJobs and the more the wiring adds.
func jobRegistry(cell *admin.Cell, clk clock.Clock, log *slog.Logger, rec *records.Recorder, svc *blob.Service, w wiring, items stationItemJobs) (*operate.Registry, error) {
	reg := operate.NewRegistry()
	if err := registerJobs(reg, cell, w.sweepInterval(), clk, log, rec, svc, items); err != nil {
		return nil, err
	}
	if err := w.moreJobs(reg); err != nil {
		return nil, err
	}
	return reg, nil
}

// projectsPart builds the Projects part, which keeps the resources of the modules in Projects, with the kinds the modules declare.
func projectsPart(a serveArgs, rec *records.Recorder, clk clock.Clock, set *module.Set, softwareGraph *graph.Graph) (*projects.Service, error) {
	places, err := projects.New(a.more.projects.config(projects.Config{Recorder: rec, Clock: clk, Kinds: set.ResourceKinds(), Hooks: set.ProjectHooks(), Graph: softwareGraph}))
	if err != nil {
		return nil, fmt.Errorf("the Projects part: %w", err)
	}
	return places, nil
}

// people builds the identity part, which serves the operators and the people of the Organizations, with the contract's catalogue
// of permissions, and the operators' part on Organizations on it.
func people(ctx context.Context, log *slog.Logger, clk clock.Clock, a serveArgs, set *module.Set, cell *admin.Cell, keys *crypt.Service, rec *records.Recorder, sp stationParts, sweeps access.SweepSubscriber, w wiring) (*access.Service, *orgs.Service, error) {
	held, err := permissionsServed(set)
	if err != nil {
		return nil, nil, fmt.Errorf("the contract: %w", err)
	}
	ids, err := startIdentity(ctx, log, clk, a, cell, keys, identityParts{rec: rec, orgs: api.CellOrganizations(cell), permissions: held, queue: sp.queue, objects: sp.objects, waiters: sp.waiters, jobs: sweeps, roleEntries: a.more.roleEntries, repositories: gitRepositories{}, providerOptions: w.providerOptions, memoryOff: w.memoryOff, stationLimits: w.stationLimits})
	if err != nil {
		return nil, nil, err
	}
	profiles, err := profile.New(keys)
	if err != nil {
		return nil, nil, err
	}
	ops, err := orgs.New(orgs.Config{Cell: cell, Keys: keys, Profiles: profiles, Access: ids, Recorder: rec, Origin: a.origin, Logger: log})
	if err != nil {
		return nil, nil, fmt.Errorf("the operators' Organizations: %w", err)
	}
	return ids, ops, nil
}

// registerJobs registers what the job queue runs: the API part's jobs, the blob part's, the sweep that carries on the deletion of
// Organizations, and the daily check of the months ahead of the ledger. The last two are schedules of the cell: one server runs each
// in each period, however many run.
func registerJobs(reg *operate.Registry, cell *admin.Cell, every time.Duration, clk clock.Clock, log *slog.Logger, rec *records.Recorder, svc *blob.Service, items stationItemJobs) error {
	if err := api.RegisterJobs(jobs.RegistryOf(reg), clk, 0); err != nil {
		return fmt.Errorf("the API part's jobs: %w", err)
	}
	if err := svc.Register(jobs.RegistryOf(reg)); err != nil {
		return fmt.Errorf("the blob part's jobs: %w", err)
	}
	if err := access.RegisterJobs(jobs.RegistryOf(reg), clk, 0); err != nil {
		return fmt.Errorf("the identity part's jobs: %w", err)
	}
	if err := access.RegisterItemJobs(jobs.RegistryOf(reg), items.queue, items.enqueue, items.lost, items.every); err != nil {
		return fmt.Errorf("the queue of station items' jobs: %w", err)
	}
	if err := operate.SweepDeletions(reg, cell, every); err != nil {
		return fmt.Errorf("the sweep of deleted Organizations: %w", err)
	}
	// The repositories of a deleted Organization are on the disk of the Git role, which alone can remove them.
	if err := reg.Prefer(operate.SweepName, git.NeedsRepositories); err != nil {
		return fmt.Errorf("the sweep of deleted Organizations: %w", err)
	}
	if err := operate.ReviveParked(reg, operate.DefaultReviveEvery); err != nil {
		return fmt.Errorf("the revival of parked jobs: %w", err)
	}
	return reg.Every(horizonName, horizonEvery, func(ctx context.Context, _ operate.Lease) error {
		checkHorizon(ctx, log, rec)
		return nil
	})
}

// openPools opens the database as the application login and as the erase login. Each refuses any other login.
func openPools(ctx context.Context, a serveArgs) (*data.Pool, *data.Pool, error) {
	url, err := readSecret(a.dbFile)
	if err != nil {
		return nil, nil, err
	}
	eraseURL, err := readSecret(a.eraseFile)
	if err != nil {
		return nil, nil, err
	}
	pool, err := data.Open(ctx, data.Config{URL: string(url), Name: "launchway-server", MaxConns: a.poolSize()})
	if err != nil {
		return nil, nil, fmt.Errorf("open the database: %w", err)
	}
	erase, err := data.OpenErase(ctx, data.Config{URL: string(eraseURL), Name: "launchway-server-erase"}, a.eraseLogin)
	if err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("open the database as the erase login: %w", err)
	}
	a.more.git.roots.pool.Store(pool)
	return pool, erase, nil
}

// sweepEvery is how often the deletion of Organizations is carried on (operate.SweepDeletions).
const sweepEvery = time.Minute

// horizonName is the name of the schedule of the daily check of the ledger's months.
const horizonName = "records.horizon"

// checkedSchema checks the schema against the kernel's migrations and those of the modules the server serves: the server
// does not start on a database that lacks one or recorded another file.
func checkedSchema(ctx context.Context, log *slog.Logger, pool *data.Pool, set *module.Set) (*schemaWatch, data.SchemaState, error) {
	schema := &schemaWatch{pool: pool, log: log, sources: sourcesOf(set)}
	state, err := schema.check(ctx)
	if err != nil {
		return nil, state, fmt.Errorf("the schema: %w", err)
	}
	return schema, state, nil
}

// configuredModules loads the modules the server serves and gives them the cell's values of their settings, from the command
// line (-setting module.name=value): a module or a setting the server does not have, or a value its declaration does not take,
// refuses the start before anything is opened.
func configuredModules(values map[string]string, g gitArgs, extra []module.Module) (*module.Set, error) {
	mods := append(modules(g.disk, g.publicURL, g.ssh.offered(g)), extra...)
	for i := range mods {
		if hosting, ok := mods[i].(git.Module); ok {
			hosting.Elsewhere = g.roots.inUse
			if g.peer != nil {
				hosting.Peer = g.peer
			}
			mods[i] = hosting
		}
		if runs, ok := mods[i].(pipelines.Module); ok {
			switch {
			case g.disk != nil:
				runs.Covered = coveredRefs(g.disk.Browser)
			case g.peer != nil:
				runs.Covered = coveredRefs(func() (git.Browser, bool) { return g.peer, true })
			}
			mods[i] = runs
		}
	}
	set, err := module.Load(mods...)
	if err != nil {
		return nil, fmt.Errorf("the modules: %w", err)
	}
	if err = set.Configure(values); err != nil {
		return nil, fmt.Errorf("the settings of the modules: %w", err)
	}
	return set, nil
}

// loadInputs reads what the server is made from before it opens a connection: the modules with the cell's values of their
// settings, the web application and the blob stores.
func loadInputs(ctx context.Context, a *serveArgs, log *slog.Logger, clk clock.Clock) (*module.Set, *site, *blob.Stores, error) {
	if err := a.more.git.makeLinks(log); err != nil {
		return nil, nil, nil, err
	}
	if err := checkNeededFiles(a.neededFiles()); err != nil {
		return nil, nil, nil, err
	}
	set, err := configuredModules(a.more.settings, a.more.git, a.more.extra)
	if err != nil {
		return nil, nil, nil, err
	}
	web, err := loadSite(a.more.webDir, a.more.headersFile, log, clk)
	if err != nil {
		return nil, nil, nil, err
	}
	stores, err := openStores(ctx, a.more.store, log, clk)
	if err != nil {
		return nil, nil, nil, err
	}
	return set, web, stores, nil
}

// wallClock is the clock the server is wired with, or the machine's.
func (w wiring) wallClock() clock.Clock {
	if w.clock == nil {
		return clock.Real()
	}
	return w.clock
}

func serve(ctx, base context.Context, log *slog.Logger, a serveArgs, w wiring, out io.Writer) error {
	clk := w.wallClock()
	// The stores last while the server serves, through its drain: what they ask for on their own, as the credentials of a role, ends with it.
	storeLife, endStores := context.WithCancel(base)
	defer endStores()
	set, web, stores, err := loadInputs(storeLife, &a, log, clk)
	if err != nil {
		return err
	}
	key, err := readSecret(a.keyFile)
	if err != nil {
		return err
	}
	pool, erase, err := openPools(ctx, a)
	if err != nil {
		return err
	}
	defer erase.Close()
	defer pool.Close()
	schema, state, err := checkedSchema(ctx, log, pool, set)
	if err != nil {
		return err
	}
	p, err := compose(ctx, base, log, clk, a, pool, erase, participants, stores, set, w)
	if err != nil {
		return err
	}
	p.pool = pool
	if w.composed != nil {
		w.composed(p)
	}
	stop := &stopping{}
	trailModule, watch, err := trailOf(base, log, p)
	if err != nil {
		return err
	}
	ready := withGitListenReadiness(a, withSSHReadiness(&a, append([]api.ReadyCheck{{Name: "stopping", Check: stop.check}, filesReadyCheck(a.neededFiles())}, readyChecks(pool, erase, schema, p)...)))
	authn, authz, doors, err := bindDoors(p, w, a, clk, log)
	if err != nil {
		return err
	}
	srv, err := api.NewServer(base, api.Config{
		Protocols: doors, Modules: append(p.started.API(), trailModule, p.orgs, p.places), Units: p.units, Identity: p.access, Organizations: api.CellOrganizations(p.cell), Platform: api.CellPlatform(p.cell), Authenticator: authn, Authorizer: authz,
		Recorder: p.rec, Crypt: p.keys, Jobs: jobs.QueueOf(p.queue), Web: web, MCP: a.more.mcp.endpoint(mcp.Options{Clock: clk, Origins: []string{a.origin}}),
		Ready: ready, ReadyCacheFor: readyCacheFor, Logger: log, Clock: clk, CursorKeys: [][]byte{key}, TrustedProxies: a.trusted, ProxyMarks: a.marks, MaxAnonymousInFlight: a.anonymousAtOnce(),
	})
	if err != nil {
		return fmt.Errorf("build the server: %w", err)
	}
	if a.more.check {
		return reportCheck(ctx, out, a, w, state, p, ready)
	}
	warnLeftoverSettings(ctx, log, p.cell, w.leftoverBudgetOr())
	aux, err := startAuxiliary(ctx, base, log, clk, a, p, authz, ready, schema, watch, w)
	if err != nil {
		return err
	}
	err = serveUntilStopped(ctx, base, log, srv, p, a, w, stop, watch, aux)
	// The probe port is the last listener to close: it answers until the API, the Git listener, the jobs and the identity part have
	// all stopped.
	grace, cancel := context.WithTimeout(base, shutdownGrace)
	defer cancel()
	return errors.Join(err, aux.stopProbe(grace))
}

// auxiliary is the Git transport and the probe listener, which stop apart from the API.
type auxiliary struct {
	// begin starts the Git listener's stop (once); the API's own stop calls it when it begins.
	begin func()
	// gitStopped begins the Git stop if it has not begun and returns when it is done.
	gitStopped func() error
	// stopProbe stops the probe listener, which the caller does last.
	stopProbe func(context.Context) error
}

// startAuxiliary starts the long-lived Git transport and the probe listener. The Git handler is wrapped in the module's transport
// door here, where the Organization resolver, permission hook, recorder and unit checker are all available.
func startAuxiliary(ctx, base context.Context, log *slog.Logger, clk clock.Clock, a serveArgs, p *parts, authz api.Authorizer,
	ready []api.ReadyCheck, schema *schemaWatch, watch *records.SearchWatch, w wiring,
) (auxiliary, error) {
	gitLaunch := a.more.git
	gitLaunch.trusted, gitLaunch.marks = a.trusted, a.marks
	gitLaunch.ssh.access = p.access
	gitLaunch.pool = p.pool
	gitLaunch.census = &gitCensus{cell: p.cell, clock: clk, log: log}
	stopGit, err := startGit(base, log, clk, gitLaunch, w.gitRunner, bindBrowser(a.more.git.disk, gitDoorFactory(p, authz, clk, log, a.more.git.addressPrefixes(), a.trusted, a.marks, a.anonymousAtOnce())))
	if err != nil {
		return auxiliary{}, err
	}
	if stopGit, err = startPeers(ctx, base, log, a.more.git, p.access, stopGit); err != nil {
		return auxiliary{}, err
	}
	stopProbe, err := startProbe(ctx, log, a.more.probeListen, probePort{checks: ready, bundles: a.more.git.bundles.link, schema: schema, rec: p.rec, watch: watch, log: log}, w.probe)
	if err != nil {
		grace, cancel := context.WithTimeout(base, shutdownGrace)
		defer cancel()
		return auxiliary{}, errors.Join(err, stopGit(grace))
	}
	begin, stopped := gitDrain(base, stopGit)
	return auxiliary{begin: begin, gitStopped: stopped, stopProbe: stopProbe}, nil
}

// gitDrain stops the Git listener when begin is called, which is when the API's own stop begins, after its drain: Git keeps serving
// through the drain, as the load balancer is still settling. The API's grace and the Git grace then run side by side. The function
// it returns begins the stop if it has not begun (an early return) and waits for it. The grace is taken once, by the one task.
func gitDrain(base context.Context, stopGit func(context.Context) error) (begin func(), stopped func() error) {
	trigger, begin := context.WithCancel(base)
	task := spawn.Go(base, "git listener shutdown", func(parent context.Context) error {
		select {
		case <-trigger.Done():
		case <-parent.Done():
		}
		grace, cancel := context.WithTimeout(parent, shutdownGrace)
		defer cancel()
		return errors.Join(stopGit(grace), grace.Err())
	})
	return begin, func() error {
		begin()
		return task.Wait(base)
	}
}

// reportCheck answers -check: it reports what the server would need to start, the listen addresses included, and opens nothing.
func reportCheck(ctx context.Context, out io.Writer, a serveArgs, w wiring, state data.SchemaState, p *parts, ready []api.ReadyCheck) error {
	checks := []api.ReadyCheck{{Name: "listen", Check: canListen(a.listen)}}
	if a.more.git.peerListen != "" {
		checks = append(checks, api.ReadyCheck{Name: "git-peer-listen", Check: canListen(a.more.git.peerListen)})
	}
	if a.more.probeListen != "" {
		checks = append(checks, api.ReadyCheck{Name: "probe-listen", Check: canListen(a.more.probeListen)})
	}
	return report(ctx, out, state, p, w.leftoverBudgetOr(), append(checks, ready...))
}

// serveUntilStopped serves until ctx ends, then stops in order, each step bounded: it says it is not ready and keeps serving for the
// drain (-drain), then stops taking connections and lets the requests in flight finish (shutdownGrace), then stops claiming jobs
// and lets the running ones finish (jobsGrace), cancelling and handing back the leases of those still running at the deadline, then
// stops the identity part's loop (identityGrace). The job queue lives on base, not ctx, so the signal that ends ctx does not cancel
// its runs; the pools close last, when serve returns.
func serveUntilStopped(ctx, base context.Context, log *slog.Logger, srv *api.Server, p *parts, a serveArgs, w wiring, stop *stopping, watch *records.SearchWatch, aux auxiliary) error {
	life, endLife := context.WithCancel(base)
	defer endLife()
	jobsRun, err := p.queue.Start(life)
	if err != nil {
		return errors.Join(fmt.Errorf("start the job queue: %w", err), aux.gitStopped())
	}
	stopIdentity := runIdentity(life, p.access)
	stopStations := p.stations.run(life, w.pacerOr())
	watching := spawn.Go(life, "trail-indexes", func(ctx context.Context) error {
		return watch.Run(ctx, w.pacerOr(), func(before, after records.Searches, err error) { searchesSeen(ctx, log, before, after, err) })
	})
	serveErr := errors.Join(listenAndServe(ctx, base, log, srv, a, w, stop, aux.begin), aux.gitStopped())
	log.LogAttrs(base, slog.LevelInfo, "stopping: the requests are done; the running jobs have their grace")
	w.step("jobs")
	grace := jobsGrace
	if w.jobsGrace > 0 {
		grace = w.jobsGrace
	}
	jobsCtx, cancel := context.WithTimeout(base, grace)
	defer cancel()
	stopErr := jobsRun.Stop(jobsCtx)
	if stopErr != nil {
		stopErr = fmt.Errorf("the running jobs did not finish in %s, and were cancelled and handed back: %w", grace, stopErr)
	}
	endLife()
	idCtx, idCancel := context.WithTimeout(base, identityGrace)
	defer idCancel()
	// The records of refused graph writes are made apart from the writes' own transactions, so they are waited for after the requests
	// and the jobs that could cause one have stopped, and before the pools close.
	idErr := errors.Join(stopIdentity(idCtx), stopStations(idCtx), drainGraph(idCtx, p.graph))
	if werr := watching.Wait(idCtx); werr != nil && !errors.Is(werr, context.Canceled) {
		idErr = errors.Join(idErr, werr)
	}
	log.LogAttrs(base, slog.LevelInfo, "stopping: the job queue has stopped; closing the database pools")
	return errors.Join(serveErr, stopErr, idErr)
}

// drainGraph waits for the records of the graph's refused writes that are under way; a server composed without a graph has none.
func drainGraph(ctx context.Context, g *graph.Graph) error {
	if g == nil {
		return nil
	}
	return g.Drain(ctx)
}

// canListen checks that the address can be listened on, and lets it go.
func canListen(addr string) func(context.Context) error {
	return func(ctx context.Context) error {
		var lc net.ListenConfig
		ln, err := lc.Listen(ctx, "tcp", addr)
		if err != nil {
			return err
		}
		return ln.Close()
	}
}

// trailOf is the module of the trail, made from the parts: the catalogue of the installation's kinds is the tenancy part's, the job
// queue's and one for each global route of the contract that changes something. Which indexes of the trails are valid is read
// from the catalogue now, and again every records.SearchCheckEvery while the server runs (the watch it returns); the server does
// not start without the indexes every read walks.
func trailOf(ctx context.Context, log *slog.Logger, p *parts) (trail.Module, *records.SearchWatch, error) {
	watch, err := p.rec.WatchSearches(ctx)
	if err != nil {
		return trail.Module{}, nil, fmt.Errorf("the indexes of the trail's searches: %w", err)
	}
	searchesSeen(ctx, log, records.AllSearches(), watch.Searches(), nil)
	doc, err := servedContract(p.set)
	if err != nil {
		return trail.Module{}, nil, fmt.Errorf("the contract: %w", err)
	}
	kinds := append(append(tenancy.TrailKinds(), operate.TrailKinds()...), api.GlobalKinds(doc)...)
	m, err := trail.New(trail.Config{Registry: p.reg, Opener: p.keys, Installation: p.cell, InstallationKinds: kinds, Searches: watch.Searches})
	return m, watch, err
}

// searchesSeen logs a reading of the indexes of the trails. A required index lost (records.Searches.MissingRequired) is an error
// at every reading, naming each index that is not valid, so that an alert on errors fires for as long as it lasts; a note says
// once that all are valid again. A search index the step after rollout has not built yet is a warning when the reading changes
// what is served. A reading that failed is a warning and changes nothing: what was held is logged again as above.
func searchesSeen(ctx context.Context, log *slog.Logger, before, after records.Searches, err error) {
	if err != nil {
		log.LogAttrs(ctx, slog.LevelWarn, "the indexes of the trails could not be read again; the last reading holds", slog.Any("error", err))
	}
	switch {
	case len(after.MissingRequired()) > 0:
		log.LogAttrs(ctx, slog.LevelError, "indexes of the trails are lost: the reads that walk them are refused until they are built and valid again",
			slog.Any("indexes", after.Missing()))
	case before == after:
	case after == records.AllSearches():
		log.LogAttrs(ctx, slog.LevelInfo, "every index of the trails is valid; every read of the trails is served")
	default:
		log.LogAttrs(ctx, slog.LevelWarn, "searches of the trails that walk these indexes are refused until the step after rollout builds them",
			slog.Any("indexes", after.Missing()))
	}
}

// checkHorizon checks the months ahead of the ledger once more and reports a warning or a refusal: the server keeps serving,
// and the operator has until the months run out to add more.
func checkHorizon(ctx context.Context, log *slog.Logger, rec *records.Recorder) {
	h, err := rec.CheckHorizon(ctx)
	switch {
	case err != nil:
		log.LogAttrs(ctx, slog.LevelError, "the ledger has fewer months left ahead than a server may start with", slog.Any("horizon", h), slog.Any("error", err))
	case h.Warn:
		log.LogAttrs(ctx, slog.LevelWarn, "the ledger has few months left ahead", slog.Any("horizon", h))
	}
}

// stopBudget is the longest the stop takes, every step at its bound; the pod's grace in deploy/chart covers it.
func stopBudget() time.Duration {
	return drainDefault + shutdownGrace + auditGrace + jobsGrace + handBackGrace + identityGrace
}

// stopping is set when the server is told to stop: from then on its readiness check fails, while it still serves.
type stopping struct{ set atomic.Bool }

// errStopping: the server has been told to stop, and serves only until its drain ends.
var errStopping = errors.New("server: stopping")

func (s *stopping) check(context.Context) error {
	if s.set.Load() {
		return errStopping
	}
	return nil
}

func listenAndServe(ctx, base context.Context, log *slog.Logger, srv *api.Server, a serveArgs, w wiring, stop *stopping, shuttingDown func()) error {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", a.listen)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	task := spawn.Go(ctx, "server", func(context.Context) error { return srv.Serve(ln) })
	log.LogAttrs(ctx, slog.LevelInfo, "listening", slog.String("address", ln.Addr().String()))
	if w.ready != nil {
		w.ready <- ln.Addr().String()
	}
	if err = task.Wait(ctx); err == nil || !errors.Is(err, context.Canceled) {
		return err
	}
	stop.set.Store(true)
	log.LogAttrs(base, slog.LevelInfo, "stopping: not ready; serving until the drain ends", slog.Duration("drain", a.more.drain))
	w.step("drain")
	if a.more.drain > 0 {
		if err = w.pauseFor(base, a.more.drain); err != nil {
			return err
		}
	}
	log.LogAttrs(base, slog.LevelInfo, "stopping: no new connections; the requests in flight have their grace")
	w.step("requests")
	grace, cancel := context.WithTimeout(base, shutdownGrace)
	defer cancel()
	shuttingDown() // the Git listener's stop begins with the API's, after the drain
	if err = srv.Shutdown(grace); err != nil {
		return err
	}
	return task.Wait(grace)
}

// serverErrorLog is the logger an http.Server writes its own complaints to (a connection it could not read, a handler that wrote twice):
// the structured log, at the error level, so that they too pass the handler that hides credentials.
func serverErrorLog(log *slog.Logger) *stdlog.Logger {
	return slog.NewLogLogger(log.Handler(), slog.LevelError)
}
