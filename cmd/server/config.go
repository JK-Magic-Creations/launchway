package main

import (
	"errors"
	"flag"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/awsauth"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/mcp"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
)

// The configuration the server cannot start without, beyond the database, the keys and the cursor key (serve.go). Each names
// what is missing.
var (
	// errNoWeb: no directory holds the built web application, or no file holds the headers it is served with.
	errNoWeb = errors.New("server: no web application: -web-dir and -web-headers-file are required")
	// errNoStore: no blob store is named. The server keeps the bytes of the platform's objects in one, and there is no stand-in.
	errNoStore = errors.New("server: no blob store: -blob-dir, or -blob-s3-endpoint with -blob-s3-bucket and -blob-s3-credentials-file or -blob-s3-role, is required")
	// errTwoStores: both kinds of blob store are named.
	errTwoStores = errors.New("server: two blob stores: name -blob-dir or the -blob-s3 flags, not both")
	// errSecretFile: a file of a secret (an address, a key, an access key) is not a plain file readable by its owner only.
	errSecretFile = errors.New("server: a secret file must be a plain file readable by its owner only")
	// errRenewEvery: the time between two renewals of a Station is out of its bounds.
	errRenewEvery = errors.New("server: -station-renew-every is between 1s and 30s")
	// errProjectLimits: a limit of the Projects part is below zero, or the default depth is above its ceiling.
	errProjectLimits = errors.New("server: the limits of Projects: none below zero, -project-depth at most -project-depth-ceiling, the ceiling at most 64")
)

// moreArgs is the part of the command line added with the web application, the blob store and the check mode.
type moreArgs struct {
	webDir, headersFile string
	store               storeArgs
	// check validates the configuration and every connection, reports, and exits without listening.
	check bool
	// roleEntries is -role-entries-enabled: every instance reads the entries made in a role server replica's name.
	roleEntries bool
	// probeListen is the address of the probe port (probe.go), for the installation's monitoring only; empty is none.
	probeListen string
	// drain is how long the server keeps serving, not ready, after it is told to stop.
	drain time.Duration
	// settings are the cell's values of the settings of modules, "module.name" to the value as written (-setting, repeated).
	settings settingValues
	// projects are the installation's limits of the Projects part; zero takes the part's default.
	projects projectArgs
	// mcp are the limits of the tools endpoint of this server instance; zero takes the endpoint's default.
	mcp mcpArgs
	// git is the Git transport: where it listens, where its repositories are, and which Git program runs.
	git gitArgs
	// renewEvery is how often a Station renews the lease of an item it works on, and so how soon it hears that the work was stopped; zero is
	// the queue's default.
	renewEvery time.Duration
	// extra are modules served besides the server's own, set by wiring and never by the command line.
	extra []module.Module
}

// errSetting: a -setting that is not module.name=value, or names one setting twice.
var errSetting = errors.New("server: -setting takes module.name=value, once for each setting")

// settingValues is the flag -setting, given once for each setting of a module the cell has a value for.
type settingValues map[string]string

func (*settingValues) String() string { return "" }

func (v *settingValues) Set(text string) error {
	key, value, ok := strings.Cut(text, "=")
	if !ok || !strings.Contains(key, ".") {
		return errSetting
	}
	if *v == nil {
		*v = settingValues{}
	}
	if _, twice := (*v)[key]; twice {
		return errSetting
	}
	(*v)[key] = value
	return nil
}

// projectArgs are the installation's limits of the Projects of every Organization.
type projectArgs struct {
	depthCeiling, depth, limit, aliases, subtree int
}

// storeArgs say where the blob store is: a directory, or a bucket of an S3-compatible object store.
type storeArgs struct {
	dir, region                    string
	endpoint, bucket, s3Region     string
	prefix, credentialsFile, allow string
	role, instance                 bool
	identity                       awsauth.Config // what the environment gave main, for role
	allowed                        []netip.Prefix
}

