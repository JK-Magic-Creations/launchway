package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/internal/door"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/forwarded"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// A protocol door serves a raw HTTP protocol of a module under a prefix of its own: the module's routes, methods, error bodies and
// challenge, with long bodies in both directions. The door does what no module may do for itself: it refuses a cookie or a credential
// in the query, authenticates the one Authorization header, limits the address and the credential, resolves the Organization the address
// names and binds every unit the module runs to it, and keeps a unit and a stream apart. The module gets the request, its decided call
// and short units on demand (ProtocolCall.Read and Write), and never holds a unit while a body moves.

// The ways a protocol door refuses a request before the module has it, or that the module asks the door to say for it.
const (
	RefusedBadRequest      ProtocolRefusalKind = "bad-request"
	RefusedUnauthenticated ProtocolRefusalKind = "unauthenticated"
	RefusedForbidden       ProtocolRefusalKind = "forbidden"
	RefusedNotFound        ProtocolRefusalKind = "not-found"
	RefusedMethod          ProtocolRefusalKind = "method-not-allowed"
	RefusedTimeout         ProtocolRefusalKind = "timeout"
	RefusedTooLarge        ProtocolRefusalKind = "too-large"
	RefusedURITooLong      ProtocolRefusalKind = "uri-too-long"
	RefusedHeadersTooLarge ProtocolRefusalKind = "headers-too-large"
	RefusedRateLimited     ProtocolRefusalKind = "rate-limited"
	RefusedInternal        ProtocolRefusalKind = "internal"
	RefusedUnavailable     ProtocolRefusalKind = "unavailable"
)

// ProtocolRefusalKind says why the door refuses; the status follows from it.
type ProtocolRefusalKind string

func (k ProtocolRefusalKind) status() int {
	switch k {
	case RefusedBadRequest:
		return http.StatusBadRequest
	case RefusedUnauthenticated:
		return http.StatusUnauthorized
	case RefusedForbidden:
		return http.StatusForbidden
	case RefusedNotFound:
		return http.StatusNotFound
	case RefusedMethod:
		return http.StatusMethodNotAllowed
	case RefusedTimeout:
		return http.StatusRequestTimeout
	case RefusedTooLarge:
		return http.StatusRequestEntityTooLarge
	case RefusedURITooLong:
		return http.StatusRequestURITooLong
	case RefusedHeadersTooLarge:
		return http.StatusRequestHeaderFieldsTooLarge
	case RefusedRateLimited:
		return http.StatusTooManyRequests
	case RefusedUnavailable:
		return http.StatusServiceUnavailable
	}
	return http.StatusInternalServerError
}

// ProtocolRefusal is what the module is told to answer: it writes its own body and challenge. Anonymous says the caller sent no
// credential, so a module that answers "not found" to a caller and "log in" to an anonymous one can. It carries nothing of the request
// that the module could repeat to the client but the route and the request id.
type ProtocolRefusal struct {
	Kind      ProtocolRefusalKind
	Status    int
	Anonymous bool
	// Route is the name of the route the request matched, empty when it matched none.
	Route     string
	RequestID string
	// RetryAfter is how long until a request is likely to be allowed (a rate limit), and Allow the methods a route answers (a refused method).
	RetryAfter time.Duration
	Allow      []string
}

// ProtocolRefuser writes the module's answer to a refusal. The door has set X-Request-Id; it must not read the body. The request it is
// given carries no Authorization header and no cookie.
type ProtocolRefuser func(w http.ResponseWriter, r *http.Request, refusal ProtocolRefusal)

// ProtocolHandler serves one request of the protocol, after the door has decided who asks and for which Organization. The writer and the
// body it is given end with the request, refuse to move a byte while a unit is open, and give the idle time to the connection.
type ProtocolHandler func(w http.ResponseWriter, r *http.Request, call *ProtocolCall)

