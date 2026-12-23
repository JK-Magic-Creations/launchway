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

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/internal/door"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/forwarded"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// The operations a module's raw transport decides. They are strings so a module's Kit declaration does not expose another
// kernel type on its surface.
const (
	TransportFetch   = "fetch"
	TransportReceive = "receive"
)

// TransportDecide resolves one repository name and decides one operation. authorize asks whether the authenticated caller
// holds a permission in the resolved Organization. The returned id and true allow the request. A zero id and false answer a
// repository the caller may not know; a real id and false on receive distinguish a reader who may not push. The unit is read-only.
type TransportDecide func(ctx context.Context, u *work.Unit, name, operation string, authorize func(context.Context, string) error) (uuid.UUID, int64, bool, error)

// RefUpdate is one ref a receive acknowledged: the object ids it moved from and to, and the paths the move changed. Changed holds
// them in order when ChangedKnown is set; when it is not (the ref is new or deleted, the change touched more files than the
// server reads, or reading them took too long) the paths are unknown and Changed is empty: an unknown list is not an empty one.
type RefUpdate struct {
	Old, New     string
	Changed      []string
	ChangedKnown bool
	// Held is which of the config's RecordPermissions the principal who pushed holds in the Organization; the same list for every ref
	// of a push.
	Held []string
	// Bypassed are the rules the pusher bypassed to make this update, as the judge said before Git ran; the record of the push carries them.
	Bypassed []RefBypass
	// HeldUnknown says the Authorizer failed (it did not refuse) when what the pusher holds was asked, so Held is empty because it could
	// not be read and not because the pusher holds none; a module that acts only as far as the pusher could have says so.
	HeldUnknown bool
}

// TransportRecord records the refs a receive acknowledged, keyed by full ref name with old and new object ids. It runs in a
// short write unit after streaming, in the name of the principal the transport authenticated.
type TransportRecord func(ctx context.Context, u *work.Unit, repository uuid.UUID, updates map[string]RefUpdate) error

// TransportAuthenticator is the one credential seam of a raw transport. It receives only the Authorization header, never a
// cookie or the request body. A zero Principal and nil error mean anonymous. The implementation defines the credential format;
// the transport door does not.
type TransportAuthenticator interface {
	AuthenticateTransport(ctx context.Context, authorization string) (Principal, error)
}

// TransportCall is the completed access decision given to a raw transport backend. Organization and Repository are the ids to
// use internally, never the names from the address. Record is set for an allowed receive and runs its own short write unit.
type TransportCall struct {
	Organization, Repository uuid.UUID
	Operation                string
	Tail                     string
	RepositoryVersion        int64
	// StartBy bounds the age of the authorization inputs when Git starts, including time spent committing the decide unit.
	StartBy time.Time
	Allowed bool
	// Denied says a receive's caller may read but may not push, rather than not being allowed to know the repository exists.
	Denied bool
	Caller string
	Err    error
	// Still asks whether the caller may still do what the call allowed, for a transfer that runs on: nil says yes, ErrDenied no, and any
	// other error that it could not be read. It asks the Authorizer alone, so it spends none of the caller's limit. It is nil when the
	// decision rests on no right of the caller: a repository anyone may read.
	Still  func(ctx context.Context) error
	Record func(ctx context.Context, updates map[string]RefUpdate) error
	// Judge is set for an allowed receive of a module that judges pushes: it runs its own short read-only unit in the name of the pusher,
	// before Git is started, and its answer holds for the refs it was given. An error that is not a RefusedPush means the rules could not be
	// read, and the push is refused.
	Judge func(ctx context.Context, changes []RefChange) (RefPlan, error)
	// Resolve is non-nil while admission is still lazy. A backend invokes it only after its protocol, size, rate and pending
	// checks, then uses the returned call. It runs authentication, Organization resolution and the decide unit under one deadline.
	// It is reusable: each call resolves from scratch, with a new start bound.
	Resolve func(ctx context.Context) TransportCall
}

// TransportBackend serves the raw protocol after the door has finished its decide unit. A denied call is still given to the
// backend so its protocol-aware refusal is identical for private, unknown and nonexistent repositories.
type TransportBackend interface {
	ServeTransport(w http.ResponseWriter, r *http.Request, call TransportCall)
}