func (m *moreArgs) register(fs *flag.FlagSet) {
	fs.StringVar(&m.webDir, "web-dir", "", "the directory of the built web application (index.html and assets/)")
	fs.StringVar(&m.headersFile, "web-headers-file", "", "the file of the headers the web application is served with (web/security-headers.json)")
	fs.BoolVar(&m.check, "check", false, "check the configuration and every connection, report, and exit without serving")
	fs.DurationVar(&m.drain, "drain", drainDefault, "how long the server keeps serving, saying it is not ready, after it is told to stop")
	fs.DurationVar(&m.renewEvery, "station-renew-every", 0, "how often a Station renews the lease of a step it runs, which is also how soon it hears of a stop: 1s to 30s; 0 is 10s, which is 1,000 requests a second for 10,000 running steps")
	fs.StringVar(&m.probeListen, "probe-listen", "", "the address of the probe port, which tells the installation's monitoring each check, the schema and the ledger's months; never expose it")
	fs.BoolVar(&m.roleEntries, "role-entries-enabled", false, "set once every instance of the installation runs a build that reads the entries a role server's replica makes; until then a replica cannot rotate its key and nothing is recorded in its name")
	fs.Var(&m.settings, "setting", "the cell's value of a setting of a module, module.name=value; once for each setting (a change takes a restart)")
	fs.StringVar(&m.store.dir, "blob-dir", "", "a directory that is the blob store (a volume of its own)")
	fs.StringVar(&m.store.region, "blob-region", "", "the region the blob store is in, for placement policies")
	fs.StringVar(&m.store.endpoint, "blob-s3-endpoint", "", "the address of an S3-compatible object store, https://host[:port]")
	fs.StringVar(&m.store.bucket, "blob-s3-bucket", "", "the bucket of the object store")
	fs.StringVar(&m.store.s3Region, "blob-s3-region", "", "the signing region of the object store")
	fs.StringVar(&m.store.prefix, "blob-s3-prefix", "", "a prefix put before every key in the bucket")
	fs.StringVar(&m.store.credentialsFile, "blob-s3-credentials-file", "", "a file that holds the object store's access key (JSON)")
	fs.BoolVar(&m.store.role, "blob-s3-role", false, "sign for the object store with the AWS role of the machine or pod, in place of -blob-s3-credentials-file")
	fs.BoolVar(&m.store.instance, "blob-s3-instance-profile", false, "with -blob-s3-role, take the machine's instance profile when no pod identity is set")
	fs.StringVar(&m.store.allow, "blob-s3-allow-networks", "", "private networks (CIDR, separated by commas) the object store may be reached in")
	fs.IntVar(&m.projects.depthCeiling, "project-depth-ceiling", 0, "the deepest an Organization may let its Projects nest; 0 is 16")
	fs.IntVar(&m.projects.depth, "project-depth", 0, "how deep Projects nest in an Organization that set nothing; 0 is 8")
	fs.IntVar(&m.projects.limit, "project-limit", 0, "how many Projects one Organization may have; 0 is 10000")
	fs.IntVar(&m.projects.aliases, "project-alias-limit", 0, "how many old paths of Projects one Organization keeps, the oldest dropped past it; 0 is 10000")
	fs.BoolVar(&m.mcp.closed, "mcp-closed", false, "do not serve the tools endpoint for agents: it is answered as a route that does not exist")
	fs.IntVar(&m.mcp.perToken, "mcp-calls-per-token", 0, "how many tool calls one token may have in progress on this server instance; 0 is 4")
	fs.IntVar(&m.mcp.calls, "mcp-calls", 0, "how many tool calls this server instance serves at once, all tokens together; 0 is 32")
	fs.Int64Var(&m.mcp.maxAnswer, "mcp-max-answer", 0, "the most bytes of an operation's answer a tool call returns; 0 is 1 MiB")
	fs.IntVar(&m.projects.subtree, "project-subtree-limit", 0, "the most Projects one move rewrites or one recursive deletion removes; 0 is 1000")
	m.git.register(fs)
}

