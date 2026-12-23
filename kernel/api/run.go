package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// pipe is the state of one request as it passes the steps of the pipeline.
type pipe struct {
	s         *Server
	r         *http.Request
	rq        *reqState
	rt        *route
	principal Principal
	values    map[string]string
	query     map[string]string
	org       tenancy.Organization
	scope     tenancy.Scope
	body      []byte
	hasBody   bool
	// upload is the body of an operation whose handler reads it (HandleOrgUpload), which is not held in body.
	upload *Upload
	// mcp says the request was made in process by the tools endpoint for a tool: the way in the ledger names is MCP, and the
	// token's own limit was spent by the endpoint's call, not by this one.
	mcp bool
	// delegation is the delegation that covers the request, when one does; delegationAsked says it was looked for.
	delegation      *Delegation
	delegationAsked bool
	// delegationHeld says the caller is a token with a live delegation, on a route one may stand in for.
	delegationHeld bool
	// may is the answer to each question the route's operation asks (AlsoAsks).
	may map[string]bool
	// holds is the answer for each permission the route's operation asks about (AlsoHolds).
	holds map[string]bool
	// stepped is, for each operation the route's operation asks about, what its step-up says of the caller (nil when it lets them).
	stepped map[string]*Error
	// holdsRoom says the request holds room of the uploads for its declared length, so its body must keep coming.
	holdsRoom bool
}

// pipeline runs the steps in their fixed order, inside the task that respond runs under the class's timeout. A step that
// returns an error ends the request with it; the steps after authentication never run for a caller who is not known.
func (s *Server) pipeline(ctx context.Context, r *http.Request, rq *reqState, pathValues map[string]string) *response {
	p := &pipe{s: s, r: r, rq: rq, rt: rq.route, values: map[string]string{}, query: map[string]string{}}
	for k, v := range pathValues {
		p.values["path:"+k] = v
	}
	// A handler may note where a request came from, such as one of a ceremony that fails.
	ctx = withAddress(ctx, rq.addr)
	steps := []func(context.Context) *Error{
		p.authenticate, p.limitCaller, p.holding, p.stepUp, p.parameters, p.organization, p.limitOrganization, p.roomForUpload, p.readBody, p.stillAllowed, p.bindBody, p.checkBody, p.asked, p.anonymousSlot,
	}
	if rq.route.stream != nil {
		steps = []func(context.Context) *Error{p.authenticate, p.limitCaller, p.holding, p.stepUp, p.parameters, p.organization, p.limitOrganization, p.noBody, p.bindBody, p.slots}
	}
	for _, step := range steps {
		if e := step(ctx); e != nil {
			return s.problem(rq, e)
		}
	}
	if rq.route.stream != nil {
		return &response{status: http.StatusOK, accepted: p}
	}
	return p.execute(ctx)
}

func (p *pipe) authenticate(ctx context.Context) *Error {
	if p.rt.op.Ceremony != "" {
		return p.ceremony(ctx)
	}
	if p.rt.op.Auth == "none" {
		return nil
	}
	// A credential that was refused too often from this address is not looked at again (the check of a credential is work too),
	// and neither is any from an address that has had too many refused: the first counts one client, so a bad one does not shut
	// out the others behind its address; the second is the backstop against guessing with a different credential each time.
	// A signed request is another credential each time, so its signer takes the credential's place, and the signed requests an
	// address had refused are counted apart from its other credentials: bad tokens from an office do not stop its Stations.
	fingerprint, sent := credentialFingerprint(p.r, p.s.credentialCookies)
	pair, whole, mark := p.refusedKeys(fingerprint)
	peeks := []RateKey{pair}
	if !sent || !p.s.accepted.has(mark) {
		// One that was lately accepted is not held to what others behind its address had refused.
		peeks = append(peeks, whole)
	}
	if !sent {
		// A request that carries no credential is from nobody: its address is asked first, so a flood of them costs no check.
		peeks = append(peeks, RateKey{Address: p.rq.addr})
		if site := siteOf(p.rq.addr); site != p.rq.addr {
			peeks = append(peeks, RateKey{Site: site})
		}
	}
	for _, k := range peeks {
		k.Peek = true
		if d := p.s.cfg.Limiter.Allow(ctx, k); !d.Allowed {
			return NewError("rate_limited", "Too many credentials were refused. Try again later.").WithRetryAfter(int(d.RetryAfter.Seconds()) + 1)
		}
	}
	who, err := p.s.cfg.Authenticator.Authenticate(withAddress(withOperation(withDelegationBearer(withBearer(withCredential(ctx, p.rt.op.Credential), p.rt.op.Bearer), p.rt.op.Delegable()), p.rt.op.ID), p.rq.addr), p.r)
	if e := p.refusal(ctx, who, err, pair, whole); e != nil {
		return e
	}
	if !who.valid() {
		// The ledger could not name this caller: the authenticator is at fault, and nothing is done in a name nobody can read.
		return NewError("unavailable", "The caller could not be identified. Try again.").WithCause(errAuthenticatorPrincipal).WithRetryAfter(1)
	}
	p.accept(mark, sent)
	p.principal = who
	if _, inner := innerFactOf(ctx); inner && who.Via == entry.ViaToken {
		p.mcp = true
	}
	p.rq.setPrincipal(who.ID.String())
	return nil
}