// TransportConfig wires a module's raw transport declaration to the API's unit door. DecideTimeout and RecordTimeout default
// to five seconds and bound only their own phases, never the stream between them. DecideTimeout also bounds the age of a
// decision before the backend asks the Authorizer again.
type TransportConfig struct {
	Module       string
	Path         string
	Routes       []string
	ValidateName func(string) error
	PushEnabled  bool // off by default: every receive is refused for every principal until the wiring enables push
	Decide       TransportDecide
	Record       TransportRecord
	// Judge, when set, judges the refs of a receive before Git runs (see TransportJudge); a receive is judged only when it is.
	Judge         TransportJudge
	Backend       TransportBackend
	Organizations Organizations
	Authenticator TransportAuthenticator
	Authorizer    Authorizer
	// Permissions are, for each operation, the permissions Decide may ask through its authorize function, the one it asks first and
	// then those it asks when that is denied. The Authorizer is asked before the decide unit opens (the first, and the rest only
	// while the one before was denied), so a request holds one database connection at a time; a permission that is not listed for
	// the operation is denied.
	Permissions map[string][]string
	// Limiter, when set, gives every API token its own limit on this transport (RateKey with a Token): a request over it is refused
	// before any Organization is read, and spends nothing of its holder's. A transport without one is not limited by token.
	Limiter RateLimiter
	// TrustedProxies are the networks of the proxies in front of this transport: the address of a request is the one the nearest
	// of them names in X-Forwarded-For, as the API door counts it, and the address the use of a token is noted from.
	TrustedProxies forwarded.Network
	// MaxDeciding is how many requests are authenticated and decided at once; each holds a database connection, so it is kept
	// below the pool. The rest wait, within DecideTimeout. The default is 6.
	MaxDeciding   int
	Recorder      entry.Recorder
	Logger        *slog.Logger
	Units         *work.Checker
	Clock         clock.Clock
	DecideTimeout time.Duration
	RecordTimeout time.Duration
	// Prefixes are the address prefixes the door accepts, each "" (the bare form, /{org}/{name}.git) or "/word". With none, the door
	// accepts the form of the module's own path. A word that begins a prefix must be one no Organization can hold (Reserved says),
	// or the door is not made: otherwise an Organization could take the word and its repositories would be shadowed.
	Prefixes []string
	// Reserved says whether no Organization can hold a word; it is required with a prefix that is not empty.
	Reserved func(word string) bool
	// RecordPermissions are permissions the door asks the Authorizer about, for the principal who pushed and in the Organization of the
	// push, when it records the push; the record is told which the pusher holds (RefUpdate.Held). A module whose work follows a push
	// reads them to act only as far as the pusher could have acted. An Authorizer that fails (not a refusal) does not fail the record: the
	// push is recorded holding none, with HeldUnknown set.
	RecordPermissions []string
}

type transportDoor struct {
	cfg      TransportConfig
	prefixes []string // longest first
	words    []string // the first word of each prefix that is not empty
	routes   []string
	deciding chan struct{}
	accepted accepted
	watch    forwarded.Watch
}

const (
	transportUnitTimeout = 5 * time.Second
	transportDeciding    = 6
)

// NewTransport makes the raw-transport door. Authentication uses Authorization alone; a request carrying any Cookie header is
// refused rather than letting a browser session become ambient authority on a protocol with no same-origin proof.
func NewTransport(cfg TransportConfig) (http.Handler, error) {
	mount, err := transportPrefix(cfg.Path)
	if err != nil {
		return nil, err
	}
	prefixes, err := acceptedPrefixes(cfg, mount)
	if err != nil {
		return nil, err
	}
	if transportCoreMissing(cfg) {
		return nil, errors.New("api: a transport needs its module, decide, backend, Organizations, recorder, units and clock")
	}
	if err = checkTransportRoutes(cfg.Routes); err != nil {
		return nil, err
	}
	if cfg.Authorizer == nil {
		cfg.Authorizer = DenyAll()
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	if cfg.DecideTimeout <= 0 {
		cfg.DecideTimeout = transportUnitTimeout
	}
	if cfg.RecordTimeout <= 0 {
		cfg.RecordTimeout = transportUnitTimeout
	}
	if cfg.MaxDeciding <= 0 {
		cfg.MaxDeciding = transportDeciding
	}
	words := make([]string, 0, len(prefixes))
	for _, p := range prefixes {
		if p != "" {
			words = append(words, strings.TrimPrefix(p, "/"))
		}
	}
	return &transportDoor{cfg: cfg, prefixes: prefixes, words: words, routes: slices.Clone(cfg.Routes), deciding: make(chan struct{}, cfg.MaxDeciding)}, nil
}

// transportPrefix reads the path a module mounts its transport at: /{org}/{name}, the bare form, or /<prefix>/{org}/{name}. The
// bare form has an empty prefix, so the door is the only handler of the host it is served on and every path is read as an
// Organization and a repository or refused.
func transportPrefix(path string) (string, error) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 2 && parts[0] == "{org}" && parts[1] == "{name}" {
		return "", nil
	}
	if len(parts) != 3 || parts[0] == "" || parts[1] != "{org}" || parts[2] != "{name}" {
		return "", fmt.Errorf("api: a transport path must be /{org}/{name} or /<prefix>/{org}/{name}, not %q", path)
	}
	return "/" + parts[0], nil
}