// ProtocolRoute is one address of the protocol.
type ProtocolRoute struct {
	// Name is the route's name (lower-case code, 1 to 64 characters of a-z, 0-9, '.', '_' and '-'): what the ledger and the module's
	// handler call it.
	Name string
	// Pattern is the address after the prefix (see protocolPattern): "{org}/{name...}/blobs/{digest}".
	Pattern string
	// Methods are the methods the route answers, HEAD wherever GET is. Routes may share addresses only with methods of their own, each
	// with its permission. A method none of them answers is refused with Allow, to a caller who passes what the reading route asks.
	Methods []string
	// Anonymous says a request with no credential reaches the handler, with a call that says so, and the route's units are reads. It is
	// for a route that is public to read. Every route declares exactly one of Anonymous and Permission: a declaration with neither,
	// or both, is refused when the module loads, so a route whose check was forgotten is never one that serves.
	Anonymous bool
	// Permission is the permission a caller must hold in the Organization of the address (an Anonymous route has none). The door asks the
	// Authorizer before the handler runs and refuses the request, with no unit opened and no handler called, when the caller does not hold
	// it. A route that names no Organization has no Permission: it is Anonymous (a route that takes its Organization from the credential
	// is reserved, and not built).
	Permission string
	// MaxBody is the most bytes of body the route takes, at most: a request that announces more is refused at once and a body that runs
	// past it fails to read. The handler may narrow it (ProtocolCall.LimitBody) but never widen it. Zero is no body.
	MaxBody int64
	// MaxDuration is the longest the route's request may go on, from its start to the last byte moved in either direction (the limits'
	// MaxDuration when zero). A transfer past it is cut.
	MaxDuration time.Duration
	// Permissions are the further permissions the handler may ask (ProtocolCall.Allowed) and a write unit may be run for (ProtocolCall.Write);
	// one that is not listed, nor the route's Permission, is denied.
	Permissions []string
	// ChangesData says a GET or HEAD of this route changes data, so it may run a write unit: without it a write unit is refused to a
	// GET or a HEAD, whatever the route's other methods. Such a request is asked of the Authorizer as a change, so a credential that
	// only reads does not reach it. A route that is Anonymous cannot say it.
	ChangesData bool
}

// ProtocolDecl is what a module declares of its protocol door: the prefix, the routes and its handlers.
type ProtocolDecl struct {
	// Prefix is the one lower-case word the protocol is served under, after a slash, which no Organization can hold. It is one the kernel
	// allows (ProtocolPrefix): today "/v2".
	Prefix string
	Routes []ProtocolRoute
	// Transfers says the protocol moves content in many small requests, so a token's requests to it are counted against the
	// limit for transfers (BucketConfig.Transfer) and not the limit of its other requests.
	Transfers bool
	Handle    ProtocolHandler
	Refuse    ProtocolRefuser
}

// ErrProtocolRoute is wrapped by the refusal of a declaration of a protocol door that cannot serve.
var ErrProtocolRoute = errors.New("api: the protocol door's declaration is not accepted")

// ErrProtocolAmbiguous is wrapped, with ErrProtocolRoute, by the refusal of two routes that share a method and some address.
var ErrProtocolAmbiguous = errors.New("api: two routes answer some of the same addresses with the same method")

// ErrUnitOpen says a handler tried to move a byte, or to open a second unit, while a unit of its call was open: a unit is short, and
// nothing streams inside one.
var ErrUnitOpen = errors.New("api: a unit of work is open: no body moves while it is, and a unit holds no other")

// ErrBodyTooLarge says the body of a request was larger than the route and the handler allow.
var ErrBodyTooLarge = errors.New("api: the request body is larger than the route allows")

// ErrProtocolAnonymous says an anonymous call asked for a unit that changes something.
var ErrProtocolAnonymous = errors.New("api: an anonymous call changes nothing")

// ErrProtocolReadOnly says a route that is public to read (Anonymous) asked for a unit that changes something.
var ErrProtocolReadOnly = errors.New("api: a route that is public to read changes nothing")

// ErrProtocolPermission says a handler asked to change something for a permission its route does not list.
var ErrProtocolPermission = errors.New("api: the permission is not one the route lists")

// ErrProtocolNoOrganization says the route names no Organization, so there is none to open a unit in.
var ErrProtocolNoOrganization = errors.New("api: the route names no Organization")

func protocolMethods() []string {
	return []string{http.MethodGet, http.MethodHead, http.MethodPut, http.MethodPatch, http.MethodPost, http.MethodDelete}
}

// protocolPrefixes is the allow-list of the prefixes a protocol door may be served under: exactly the one a container registry's
// clients speak. Adding a prefix is a change of the kernel, made here and reviewed as one: a word a module may take is a word an
// Organization's slug can no longer be, and a prefix the kernel does not know is not one the kernel can keep apart from its own routes.
func protocolPrefixes() []string { return []string{"/v2"} }

// ProtocolPrefix says why a prefix cannot be a door's: it is not on the kernel's allow-list.
func ProtocolPrefix(prefix string) error {
	if !slices.Contains(protocolPrefixes(), prefix) {
		return fmt.Errorf("%w: %q is not a prefix the kernel serves a protocol door under (%s)", ErrProtocolRoute, prefix, strings.Join(protocolPrefixes(), ", "))
	}
	return nil
}

