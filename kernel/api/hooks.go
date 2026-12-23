package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// Principal is who a request was made by, as the identity part verified it. ID is the uuid the identity part gives the caller,
// never a name or an address: the ledger, the idempotency keys and the rate limiter use it to tell callers apart. Kind and Via
// say what sort of caller it is and how it came in, in the words of the ledger (entry.ActorKind and the entry.Via constants);
// OnBehalfOf and TokenRef are what the ledger keeps of an agent's person and of the credential used, when there are such.
type Principal struct {
	ID   uuid.UUID
	Kind entry.ActorKind
	Via  string
	// OnBehalfOf is the person an agent or a service acted for; TokenRef the id of the credential, never its value.
	OnBehalfOf, TokenRef uuid.UUID
	// Organization is the id of the one Organization the credential is bound to (an Organization's token, say); empty when it is
	// bound to none. The server refuses a request for another Organization with the answer for an Organization that does not
	// exist, whatever the Authorizer would say, unless the caller is an operator.
	Organization string
	// AuthTime is when the caller last proved who they are (a sign-in or a step-up), on the server's clock; the zero time when the
	// credential carries no such proof. An operation the contract marks with x-launchway-step-up is refused
	// unless it is recent enough.
	AuthTime time.Time
	// Provider is the connection of the identity provider whose word that proof was, and the zero id when it was a passkey. What such a
	// caller makes must not outlive the connection: an operation that makes a credential refuses it or ties the credential to it.
	Provider uuid.UUID
	// Repositories are, for a deploy key, the repositories it names: a transport of Git answers every other repository as a missing
	// one. It is read for every command and is meaningful only for the kinds ActorDeployKey and ActorItem, whose set may be empty (but
	// never nil).
	Repositories *RepositoryScope
	// NeedsDelegation says the token was read on a route that takes none of its own: it is served only under a delegation.
	NeedsDelegation bool
}

// ProvedByPasskey says that the last proof of the caller was no identity provider's word.
func (p Principal) ProvedByPasskey() bool { return p.Provider == uuid.Nil }

// RepositoryScope is the set of repositories a credential is limited to, by id: a rename of a repository changes no id.
type RepositoryScope struct{ IDs []uuid.UUID }

// Contains says whether the repository is in the set. A nil set holds none.
func (r *RepositoryScope) Contains(id uuid.UUID) bool {
	return r != nil && slices.Contains(r.IDs, id)
}

// Operator says the caller is an operator of the installation: the one marker of one, its kind. Only an operator may act in
// every Organization its policy lets it, and only it lifts the binding to one Organization above.
func (p Principal) Operator() bool { return p.Kind == entry.ActorOperator }

// actor is the principal as the ledger names it.
func (p Principal) actor() entry.Actor {
	return entry.Actor{Kind: p.Kind, Ref: p.ID, OnBehalfOf: p.OnBehalfOf, Via: p.Via, TokenRef: p.TokenRef}
}

// valid says whether the ledger can name the principal: an id, a kind of actor that is not the system, and a known way in. An
// authenticator that returns anything else is at fault, and the request is not served.
func (p Principal) valid() bool {
	return p.ID != uuid.Nil && p.Kind != entry.ActorSystem && slices.Contains(entry.Actors(), p.Kind) && slices.Contains(entry.Vias(), p.Via)
}

// boundElsewhere says whether the credential is bound to an Organization other than org and is not an operator's.
func (p Principal) boundElsewhere(org tenancy.Organization) bool {
	return p.Organization != "" && !p.Operator() && p.Organization != org.ID().String()
}

// IsZero says whether there is no principal.
func (p Principal) IsZero() bool { return p.ID == uuid.Nil }

// Authenticator turns the credentials of a request into a Principal. It returns ErrUnauthenticated (or wraps it) when there
// is none or it is not accepted; any other error is a failure of the authenticator and is answered as unavailable. It must
// not read the body. The real authenticators come with the identity part.
type Authenticator interface {
	Authenticate(ctx context.Context, r *http.Request) (Principal, error)
}

// StationStreamRechecker is what an Authenticator may add for the streams a Station holds open: the check of a Station's
// credential again, once the stream was accepted, every recheck-ms. A Station's request is signed for one use, and the Authenticator
// remembers that it saw it (a request signed twice is refused), so asking Authenticate again with the request that opened the
// stream would refuse a Station that has done nothing wrong. This is the one path that asks again, and only the recheck of an open
// stream of a route that accepts a Station's credential takes it, never the accept of a request: it is given the principal that
// was accepted, and says whether the credential still holds for that same caller (not revoked, not moved to another key), without
// accepting the request a second time. It returns ErrUnauthenticated (or wraps it) when it does not; any other error is a failure
// to ask, as for Authenticate. An Authenticator without it is asked with Authenticate, which refuses the Station's second look
// at its own request: the stream then ends at its first recheck, and the Station asks again.
type StationStreamRechecker interface {
	RecheckStationStream(ctx context.Context, r *http.Request, who Principal) error
}