// ErrTransportPrefix is wrapped by the refusal of a door whose prefixes are not accepted: not one word, listed twice, or beginning
// with a word an Organization may hold.
var ErrTransportPrefix = errors.New("api: the transport prefixes are not accepted")

// acceptedPrefixes are the prefixes the door answers at, longest first: the configured ones, or the module's own. A prefix is
// "" or one word, and a word is accepted only when no Organization can hold it, so the first word of an address is never both an
// Organization and a prefix.
func acceptedPrefixes(cfg TransportConfig, mount string) ([]string, error) {
	list := slices.Clone(cfg.Prefixes)
	if len(list) == 0 {
		list = []string{mount}
	}
	seen := map[string]bool{}
	for _, p := range list {
		if seen[p] {
			return nil, fmt.Errorf("%w: %q is listed twice", ErrTransportPrefix, p)
		}
		seen[p] = true
		if p == "" {
			continue
		}
		word := strings.TrimPrefix(p, "/")
		if !strings.HasPrefix(p, "/") || word == "" || strings.Contains(word, "/") || word != strings.ToLower(word) {
			return nil, fmt.Errorf("%w: a prefix is empty or one lower-case word after a slash, not %q", ErrTransportPrefix, p)
		}
		if cfg.Reserved == nil || !cfg.Reserved(word) {
			return nil, fmt.Errorf("%w: %q begins with %q, which an Organization may take: only a word no Organization can hold may begin an address", ErrTransportPrefix, p, word)
		}
	}
	slices.SortStableFunc(list, func(a, b string) int { return len(b) - len(a) })
	return list, nil
}

func transportCoreMissing(cfg TransportConfig) bool {
	return cfg.Module == "" || cfg.ValidateName == nil || cfg.Decide == nil || cfg.Backend == nil || cfg.Organizations == nil || cfg.Recorder == nil || cfg.Units == nil || cfg.Clock == nil
}

func checkTransportRoutes(routes []string) error {
	if len(routes) == 0 {
		return errors.New("api: a transport needs its routes")
	}
	for _, route := range routes {
		if route == "" || strings.Trim(route, "/") != route || strings.Contains(route, "//") {
			return fmt.Errorf("api: transport route %q is not a clean relative path", route)
		}
	}
	return nil
}

// transportAddress is the name-based part of a raw request.
type transportAddress struct {
	org, name, tail, operation string
}

func (d *transportDoor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if say := d.watch.Warning(d.cfg.TrustedProxies, r, d.cfg.Clock.Now()); say != "" {
		d.cfg.Logger.LogAttrs(r.Context(), slog.LevelWarn, say)
	}
	a, ok := d.address(w, r)
	if !ok {
		return
	}
	if len(r.Header.Values("Authorization")) > 1 {
		d.refuse(w, "Send one Authorization header.", http.StatusBadRequest)
		return
	}
	if len(r.Header.Values("Cookie")) != 0 {
		d.refuse(w, "Cookies are not accepted on this transport. Use an Authorization header without a session cookie.", http.StatusForbidden)
		return
	}
	call := TransportCall{Operation: a.operation, Tail: a.tail, Organization: uuid.NameSpaceOID, Repository: uuid.NameSpaceOID}
	// Nothing that needs a credential or a database runs here. The role invokes Resolve only after its protocol, size, rate and
	// pending checks, with its shutdown-aware request context. Resolve is reusable: each call runs authentication, Organization
	// resolution and the decide unit from scratch.
	call.Resolve = func(ctx context.Context) TransportCall { return d.resolve(ctx, r, a, call) }
	d.cfg.Backend.ServeTransport(w, r, call)
}

