// Package entry is the small part of the records part that other parts hold: the words an entry is made of, the kinds a part
// declares, the Recorder that writes an entry in the transaction of the change it records, and a Recorder for the tests of
// those parts. It imports nothing of the kernel but the tenancy door and the clock, so the API framework, blob storage and
// the writer of entries (kernel/records) never import each other in a cycle.
//
// A part never says who acted or which request it was: the door that authenticated the caller puts the Actor and the Call in
// the context (WithActor, WithCall), and Record reads them from there, so a part cannot write an entry in another's name.
package entry

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Kind names what happened, in the grammar of a declared kind: lower-case words joined by dots, the first of which is the
// part that declares it ("blob.object.tombstoned"). A call site names a kind with a constant.
type Kind string

// Outcome says how the thing ended. The zero value means succeeded.
type Outcome string

// The outcomes.
const (
	Succeeded Outcome = "succeeded"
	Denied    Outcome = "denied"
	Failed    Outcome = "failed"
)

// Resolved is the outcome with the zero value read as Succeeded.
func (o Outcome) Resolved() Outcome {
	if o == "" {
		return Succeeded
	}
	return o
}

// Valid says whether the outcome is one of the three (or the zero value).
func (o Outcome) Valid() bool {
	switch o.Resolved() {
	case Succeeded, Denied, Failed:
		return true
	}
	return false
}

// ActorKind says what kind of party acted.
type ActorKind string

// The kinds of actor.
const (
	ActorPerson   ActorKind = "person"
	ActorService  ActorKind = "service"
	ActorStation  ActorKind = "station"
	ActorAgent    ActorKind = "agent"
	ActorSystem   ActorKind = "system"
	ActorOperator ActorKind = "operator"
	ActorVendor   ActorKind = "vendor"
	// ActorRole is a replica of a role server, acting with the key it enrolled.
	ActorRole ActorKind = "role"
	// ActorDeployKey is a deploy key of an Organization: a program that reaches Git over SSH with a key the Organization added.
	ActorDeployKey ActorKind = "deploy_key"
	// ActorItem is the read credential of one item of work, made for the Station that holds it: it reads one repository over HTTPS and nothing
	// else, and ends with the item.
	ActorItem ActorKind = "item"
)

// The ways an actor reached the platform (Actor.Via).
const (
	ViaSession = "session"
	ViaToken   = "token"
	ViaOAuth   = "oauth"
	ViaMCP     = "mcp"
	ViaStation = "station"
	ViaConsole = "console"
	ViaJob     = "job"
	ViaCell    = "cell"
	// ViaRole is a replica's signed call.
	ViaRole = "role"
)

// Actors lists the kinds of actor, and Vias the ways they come in.
func Actors() []ActorKind {
	return []ActorKind{ActorPerson, ActorService, ActorStation, ActorAgent, ActorSystem, ActorOperator, ActorVendor, ActorRole, ActorDeployKey, ActorItem}
}

// Vias lists the ways an actor reaches the platform.
func Vias() []string {
	return []string{ViaSession, ViaToken, ViaOAuth, ViaMCP, ViaStation, ViaConsole, ViaJob, ViaCell, ViaRole}
}

// Actor is who did it, as the authenticator knows them. Ref is an opaque principal id, never a name; it is zero only for the
// system itself.
type Actor struct {
	Kind ActorKind
	Ref  uuid.UUID
	// OnBehalfOf is the person an agent or a service acted for.
	OnBehalfOf uuid.UUID
	// Via is how the actor came in: one of the Via constants.
	Via string
	// TokenRef says which credential was used (its id, never its value).
	TokenRef uuid.UUID
	// Delegated says the token holds a delegation that covers what is being done. It is not recorded with the actor: each use of a
	// delegation has a record of its own.
	Delegated bool
}

// DrivenByAgent says whether an agent does what the actor is recorded for: the actor is one, or came in through the tools endpoint, which
// is an agent's whoever holds the credential, or decides under a person's delegation. What a person may do because of who they are (a decision, a bypass of a rule) is not an
// agent's to do for them.
func (a Actor) DrivenByAgent() bool { return a.Kind == ActorAgent || a.Via == ViaMCP || a.Delegated }

// InPerson says whether a person who is signed in does it: not a token of theirs, which may be in anybody's or anything's hands, and not an
// agent that acts for them.
func (a Actor) InPerson() bool { return a.Kind == ActorPerson && a.Via == ViaSession }

type actorKey struct{}

// WithActor returns a context that carries who is acting. Only the code that authenticated the caller calls it.
func WithActor(ctx context.Context, a Actor) context.Context {
	ctx = context.WithValue(ctx, actorKey{}, a)
	return withCellCaller(ctx)
}

// ActorFrom returns the actor a context carries.
func ActorFrom(ctx context.Context) (Actor, bool) {
	a, ok := ctx.Value(actorKey{}).(Actor)
	return a, ok
}