// refusedKeys are what a refusal of this request's one credential is counted under, the credential's own count and the whole of
// its address, and the mark the credential is remembered by once accepted: its fingerprint, or for a signed request the signer it
// names, which nobody has verified when the counts are asked.
func (p *pipe) refusedKeys(fingerprint string) (pair, whole RateKey, mark string) {
	pair = RateKey{Address: p.rq.addr, Failed: true, Credential: fingerprint}
	whole = RateKey{Address: p.rq.addr, Failed: true}
	if s, ok := p.s.cfg.Authenticator.(RequestSigner); ok {
		if name, ok := s.Signer(p.r); ok {
			// A signature cannot be guessed, and whoever is at the signer's address may send forged ones in its name, so its count is
			// held to the larger limit.
			pair.Credential, pair.Signer, whole.Address = "signer:"+name, true, "signed "+p.rq.addr
			return pair, whole, pair.Credential
		}
	}
	return pair, whole, fingerprint
}

func (p *pipe) accept(fingerprint string, sent bool) {
	if sent {
		p.s.accepted.add(fingerprint, p.s.cfg.Clock.Now())
	}
}

// refusal is the answer for what the Authenticator said of the caller, nil when it named one.
func (p *pipe) refusal(ctx context.Context, who Principal, err error, pair, whole RateKey) *Error {
	switch {
	case errors.Is(err, ErrUnauthenticated) || err == nil && who.IsZero():
		if e := p.recordRefusal(ctx, pair, whole); e != nil {
			return e
		}
		// A request that is from nobody is counted against its address like any other.
		if d := p.s.countNobody(ctx, p.rq); !d.Allowed {
			return NewError("rate_limited", "Too many requests from this address. Try again later.").WithRetryAfter(int(d.RetryAfter.Seconds()) + 1)
		}
		return NewError("unauthenticated", "A valid credential is required.")
	case errors.Is(err, ErrClockSkew):
		if e := p.limit(ctx, RateKey{Address: p.rq.addr}); e != nil {
			return e
		}
		return NewError("clock_skew", "The request was made at a time too far from this server's clock. Set the clock of the machine that made it.")
	case errors.Is(err, ErrNeedsSignIn):
		if e := p.limit(ctx, RateKey{Address: p.rq.addr}); e != nil {
			return e
		}
		return NewError("sign_in_required", "This operation needs a signed-in person: an API token cannot call it.")
	case err != nil:
		return NewError("unavailable", "The caller could not be identified. Try again.").WithCause(err).WithRetryAfter(1)
	}
	return nil
}