// resolve is the one bounded access-decision phase. Its context covers authentication, the Organization resolver and the unit;
// it ends before any repository data streams.
func (d *transportDoor) resolve(ctx context.Context, r *http.Request, a transportAddress, call TransportCall) TransportCall {
	ctx, cancel := context.WithTimeout(ctx, d.cfg.DecideTimeout)
	defer cancel()
	call.Resolve = nil
	// Sample before the first authorization input is read. A slow commit or after-commit hook must not extend the decision.
	call.StartBy = d.cfg.Clock.Now().Add(d.cfg.DecideTimeout)
	select {
	case d.deciding <- struct{}{}:
		defer func() { <-d.deciding }()
	case <-ctx.Done():
		call.Err = RateLimited{RetryAfter: time.Second}
		return call
	}
	who, err := d.authenticate(ctx, r)
	if !who.IsZero() {
		call.Caller = who.ID.String()
	}
	if err != nil {
		call.Err = err
		return call
	}
	return d.resolveFor(ctx, who, nil, r.Method, a, call)
}

// resolveFor is the access decision of a caller whose credential has been checked: the one function every way in ends in (a token
// over HTTPS, a key over SSH), so that none of them can decide differently from another. A way in that proves its credential before
// any address is known passes an identity, which says who the caller is in the Organization the address names.
func (d *transportDoor) resolveFor(ctx context.Context, who Principal, identity TransportIdentity, method string, a transportAddress, call TransportCall) TransportCall {
	// A receive is refused for every principal, including one holding git.push, until the wiring enables push; over SSH as over HTTPS.
	// The refusal is the missing-repository answer, so a disabled receive does not say that the repository exists.
	if a.operation == TransportReceive && !d.cfg.PushEnabled {
		return call
	}
	org, err := d.cfg.Organizations.Organization(ctx, a.org)
	if errors.Is(err, tenancy.ErrGone) || errors.Is(err, tenancy.ErrNotFound) || errors.Is(err, tenancy.ErrNotHere) {
		return call
	}
	if err != nil {
		call.Err = err
		return call
	}
	call.Organization = org.ID()
	if identity != nil {
		if who, err = identity(ctx, org.ID()); err != nil {
			call.Err = err
			return call
		}
		if !who.IsZero() {
			call.Caller = who.ID.String()
		}
	}
	if org.State() == tenancy.Deleting || org.State() == tenancy.Deleted || a.operation == TransportReceive && org.State() != tenancy.Active || who.boundElsewhere(org) {
		return call
	}
	d.decide(ctx, method, &call, org, a, who)
	return call
}

// tokenLimit is RateLimited when the caller's token has used its limit on this transport, and nil for any other caller or a
// transport with no limiter.
func (d *transportDoor) tokenLimit(ctx context.Context, who Principal) error {
	if d.cfg.Limiter == nil || who.Via != entry.ViaToken || who.TokenRef == uuid.Nil {
		return nil
	}
	if verdict := d.cfg.Limiter.Allow(ctx, RateKey{Token: who.TokenRef.String()}); !verdict.Allowed {
		return RateLimited{RetryAfter: verdict.RetryAfter}
	}
	return nil
}

// refuse answers before the role owns the request. Closing HTTP/1 and expiring its read deadline keep an unread or slow body
// from holding the connection in net/http's final drain.
func (d *transportDoor) refuse(w http.ResponseWriter, message string, status int) {
	w.Header().Set("Connection", "close")
	if err := http.NewResponseController(w).SetReadDeadline(d.cfg.Clock.Now()); err != nil {
		d.cfg.Logger.Debug("could not end the transport's final body-drain read", "error", err)
	}
	http.Error(w, message, status)
}