// OverlapsPrefix says two prefixes answer some address in common: they are the same, or one is a path-prefix of the other.
func OverlapsPrefix(a, b string) bool {
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

// CheckProtocol says why a declaration cannot serve, or nil.
func CheckProtocol(decl ProtocolDecl) error {
	if err := ProtocolPrefix(decl.Prefix); err != nil {
		return err
	}
	if decl.Handle == nil || decl.Refuse == nil || len(decl.Routes) == 0 {
		return fmt.Errorf("%w: a door needs its handler, its refusal and its routes", ErrProtocolRoute)
	}
	_, err := compileRoutes(decl.Routes)
	return err
}

type protocolRoute struct {
	ProtocolRoute
	pattern protocolPattern
}

// ambiguous says a route answers some of the same addresses with the same method as one before it: the order they are declared in would
// decide which serves, and a declaration must not leave that to its order.
func ambiguous(before []protocolRoute, p protocolPattern, r ProtocolRoute) error {
	for _, other := range before {
		if p.overlaps(other.pattern) && slices.ContainsFunc(r.Methods, func(m string) bool { return slices.Contains(other.Methods, m) }) {
			return fmt.Errorf("%w: %w: routes %s and %s answer some of the same addresses with the same method, and the order they are declared in would decide which serves", ErrProtocolRoute, ErrProtocolAmbiguous, other.Name, r.Name)
		}
	}
	return nil
}

// routeProblem says why a route cannot be served: its name, methods, limits, who may reach it, or its address.
func routeProblem(r ProtocolRoute, p protocolPattern, names map[string]bool) error {
	switch {
	case !protocolName(r.Name) || names[r.Name]:
		return fmt.Errorf("%w: the route name %q is not a lower-case code or is used twice", ErrProtocolRoute, r.Name)
	case len(r.Methods) == 0 || slices.ContainsFunc(r.Methods, func(m string) bool { return !slices.Contains(protocolMethods(), m) }):
		return fmt.Errorf("%w: route %s answers GET, HEAD, PUT, PATCH, POST or DELETE", ErrProtocolRoute, r.Name)
	case r.MaxDuration < 0:
		return fmt.Errorf("%w: route %s has a negative longest time", ErrProtocolRoute, r.Name)
	case r.MaxBody < 0:
		return fmt.Errorf("%w: route %s has a negative body limit", ErrProtocolRoute, r.Name)
	case r.Anonymous == (r.Permission != ""):
		return fmt.Errorf("%w: route %s declares exactly one of Anonymous and a Permission, and a route with neither or both is not served", ErrProtocolRoute, r.Name)
	case r.Anonymous && r.ChangesData:
		return fmt.Errorf("%w: route %s is public to read and says it changes data", ErrProtocolRoute, r.Name)
	case r.Permission != "" && !p.org:
		return fmt.Errorf("%w: route %s needs a permission and names no Organization to hold it in; such a route is Anonymous", ErrProtocolRoute, r.Name)
	case !permissionsClean(r):
		return fmt.Errorf("%w: route %s names a permission that is not a lower-case code, or twice", ErrProtocolRoute, r.Name)
	}
	return nil
}

func compileRoutes(routes []ProtocolRoute) ([]protocolRoute, error) {
	names := map[string]bool{}
	out := make([]protocolRoute, 0, len(routes))
	for _, r := range routes {
		p, err := parsePattern(r.Pattern)
		if err != nil {
			return nil, err
		}
		if err = routeProblem(r, p, names); err != nil {
			return nil, err
		}
		r.Methods = withHead(r.Methods)
		if err = ambiguous(out, p, r); err != nil {
			return nil, err
		}
		names[r.Name] = true
		out = append(out, protocolRoute{ProtocolRoute: r, pattern: p})
	}
	return out, nil
}

// withHead is a route's methods with HEAD wherever GET is: a HEAD asks what a GET would answer, so the route that answers one answers
// the other, and no other route of those addresses can take it.
func withHead(methods []string) []string {
	if !slices.Contains(methods, http.MethodGet) || slices.Contains(methods, http.MethodHead) {
		return methods
	}
	return append(slices.Clone(methods), http.MethodHead)
}

// permissionsClean says the permissions of a route are codes, each once: the route's own (when it has one) and the further ones.
func permissionsClean(r ProtocolRoute) bool {
	seen := map[string]bool{}
	if r.Permission != "" {
		seen[r.Permission] = true
		if !protocolName(r.Permission) {
			return false
		}
	}
	for _, name := range r.Permissions {
		if !protocolName(name) || seen[name] {
			return false
		}
		seen[name] = true
	}
	return true
}

// lists says the route names the permission: it is the route's own or one of its further ones.
func (r *protocolRoute) lists(permission string) bool {
	return permission != "" && (permission == r.Permission || slices.Contains(r.Permissions, permission))
}

func protocolName(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

// ProtocolLimits bound what a request may be before the module sees it. Zero is the default.
type ProtocolLimits struct {
	// MaxURL is the longest address, in bytes (4096).
	MaxURL int
	// MaxHeaderValues is how many header values a request may carry (100), MaxHeaderBytes how many bytes they take together (16 KiB).
	MaxHeaderValues, MaxHeaderBytes int
	// MaxAuthorization is the longest Authorization header (8 KiB).
	MaxAuthorization int
	// IdleTimeout is how long a body or a response may go without a byte moving (30 s): each byte given or taken renews the connection's
	// deadlines.
	IdleTimeout time.Duration
	// MaxInFlight is how many requests the door serves at once (512), MaxInFlightPerCredential how many one credential has at once (16;
	// a request with none counts under its address) and MaxInFlightPerOrganization how many one Organization has (128). A request past a cap
	// is answered busy at once, with Retry-After, and is never queued.
	MaxInFlight, MaxInFlightPerCredential, MaxInFlightPerOrganization int
	// MaxInFlightAnonymous is how many requests with no credential the door serves at once, all addresses together (a quarter of
	// MaxInFlight), so anonymous traffic never holds the slots of callers who authenticated.
	MaxInFlightAnonymous int
	// MaxDuration is the longest a request may go on (10 min), a route's own MaxDuration set otherwise.
	MaxDuration time.Duration
	// MinRate is the least bytes a second a body or an answer must move at (1 KiB), once RateGrace (10 s) of the time spent inside the
	// connection's reads or writes is over; a transfer below it is cut. A rate is of the time inside the calls, so a handler that is slow on
	// its own work is not blamed for it, and a client that sends a byte in every idle time is.
	MinRate   int64
	RateGrace time.Duration
	// UnitTimeout bounds one unit of work and one question to the Authorizer (5 s).
	UnitTimeout time.Duration
}

func (l ProtocolLimits) withDefaults() ProtocolLimits {
	l.MaxURL = defaultInt(l.MaxURL, 4096)
	l.MaxHeaderValues = defaultInt(l.MaxHeaderValues, 100)
	l.MaxHeaderBytes = defaultInt(l.MaxHeaderBytes, 16<<10)
	l.MaxAuthorization = defaultInt(l.MaxAuthorization, 8<<10)
	if l.IdleTimeout <= 0 {
		l.IdleTimeout = 30 * time.Second
	}
	l.MaxInFlight = defaultInt(l.MaxInFlight, 512)
	l.MaxInFlightPerCredential = defaultInt(l.MaxInFlightPerCredential, 16)
	l.MaxInFlightPerOrganization = defaultInt(l.MaxInFlightPerOrganization, 128)
	l.MaxInFlightAnonymous = defaultInt(l.MaxInFlightAnonymous, max(l.MaxInFlight/4, 1))
	if l.MaxDuration <= 0 {
		l.MaxDuration = 10 * time.Minute
	}
	if l.MinRate <= 0 {
		l.MinRate = 1 << 10
	}
	if l.RateGrace <= 0 {
		l.RateGrace = 10 * time.Second
	}
	if l.UnitTimeout <= 0 {
		l.UnitTimeout = transportUnitTimeout
	}
	return l
}

func defaultInt(v, d int) int {
	if v <= 0 {
		return d
	}
	return v
}

// ProtocolConfig wires a module's declaration to the kernel's parts.
type ProtocolConfig struct {
	Module string
	ProtocolDecl
	Organizations Organizations
	// Authenticator reads the Authorization header, and only it: never a cookie, a query or the body.
	Authenticator TransportAuthenticator
	Authorizer    Authorizer
	// Limiter counts the address of a request with no accepted credential, the refused credentials of an address and each API token. Nil
	// limits nothing.
	Limiter RateLimiter
	// Metrics is told of each request after it is answered. Nil counts nothing; the request is logged all the same.
	Metrics        ProtocolMetrics
	TrustedProxies forwarded.Network
	Recorder       entry.Recorder
	Logger         *slog.Logger
	Units          *work.Checker
	Clock          clock.Clock
	Limits         ProtocolLimits
	// Reserved says no Organization can hold a word: the prefix must be one.
	Reserved func(word string) bool
}

// ProtocolMount is a door at its prefix: the API server serves it ahead of everything but its own /v1.
type ProtocolMount struct {
	Prefix  string
	Handler http.Handler
}

type protocolDoor struct {
	cfg    ProtocolConfig
	routes []protocolRoute
	limits ProtocolLimits
	slots  *slots
}

// NewProtocol makes the door of a module's protocol. It refuses a declaration that cannot serve, a prefix an Organization may hold,
// and a configuration that lacks what the door needs.
func NewProtocol(cfg ProtocolConfig) (http.Handler, error) {
	if err := CheckProtocol(cfg.ProtocolDecl); err != nil {
		return nil, err
	}
	if cfg.Reserved == nil || !cfg.Reserved(strings.TrimPrefix(cfg.Prefix, "/")) {
		return nil, fmt.Errorf("%w: %q begins with a word an Organization may take", ErrProtocolRoute, cfg.Prefix)
	}
	if cfg.Module == "" || cfg.Organizations == nil || cfg.Recorder == nil || cfg.Units == nil || cfg.Clock == nil {
		return nil, errors.New("api: a protocol door needs its module, Organizations, recorder, units and clock")
	}
	routes, err := compileRoutes(cfg.Routes)
	if err != nil {
		return nil, err
	}
	if cfg.Authorizer == nil {
		cfg.Authorizer = DenyAll()
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	limits := cfg.Limits.withDefaults()
	// A cluster pulls with one credential, many layers at once: a door that moves content lets one credential have most of what
	// its Organization may, and leaves the rest to the others.
	if cfg.Transfers && cfg.Limits.MaxInFlightPerCredential <= 0 {
		limits.MaxInFlightPerCredential = max(limits.MaxInFlightPerOrganization-limits.MaxInFlightPerOrganization/8, 1)
	}
	return &protocolDoor{cfg: cfg, routes: routes, limits: limits, slots: newSlots(limits.MaxInFlight, limits.MaxInFlightPerCredential, limits.MaxInFlightPerOrganization, limits.MaxInFlightAnonymous)}, nil
}

// request is what the door has found out about a request so far.
type request struct {
	id     string
	route  *protocolRoute
	params map[string]string
	anon   bool
	allow  []string // the methods the address answers, when the request's is none of them
}

func (d *protocolDoor) refuse(w http.ResponseWriter, r *http.Request, rq request, kind ProtocolRefusalKind, retry time.Duration, allow []string) {
	if r.ContentLength != 0 {
		w.Header().Set("Connection", "close")
	}
	route := ""
	if rq.route != nil {
		route = rq.route.Name
	}
	d.cfg.Refuse(w, withoutCredential(r), ProtocolRefusal{Kind: kind, Status: kind.status(), Anonymous: rq.anon, Route: route, RequestID: rq.id, RetryAfter: retry, Allow: allow})
}

// withoutCredential is the request as a module may see it: a copy with no credential in its header, whatever the door is about to say
// of it. The module is told who asks, never given what proves it.
func withoutCredential(r *http.Request) *http.Request {
	c := r.Clone(r.Context())
	c.Header.Del("Authorization")
	c.Header.Del("Cookie")
	return c
}

// ServeHTTP serves one request: it checks what it can check before any credential is read, then who asks, then which Organization, and
// only then gives the request to the module.
func (d *protocolDoor) ServeHTTP(raw http.ResponseWriter, r *http.Request) {
	began := d.cfg.Clock.Now()
	w := &observed{ResponseWriter: raw}
	var rq request
	defer func() { d.observe(r, rq, w, began) }()
	rq = request{id: uuid.NewString(), anon: len(r.Header.Values("Authorization")) == 0}
	w.Header().Set("X-Request-Id", rq.id)
	if !d.admit(w, r, &rq) {
		return
	}
	who, ok := d.identify(w, r, &rq)
	if !ok {
		return
	}
	rq.anon = who.IsZero()
	switch {
	case rq.anon && !rq.route.Anonymous:
		d.refuse(w, r, rq, RefusedUnauthenticated, 0, nil)
		return
	case who.narrowed():
		// A credential that reaches only some repositories is narrowed by the Git door's rule; this door has no such rule yet, and a
		// narrowed credential must never reach a route as if it were a person's. A route that opts in to a declared narrowing is reserved
		// (see the registry's design), and none does.
		d.refuse(w, r, rq, RefusedForbidden, 0, nil)
		return
	}
	call, ok := d.resolve(w, r, &rq, who)
	if !ok {
		return
	}
	if !d.permitted(w, r, &rq, call) {
		return
	}
	if rq.allow != nil {
		d.refuse(w, r, rq, RefusedMethod, 0, rq.allow)
		return
	}
	release, full := d.slots.take(d.slotKey(r, who), call.org.Slug(), who.IsZero())
	if full != slotsFree {
		// A client that moves content waits and tries again when told it is past its own share, not when told the server is down.
		kind := RefusedUnavailable
		if d.cfg.Transfers && full == slotsShareTaken {
			kind = RefusedRateLimited
		}
		d.refuse(w, r, rq, kind, time.Second, nil)
		return
	}
	defer release()
	d.run(w, r, rq, call)
}

// slotKey is what a request is counted under as its credential: the token or the holder it names, and for a request with none the
// address it came from (after the trusted proxies are resolved, a v6 address as its /64).
func (d *protocolDoor) slotKey(r *http.Request, who Principal) string {
	switch {
	case who.TokenRef != uuid.Nil:
		return who.TokenRef.String()
	case !who.IsZero():
		return who.ID.String()
	}
	return addressOfPeer(d.cfg.TrustedProxies.Client(r))
}

// admit checks the request's shape: its address, headers, cookies, query, route and method. Nothing here reads a credential or a database.
func (d *protocolDoor) admit(w http.ResponseWriter, r *http.Request, rq *request) bool {
	path := r.URL.Path
	rest, under := strings.CutPrefix(path, d.cfg.Prefix+"/")
	if !under && path == d.cfg.Prefix {
		rest, under = "", true
	}
	if !under {
		d.refuse(w, r, *rq, RefusedNotFound, 0, nil)
		return false
	}
	switch {
	case len(r.URL.RequestURI()) > d.limits.MaxURL:
		d.refuse(w, r, *rq, RefusedURITooLong, 0, nil)
	case d.headersTooLarge(r):
		d.refuse(w, r, *rq, RefusedHeadersTooLarge, 0, nil)
	case len(r.Header.Values("Authorization")) > 1, len(r.Header.Get("Authorization")) > d.limits.MaxAuthorization:
		d.refuse(w, r, *rq, RefusedBadRequest, 0, nil)
	case len(r.Header.Values("Cookie")) != 0:
		d.refuse(w, r, *rq, RefusedForbidden, 0, nil)
	case isBasic(r.Header.Get("Authorization")) && !d.cfg.TrustedProxies.Secure(r):
		// A password in Basic form is sent in the clear over plain HTTP: it is refused whatever it holds, as the Git door refuses it. The
		// connection is secure when it is TLS itself, or when a trusted proxy that ended the TLS says so.
		d.refuse(w, r, *rq, RefusedBadRequest, 0, nil)
	case strings.ContainsAny(r.URL.EscapedPath(), "%\\") || !segmentsClean(rest):
		d.refuse(w, r, *rq, RefusedBadRequest, 0, nil)
	default:
		return d.route(w, r, rq, rest)
	}
	return false
}

// isBasic says an Authorization header is in Basic form.
func isBasic(header string) bool {
	scheme, _, _ := strings.Cut(header, " ")
	return strings.EqualFold(scheme, "Basic")
}

// protocolQueryCredential says a query carries something that looks like a credential, whatever it is called by the client: the names
// of tokens and passwords, of keys and secrets, of signatures (and every parameter of a signed address of the big clouds). A credential
// belongs in the Authorization header, where the door reads it and the logs do not; one in an address is in every proxy log. A name that
// is no credential is refused all the same when it is one of these: the refusal errs toward refusing.
func protocolQueryCredential(query url.Values) bool {
	for key := range query {
		name := strings.ToLower(key)
		switch name {
		case "token", "access_token", "private_token", "password", "api_key", "api-key", "apikey", "jwt", "auth", "key", "secret", "client_secret", "signature", "sig":
			return true
		}
		if strings.HasPrefix(name, "x-amz-") || strings.HasPrefix(name, "x-goog-") {
			return true
		}
	}
	return false
}

func (d *protocolDoor) headersTooLarge(r *http.Request) bool {
	values, size := 0, 0
	for name, vs := range r.Header {
		for _, v := range vs {
			values++
			size += len(name) + len(v)
		}
	}
	return values > d.limits.MaxHeaderValues || size > d.limits.MaxHeaderBytes
}

// route finds the route of the address and the method, and refuses a query that carries a credential.
func (d *protocolDoor) route(w http.ResponseWriter, r *http.Request, rq *request, rest string) bool {
	if query, err := url.ParseQuery(r.URL.RawQuery); err != nil || protocolQueryCredential(query) {
		d.refuse(w, r, *rq, RefusedBadRequest, 0, nil)
		return false
	}
	// A method that no route of the address answers is refused only after the caller has passed what the address's reading route asks, so
	// the refusal tells nobody more than a read would.
	var allow []string
	for i := range d.routes {
		params, ok := d.routes[i].pattern.match(rest)
		if !ok {
			continue
		}
		if slices.Contains(d.routes[i].Methods, r.Method) {
			rq.route, rq.params, rq.allow = &d.routes[i], params, nil
			return true
		}
		if rq.route == nil || slices.Contains(d.routes[i].Methods, http.MethodGet) {
			rq.route, rq.params = &d.routes[i], params
		}
		allow = append(allow, d.routes[i].Methods...)
	}
	if rq.route == nil {
		d.refuse(w, r, *rq, RefusedNotFound, 0, nil)
		return false
	}
	slices.Sort(allow)
	rq.allow = slices.Compact(allow)
	return true
}

// identify limits the address, reads the one credential and counts the request against the credential's own limit. A request with no
// credential is anonymous; one whose credential is refused is never anonymous in its place.
func (d *protocolDoor) identify(w http.ResponseWriter, r *http.Request, rq *request) (Principal, bool) {
	address := addressOfPeer(d.cfg.TrustedProxies.Client(r))
	headers := r.Header.Values("Authorization")
	if len(headers) == 0 {
		if retry, limited := d.limited(r.Context(), RateKey{Address: address}); limited {
			d.refuse(w, r, *rq, RefusedRateLimited, retry, nil)
			return Principal{}, false
		}
		return Principal{}, true
	}
	if retry, limited := d.limited(r.Context(), RateKey{Address: address, Failed: true, Peek: true}); limited {
		d.refuse(w, r, *rq, RefusedRateLimited, retry, nil)
		return Principal{}, false
	}
	// A header that is there and empty is a credential that is refused, never the absence of one.
	header := headers[0]
	scheme, _, _ := strings.Cut(header, " ")
	if header == "" || d.cfg.Authenticator == nil || (!strings.EqualFold(scheme, "Bearer") && !strings.EqualFold(scheme, "Basic")) {
		return d.credentialRefused(w, r, rq, address)
	}
	who, err := d.cfg.Authenticator.AuthenticateTransport(withAddress(r.Context(), address), header)
	switch {
	case errors.Is(err, ErrUnauthenticated):
		return d.credentialRefused(w, r, rq, address)
	case err != nil:
		d.cfg.Logger.LogAttrs(r.Context(), slog.LevelError, "the protocol door's authenticator failed", slog.String("request_id", rq.id), slog.Any("error", err))
		d.refuse(w, r, *rq, RefusedUnavailable, time.Second, nil)
		return Principal{}, false
	case who.IsZero():
		// A credential that was sent and stands for no one is a credential that is refused: it is not the absence of one.
		return d.credentialRefused(w, r, rq, address)
	case !who.valid():
		d.refuse(w, r, *rq, RefusedInternal, 0, nil)
		return Principal{}, false
	}
	if who.Via == entry.ViaToken && who.TokenRef != uuid.Nil {
		if retry, limited := d.limited(r.Context(), RateKey{Token: who.TokenRef.String(), Transfer: d.cfg.Transfers}); limited {
			d.refuse(w, r, *rq, RefusedRateLimited, retry, nil)
			return Principal{}, false
		}
	}
	return who, true
}

func (d *protocolDoor) credentialRefused(w http.ResponseWriter, r *http.Request, rq *request, address string) (Principal, bool) {
	if d.cfg.Limiter != nil {
		d.cfg.Limiter.Allow(r.Context(), RateKey{Address: address, Failed: true})
	}
	d.refuse(w, r, *rq, RefusedUnauthenticated, 0, nil)
	return Principal{}, false
}

func (d *protocolDoor) limited(ctx context.Context, key RateKey) (time.Duration, bool) {
	if d.cfg.Limiter == nil {
		return 0, false
	}
	v := d.cfg.Limiter.Allow(ctx, key)
	return v.RetryAfter, !v.Allowed
}

// resolve finds the Organization the address names, and answers a missing one, one being deleted and one the credential is bound
// away from in the same way, which is the way a repository the caller may not know is answered.
func (d *protocolDoor) resolve(w http.ResponseWriter, r *http.Request, rq *request, who Principal) (*ProtocolCall, bool) {
	call := &ProtocolCall{door: d, route: rq.route, params: rq.params, id: rq.id, who: who, bodyLimit: rq.route.MaxBody, method: r.Method, answers: map[string]bool{}}
	if rq.allow != nil {
		call.method = http.MethodGet
	}
	if rq.allow == nil && r.ContentLength > rq.route.MaxBody {
		d.refuse(w, r, *rq, RefusedTooLarge, 0, nil)
		return nil, false
	}
	if !rq.route.pattern.org {
		return call, true
	}
	slug := rq.params["org"]
	if admin.ValidateSlug(slug) != nil {
		d.refuse(w, r, *rq, RefusedNotFound, 0, nil)
		return nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), d.limits.UnitTimeout)
	defer cancel()
	org, err := d.cfg.Organizations.Organization(ctx, slug)
	switch {
	case errors.Is(err, tenancy.ErrGone), errors.Is(err, tenancy.ErrNotFound), errors.Is(err, tenancy.ErrNotHere):
		d.refuse(w, r, *rq, RefusedNotFound, 0, nil)
		return nil, false
	case err != nil:
		d.cfg.Logger.LogAttrs(r.Context(), slog.LevelError, "the protocol door could not resolve the Organization", slog.String("request_id", rq.id), slog.Any("error", err))
		d.refuse(w, r, *rq, RefusedUnavailable, time.Second, nil)
		return nil, false
	case org.State() == tenancy.Deleting || org.State() == tenancy.Deleted || who.boundElsewhere(org):
		d.refuse(w, r, *rq, RefusedNotFound, 0, nil)
		return nil, false
	}
	call.org = org
	return call, true
}

// permitted asks the Authorizer for the permission the route requires, before the handler runs, and refuses a request whose caller does
// not hold it in the way an Organization the caller may not use is refused: as not found, so no answer tells a caller who is no member
// that the Organization is there. A route with no required permission asks nothing.
func (d *protocolDoor) permitted(w http.ResponseWriter, r *http.Request, rq *request, call *ProtocolCall) bool {
	if rq.route.Permission == "" {
		return true
	}
	ok, err := call.holds(r.Context(), rq.route.Permission)
	switch {
	case err != nil:
		d.cfg.Logger.LogAttrs(r.Context(), slog.LevelError, "the protocol door's authorizer failed", slog.String("request_id", rq.id), slog.Any("error", err))
		d.refuse(w, r, *rq, RefusedUnavailable, time.Second, nil)
		return false
	case !ok:
		d.refuse(w, r, *rq, RefusedNotFound, 0, nil)
		return false
	}
	return true
}

// run gives the request to the module's handler, contains its panic and keeps its writer and body from outliving the request. The door
// returns to net/http only after it has ended the guard (see protocol_guard.go): from then on no goroutine of the handler can touch the
// connection's writer, header map or body, so a handler that does not stop when the request context ends is a goroutine that gets
// errors, and nothing else. When the request context is done (the client is gone), the door writes nothing: there is nobody to tell,
// and the handler may still be running.
func (d *protocolDoor) run(w http.ResponseWriter, r *http.Request, rq request, call *ProtocolCall) {
	g := newGuard(d, w, call, r.Method)
	// The handler's context names the caller and the request, as the API door's does for a handler: the forms of the kernel that run after a
	// unit (an upload's parts) record in that name, and a form given a context of another caller refuses.
	ctx := r.Context()
	if who := call.caller(); who != nil {
		ctx = door.As(ctx, *who)
	}
	inner := withoutCredential(r.WithContext(ctx)) // the handler is told who asks (ProtocolCall), never given the credential
	inner.Body = &guardBody{g: g, in: r.Body}
	task := spawn.Go(r.Context(), "protocol-request", func(context.Context) error {
		d.cfg.Handle(g, inner, call)
		return nil
	})
	err := task.Wait(r.Context())
	var panicked *spawn.PanicError
	isPanic := errors.As(err, &panicked)
	// A handler that panicked has stopped: its connection is whole, and is answered. Cutting it here would reset it instead.
	g.end(err != nil && !isPanic)
	d.finish(w, r, rq, g, err, panicked)
}

// finish answers what the handler left unanswered, once the request has ended. A transfer cut for its time or rate is answered as too
// slow whether or not the connection's own context ended with it (net/http ends it when a read times out); when the client is gone, the
// answer is written to nobody.
func (d *protocolDoor) finish(w http.ResponseWriter, r *http.Request, rq request, g *guard, err error, panicked *spawn.PanicError) {
	answer := func(kind ProtocolRefusalKind) {
		g.within(g.rc.SetReadDeadline, d.limits.IdleTimeout)
		g.within(g.rc.SetWriteDeadline, d.limits.IdleTimeout)
		d.refuse(w, r, rq, kind, 0, nil)
	}
	attrs := []slog.Attr{slog.String("request_id", rq.id), slog.String("route", rq.route.Name)}
	switch {
	case panicked != nil:
		d.cfg.Logger.LogAttrs(r.Context(), slog.LevelError, "protocol handler panicked", append(attrs, slog.String("stack", string(panicked.Stack)))...)
		if !g.started() {
			answer(RefusedInternal)
		}
	case g.cut():
		d.cfg.Logger.LogAttrs(r.Context(), slog.LevelInfo, "a protocol transfer was cut for its time or rate", attrs...)
		if !g.started() {
			w.Header().Set("Connection", "close")
			answer(RefusedTimeout)
		}
	case err != nil:
		// The request is over and the handler may still run: nothing is written to the connection.
		d.cfg.Logger.LogAttrs(r.Context(), slog.LevelDebug, "the protocol request ended before its handler did", attrs...)
	case g.failure() != nil && !g.started():
		// The handler tried to start an answer where none may be started, and started none: it is not an empty success.
		d.cfg.Logger.LogAttrs(r.Context(), slog.LevelError, "a protocol handler's writer was refused", append(attrs, slog.Any("error", g.failure()))...)
		answer(RefusedInternal)
	default:
		g.settle(r.ContentLength)
	}
}
