package api

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jk-magic-creations/launchway-kernel/kernel/forwarded"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

//go:embed core.yaml
var coreContract []byte

// CoreContract is the core part of the contract: the route classes, the catalogue of error codes, the shared schemas and
// parameters, and the operations of the server itself (health, readiness and the contract).
func CoreContract() contract.Fragment { return contract.Fragment{Name: "core", Data: coreContract} }

// Config is what a Server is made from. Only Logger, Clock and CursorKeys are required; every hook that is left out has a
// safe default: no authenticator refuses every request that needs one, no authorizer allows nothing.
type Config struct {
	// Core replaces the core part of the contract; it exists for tests that need other limits. Leave it nil.
	Core *contract.Fragment
	// Modules are the modules whose operations the server serves.
	Modules []Module
	// Identity is the identity part: its operations are served like a module's, and its fragment is the only one that may declare
	// a passkey ceremony (the only operations that change something and need no authentication) or a cookie. Leave it nil for a
	// server without sign-in.
	Identity Module
	// Organizations finds the Organization of a route; it is required when the contract has an Organization route.
	Organizations Organizations
	// Platform opens the transaction of a global route that changes something (see Call.Platform); it is required when a global
	// operation with an unsafe method has a handler. CellPlatform makes one from a Cell.
	Platform Platform
	// Authenticator, Authorizer, Limiter, Auditor and Metrics are the hooks; see their types for the defaults.
	Authenticator Authenticator
	Authorizer    Authorizer
	Limiter       RateLimiter
	Auditor       Auditor
	Metrics       Metrics
	// Ready are the checks of the readiness endpoint, the database first.
	Ready []ReadyCheck
	// Logger receives the structured request log. It never receives a body, a header or a credential.
	Logger *slog.Logger
	// Clock tells the time of the rate limiter, the cursors, the idempotency keys and the windows of denials.
	Clock clock.Clock
	// CursorKeys sign the cursors of lists: the first signs, all verify. Each is at least 32 bytes.
	CursorKeys [][]byte
	// Pause waits for d or until ctx ends, and returns nil only after the full wait. Streams use it for their heartbeat. The
	// default waits in real time; a test supplies one it controls, so no test depends on how long anything takes.
	Pause func(ctx context.Context, d time.Duration) error
	// StreamGrace is how long a stream's handler has to return after the stream ended; the default is five seconds.
	StreamGrace time.Duration
	// Jobs starts the schedule of the job that removes expired idempotency keys (see RegisterJobs) for an Organization when it
	// first claims a key. Without it nothing removes them: whoever owns the table does.
	Jobs KeySubscriber
	// StreamRecheckFailures is how many re-checks of a stream may fail to be made in a row (the identity service is down) before
	// the stream is closed as unverified; the default is 3. StreamUnverifiedMax is the longest a stream may go without a
	// successful re-check; the default is five minutes.
	StreamRecheckFailures int
	StreamUnverifiedMax   time.Duration
	// TrustedProxies are the proxies in front of the server, in order, the one that connects to it first, each as the networks it
	// connects from (kernel/forwarded). X-Forwarded-For is read only from a request that arrives from the first.
	TrustedProxies [][]netip.Prefix
	// ProxyMarks are the headers the furthest of them writes about who connected to it (forwarded.Marks).
	ProxyMarks forwarded.Marks
	// MaxInFlight caps the requests being served at once (streams have caps of their own), and MaxInFlightPerOrganization the
	// requests of one Organization. A request past a cap is answered at once with 503 and Retry-After; none waits. The defaults
	// are 4096 and 256. The routes that need no authentication (health, readiness, the contract) are not counted.
	MaxInFlight, MaxInFlightPerOrganization int
	// MaxAnonymousInFlight caps the requests being served at once that need no credential (not health and readiness), and one
	// address may have two thirds of them. Each may hold a database connection, so it is kept below the size of the pool. The
	// default is 64.
	MaxAnonymousInFlight int
	// ReadyCacheFor is how long an answer of the readiness check is reused, so that a probe cannot become load on the database;
	// the default is two seconds.
	ReadyCacheFor time.Duration
	// Recorder writes the ledger: the door ends every call that can change something with it, in the transaction of the change,
	// and denials are recorded through it. Required; the kinds it writes for the API part must be declared in its registry
	// (DeclareKinds) before it is made. Tests use recordtest.Memory (internal/testlib/recordtest).
	Recorder entry.Recorder
	// Units is the end check of the units of work handlers are given (work.NewChecker): a transaction that wrote a row behind
	// the wall and recorded nothing does not commit. Required when an operation inside an Organization can change something.
	Units *work.Checker
	// Crypt seals the answers kept under idempotency keys with the Organization's key. Required when an operation inside an
	// Organization takes an idempotency key.
	Crypt *crypt.Service
	// DenialPacer paces the writing of the counts of denials that were not recorded one by one (see denials.go); the default is
	// the machine's clock. A test supplies one it moves.
	DenialPacer wait.Pacer
	// MCP answers the tools endpoint (the operation mcpCall); kernel/api/mcp makes it. Without one the endpoint is not found.
	MCP MCPEndpoint
	// Web serves every path outside /v1 (the web application). The server hands such a request to it before anything else, and
	// never to it a path under /v1. Nil answers those paths as the API answers an unknown route.
	Web http.Handler
	// Protocols are the modules' protocol doors (NewProtocol), each served at its prefix ahead of the web application. A prefix that is the API's
	// own, is listed twice or overlaps another is no server: a door can neither shadow the API or another door nor be shadowed by one.
	Protocols []ProtocolMount
	// UncheckedResponses switches off the check of every response body against the contract. The check is on by default:
	// a response that does not fit the contract is answered as an internal error and logged, so the contract cannot lie.
	UncheckedResponses bool
}