// recordRefusal counts a refused credential, and fails closed. The count of the one credential may not be recordable (its table
// is full of keys that still owe time): then the refusal is still counted, against the backstop of all the refused credentials of
// the address, which every refusal is counted against anyway. If even that cannot be recorded, or the address is over it, the
// attempt is answered with the retryable limit error and not as a plain refusal that would leave no trace.
func (p *pipe) recordRefusal(ctx context.Context, pair, whole RateKey) *Error {
	p.s.cfg.Limiter.Allow(ctx, pair)
	if d := p.s.cfg.Limiter.Allow(ctx, whole); !d.Allowed {
		return NewError("rate_limited", "Too many credentials were refused. Try again later.").WithRetryAfter(int(d.RetryAfter.Seconds()) + 1)
	}
	return nil
}

// ceremonyFailures is what the ceremonies that failed from an address are counted under, apart from its other refused credentials:
// whoever sends bad tokens from an office does not stop the office signing in.
func (p *pipe) ceremonyFailures() RateKey {
	return RateKey{Address: "ceremony " + p.rq.addr, Failed: true}
}

// ceremony is the gate of a step of a passkey ceremony, which is someone proving who they are: it is held to the limits of
// credentials, because a ceremony that fails is a credential refused. An address that has had too many ceremonies fail is not served,
// and every request of a ceremony is counted against its address, once: at the door when its route needs no credential, here
// when it needs one. A ceremony that fails is counted as a refusal (see execute).
func (p *pipe) ceremony(ctx context.Context) *Error {
	failed := p.ceremonyFailures()
	failed.Peek = true
	if d := p.s.cfg.Limiter.Allow(ctx, failed); !d.Allowed {
		return NewError("rate_limited", "Too many credentials were refused. Try again later.").WithRetryAfter(int(d.RetryAfter.Seconds()) + 1)
	}
	if p.rt.op.Auth == "none" {
		return nil
	}
	d := p.s.cfg.Limiter.Allow(ctx, RateKey{Address: p.rq.addr})
	p.rq.noteRate(d)
	if !d.Allowed {
		return NewError("rate_limited", "Too many requests from this address. Try again later.").WithRetryAfter(int(d.RetryAfter.Seconds()) + 1)
	}
	return nil
}

// refusedCeremony counts a step of a ceremony that failed against those of its address.
func (p *pipe) refusedCeremony(ctx context.Context) {
	p.s.cfg.Limiter.Allow(ctx, p.ceremonyFailures())
}

// stepUp refuses an operation the contract marks with x-launchway-step-up when the caller's last passkey assertion is older than
// it allows, or the credential carries none. It runs for every such operation, whatever its handler does.
func (p *pipe) stepUp(_ context.Context) *Error {
	if p.rt.op.StepUp == 0 {
		return nil
	}
	e := stepUpRefusal(p.principal, p.s.cfg.Clock.Now(), p.rt.op)
	switch {
	case e == nil:
	case p.delegation != nil:
		p.delegation.Relied = true
		return nil
	case p.mayBeDelegated():
		return nil // judged once the Organization, and so the delegation, is known (authorize)
	}
	return e
}

// stepUpRefusal refuses a caller whose last proof is older than the operation's x-launchway-step-up allows, or nil: the one check of a
// step-up, which the door asks of the operation it serves and SteppedUp of one a handler asks about.
func stepUpRefusal(who Principal, now time.Time, op contract.Operation) *Error {
	if op.StepUp == 0 {
		return nil
	}
	return provedWithin(who, now, time.Duration(op.StepUp)*time.Second)
}

// provedWithin refuses a caller who last proved who they are longer ago than the time given, or never.
func provedWithin(p Principal, now time.Time, within time.Duration) *Error {
	age := now.Sub(p.AuthTime)
	if p.AuthTime.IsZero() || age < 0 || age > within {
		return NewError("step_up_required", "Use your passkey again, then repeat the request.")
	}
	return nil
}

