package role

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Operation is what a request does to a repository: fetching (and the advertisement before it) reads, and pushing writes.
type Operation int

// The two operations.
const (
	Read Operation = iota + 1
	Write
)

// String is the name of the operation.
func (o Operation) String() string {
	switch o {
	case Read:
		return "read"
	case Write:
		return "write"
	}
	return "unknown"
}

// Verdict is an Authorizer's answer.
type Verdict int

// The three answers. The zero Verdict is none of them and is refused like a deny.
const (
	// Allow lets the request through.
	Allow Verdict = iota + 1
	// Deny says the caller may not do this to a repository the caller is allowed to know exists: someone who can read a
	// repository and may not write it. A caller who may not even read a repository is answered with NotFound, so that a private
	// repository and a missing one look the same.
	Deny
	// NotFound says there is no such repository, or the caller may not know whether there is.
	NotFound
)

// Access is what an Authorizer is asked about one request.
type Access struct {
	Organization uuid.UUID
	Repository   uuid.UUID
	Operation    Operation
	// Header holds the request's headers, which carry the credential. It must not be changed.
	Header http.Header
	// RemoteAddr is the address of the peer, as the HTTP server saw it: the socket's, never a header's.
	RemoteAddr string
	// ClientAddr is the address of the client the request came from: the socket peer's, unless that peer is one of the Config's
	// trusted proxies, in which case it is the address the proxy reports in X-Forwarded-For. It is empty when it is not known.
	ClientAddr string
	// Secure says the request came over TLS. A server behind a proxy that ends TLS sees false and decides for itself whether to
	// trust the proxy.
	Secure bool
}

// Decision is the answer to an Access.
type Decision struct {
	Verdict Verdict
	// Organization and Repository, when non-zero, replace the provisional ids parsed from the address. An authorizer that
	// resolves names supplies them after the role's admission checks; the lease and every later stage use the resolved pair.
	Organization, Repository uuid.UUID
	// Caller names who is calling, for the share of the server one caller may take and for the notification of a push. The
	// empty string means no one has signed in: an anonymous caller, who is answered with a request to sign in when the verdict is
	// Deny or NotFound, and is never told which.
	Caller string
	// StartBy is the latest time the Git child may start under this decision. When it has passed before Git starts, the server
	// puts the request's original Access to the Authorizer again and starts Git only if the fresh decision still allows it.
	// Zero leaves the request's ordinary total deadline as the only bound.
	StartBy time.Time
	// Still, when set, is asked twice a second while the transfer runs: ErrAccessEnded ends it, and so does no answer (any other error)
	// ten times in a row. Nil is a transfer that rests on no right that can end, such as a fetch of a public repository.
	Still func(ctx context.Context) error
	// RepositoryVersion is the optimistic version of the repository record the authorizer read.
	RepositoryVersion int64
	// Notify, when set, is this request's push destination. It lets the transport door keep the write unit and caller of this
	// request apart from every other request using the same Server. Nil uses Config.Notifier.
	Notify Notifier
	// Judge, when set, is this request's judgement of a push: it is asked after the commands of a push are read and the Gate has allowed
	// them, every two seconds while the pack comes in, and once more right before Git starts, so it may be asked twice at once. A *Refusal
	// refuses the push with its message, any other error refuses it without saying why, and the Plan it returns says how Git is to run.
	// Nil judges nothing.
	Judge Judge
}

// ErrAccessEnded is what Decision.Still answers once the caller may no longer do what they were allowed.
var ErrAccessEnded = errors.New("role: the caller's access has ended")

// Judge judges the refs a push asks to move, for one request.
type Judge func(ctx context.Context, p Push) (Plan, error)

// Plan is how Git is to run a push the judge did not refuse.
type Plan struct {
	// DenyNonFastForward makes Git refuse every update of the push that is not a fast-forward.
	DenyNonFastForward bool
}

// An Authorizer decides whether a request may go on. It is the only place a permission is read: this package has none of its
// own. An error is a failure to decide, and the request is refused (the server fails closed) with an answer that says nothing of
// the repository. The server asks once when the request begins and asks again with the request's original Access if a decision's
// StartBy has passed before Git starts. The context ends no later than the request's total time, and the request does not wait
// for an Authorizer past it, whether or not it heeds the context.
type Authorizer interface {
	Authorize(ctx context.Context, a Access) (Decision, error)
}

// RefUpdate is one command a push asks Git to apply to a ref. Old and New are object ids in hex; the all-zero id stands for no
// object, so a create command has a zero Old and a delete command a zero New. An acknowledged command need not have changed a ref:
// deleting a ref that was already absent is one example.
type RefUpdate struct {
	Ref string
	Old string
	New string
}

// Created says the push makes the ref.
func (u RefUpdate) Created() bool { return isZeroID(u.Old) }

// Deleted says the push removes the ref.
func (u RefUpdate) Deleted() bool { return isZeroID(u.New) }

func isZeroID(id string) bool { return id != "" && strings.Trim(id, "0") == "" }

// Push is the ref commands one push asks Git to apply.
type Push struct {
	Organization      uuid.UUID
	Repository        uuid.UUID
	RepositoryVersion int64
	// Caller is the Decision's Caller.
	Caller  string
	Updates []RefUpdate
	// Changed holds, for the refs of Updates that moved from one commit to another, the paths the move changed, as far as the server
	// could read them (see ChangedPaths); a ref it holds nothing for is one whose paths are unknown.
	Changed map[string]ChangedPaths
}