// CredentialRechecker is what an Authenticator may add for requests whose body takes its time: once the body is there, the server asks
// whether the credential the caller was accepted with still holds, before it asks the Authorizer again. It returns ErrUnauthenticated (or
// wraps it) when the credential ended meanwhile (a session that was signed out of or ended from another device, say); any other error is
// a failure to ask, as for Authenticate. What holds the credential in the transaction of a change is the CallerHolder's.
type CredentialRechecker interface {
	RecheckCredential(ctx context.Context, who Principal) error
}

// StationBodyChecker is what an Authenticator may add to bind a Station's credential to the body of its request and to admit it: the
// Authenticator must not read the body, so the server gives it the body once it has been read, for every request of a route that
// accepts a Station's credential (a stream has none, and is given nil, after the server has established that it has none), after
// the request was authenticated and before the body is checked against the contract and any handler runs. The order is the
// credential's signature, then its binding to the request (method, path, query, body, key), then its admission: the checker spends
// the credential's single use only here, so a request that is not the one signed spends nothing. It returns ErrUnauthenticated (or
// wraps it) when the credential was not made for exactly these bytes or was admitted before. An Authenticator without it binds and
// admits nothing beyond Authenticate.
type StationBodyChecker interface {
	CheckStationBody(ctx context.Context, r *http.Request, who Principal, body []byte) error
}

// RequestSigner is what an Authenticator may add for a credential that is made afresh for each request (a Station's signature): who a
// request says signed it. It is read before anything is verified, so it names nobody for certain; it is only what the refused
// credentials of such a request are counted under, beside its address.
type RequestSigner interface {
	Signer(r *http.Request) (string, bool)
}

// refuseAll is the authenticator a server has when none is configured: nobody is let in.
type refuseAll struct{}

func (refuseAll) Authenticate(context.Context, *http.Request) (Principal, error) {
	return Principal{}, ErrUnauthenticated
}

// RefuseAll is the Authenticator a server without one gets: every request that needs authentication is refused. The server
// is never open by default.
func RefuseAll() Authenticator { return refuseAll{} }

// AuthzRequest is what an Authorizer judges.
type AuthzRequest struct {
	// Principal is the verified caller.
	Principal Principal
	// OperationID and Method name what is asked.
	OperationID string
	Method      string
	// Permission is the permission the operation declares (x-launchway-permission), such as audit.read; empty when it declares
	// none. The contract names it and the Authorizer decides whether the principal holds it, in the Organization of the route, or,
	// on a global route, in the installation.
	Permission string
	// Safety is how much harm the operation can do (x-launchway-safety): read, change, destructive or decision. Empty only where
	// the door has no operation of the contract to name; RefuseAgentDecisions treats nothing as a decision but "decision", and the
	// lint makes the contract name one for every operation.
	Safety string
	// Organization is the Organization the route is for. For a route that is not inside an Organization it is the zero
	// value; so it is when the Organization named in the path does not exist, and the server then refuses whatever the
	// Authorizer answers, so that a missing Organization and one the caller may not use are one answer.
	Organization tenancy.Organization
	// MCP says the call comes through the tools endpoint: the door sets it from what only the endpoint can put in the request, never
	// from a header. The principal is still the token's, so an Authorizer judges it as the token's; RefuseAgentDecisions treats it as an
	// agent's.
	MCP bool
	// Area is the area in which a delegation may stand in for the operation (x-launchway-delegation), empty where none may, and
	// Address is the network address the request came from.
	Area, Address string
	// Delegation is set to ask what the request's delegation allows, rather than what the caller's own token does.
	Delegation *Delegation
	// Irreversible says that what the operation does cannot be undone: a delegation covers it only with that word.
	Irreversible bool
	// Request is the id of the request, which what a delegation was used for is recorded with.
	Request string
}

// Authorizer decides whether a principal may do what it asks. It returns nil to allow, ErrDenied (or an error that wraps it)
// to refuse; any other error is a failure of the authorizer and is answered as unavailable.
type Authorizer interface {
	Authorize(ctx context.Context, req AuthzRequest) error
}