// The limits the server puts on every connection: the time to send the headers, to send the whole request, and to sit idle
// between requests. writeTimeout is the time to write the answer of a route that has no class timeout of its own (one that
// matched nothing); a matched route is given its class's timeout and a margin.
const (
	readHeaderTimeout = 10 * time.Second
	readTimeout       = 30 * time.Second
	idleTimeout       = 60 * time.Second
	writeTimeout      = 30 * time.Second
	writeMargin       = 5 * time.Second
)

// ErrConfig means a Config cannot make a Server.
var ErrConfig = errors.New("api: the server cannot be made")

// route is an operation with everything the server needs to serve it.
type route struct {
	op      contract.Operation
	class   contract.Class
	bind    *binding
	segs    []contract.Segment
	timeout time.Duration
	// stream is the operation's x-launchway-stream, nil for an ordinary route.
	stream *contract.StreamSpec
	// globalKind is the kind of the entry of the installation's trail for a global route that changes something.
	globalKind string
	// asks are the operations the handler asks about (AlsoAsks), as the contract declares them.
	asks []contract.Operation
	// holds are the permissions the handler asks about (AlsoHolds).
	holds []string
}

// Server serves the contract over HTTP. Make one with NewServer and hand it to an http.Server (Serve does) or call it as an
// http.Handler.
type Server struct {
	// network is Config.TrustedProxies, read by the one rule the Git transport reads too (kernel/forwarded).
	network forwarded.Network
	cfg     Config
	doc     *contract.Document
	// version names the contract that runs, for the caches of what is made from it.
	version func() string
	routes  map[int][]*route
	codec   *CursorCodec
	srv     *http.Server
	// drain is closed when Shutdown begins: open streams tell their clients to reconnect and end, and new ones are refused.
	drain     chan struct{}
	drainOnce sync.Once
	// life ends with the server: Shutdown, or the end of Config.Context.
	life context.Context
	// flight counts the requests being served.
	// uploads bounds the bytes of the uploads held at once.
	uploads *byteRoom
	flight  *flight
	// anonymous counts the requests that need no credential; accepted remembers the credentials lately accepted.
	anonymous *flight
	// bodies holds the bodies being read of requests that need no credential, apart from anonymous and much higher: a body that
	// comes slowly holds a place here and none of the places a handler runs in.
	bodies *bodyPool
	// credentialCookies are the cookies the Authenticator reads credentials from (CredentialCookies).
	credentialCookies []string
	// unnamed notices a proxy nobody named.
	watch    forwarded.Watch
	accepted accepted
	// grace waits for the handler of a stream that has ended to return, for at most Config.StreamGrace, and says whether it did. It
	// is made when the server is, from the life of the server, because the wait outlives the request it is for.
	grace func(handlerDone <-chan struct{}) bool
	// laterUnit runs a second unit (LaterUnit) for at most LaterUnitTime, in the life of the server for the same reason.
	laterUnit func(run func(ctx context.Context) error) error
	stopLife  context.CancelFunc
	// answerCol is the sealed column of the answers of idempotency keys.
	answerCol crypt.Column
	// denials records the denials of callers inside an Organization, off the request's path.
	denials *denials
}