// address checks the canonical name-based spelling and the declared route before any Organization or repository lookup. The
// backend checks the protocol headers again after the ids have replaced the names.
func (d *transportDoor) address(w http.ResponseWriter, r *http.Request) (transportAddress, bool) {
	if raw := r.URL.EscapedPath(); strings.ContainsAny(raw, "%\\") || strings.Contains(r.URL.Path, "\\") {
		d.refuse(w, "The transport address is not canonical; no character needs escaping.", http.StatusBadRequest)
		return transportAddress{}, false
	}
	a, ok := d.namedAddress(r.URL.Path)
	if !ok {
		status := http.StatusNotFound
		message := "Not found."
		if d.underPrefix(r.URL.Path) && r.Method == http.MethodGet {
			status, message = http.StatusForbidden, "This transport speaks the smart protocol only."
		}
		d.refuse(w, message, status)
		return transportAddress{}, false
	}
	if err := admin.ValidateSlug(a.org); err != nil {
		d.refuse(w, "The Organization slug is not in its canonical lowercase form.", http.StatusBadRequest)
		return transportAddress{}, false
	}
	if err := d.cfg.ValidateName(a.name); err != nil {
		d.refuse(w, "The repository name is not in the form the module serves.", http.StatusBadRequest)
		return transportAddress{}, false
	}
	status, message := checkTransportAddress(&a, r.Method, r.URL.RawQuery)
	if status != 0 {
		d.refuse(w, message, status)
		return transportAddress{}, false
	}
	return a, true
}

// underPrefix says a path has the shape of a transport address, whose route is wrong: below a prefix, or for the bare form with
// an Organization and a name ending in .git, so that "/", "/x" and a path of no accepted prefix are plain not-found answers.
func (d *transportDoor) underPrefix(path string) bool {
	for _, p := range d.prefixes {
		if p != "" {
			if strings.HasPrefix(path, p+"/") {
				return true
			}
			continue
		}
		parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
		if len(parts) >= 3 && parts[0] != "" && strings.HasSuffix(parts[1], ".git") && parts[1] != ".git" {
			return true
		}
	}
	return false
}

// namedAddress reads the Organization, the repository and the route from a path, by the longest prefix that fits. The bare form
// never reads the word of another prefix as an Organization, so /git/acme/info/refs is not the repository acme of an Organization
// named git whatever the Organizations are.
func (d *transportDoor) namedAddress(path string) (transportAddress, bool) {
	for _, p := range d.prefixes {
		rest, ok := strings.CutPrefix(path, p+"/")
		parts := strings.SplitN(rest, "/", 3)
		if !ok || len(parts) != 3 || parts[0] == "" || parts[1] == "" || !slices.Contains(d.routes, parts[2]) {
			continue
		}
		if p == "" && slices.Contains(d.words, parts[0]) {
			continue
		}
		a := transportAddress{org: parts[0], name: strings.TrimSuffix(parts[1], ".git"), tail: parts[2], operation: TransportFetch}
		if a.name != "" {
			return a, true
		}
	}
	return transportAddress{}, false
}

// checkTransportAddress preserves the role's early protocol answers: a bad method or ref service is judged before repository lookup.
func checkTransportAddress(a *transportAddress, method, rawQuery string) (int, string) {
	query, err := url.ParseQuery(rawQuery)
	if err != nil || len(query["service"]) > 1 || transportCredential(query) {
		return http.StatusBadRequest, "The transport address or query is not accepted; send credentials only in the Authorization header."
	}
	if a.tail == "info/refs" {
		if method != http.MethodGet {
			return http.StatusMethodNotAllowed, "This transport route answers only its declared method."
		}
		service := query.Get("service")
		if service != "git-upload-pack" && service != "git-receive-pack" {
			return http.StatusForbidden, "This transport speaks the smart protocol only."
		}
		if service == "git-receive-pack" {
			a.operation = TransportReceive
		}
		return 0, ""
	}
	if method != http.MethodPost {
		return http.StatusMethodNotAllowed, "This transport route answers only its declared method."
	}
	if a.tail == "git-receive-pack" {
		a.operation = TransportReceive
	}
	return 0, ""
}

func transportCredential(query url.Values) bool {
	for key := range query {
		switch strings.ToLower(key) {
		case "token", "access_token", "private_token", "password", "api_key":
			return true
		}
	}
	return false
}

// refusedKeys are the counts of the refused credentials of an address: the one credential's, and all of them together.
func refusedKeys(address, fingerprint string) (pair, whole RateKey) {
	return RateKey{Address: address, Failed: true, Credential: fingerprint}, RateKey{Address: address, Failed: true}
}