// UnitAuthorizer is an Authorizer that also answers a question asked inside a unit of work, in the unit's own transaction, which is bound to
// the Organization already: a second connection would be asked for while the unit holds one, and under load the two wait for each other, so
// the tenancy part refuses it (tenancy.ErrNested). The unit is an argument and is never kept. What wraps the Authorizer that modules ask is
// one of these too, so a wrapper that forgets the question inside a unit does not build; it never answers it with Authorize.
type UnitAuthorizer interface {
	Authorizer
	// AuthorizeIn decides as Authorize does, inside u, a unit of the request's Organization. A unit that is none or has ended is an error.
	AuthorizeIn(ctx context.Context, u *work.Unit, req AuthzRequest) error
}

// MemberAuthorizer is an Authorizer that also says what a member holds who is not the caller: whether the one who approved a change may
// still approve, for instance. It is asked inside a unit of the member's Organization and answered in its transaction. It decides nothing about
// a request, and no request is let through by it alone.
type MemberAuthorizer interface {
	MemberHolds(ctx context.Context, u *work.Unit, member uuid.UUID, permission string) (bool, error)
}

var errNoMemberAuthorizer = errors.New("api: the authorizer does not say what a member holds")

// CallerHolder is an Authorizer that decides once more in the transaction of a change. The door asks it first in the transaction of every
// operation inside an Organization that changes something, before the handler and before a stored answer is given again: it reads what
// the caller may do in that transaction and holds it until the transaction ends, so a removal, a change of role or a disabling that comes
// beside the change waits for it, and then ends what it made, and one that came before it refuses it (ErrDenied, or ErrUnauthenticated when the credential itself has ended). No handler can forget it.
type CallerHolder interface {
	HoldCaller(ctx context.Context, tx tenancy.Tx, req AuthzRequest) error
}

// PerOperationAuthorizer is what an Authorizer says of itself when its answer depends on more than the permission and the safety of
// the operation: on the operation's id or method, or on the thing asked about. The tools list groups the tools by permission and
// safety and asks once for each group, which is right only for an Authorizer that does not read anything else; one that does must
// implement this and answer true, and the list then asks once for each tool.
type PerOperationAuthorizer interface {
	DecidesPerOperation() bool
}

// decidesPerOperation says whether the Authorizer wants to be asked about each operation: the ones that say so, and the wrappers of
// one that does.
func decidesPerOperation(a Authorizer) bool {
	switch v := a.(type) {
	case agentRule:
		return decidesPerOperation(v.next)
	case PerOperationAuthorizer:
		return v.DecidesPerOperation()
	}
	return false
}

type denyAll struct{}

func (denyAll) Authorize(context.Context, AuthzRequest) error { return ErrDenied }

// DenyAll is the Authorizer a server without one gets: nothing is allowed.
func DenyAll() Authorizer { return denyAll{} }

// RateKey says whose requests a RateLimiter counts: a caller (Organization empty) or an Organization (all of its callers).
type RateKey struct {
	Caller       string
	Organization string
	// Address is a network address (see Config.TrustedProxies): the key of a request nobody has been identified for. With
	// Failed it counts the requests of that address whose credentials were refused: those of one Credential (a short
	// fingerprint of what the request sent, so a bad client is told apart from the others behind its address), or, with no
	// Credential, all of them together.
	Address    string
	Failed     bool
	Credential string
	// Site is the IPv6 /48 of a request nobody has been identified for, counted beside its Address.
	Site string
	// Token is the id of an API token: with it the key counts the requests made with that one token, apart from its holder's.
	Token string
	// Transfer says, with Token, that the request is one of a protocol that moves content in many small requests
	// (ProtocolDecl.Transfers): it is counted apart from the token's other requests, against BucketConfig.Transfer.
	Transfer bool
	// Ending says, with a Caller, that the request ends a session (the route class ending): it is counted apart from the caller's others, so
	// that whoever uses up what a caller may do cannot keep them from ending the session it is done with.
	Ending bool
	// Peek asks without spending: the answer is what a request would get, and nothing is counted.
	Peek bool
	// Signer says Credential names who signed a request, which holds its refusals to AuthFailureAddress.
	Signer bool
}

// RateDecision is a RateLimiter's answer.
type RateDecision struct {
	// Allowed says the request may go on.
	Allowed bool
	// RetryAfter says how long until a request of the key is likely to be allowed.
	RetryAfter time.Duration
	// Limit is the burst of the limit the decision was made against, Remaining how many more requests it allows now (0 for a
	// refusal) and Reset how long until it has recovered all its burst. The server sends them as RateLimit-Limit,
	// RateLimit-Remaining and RateLimit-Reset. A limiter that does not say (a Limit of zero) causes no header to be sent.
	Limit, Remaining int
	Reset            time.Duration
}