// Call is the request an entry was made in, stamped on every entry of the transaction. Method is part of what the door knows
// of the request; the operation names it, so only the operation and the request id are kept with an entry.
type Call struct{ Operation, Method, Request string }

type callKey struct{}

// WithCall returns a context that carries the request being served.
func WithCall(ctx context.Context, c Call) context.Context {
	ctx = context.WithValue(ctx, callKey{}, c)
	return withCellCaller(ctx)
}

// withCellCaller names, for the installation's trail, the actor and the call the context carries, so the global work done in
// this context is recorded in the same name as the entries of the ledger.
func withCellCaller(ctx context.Context) context.Context {
	a, _ := ActorFrom(ctx)
	c, _ := CallFrom(ctx)
	return tenancy.WithCellCaller(ctx, tenancy.CellCaller{Kind: string(a.Kind), Ref: a.Ref, Operation: c.Operation, Request: c.Request})
}

// CallFrom returns the call a context carries.
func CallFrom(ctx context.Context) (Call, bool) {
	c, ok := ctx.Value(callKey{}).(Call)
	return c, ok
}

// Ref names a thing an entry is about: what kind of thing, and its id.
type Ref struct {
	Kind string
	ID   uuid.UUID
}

// Entry is one fact to record. What it leaves out (who acted, which request, when, its id and its Organization) the Recorder
// takes from the context, the clock and the transaction.
type Entry struct {
	Kind    Kind
	Target  Ref
	Outcome Outcome
	// Facts are the fields the kind declares, with the declared types: string, int64, bool, uuid.UUID or time.Time.
	Facts map[string]any
	// Private and Subject are for personal and customer-content fields kept apart and sealed. They are not available yet:
	// an entry that sets them is refused (ErrPrivateNotAvailable).
	Private map[string]any
	Subject uuid.UUID
	// Change and Decision belong to kinds under change control. They are not available yet (ErrControlledNotAvailable).
	Change   uuid.UUID
	Decision uuid.UUID
}

// Recorder writes entries in the caller's transaction. An error means the entry is not written, and the caller must fail its
// transaction, so a change and its record stand or fall together.
type Recorder interface {
	// Record writes e in tx, which must be the transaction of the scope's Organization.
	Record(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e Entry) error
	// EndCall writes the one api.call entry of a call that changed something. The API door calls it once, after the handler
	// and before the commit, when the end of the call's unit of work found that the transaction wrote (kernel/work), and never
	// for a call that wrote nothing or replayed a stored answer: no handler says whether it changed anything.
	EndCall(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error
}

// CellEntry is one record of the installation's own work, kept apart from every Organization's ledger. See CellRecorder.
type CellEntry = tenancy.CellEntry

// CellRecorder writes the installation's trail of global work. Only the tenancy part and the operator part of the jobs hold one.
type CellRecorder = tenancy.CellRecorder

// The errors a Recorder gives. Match them with errors.Is.
var (
	// ErrUndeclared means the kind is not declared by any part (or the registry is not frozen yet).
	ErrUndeclared = errors.New("entry: the kind is not declared")
	// ErrNotAllowedField means a fact the kind does not declare, or one of another type than it declares.
	ErrNotAllowedField = errors.New("entry: a fact the kind does not declare, or of another type")
	// ErrNotInTx means there is no transaction to write in.
	ErrNotInTx = errors.New("entry: no transaction")
	// ErrWrongOrganization means the transaction is not the scope's Organization's.
	ErrWrongOrganization = errors.New("entry: the transaction is not the scope's Organization's")
	// ErrNoActor means the context carries no valid actor.
	ErrNoActor = errors.New("entry: no actor in the context")
	// ErrNoCall means the context carries no request to end, or one that does not name its operation.
	ErrNoCall = errors.New("entry: no call in the context")
	// ErrBadEntry means an entry whose target, outcome or text is not allowed.
	ErrBadEntry = errors.New("entry: the entry is not allowed")
	// ErrTooLarge means facts that do not fit.
	ErrTooLarge = errors.New("entry: the facts are too large")
	// ErrPrivateNotAvailable means Private or Subject was set: the sealed side is not built yet.
	ErrPrivateNotAvailable = errors.New("entry: private fields are not available yet")
	// ErrControlledNotAvailable means a kind under change control, or a Change or Decision: change control is not built yet.
	ErrControlledNotAvailable = errors.New("entry: change control is not available yet")
	// ErrFrozen means a kind was declared after the registry was frozen.
	ErrFrozen = errors.New("entry: the registry is frozen")
	// ErrBadDeclaration means a declaration that breaks the rules of a kind.
	ErrBadDeclaration = errors.New("entry: the declaration is not allowed")
	// ErrDuplicateKind means a kind declared twice.
	ErrDuplicateKind = errors.New("entry: the kind is declared twice")
)
