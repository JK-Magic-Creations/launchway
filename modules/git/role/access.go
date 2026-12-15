package role

import (
	"context"
	"net/http"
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
	// RemoteAddr is the address of the peer, as the HTTP server saw it.
	RemoteAddr string
	// Secure says the request came over TLS. A server behind a proxy that ends TLS sees false and decides for itself whether to
	// trust the proxy.
	Secure bool
}

// Decision is the answer to an Access.
type Decision struct {
	Verdict Verdict
	// Caller names who is calling, for the share of the server one caller may take and for the notification of a push. The
	// empty string means no one has signed in: an anonymous caller, who is answered with a request to sign in when the verdict is
	// Deny or NotFound, and is never told which.
	Caller string
}

// An Authorizer decides whether a request may go on. It is the only place a permission is read: this package has none of its
// own. An error is a failure to decide, and the request is refused (the server fails closed) with an answer that says nothing of
// the repository.
type Authorizer interface {
	Authorize(ctx context.Context, a Access) (Decision, error)
}

// RefUpdate is one ref a push moves. Old and New are object ids in hex; the all-zero id stands for no object, so a ref that is
// created has a zero Old and one that is deleted has a zero New.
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

// Push is the refs one push moves.
type Push struct {
	Organization uuid.UUID
	Repository   uuid.UUID
	// Caller is the Decision's Caller.
	Caller  string
	Updates []RefUpdate
}

// A Notifier is told after a push. Updates holds only the refs Git reported as updated: a ref it refused is not in the list, and a
// push that moved nothing is not reported at all. It is called after Git has finished and before the request ends, so the
// refs have moved when it runs. An error is logged and changes nothing: the push is done, and the client has been told so.
//
// A Notifier that must record a push before the client hears of it cannot be built on this: it needs the commit point inside
// Git's receive, which is a later part of the push path.
type Notifier interface {
	PushReceived(ctx context.Context, p Push) error
}

// A Gate is the hook point for the rules that refuse a push, and the only one. It is called with the refs a push asks to move,
// after the request has been read as far as the names and ids of the refs and before Git is started, so nothing of the push has
// been stored. It can therefore judge names (a namespace that may not be pushed, the deletion of a branch) and not objects
// (whether an update is a fast-forward, what a commit contains, how large a file is): rules that need objects belong in a check
// inside Git's receive, which sees the pushed objects while they are still held apart, and are a later part of the push path.
//
// A *Refusal refuses the push with its message, which the pusher is shown. Any other error is a failure to judge, and the push
// is refused without saying why. A nil Gate allows every push.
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
	OutcomeError      Outcome = "error"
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
}

// An Observer receives an Observation of every request. It must not block.
type Observer interface {
	Observe(o Observation)
}