// FreshPasskey refuses (step_up_required) a caller who asserted no passkey within the time given. It is for a choice that says where a secret or
// the content of a repository goes: x-launchway-step-up holds a whole operation to a recent proof, and takes the word of an identity
// provider for one, which whoever runs the provider can give in a member's name.
func FreshPasskey(call *Call, within time.Duration) error {
	// A delegation that is held in the transaction stands in, unless it names secrets: a handler that names none cannot be judged
	// against that list (FreshPasskeyFor).
	if d := call.delegation; d != nil && d.Bound && len(d.Secrets) == 0 {
		return nil
	}
	if !call.Principal.ProvedByPasskey() {
		return NewError("step_up_required", "Use a passkey, then repeat the request: a sign-in through an identity provider is not enough to choose where a secret or a repository goes. If you have no passkey yet, add one first.")
	}
	if err := provedWithin(call.Principal, call.Now(), within); err != nil {
		return err
	}
	return nil
}

// classEnding is the class of the routes that end a session, which have a limit of their own.
const classEnding = "ending"

func (p *pipe) limitCaller(ctx context.Context) *Error {
	if p.principal.IsZero() {
		return nil
	}
	if p.rt.op.Class == classEnding {
		return p.limit(ctx, RateKey{Caller: p.principal.ID.String(), Ending: true})
	}
	if p.principal.Via == entry.ViaToken && p.principal.TokenRef != uuid.Nil && !p.mcp {
		// A token has a limit of its own, asked first: a request it refuses spends nothing of its holder's, so one program that loops
		// uses up neither what the same person's other tokens nor their browser may do.
		if e := p.limit(ctx, RateKey{Token: p.principal.TokenRef.String()}); e != nil {
			return e
		}
	}
	return p.limit(ctx, RateKey{Caller: p.principal.ID.String()})
}

func (p *pipe) limitOrganization(ctx context.Context) *Error {
	if p.org.IsZero() {
		return nil
	}
	if p.rt.stream == nil {
		release, ok := p.s.flight.enter(p.org.ID().String())
		if !ok {
			return NewError("unavailable", "This Organization has too many requests in progress. Try again.").WithRetryAfter(1)
		}
		p.rq.flight.add(release)
	}
	return p.limit(ctx, RateKey{Caller: p.principal.ID.String(), Organization: p.org.ID().String()})
}

func (p *pipe) limit(ctx context.Context, key RateKey) *Error {
	d := p.s.cfg.Limiter.Allow(ctx, key)
	p.rq.noteRate(d)
	if d.Allowed {
		return nil
	}
	seconds := int(d.RetryAfter.Seconds()) + 1
	return NewError("rate_limited", "Too many requests. Try again later.").WithRetryAfter(seconds)
}

// parameters checks the path, query and header parameters against the contract: each declared one against its schema, a
// query parameter that is not declared or is sent twice is refused.
func (p *pipe) parameters(_ context.Context) *Error {
	if p.rt.op.Concurrency == "etag" && p.r.Header.Get("If-Match") == "" {
		return NewError("precondition_required", "Send If-Match with the ETag of the version you read.")
	}
	q, err := url.ParseQuery(p.r.URL.RawQuery)
	if err != nil {
		return badRequest("The query is not valid.", nil)
	}
	var bad []contract.Violation
	for name, vals := range q {
		if _, ok := p.rt.op.Param("query", name); !ok || len(vals) != 1 {
			bad = append(bad, contract.Violation{Pointer: name, Message: "is not a parameter of this operation, or is sent twice"})
			continue
		}
		p.query[name] = vals[0]
	}
	for _, par := range p.rt.op.Params {
		bad = append(bad, p.parameter(par)...)
	}
	// The shared header parameter is optional; an operation that requires a key says so in x-launchway-idempotency, and a retry of
	// it is safe only if every request carries one.
	if p.rt.op.Idempotency == "required" && p.r.Header.Get("Idempotency-Key") == "" {
		bad = append(bad, contract.Violation{Pointer: "Idempotency-Key", Message: "is required"})
	}
	if len(bad) > 0 {
		sortViolations(bad)
		return badRequest("A parameter does not fit the contract.", bad)
	}
	return nil
}

func sortViolations(v []contract.Violation) {
	for i := 1; i < len(v); i++ {
		for j := i; j > 0 && v[j].Pointer < v[j-1].Pointer; j-- {
			v[j], v[j-1] = v[j-1], v[j]
		}
	}
}