// NewServer merges the contract, binds the handlers and proves that the two agree. It fails, naming every disagreement, when
// an operation has no handler, a handler has no operation, a handler's class does not match the operation's scope, or an
// example of the contract does not fit the Go types of its handler; and when the document is not explorer-ready (Lint). The
// context is the life of the server: its background work (the removal of expired idempotency keys) ends with it, and with Shutdown.
func NewServer(ctx context.Context, cfg Config) (*Server, error) {
	if err := required(cfg); err != nil {
		return nil, err
	}
	codec, err := NewCursorCodec(cfg.Clock, cfg.CursorKeys...)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrConfig, err)
	}
	cfg = withDefaults(cfg)
	if err = checkMounts(cfg.Protocols); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrConfig, err)
	}
	if cfg.MCP != nil {
		cfg.Modules = append(slices.Clone(cfg.Modules), mcpModule{endpoint: cfg.MCP})
	}
	doc, owners, err := buildContract(cfg)
	if err != nil {
		return nil, err
	}
	reg := NewRegistry()
	if err = registerAll(reg, cfg, doc); err != nil {
		return nil, err
	}
	if err = reg.verify(doc, owners); err != nil {
		return nil, err
	}
	if err = prepareMCP(cfg, doc); err != nil {
		return nil, err
	}
	answerCol, err := crypt.SealedColumn("kernel.idempotency_keys", "answer_sealed")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrConfig, err)
	}
	network, err := forwarded.New(cfg.TrustedProxies)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrConfig, err)
	}
	life, stop := context.WithCancel(ctx)
	network = network.With(cfg.ProxyMarks)
	s := &Server{network: network, cfg: cfg, doc: doc, codec: codec, drain: make(chan struct{}), life: life, stopLife: stop, flight: newFlight(cfg.MaxInFlight, cfg.MaxInFlightPerOrganization), uploads: newByteRoom(), anonymous: newFlight(cfg.MaxAnonymousInFlight, max(1, cfg.MaxAnonymousInFlight-cfg.MaxAnonymousInFlight/3)), answerCol: answerCol, version: versionOf(doc), bodies: newBodyPool(anonymousBodies, anonymousBodiesPerAddress, anonymousBodiesPerSite)}
	if c, ok := cfg.Authenticator.(interface{ CredentialCookies() []string }); ok {
		s.credentialCookies = c.CredentialCookies()
	}
	s.grace = graceWaiter(life, cfg)
	s.laterUnit = laterUnits(life)
	// The limits of the connection itself. The time to write is set for each request (a stream sets it for each write), because
	// a limit for the whole server would cut the streams; the time to read is set again for each route class.
	s.srv = &http.Server{Handler: s, ReadHeaderTimeout: readHeaderTimeout, ReadTimeout: readTimeout, IdleTimeout: idleTimeout, MaxHeaderBytes: 16 << 10, ErrorLog: slog.NewLogLogger(cfg.Logger.Handler(), slog.LevelError)}
	if err = s.buildRoutes(reg); err != nil {
		stop()
		return nil, err
	}
	s.denials = startDenials(life, cfg)
	cfg.Logger.LogAttrs(ctx, slog.LevelInfo, "how forwarded requests are read", slog.String("rule", network.Describe()))
	return s, nil
}