// tooManyRefused is RateLimited when the address has had too many credentials refused: this one, or, for one not lately
// accepted, any.
func (d *transportDoor) tooManyRefused(ctx context.Context, address, fingerprint string) error {
	pair, whole := refusedKeys(address, fingerprint)
	peeks := []RateKey{pair}
	if !d.accepted.has(fingerprint) {
		peeks = append(peeks, whole)
	}
	for _, k := range peeks {
		k.Peek = true
		if verdict := d.cfg.Limiter.Allow(ctx, k); !verdict.Allowed {
			return RateLimited{RetryAfter: verdict.RetryAfter}
		}
	}
	return nil
}

func (d *transportDoor) authenticate(ctx context.Context, r *http.Request) (Principal, error) {
	if d.cfg.Authenticator == nil {
		return Principal{}, nil
	}
	address, header := addressOfPeer(d.cfg.TrustedProxies.Client(r)), r.Header.Get("Authorization")
	fingerprint, sent := credentialFingerprint(r, nil)
	counted := sent && d.cfg.Limiter != nil
	if counted {
		if err := d.tooManyRefused(ctx, address, fingerprint); err != nil {
			return Principal{}, err
		}
	}
	who, err := d.cfg.Authenticator.AuthenticateTransport(withAddress(ctx, address), header)
	if errors.Is(err, ErrUnauthenticated) {
		// A refused credential is from nobody, who may still read what is public; it is counted against its address.
		if counted {
			pair, whole := refusedKeys(address, fingerprint)
			d.cfg.Limiter.Allow(ctx, pair)
			d.cfg.Limiter.Allow(ctx, whole)
		}
		return Principal{}, nil
	}
	if err != nil {
		return Principal{}, err
	}
	if !who.IsZero() && !who.valid() {
		return Principal{}, errors.New("api: the transport authenticator returned an invalid principal")
	}
	if sent && !who.IsZero() {
		d.accepted.add(fingerprint, d.cfg.Clock.Now())
	}
	return who, d.tokenLimit(ctx, who)
}

// decide runs the whole module decision in a read-only unit and returns only after that unit and its transaction have ended.
// The stream therefore holds no database transaction or unit.
func (d *transportDoor) decide(request context.Context, method string, call *TransportCall, org tenancy.Organization, a transportAddress, who Principal) {
	caller := transportCaller(who, a.operation, method)
	held := d.askAuthorizer(request, method, org, who, a.operation)
	err := door.Org(request, d.cfg.Organizations.Scope(org), true, d.cfg.Recorder, door.Unit{Module: d.cfg.Module, Checker: d.cfg.Units, Clock: d.cfg.Clock}, caller,
		func(ctx context.Context, _ tenancy.Tx, u *work.Unit) (bool, error) {
			authorize := func(_ context.Context, permission string) error {
				// Public fetch is the only anonymous operation. This does not depend on an Authorizer rejecting the zero principal.
				if who.IsZero() {
					return ErrDenied
				}
				err, listed := held[permission]
				if !listed {
					return ErrDenied
				}
				return err
			}
			repository, version, allowed, err := d.cfg.Decide(ctx, u, a.name, a.operation, authorize)
			repository, version, allowed = who.limitRepository(repository, version, allowed)
			if err == nil && allowed && repository == uuid.Nil {
				err = errors.New("api: the transport decide allowed the zero repository id")
			}
			if err == nil {
				call.Allowed = allowed
				call.RepositoryVersion = version
				call.Denied = a.operation == TransportReceive && !allowed && repository != uuid.Nil
				if repository != uuid.Nil {
					call.Repository = repository
				}
			}
			return false, err
		})
	if err != nil {
		call.Allowed = false
		call.Err = err
		return
	}
	if call.Allowed {
		call.Still = d.stillFunc(method, org, who, held)
	}
	if call.Allowed && a.operation == TransportReceive && !who.IsZero() {
		d.attachReceive(call, org, *caller, who, method)
	}
}

// stillFunc asks again for the permission the caller was found to hold, and is nil for a caller who held none.
func (d *transportDoor) stillFunc(method string, org tenancy.Organization, who Principal, held map[string]error) func(context.Context) error {
	for permission, err := range held {
		if err != nil {
			continue
		}
		return func(ctx context.Context) error {
			return d.cfg.Authorizer.Authorize(ctx, AuthzRequest{Principal: who, OperationID: "gitTransport", Method: method, Permission: permission, Safety: transportSafety(method), Organization: org})
		}
	}
	return nil
}