func (p *pipe) parameter(par contract.Param) []contract.Violation {
	var raw string
	var present bool
	switch par.In {
	case "path":
		raw, present = p.values["path:"+par.Name]
	case "query":
		raw, present = p.query[par.Name]
	case "header":
		raw = p.r.Header.Get(par.Name)
		present = raw != ""
		if present {
			p.values["header:"+strings.ToLower(par.Name)] = raw
		}
	case "cookie":
		raw, present = p.cookie(par.Name)
		if present {
			p.values["cookie:"+par.Name] = raw
		}
	}
	if !present {
		if par.Required {
			return []contract.Violation{{Pointer: par.Name, Message: "is required"}}
		}
		return nil
	}
	if par.In == "query" {
		p.values["query:"+par.Name] = raw
	}
	out := p.s.doc.Validate(par.Schema, typed(par.Schema, raw))
	for i := range out {
		out[i].Pointer = par.Name + out[i].Pointer
	}
	return out
}

// cookie reads a cookie the request sent once; one sent twice (a second copy planted by a sibling domain, say) is not read.
func (p *pipe) cookie(name string) (string, bool) {
	var value string
	n := 0
	for _, c := range p.r.CookiesNamed(name) {
		value = c.Value
		n++
	}
	return value, n == 1 && value != ""
}

// typed reads the text of a parameter as the type its schema names, so an integer parameter is checked as a number.
func typed(schema map[string]any, raw string) any {
	switch schema["type"] {
	case "integer", "number":
		if _, err := strconv.ParseFloat(raw, 64); err == nil {
			return json.Number(raw)
		}
	case "boolean":
		if b, err := strconv.ParseBool(raw); err == nil && (raw == "true" || raw == "false") {
			return b
		}
	}
	return raw
}

// organization finds the Organization of the route and asks the Authorizer. A missing Organization, one in another cell and one
// the caller may not use are one answer, not_found, and the work done is the same in every case: one lookup and one question to
// the Authorizer.
func (p *pipe) organization(ctx context.Context) *Error {
	op := p.rt.op
	if op.Scope != "organization" {
		return p.authorize(ctx, tenancy.Organization{}, false)
	}
	org, err := p.s.cfg.Organizations.Organization(ctx, p.values["path:organization"])
	if err != nil && !errors.Is(err, tenancy.ErrNotFound) && !errors.Is(err, tenancy.ErrNotHere) {
		return asProblem(err, false)
	}
	if err != nil {
		org = tenancy.Organization{}
	}
	if e := p.authorize(ctx, org, true); e != nil {
		return e
	}
	if p.rt.stream != nil && org.State() != tenancy.Active {
		return NewError("organization_suspended", "The Organization is not active, so nothing can be streamed from it.")
	}
	p.org, p.scope = org, p.s.cfg.Organizations.Scope(org)
	p.rq.setOrg(org.ID().String())
	p.values["org"] = org.ID().String()
	return nil
}

func (p *pipe) authorize(ctx context.Context, org tenancy.Organization, inOrg bool) *Error {
	forced := p.forbidden(ctx)
	if e := p.findDelegation(ctx, org); e != nil {
		return e
	}
	if p.rt.op.Auth == "none" && !forced {
		return nil
	}
	var err error
	if forced {
		err = ErrDenied
	} else {
		err = p.s.cfg.Authorizer.Authorize(ctx, p.question(org))
	}
	if errors.Is(err, ErrDenied) && !forced {
		err = p.askDelegated(ctx, org)
	}
	return p.answered(ctx, org, inOrg, err)
}

// answered turns what the Authorizer said into the door's answer.
func (p *pipe) answered(ctx context.Context, org tenancy.Organization, inOrg bool, err error) *Error {
	denied := errors.Is(err, ErrDenied) || (inOrg && (org.IsZero() || p.principal.boundElsewhere(org)))
	switch {
	case err != nil && !errors.Is(err, ErrDenied):
		return NewError("unavailable", "The request could not be authorised. Try again.").WithCause(err).WithRetryAfter(1)
	case denied && inOrg:
		return p.deniedIn(org)
	case denied:
		return NewError("forbidden", "You may not do this.")
	}
	if inOrg && p.rt.op.Delegable() {
		return p.stepUp(ctx) // the first step left it to here, where it is known whether a delegation stands in
	}
	return nil
}