// required says what a server cannot be made without.
func required(cfg Config) error {
	if cfg.Logger == nil || cfg.Clock == nil || len(cfg.CursorKeys) == 0 {
		return fmt.Errorf("%w: a Logger, a Clock and a cursor key are required", ErrConfig)
	}
	if cfg.Recorder == nil {
		return fmt.Errorf("%w: a Recorder is required: every change is recorded in its transaction", ErrConfig)
	}
	return nil
}

// prepareMCP has the agents' endpoint make the tools of the contract, when it is one that prepares them.
func prepareMCP(cfg Config, doc *contract.Document) error {
	prep, ok := cfg.MCP.(MCPPreparer)
	if !ok {
		return nil
	}
	text, err := doc.JSON()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrConfig, err)
	}
	if err = prep.Prepare(text, versionOf(doc)()); err != nil {
		return fmt.Errorf("%w: the tools of the contract cannot be made: %w", ErrConfig, err)
	}
	return nil
}

func withDefaults(cfg Config) Config {
	if cfg.Authenticator == nil {
		cfg.Authenticator = RefuseAll()
	}
	if cfg.Authorizer == nil {
		cfg.Authorizer = DenyAll()
	}
	if cfg.Limiter == nil {
		cfg.Limiter = NewTokenBucket(cfg.Clock, DefaultBuckets())
	}
	if cfg.Auditor == nil {
		cfg.Auditor = LogAuditor(cfg.Logger)
	}
	if cfg.Pause == nil {
		cfg.Pause = everyPause(wait.Real())
	}
	if cfg.StreamRecheckFailures <= 0 {
		cfg.StreamRecheckFailures = 3
	}
	if cfg.StreamUnverifiedMax <= 0 {
		cfg.StreamUnverifiedMax = 5 * time.Minute
	}
	if cfg.MaxInFlight <= 0 {
		cfg.MaxInFlight = 4096
	}
	if cfg.MaxInFlightPerOrganization <= 0 {
		cfg.MaxInFlightPerOrganization = 256
	}
	if cfg.MaxAnonymousInFlight <= 0 {
		cfg.MaxAnonymousInFlight = 64
	}
	if cfg.ReadyCacheFor <= 0 {
		cfg.ReadyCacheFor = 2 * time.Second
	}
	if cfg.StreamGrace <= 0 {
		cfg.StreamGrace = 5 * time.Second
	}
	if cfg.Metrics == nil {
		cfg.Metrics = noMetrics{}
	}
	if cfg.DenialPacer == nil {
		cfg.DenialPacer = wait.Real()
	}
	return cfg
}

// buildContract merges the core and the modules' fragments into the one contract and lints it. It also says which module owns
// each operation: the one whose fragment declares it (the core's belong to the API part).
func buildContract(cfg Config) (*contract.Document, map[string]string, error) {
	core := CoreContract()
	if cfg.Core != nil {
		core = *cfg.Core
	}
	frags := make([]contract.Fragment, 0, len(cfg.Modules)+1)
	names := make([]string, 0, len(cfg.Modules)+1)
	for _, m := range cfg.Modules {
		f := m.Contract()
		f.Identity = false
		_, f.Unitless = m.(mcpModule)
		frags, names = append(frags, f), append(names, m.Name())
	}
	if cfg.Identity != nil {
		f := cfg.Identity.Contract()
		f.Identity = true
		frags, names = append(frags, f), append(names, cfg.Identity.Name())
	}
	doc, err := contract.Merge(core, frags...)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrConfig, err)
	}
	if findings := doc.Lint(); len(findings) > 0 {
		parts := make([]string, 0, len(findings))
		for _, f := range findings {
			parts = append(parts, f.String())
		}
		return nil, nil, fmt.Errorf("%w: the contract is not good enough: %s", ErrConfig, strings.Join(parts, "; "))
	}
	owners, err := ownersOf(core, frags, names)
	if err != nil {
		return nil, nil, err
	}
	return doc, owners, nil
}