// attachReceive gives an allowed receive its judge and its record, which share what the judge said of the push.
func (d *transportDoor) attachReceive(call *TransportCall, org tenancy.Organization, caller door.Caller, who Principal, method string) {
	judged := &judgement{}
	if d.cfg.Judge != nil {
		call.Judge = d.judgeFunc(org, call.Repository, caller, judged)
		if call.Still != nil {
			call.Still = stillTakes(call.Still, judged, call.Judge)
		}
	}
	if d.cfg.Record != nil {
		call.Record = d.recordFunc(org, call.Repository, caller, who, method, judged)
	}
}

// recordFunc closes over values, never the decide unit. The role calls it under its server-life context after the request may
// have ended; this function adds its own short deadline and synchronously commits before returning.
func (d *transportDoor) recordFunc(org tenancy.Organization, repository uuid.UUID, caller door.Caller, who Principal, method string, judged *judgement) func(context.Context, map[string]RefUpdate) error {
	return func(ctx context.Context, updates map[string]RefUpdate) error {
		ctx, cancel := context.WithTimeout(ctx, d.cfg.RecordTimeout)
		defer cancel()
		// An Authorizer that fails (and does not refuse) does not lose the record of a push that is already on disk: it is recorded holding
		// nothing, marked as not read, so that nothing acts for the pusher.
		held, err := d.held(ctx, org, who, method)
		for ref, u := range updates {
			u.Held, u.HeldUnknown = held, err != nil
			u.Bypassed = judged.bypassedOf(ref)
			updates[ref] = u
		}
		return door.Org(ctx, d.cfg.Organizations.Scope(org), false, d.cfg.Recorder, door.Unit{Module: d.cfg.Module, Checker: d.cfg.Units, Clock: d.cfg.Clock}, &caller,
			func(ctx context.Context, _ tenancy.Tx, u *work.Unit) (bool, error) {
				return false, d.cfg.Record(ctx, u, repository, updates)
			})
	}
}

// held says which of the RecordPermissions the principal holds in the Organization. A principal that is nobody holds none.
func (d *transportDoor) held(ctx context.Context, org tenancy.Organization, who Principal, method string) ([]string, error) {
	out := []string{}
	for _, permission := range d.cfg.RecordPermissions {
		if who.IsZero() {
			break
		}
		err := d.cfg.Authorizer.Authorize(ctx, AuthzRequest{Principal: who, OperationID: "gitTransport", Method: method, Permission: permission, Safety: contract.SafetyChange, Organization: org})
		switch {
		case err == nil:
			out = append(out, permission)
		case !errors.Is(err, ErrDenied):
			return []string{}, err
		}
	}
	return out, nil
}

func transportCaller(who Principal, operation, method string) *door.Caller {
	if who.IsZero() {
		return nil
	}
	return &door.Caller{Actor: who.actor(), Call: entry.Call{Operation: "gitTransport/" + operation, Method: method, Request: uuid.NewString()}}
}

// transportSafety is the safety of a call of the Git transport, which has no operation of the contract: a fetch reads, a push changes.
func transportSafety(method string) string {
	if method == http.MethodGet || method == http.MethodHead {
		return contract.SafetyRead
	}
	return contract.SafetyChange
}

// askAuthorizer asks the Authorizer, before the decide unit opens, whether the caller holds each permission the module may ask. The
// one that reads a grant and a role opens a transaction of its own, which must not be opened inside the unit's: a request would
// then hold two connections, and as many requests as the pool has connections would wait on each other. Asked first, a request
// holds one at a time. An anonymous caller is asked nothing.
func (d *transportDoor) askAuthorizer(request context.Context, method string, org tenancy.Organization, who Principal, operation string) map[string]error {
	if who.IsZero() {
		return nil
	}
	held := make(map[string]error, 2)
	for _, permission := range d.cfg.Permissions[operation] {
		err := d.cfg.Authorizer.Authorize(request, AuthzRequest{Principal: who, OperationID: "gitTransport", Method: method, Permission: permission, Safety: transportSafety(method), Organization: org})
		held[permission] = err
		if err == nil {
			break
		}
	}
	return held
}