// askDelegated asks what the caller's delegation allows, after its own rights were not enough.
func (p *pipe) askDelegated(ctx context.Context, org tenancy.Organization) error {
	if p.delegation == nil {
		return ErrDenied
	}
	asked := p.question(org)
	asked.Delegation = p.delegation
	err := p.s.cfg.Authorizer.Authorize(ctx, asked)
	if err == nil {
		p.delegation.Relied = true
	}
	return err
}

// mayBeDelegated says whether a delegation could stand in for this request: the operation allows one, the caller holds an API token,
// and the call did not come through the tools endpoint, which decides nothing.
func (p *pipe) mayBeDelegated() bool {
	return p.delegationHeld && !p.delegationAsked
}

// holding asks, before anything else is judged, whether the caller is a token that holds a delegation at all. Without one the request
// goes on as if there were no delegations: a route that takes no bearer token of its own refuses it here.
func (p *pipe) holding(ctx context.Context) *Error {
	d, ok := p.s.cfg.Authorizer.(Delegator)
	if ok && p.rt.op.Delegable() && p.principal.Via == entry.ViaToken && !p.mcp {
		held, err := d.HoldsDelegation(ctx, p.principal)
		if err != nil {
			return NewError("unavailable", "The request could not be authorised. Try again.").WithCause(err).WithRetryAfter(1)
		}
		p.delegationHeld = held
	}
	if p.principal.NeedsDelegation && !p.delegationHeld {
		return needsPerson()
	}
	return nil
}

func needsPerson() *Error {
	return NewError("sign_in_required", "This operation needs a signed-in person: an API token cannot call it.")
}

// findDelegation asks, once the Organization is known, for the delegation that covers the request. A token that was read on a route
// that takes none, only so that its delegation could be looked for, is refused as before when there is none.
func (p *pipe) findDelegation(ctx context.Context, org tenancy.Organization) *Error {
	if e := p.lookForDelegation(ctx, org); e != nil || org.IsZero() || !p.principal.NeedsDelegation || p.delegation != nil {
		return e
	}
	return needsPerson()
}

func (p *pipe) lookForDelegation(ctx context.Context, org tenancy.Organization) *Error {
	eligible := p.mayBeDelegated()
	p.delegationAsked = p.delegationAsked || eligible
	d, ok := p.s.cfg.Authorizer.(Delegator)
	if !ok || org.IsZero() || !eligible {
		return nil
	}
	found, err := d.Delegation(ctx, p.question(org))
	if err != nil {
		return NewError("unavailable", "The request could not be authorised. Try again.").WithCause(err).WithRetryAfter(1)
	}
	if found != nil {
		found.Relied = p.principal.NeedsDelegation
	}
	p.delegation = found
	return nil
}

// question is what the Authorizer is asked about the request in the Organization.
func (p *pipe) question(org tenancy.Organization) AuthzRequest {
	op := p.rt.op
	area := ""
	if op.Delegable() {
		area = op.Delegation.Area
	}
	return AuthzRequest{Principal: p.principal, OperationID: op.ID, Method: op.Method, Permission: op.Permission, Safety: op.Safety, Organization: org, MCP: p.mcp,
		Area: area, Address: p.rq.addr, Request: p.rq.id,
		Irreversible: op.Safety == contract.SafetyDestructive || (op.Delegation != nil && op.Delegation.Irreversible)}
}

// deniedIn is the answer to a caller denied in an Organization. The denial in one that exists, of a caller the ledger can name, is
// recorded there; the request only queues it, so the answer comes after the same work as for an Organization that does not exist.
func (p *pipe) deniedIn(org tenancy.Organization) *Error {
	if !org.IsZero() && !p.principal.IsZero() {
		p.s.denials.offer(denial{scope: p.s.cfg.Organizations.Scope(org), caller: *p.caller(), at: p.s.cfg.Clock.Now()})
	}
	return notFound()
}