// ownersOf names the owner of every operation: the core's operations are the API part's, a module's are those its fragment adds
// to the core's (each fragment merged alone with the core, which the merge of all of them has already proved disjoint). names[i]
// is the module of frags[i].
func ownersOf(core contract.Fragment, frags []contract.Fragment, names []string) (map[string]string, error) {
	base, err := contract.Merge(core)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrConfig, err)
	}
	owners := map[string]string{}
	for _, op := range base.Operations() {
		owners[op.ID] = corePart
	}
	for i, f := range frags {
		alone, merr := contract.Merge(core, f)
		if merr != nil {
			return nil, fmt.Errorf("%w: module %s: %w", ErrConfig, names[i], merr)
		}
		for _, op := range alone.Operations() {
			if _, core := owners[op.ID]; !core {
				owners[op.ID] = names[i]
			}
		}
	}
	return owners, nil
}

// ConnectionLimits are the times the server allows a connection, whatever the route: to send the headers, to send the whole
// request, to write an answer that has no class timeout of its own, and to sit idle between requests. A route class adds its own
// timeout for the work, and a stream its own times for each write.
type ConnectionLimits struct {
	ReadHeader, Read, Write, Idle time.Duration
}

// ConnectionLimits returns the limits the server was made with.
func (s *Server) ConnectionLimits() ConnectionLimits {
	return ConnectionLimits{ReadHeader: s.srv.ReadHeaderTimeout, Read: s.srv.ReadTimeout, Write: writeTimeout, Idle: s.srv.IdleTimeout}
}

// Contract returns the merged document the server serves and enforces.
func (s *Server) Contract() *contract.Document { return s.doc }

// serves refuses an operation the config lacks a part for.
func (c Config) serves(op contract.Operation) error {
	switch {
	case op.Scope == "global" && !op.Safe() && c.Platform == nil:
		return fmt.Errorf("%w: operation %s changes something outside an Organization and the config has no Platform", ErrConfig, op.ID)
	case op.Scope != "organization":
		return nil
	case c.Organizations == nil:
		return fmt.Errorf("%w: operation %s is inside an Organization and the config has no Organizations", ErrConfig, op.ID)
	case op.Idempotency != "none" && c.Crypt == nil:
		return fmt.Errorf("%w: operation %s takes an idempotency key and the config has no Crypt to seal its answer", ErrConfig, op.ID)
	case (!op.Safe() || op.Stream != nil) && c.Units == nil:
		return fmt.Errorf("%w: operation %s can change an Organization's data and the config has no Units to check its unit of work", ErrConfig, op.ID)
	}
	return nil
}

func (s *Server) buildRoutes(reg *Registry) error {
	s.routes = map[int][]*route{}
	for _, op := range s.doc.Operations() {
		class, ok := s.doc.Class(op.Class)
		if !ok {
			return fmt.Errorf("%w: operation %s names the class %q, which is not declared", ErrConfig, op.ID, op.Class)
		}
		if err := s.cfg.serves(op); err != nil {
			return err
		}
		rt := &route{op: op, class: class, bind: reg.bindings[op.ID], segs: op.Segments(), timeout: time.Duration(class.TimeoutMS) * time.Millisecond, stream: op.Stream}
		if rt.bind != nil && rt.bind.within > 0 {
			rt.timeout = rt.bind.within
		}
		for _, id := range rt.bind.asks {
			asked, ok := s.doc.Operation(id)
			if !ok || asked.Scope != "organization" || reg.bindings[id].module != rt.bind.module {
				return fmt.Errorf("%w: operation %s asks about %q, which is not an operation of its module inside an Organization", ErrConfig, op.ID, id)
			}
			rt.asks = append(rt.asks, asked)
		}
		for _, name := range rt.bind.holds {
			if _, ok := s.doc.Permission(name); !ok {
				return fmt.Errorf("%w: operation %s asks about the permission %q, which is not in the catalogue", ErrConfig, op.ID, name)
			}
		}
		rt.holds = rt.bind.holds
		if op.Scope == "global" && !op.Safe() {
			rt.globalKind = globalKind(op.ID)
		}
		s.routes[len(rt.segs)] = append(s.routes[len(rt.segs)], rt)
	}
	return nil
}