// PushState says what is known of a push once Git has ended, from the status Git reported to the client. It is Git's report, read
// as it passed, and not a record the server holds: nothing here is a transaction the server committed, and a later part of the
// push path, which commits refs inside Git's receive, is the trusted record.
type PushState int

// The three states. The zero PushState is none of them.
const (
	// PushDone says Git's complete report, terminal flush included, acknowledged every command. It does not prove every command
	// changed a ref: Git also acknowledges a no-op.
	PushDone PushState = iota + 1
	// PushRefused says Git's complete report said the pack could not be used or at least one command was refused; Updates holds
	// the commands it acknowledged, if any, and Refused the others.
	PushRefused
	// PushUnknown says Git's report is incomplete, terminal flush included: it was killed, it failed, or the report could not be
	// read. Refs may or may not have moved. Updates holds the commands Git acknowledged before it stopped, Refused those it
	// reported as refused, and Unknown the rest.
	PushUnknown
)

// String is the name of the state.
func (p PushState) String() string {
	switch p {
	case PushDone:
		return "done"
	case PushRefused:
		return "refused"
	case PushUnknown:
		return "unknown"
	}
	return "none"
}

// PushResult is what a push came to, as Git reported it. Push.Updates holds the commands Git acknowledged with "ok", not refs
// independently confirmed to have changed.
type PushResult struct {
	Push
	State PushState
	// Refused are the refs Git reported as refused, and Unknown the refs it said nothing of before it stopped.
	Refused []RefUpdate
	Unknown []RefUpdate
}

// A Notifier is told after a push, with what Git reported: the commands it acknowledged, the ones it refused and, when its report
// is incomplete (terminal flush included), the ones whose fate is not known. A push with no acknowledged commands and nothing
// unknown is not reported at all. It is called after Git has finished, whether or not the client is still there to hear, and before
// the request ends. An error is logged and changes nothing.
//
// The notice describes Git's report, read from the answer it sent the client; it is not a record the server committed, and a
// Notifier that must record a push before the client hears of it cannot be built on this: it needs the commit point inside Git's
// receive, which is a later part of the push path.
type Notifier interface {
	PushReceived(ctx context.Context, r PushResult) error
}

// A Gate is the hook point for the rules that refuse a push, and the only one. It is called with the refs a push asks to move,
// after the request has been read as far as the names and ids of the refs and before Git is started, so nothing of the push has
// been stored. It can therefore judge names (a namespace that may not be pushed, the deletion of a branch) and not objects
// (whether an update is a fast-forward, what a commit contains, how large a file is): rules that need objects belong in a check
// inside Git's receive, which sees the pushed objects while they are still held apart, and are a later part of the push path.
//
// A *Refusal refuses the push with its message, which the pusher is shown. Any other error is a failure to judge, and the push
// is refused without saying why. The context the Gate is given ends with the request's time, and the request does not wait for a
// Gate past it, whether or not the Gate heeds it. A nil Gate allows every push.
type Gate interface {
	BeforePush(ctx context.Context, p Push) error
}

// Refusal is an error that refuses a push in words the pusher is shown.
type Refusal struct{ Message string }

// Error is the message.
func (r *Refusal) Error() string { return r.Message }

// Transport names the way a request arrived, for an Observation.
const (
	TransportHTTPS = "https"
	TransportSSH   = "ssh"
	TransportAPI   = "api" // a commit the server made of files it was given (see PublishWrite)
)

// Outcome says how a request ended, for an Observation. The set is closed, so it can label a metric.
type Outcome string

// The outcomes of a request.
const (
	OutcomeOK         Outcome = "ok"
	OutcomeDenied     Outcome = "denied"
	OutcomeNotFound   Outcome = "not_found"
	OutcomeBadRequest Outcome = "bad_request"
	OutcomeTooLarge   Outcome = "too_large"
	OutcomeBusy       Outcome = "busy"
	OutcomeTimeout    Outcome = "timeout"
	OutcomeCanceled   Outcome = "canceled"
	OutcomeRefused    Outcome = "refused"
	OutcomeLimited    Outcome = "rate_limited"
	OutcomeError      Outcome = "error"
	// OutcomeRefsRefused is a push whose Git process ended well and whose report said a ref, or the whole pack, was refused.
	OutcomeRefsRefused Outcome = "refs_refused"
	// OutcomeUnknown is a push whose Git process ended without a complete report and for which no other outcome says why: the
	// refs may or may not have moved.
	OutcomeUnknown Outcome = "unknown"
)

// Observation is what one request came to, reported to an Observer whatever way it ended, a refusal before any Git ran included.
// A transport other than HTTPS reports the same thing with its own Transport, so one metric and one audit of reads covers them all.
type Observation struct {
	Transport string
	// Service is "upload-pack" or "receive-pack"; Advertise says it was the request for the refs that comes before.
	Service   string
	Advertise bool
	Outcome   Outcome
	// Status is the HTTP status sent.
	Status       int
	Duration     time.Duration
	BytesIn      int64
	BytesOut     int64
	Organization uuid.UUID
	Repository   uuid.UUID
	Caller       string
	Verdict      Verdict
	// Push is what is known of a push's refs, from Git's report, whatever the Outcome says of why the request ended: a push that
	// timed out after the pack was received is PushUnknown, and the Outcome is timeout. It is zero for every other request.
	Push PushState
	// Client is the address the request came from, as the server believes it: for the log, and never a label of a count.
	Client netip.Addr
}

// An Observer receives an Observation of every request. It must not block.
type Observer interface {
	Observe(o Observation)
}