// stillAllowed asks the Authorizer again once the body has been read: whoever sends it decides how long that takes, and a caller who was
// removed or lost the right meanwhile, whose session ended or whose proof has become too old, is refused as they would be at the start.
func (p *pipe) stillAllowed(ctx context.Context) *Error {
	if !p.hasBody {
		return nil
	}
	if e := p.credentialStands(ctx); e != nil {
		return e
	}
	if e := p.authorize(ctx, p.org, p.rt.op.Scope == "organization"); e != nil {
		return e
	}
	return p.stepUp(ctx)
}

// credentialStands asks the Authenticator whether the credential of the caller still holds (CredentialRechecker).
func (p *pipe) credentialStands(ctx context.Context) *Error {
	rc, ok := p.s.cfg.Authenticator.(CredentialRechecker)
	if !ok || p.principal.IsZero() {
		return nil
	}
	err := rc.RecheckCredential(ctx, p.principal)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrUnauthenticated):
		return NewError("unauthenticated", "A valid credential is required.")
	}
	return NewError("unavailable", "The caller could not be identified. Try again.").WithCause(err).WithRetryAfter(1)
}

type provedKey struct{}

// withProof gives the handler what StillProved asks.
func (p *pipe) withProof(ctx context.Context) context.Context {
	return context.WithValue(ctx, provedKey{}, p)
}

// StillProved says, in the transaction of a change and after whatever it waited for, whether the caller's last proof of who they are is
// recent enough for the operation the context is of (x-launchway-step-up); the error is the answer to the caller. It is nil outside a
// request. Whoever holds the caller's session in a transaction asks it (access.HoldCaller and its like).
func StillProved(ctx context.Context) error {
	if p, ok := ctx.Value(provedKey{}).(*pipe); ok {
		if e := p.stepUp(ctx); e != nil {
			return e
		}
	}
	return nil
}

// holdCaller asks the Authorizer once more in the transaction of a change (CallerHolder), which holds the answer until the end of it.
func (p *pipe) holdCaller(ctx context.Context, tx tenancy.Tx) error {
	h, ok := p.s.cfg.Authorizer.(CallerHolder)
	if !ok || p.rt.op.Safe() || p.principal.IsZero() {
		return nil
	}
	asked := p.question(p.org)
	asked.Delegation = p.delegation
	err := h.HoldCaller(ctx, tx, asked)
	if errors.Is(err, ErrDenied) {
		return p.deniedIn(p.org)
	}
	return err
}

// forbidden is the two refusals the door makes itself for a call that came through the tools endpoint, whatever the Authorizer below
// would say, and recorded as any denial is: a call that was not made for exactly the operation that was matched (an empty operation matches none) (so a value that equals
// a literal segment of another route cannot reach it), and a decision (nobody settles a decision through the endpoint).
func (p *pipe) forbidden(ctx context.Context) bool {
	f, inner := innerFactOf(ctx)
	if !inner {
		return false
	}
	return f.operation != p.rt.op.ID || (p.mcp && p.rt.op.Safety == contract.SafetyDecision)
}

// readBody reads the body within the class's size, and refuses one on an operation that takes none.
func (p *pipe) readBody(ctx context.Context) *Error {
	op := p.rt.op
	limit := p.rt.class.MaxBodyBytes
	if op.Body == nil {
		limit = 0
	}
	if op.Body != nil && p.r.ContentLength > limit {
		// A body that says it is larger than the class allows is refused without a byte of it read.
		return NewError("payload_too_large", "The body is larger than this route allows.")
	}
	if p.rt.op.Auth == "none" && p.r.ContentLength != 0 {
		done := p.s.holdBody(ctx, p.rq)
		defer done()
	}
	if op.Body != nil && p.rt.bind != nil && p.rt.bind.upload {
		e := p.keep(ctx, p.r.Body, limit)
		p.hasBody = p.upload != nil && p.upload.Size > 0
		return e
	}
	data, err := io.ReadAll(io.LimitReader(p.r.Body, limit+1))
	switch {
	case err != nil:
		return unread(err)
	case int64(len(data)) > limit && op.Body == nil:
		return badRequest("This operation takes no body.", nil)
	case int64(len(data)) > limit:
		return NewError("payload_too_large", "The body is larger than this route allows.")
	}
	p.body, p.hasBody = data, len(data) > 0
	return nil
}