// validate refuses a command line that leaves out what the server cannot run without.
func (m *moreArgs) validate() error {
	if m.webDir == "" || m.headersFile == "" {
		return errNoWeb
	}
	for _, part := range []func() error{m.store.oneStore, m.validateRenewal, m.projects.validate, m.mcp.validate, m.git.validate} {
		if err := part(); err != nil {
			return err
		}
	}
	allowed, err := parseProxies(m.store.allow)
	if err != nil {
		return fmt.Errorf("the networks of the object store: %w", err)
	}
	m.store.allowed = allowed
	return nil
}

// oneStore refuses a command line that names no object store, two of them, or half of one.
func (a storeArgs) oneStore() error {
	s3 := a.endpoint != "" || a.bucket != "" || a.credentialsFile != "" || a.role
	switch {
	case a.instance && !a.role:
		return errNoStore
	case a.dir != "" && s3:
		return errTwoStores
	case a.dir == "" && (a.endpoint == "" || a.bucket == "" || (a.credentialsFile == "") != a.role):
		return errNoStore
	}
	return nil
}

// validateRenewal refuses a time between the renewals of an item that is no time, or that leaves a Station fewer than three in a lease.
func (m *moreArgs) validateRenewal() error {
	if m.renewEvery != 0 && (m.renewEvery < time.Second || m.renewEvery > stations.Defaults().Lease/3) {
		return errRenewEvery
	}
	return nil
}

// validate refuses a limit below zero and a default depth above its ceiling; the part checks the rest when it is made.
func (p projectArgs) validate() error {
	ceiling, depth := p.depthCeiling, p.depth
	if ceiling == 0 {
		ceiling = projects.DefaultDepthCeiling
	}
	if depth == 0 {
		depth = min(projects.DefaultDepth, ceiling)
	}
	for _, v := range []int{p.depthCeiling, p.depth, p.limit, p.aliases, p.subtree} {
		if v < 0 {
			return errProjectLimits
		}
	}
	if depth > ceiling || ceiling > projects.HardDepth {
		return errProjectLimits
	}
	return nil
}

// config is the part's configuration with these limits.
func (p projectArgs) config(cfg projects.Config) projects.Config {
	cfg.DepthCeiling, cfg.Depth, cfg.ProjectLimit, cfg.AliasLimit, cfg.SubtreeLimit = p.depthCeiling, p.depth, p.limit, p.aliases, p.subtree
	if cfg.Depth == 0 && cfg.DepthCeiling != 0 {
		cfg.Depth = min(projects.DefaultDepth, cfg.DepthCeiling)
	}
	return cfg
}

// mcpArgs are the limits of the tools endpoint. Each server instance has its own: the caps count the calls of the process that serves
// them, and nothing is shared between instances.
type mcpArgs struct {
	// closed leaves the endpoint out: no token reaches a tool, whatever it may do over the plain API.
	closed          bool
	perToken, calls int
	maxAnswer       int64
}

func (a mcpArgs) validate() error {
	if a.perToken < 0 || a.calls < 0 || a.maxAnswer < 0 {
		return errMCPLimits
	}
	return nil
}

// endpoint is the tools endpoint, or none when it is closed, which the API answers as a route that is not there.
func (a mcpArgs) endpoint(opts mcp.Options) api.MCPEndpoint {
	if a.closed {
		return nil
	}
	return mcp.New(a.options(opts))
}

// options puts the limits into the options of the endpoint; a zero is left for the endpoint's default.
func (a mcpArgs) options(opts mcp.Options) mcp.Options {
	opts.PerToken, opts.Ceiling, opts.MaxAnswer = a.perToken, a.calls, a.maxAnswer
	return opts
}

// errMCPLimits: a limit of the tools endpoint below zero.
var errMCPLimits = errors.New("server: the limits of the tools endpoint (-mcp-calls-per-token, -mcp-calls, -mcp-max-answer) are not below zero")