// RateLimiter decides whether a request may go on. The server asks twice: once for the caller, as soon as it is known, and
// once for the Organization, after the caller is known to be allowed to use it. NewTokenBucket is the default and counts in
// the memory of one server: with several servers the limits are per server.
type RateLimiter interface {
	Allow(ctx context.Context, key RateKey) RateDecision
}

// StreamLimiter is the part of the rate-limit hook that caps streams: how many a caller, and all the callers of an Organization
// together, may hold open at once. The server asks for the caller (RateKey with no Organization) and then for the Organization,
// and calls the release function when the stream ends. A RateLimiter that does not implement it puts no cap on streams.
// NewTokenBucket does, in the memory of one server.
type StreamLimiter interface {
	AcquireStream(ctx context.Context, key RateKey) (release func(), d RateDecision)
}

// AuditRecord says that a request that changes something was made: who, for which Organization, which operation, how it
// ended, and the request id. It holds no body, no header and no value of the request.
type AuditRecord struct {
	RequestID   string
	OperationID string
	Method      string
	// Principal is the id of the caller, empty when there was none.
	Principal string
	// Organization is the id of the Organization, empty when the route is not inside one or the Organization was not found.
	Organization string
	// Outcome is "succeeded" (a 2xx or 3xx status), "rejected" (a 4xx) or "failed" (a 5xx).
	Outcome string
	Status  int
	At      time.Time
	// Phase is "" for an ordinary request, and "open" or "close" for the two records of a stream.
	Phase string
	// Reason says why a stream ended (one of the Reason constants); it is set on the "close" record only.
	Reason string
	// Duration is how long a stream was open; it is set on the "close" record only.
	Duration time.Duration
}

// Auditor receives one AuditRecord for every request whose method can change something, and two for every stream (when it opens
// and when it closes), after the answer is written. It is a feed for a log line and for metrics, not the record of a change: that
// is the ledger entry the server writes through Config.Recorder in the transaction of the change, which commits with it or not at
// all. The context of the close record of a stream whose client has left is already done. An error is logged; the request has
// already been answered. LogAuditor is the default.
type Auditor interface {
	Record(ctx context.Context, rec AuditRecord) error
}

type logAuditor struct{ log *slog.Logger }

func (a logAuditor) Record(ctx context.Context, rec AuditRecord) error {
	a.log.LogAttrs(ctx, slog.LevelInfo, "audit",
		slog.String("request_id", rec.RequestID), slog.String("operation", rec.OperationID), slog.String("method", rec.Method),
		slog.String("principal", rec.Principal), slog.String("organization", rec.Organization),
		slog.String("outcome", rec.Outcome), slog.Int("status", rec.Status),
		slog.String("phase", rec.Phase), slog.String("reason", rec.Reason), slog.Duration("duration", rec.Duration))
	return nil
}

// LogAuditor writes each record to the structured log. It is the default.
func LogAuditor(log *slog.Logger) Auditor { return logAuditor{log: log} }

// RequestObservation is what a Metrics hook is told about a finished request.
type RequestObservation struct {
	// OperationID is empty when no route matched.
	OperationID string
	Method      string
	Status      int
	Duration    time.Duration
	// ResponseBytes is the size of the body that was sent.
	ResponseBytes int
}

// Metrics receives one observation per request. It must not block. The default does nothing.
type Metrics interface {
	ObserveRequest(obs RequestObservation)
	// ObserveStreamLeak says that the handler of a stream did not return within Config.StreamGrace of the stream ending.
	ObserveStreamLeak(operationID string)
	// ObserveDenial says what became of a denial inside an Organization, or of a window's count of them (see DeniedIndividually).
	ObserveDenial(what DenialRecord)
}

type noMetrics struct{}

func (noMetrics) ObserveRequest(RequestObservation) {}

func (noMetrics) ObserveStreamLeak(string) {}

func (noMetrics) ObserveDenial(DenialRecord) {}

// ReadyCheck is one thing the readiness check looks at, such as the database.
type ReadyCheck struct {
	// Name is logged when the check fails; it is never sent to the caller.
	Name string
	// Check returns an error when the dependency does not answer.
	Check func(ctx context.Context) error
}