// anonymousSlot counts a request that needs no credential against the places such requests run in, once its body is in: the
// last step, so that a place is held only while there is work to do.
func (p *pipe) anonymousSlot(ctx context.Context) *Error {
	if takesAnonymousSlot(p.rt) && !p.s.waitAnonymous(ctx, p.rq) {
		return NewError("unavailable", "The server is busy. Try again.").WithRetryAfter(1)
	}
	return nil
}

// bindBody gives the Authenticator the body that was read (nil for a stream, which has none) when the route accepts a Station's
// credential and the Authenticator binds it (StationBodyChecker): a credential made for another body is a credential refused,
// counted like any, and no handler runs.
func (p *pipe) bindBody(ctx context.Context) *Error {
	bc, ok := p.s.cfg.Authenticator.(StationBodyChecker)
	if !ok || (p.rt.op.Credential != CredentialStation && p.rt.op.Credential != CredentialRole) || p.rt.op.Auth != "required" {
		return nil
	}
	err := bc.CheckStationBody(withOperation(ctx, p.rt.op.ID), p.r, p.principal, p.body)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrUnauthenticated):
		fingerprint, _ := credentialFingerprint(p.r, p.s.credentialCookies)
		pair, whole, _ := p.refusedKeys(fingerprint)
		if e := p.recordRefusal(ctx, pair, whole); e != nil {
			return e
		}
		return NewError("unauthenticated", "A valid credential is required.")
	}
	return NewError("unavailable", "The caller could not be identified. Try again.").WithCause(err).WithRetryAfter(1)
}

// checkBody checks the body against the contract: the media type, that it is JSON with no repeated name, and its schema.
func (p *pipe) checkBody(_ context.Context) *Error {
	body := p.rt.op.Body
	if body == nil {
		return nil
	}
	if body.Raw {
		return p.checkBytes()
	}
	if !p.hasBody {
		if body.Required {
			return badRequest("A body is required.", []contract.Violation{{Pointer: "", Message: "is required"}})
		}
		return nil
	}
	if !isJSONMedia(p.r.Header.Get("Content-Type")) {
		return NewError("unsupported_media_type", "The body must be application/json.")
	}
	value, err := parseJSON(p.body)
	if err != nil {
		return badRequest("The body is not valid JSON.", nil).WithCause(err)
	}
	if bad := p.s.doc.Validate(body.Schema, value); len(bad) > 0 {
		return badRequest("The body does not fit the contract.", bad)
	}
	return nil
}

// checkBytes checks the body of an operation of bytes: the media type is application/octet-stream, and the bytes are the ones whose
// SHA-256 the caller declared in X-Content-SHA256 (lower-case hexadecimal, the digest of the empty body for none). The body was read
// within the class's size before this, once, and is handed to the handler as it is: nothing parses it.
func (p *pipe) checkBytes() *Error {
	media, _, _ := strings.Cut(p.r.Header.Get("Content-Type"), ";")
	if p.hasBody && !strings.EqualFold(strings.TrimSpace(media), "application/octet-stream") {
		return NewError("unsupported_media_type", "The body must be application/octet-stream.")
	}
	declared := p.r.Header.Get(contract.BytesHeader)
	var came string
	if p.upload != nil {
		came = p.upload.SHA256
	} else {
		sum := sha256.Sum256(p.body)
		came = hex.EncodeToString(sum[:])
	}
	if declared != came {
		return NewError("digest_mismatch", "The body does not match the SHA-256 in "+contract.BytesHeader+".").WithViolations([]contract.Violation{{Pointer: "header/" + contract.BytesHeader, Message: "is not the SHA-256 of the body, in lower-case hexadecimal"}})
	}
	p.values["bytes:sha256"] = declared
	return nil
}