// Serve serves on the listener until Shutdown is called, and returns nil after a clean shutdown. Requests in flight keep their
// own contexts, so a shutdown lets them finish. The server sets the limits of the connection that the route classes do not
// (the time to send the headers, idle connections, the size of the headers).
func (s *Server) Serve(ln net.Listener) error {
	if err := s.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("api: serve: %w", err)
	}
	return nil
}

// Shutdown stops accepting connections and waits for the requests in flight to finish, until ctx ends; then it closes what is
// left, and writes the counts of denials it holds. Call it from the command's main, with a context that has the grace period.
func (s *Server) Shutdown(ctx context.Context) error {
	s.drainOnce.Do(func() { close(s.drain) })
	err := s.srv.Shutdown(ctx)
	s.stopLife()
	s.denials.stop(ctx)
	if err != nil {
		return fmt.Errorf("api: shutdown: %w", errors.Join(err, s.srv.Close()))
	}
	return nil
}

// everyPause makes the default Pause out of wait.Every, the one way to do periodic work: it waits for one period of the pacer, then
// ends the rhythm. It returns nil only after the full wait.
func everyPause(p wait.Pacer) func(ctx context.Context, d time.Duration) error {
	return func(ctx context.Context, d time.Duration) error {
		inner, done := context.WithCancel(ctx)
		defer done()
		fired := false
		err := wait.EveryOn(inner, p, d, func(context.Context) {
			fired = true
			done()
		})
		if fired {
			return nil
		}
		return fmt.Errorf("the wait of %s ended early: %w", d, err)
	}
}

// GlobalKinds are the kinds of entry of the installation's trail that the routes of the contract write: one for each global route
// that changes something, named after its operation, with its summary.
func GlobalKinds(doc *contract.Document) []tenancy.TrailKind {
	var out []tenancy.TrailKind
	for _, op := range doc.Operations() {
		if op.Scope == "global" && !op.Safe() {
			out = append(out, tenancy.TrailKind{Kind: globalKind(op.ID), Explain: "An operator called " + op.ID + ": " + op.Summary + "."})
		}
	}
	return out
}

// globalKind is the kind of the entry of the installation's trail for the global operation id: "api." and the id in lower-case
// words joined by underscores (createThing is api.create_thing). The lint holds an id to lower-case letters and digits with
// capitals between words, so the kind is always in the grammar of a kind.
func globalKind(id string) string {
	var b strings.Builder
	b.WriteString("api.")
	for _, r := range id {
		if unicode.IsUpper(r) {
			b.WriteByte('_')
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return b.String()
}

// contractVersion names the contract this server runs: the start of the hash of its text.
func (s *Server) contractVersion() string { return s.version() }

func versionOf(doc *contract.Document) func() string {
	return sync.OnceValue(func() string {
		text, err := doc.JSON()
		if err != nil {
			return "unknown"
		}
		sum := sha256.Sum256(text)
		return hex.EncodeToString(sum[:8])
	})
}

// checkMounts refuses protocol doors that cannot be told apart: a prefix that is not one word, is the API's, or answers an address another
// answers.
func checkMounts(mounts []ProtocolMount) error {
	for i, m := range mounts {
		if err := ProtocolPrefix(m.Prefix); err != nil {
			return err
		}
		if m.Handler == nil {
			return fmt.Errorf("%w: the door at %q has no handler", ErrProtocolRoute, m.Prefix)
		}
		for _, other := range mounts[:i] {
			if OverlapsPrefix(m.Prefix, other.Prefix) {
				return fmt.Errorf("%w: the doors at %q and %q answer the same addresses", ErrProtocolRoute, m.Prefix, other.Prefix)
			}
		}
	}
	return nil
}