// RefuseAgentDecisions wraps an Authorizer so that a caller driven by an agent gets only the operations an agent may do: those whose
// safety is exactly read, change or destructive. The caller is an agent when its kind is agent, or when it came in through the
// agents' endpoint (Via mcp), whoever holds the credential: a person's token used through that endpoint is driven by an agent too.
// Whatever else the safety is (a decision, a word nobody knows, nothing) is refused, so a mark that is missing or wrong narrows and
// never widens. The refusal is ErrDenied, so the door answers and records it as any other denial. The wrapped Authorizer is asked
// first: a caller it would refuse is refused for that, not for this. Below every face, so a raw HTTP client is refused too.
func RefuseAgentDecisions(next UnitAuthorizer) UnitAuthorizer { return agentRule{next: next} }

type agentRule struct{ next UnitAuthorizer }

func (a agentRule) Authorize(ctx context.Context, req AuthzRequest) error {
	if err := a.next.Authorize(ctx, req); err != nil {
		return err
	}
	return refuseDriven(req)
}

// AuthorizeIn holds a question inside a unit to the same rule.
func (a agentRule) AuthorizeIn(ctx context.Context, u *work.Unit, req AuthzRequest) error {
	if err := a.next.AuthorizeIn(ctx, u, req); err != nil {
		return err
	}
	return refuseDriven(req)
}

// MemberHolds is the next Authorizer's. It is a question about a member and not one of the caller, so the rule for agents does not touch it.
func (a agentRule) MemberHolds(ctx context.Context, u *work.Unit, member uuid.UUID, permission string) (bool, error) {
	if m, ok := a.next.(MemberAuthorizer); ok {
		return m.MemberHolds(ctx, u, member, permission)
	}
	return false, errNoMemberAuthorizer
}

// refuseDriven refuses a caller driven by an agent what an agent may not do.
func refuseDriven(req AuthzRequest) error {
	if req.Delegation != nil && !req.MCP {
		return nil // the person who made the delegation is who decides
	}
	driven := req.MCP || entry.Actor{Kind: req.Principal.Kind, Via: req.Principal.Via}.DrivenByAgent()
	if driven && !slices.Contains(agentSafeties(), req.Safety) {
		return ErrDenied
	}
	return nil
}

// Delegation is the next Authorizer's, when it knows delegations.
func (a agentRule) Delegation(ctx context.Context, req AuthzRequest) (*Delegation, error) {
	if d, ok := a.next.(Delegator); ok {
		return d.Delegation(ctx, req)
	}
	return nil, nil
}

// HoldsDelegation is the next Authorizer's, when it knows delegations.
func (a agentRule) HoldsDelegation(ctx context.Context, caller Principal) (bool, error) {
	if d, ok := a.next.(Delegator); ok {
		return d.HoldsDelegation(ctx, caller)
	}
	return false, nil
}

// The wrapper is what the server is made with: what it does not pass on, the product does not have.
var (
	_ Delegator    = agentRule{}
	_ CallerHolder = agentRule{}
)

// HoldCaller is the next Authorizer's, when it holds callers.
func (a agentRule) HoldCaller(ctx context.Context, tx tenancy.Tx, req AuthzRequest) error {
	if h, ok := a.next.(CallerHolder); ok {
		return h.HoldCaller(ctx, tx, req)
	}
	return nil
}

// agentSafeties are the safeties an agent may be let do: everything but a decision, and nothing that is not named.
func agentSafeties() []string {
	return []string{contract.SafetyRead, contract.SafetyChange, contract.SafetyDestructive}
}

// Reaches says whether the credential may reach the repository: a deploy key reaches the repositories it names, an item credential the one
// it was made for, and every other kind of caller is not narrowed here. A route of a module that reads a repository asks it before it
// answers, so a credential limited to some repositories reads no other, and is answered as for one that is not there.
func (p Principal) Reaches(repository uuid.UUID) bool {
	_, _, ok := p.limitRepository(repository, 0, true)
	return ok
}

// narrowed says the credential reaches only some repositories (a deploy key, an item credential): every kind of caller the Git door
// limits by repository (limitRepository), and no other. A door that has no such limit refuses these callers.
func (p Principal) narrowed() bool {
	return p.Kind == entry.ActorDeployKey || p.Kind == entry.ActorItem
}

// limitRepository narrows the decision of the module to what the credential may reach: a deploy key reaches the repositories it names, an item
// credential the one it was made for, and no other, and any other repository, a public one too, is answered as one that is not there (the zero id, not allowed). Every other
// kind of caller is not narrowed.
func (p Principal) limitRepository(repository uuid.UUID, version int64, allowed bool) (uuid.UUID, int64, bool) {
	if p.narrowed() && !p.Repositories.Contains(repository) {
		return uuid.Nil, 0, false
	}
	return repository, version, allowed
}
