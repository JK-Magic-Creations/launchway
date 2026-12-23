package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// None is the type of a request or a response that has no body.
type None struct{}

// Module is what a module hands the API: its name, the part of the contract it owns and the handlers of its operations. The
// contract part is merged with the core and the other modules' (a name that is taken is refused); every operation in it must get a
// handler, every handler an operation, and every operation of a module's part a handler of that module, or the server does not
// start. The kernel's module part (kernel/module) makes one from each module's manifest and the handlers it binds when it starts.
type Module interface {
	// Name is the module's name: the owner of the unit of work its handlers are given.
	Name() string
	// Contract is the OpenAPI fragment the module owns: its paths, schemas and parameters, and error codes.
	Contract() contract.Fragment
	// Register binds the module's handlers to its operation ids with Handle and HandleOrg, on a Registry that binds them to the
	// module.
	Register(r *Registry) error
}

// ErrRegistry means a handler cannot be bound: the operation id is taken, or the Registry is closed.
var ErrRegistry = errors.New("api: the handler cannot be registered")

// Registry collects the handlers of the modules, each under the id of the operation of the contract it serves and the name of the
// module that bound it.
type Registry struct {
	bindings map[string]*binding
	module   string
}

// NewRegistry makes an empty Registry, whose handlers belong to the kernel's API part.
func NewRegistry() *Registry { return &Registry{bindings: map[string]*binding{}, module: corePart} }

// corePart is the name the API part's own handlers are bound under.
const corePart = "api"

// RegistryFor returns a view of the Registry that binds handlers to the named module: the unit of work each of them is given is the
// module's, and records only the module's kinds of entry. It, Adopt and Owners are functions, not methods: a module is handed its
// Registry, and could reach a method it does not name (and bind as another module); the rule registry-kernel keeps them to the
// kernel.
func RegistryFor(r *Registry, module string) *Registry {
	return &Registry{bindings: r.bindings, module: module}
}

// Adopt binds every handler bound on another Registry (a module's own, made with RegistryFor(NewRegistry(), ...)) into r, under the
// module that Registry is for. A handler the other Registry holds under another module's name (bound through a view RegistryFor
// made of it), or an operation id bound in both, is refused.
func Adopt(r, from *Registry) error {
	for id, b := range from.bindings {
		if b.module != from.module {
			return fmt.Errorf("%w: operation %s was bound as module %s on the registry of module %s", ErrRegistry, id, b.module, from.module)
		}
		if _, taken := r.bindings[id]; taken {
			return fmt.Errorf("%w: operation %s already has a handler", ErrRegistry, id)
		}
		r.bindings[id] = b
	}
	return nil
}

// Owners maps each bound operation id to the module that bound it.
func Owners(r *Registry) map[string]string {
	out := make(map[string]string, len(r.bindings))
	for id, b := range r.bindings {
		out[id] = b.module
	}
	return out
}

// invoker runs a handler: it reads the body into the handler's input type and calls it, and returns the value to send.
type invoker func(ctx context.Context, call *OrgCall, body []byte, hasBody bool) (any, error)

// binding is a handler as the server keeps it, with what is needed to prove it agrees with the contract.
type binding struct {
	// raw says the handler takes the body as Bytes (HandlePartBytes), and file that it answers with a File (HandleOrgFile).
	raw, file bool
	// upload says the handler reads the body as an Upload (HandleOrgUpload), which is kept outside memory.
	upload bool
	// within is the time of a slow file (HandleOrgSlowFile), zero otherwise.
	within time.Duration
	// asks are the operations the handler asks whether the caller could call (AlsoAsks).
	asks []string
	// holds are the permissions the handler asks whether the caller holds (AlsoHolds).
	holds  []string
	module string
	scope  string
	run    invoker
	// stream is set for the handler of a streaming operation; serve is then the handler and run, checkIn and checkOut are nil.
	stream bool
	serve  func(ctx context.Context, call *StreamCall, st *Stream) error
	// checkIn reads an example of a request body into the handler's input type, strictly.
	checkIn func(example any) error
	// checkOut reads an example of a response body into the handler's output type, strictly, and compares what it writes
	// back with the example.
	checkOut func(example any) error
}

// OrgCall is what a handler of an Organization route is given: the call, and the unit of work of the handler's module, made
// for the Organization of the route before the handler runs and ended when it returns. The unit's transaction is the one the door
// opened (read-only for a safe method); the handler uses it for its queries, records what it changes with the unit, and has no
// way to name another Organization or open another transaction.
type OrgCall struct {
	*Call
	// Unit is the unit of work of the call.
	Unit *work.Unit
	// scope is the Organization of the call, which only the kernel parts' form of the call (PartCall) hands out.
	scope tenancy.Scope
	// upload is the body of an operation of HandleOrgUpload.
	upload Upload
}

// PartCall is what the handler of a kernel part's operation inside an Organization is given (HandlePart): the call and its unit,
// and the unit's transaction and the Organization's Scope, which a part of the kernel (the identity part) passes to its own
// functions. Only the kernel parts the server composes name it (rule part-call); a module's handler gets an OrgCall, which hands
// out neither. The transaction is the unit's guarded handle: it refuses every statement once the handler returns, and the
// database checks it at its commit like a module's.
type PartCall struct {
	*OrgCall
	Tx    tenancy.Tx
	Scope tenancy.Scope
}

// Handle binds the handler of an operation that is not inside an Organization (x-launchway-scope: global), such as a route
// that needs no sign-in or one that lists what the caller belongs to. It is the separate, explicit class for routes that cross
// Organizations: such a handler gets no transaction and no Scope. The input is decoded strictly from the request body
// (None when the operation takes none), and the output is written as the response body.
func Handle[In, Out any](r *Registry, operationID string, fn func(ctx context.Context, call *Call, in In) (Out, error)) error {
	run := func(ctx context.Context, oc *OrgCall, body []byte, hasBody bool) (any, error) {
		in, err := decodeInput[In](body, hasBody)
		if err != nil {
			return nil, err
		}
		return fn(ctx, oc.Call, in)
	}
	return bind[In, Out](r, operationID, "global", run)
}

// HandleOrg binds the handler of an operation inside an Organization (x-launchway-scope: organization). The handler is run
// by the server inside a transaction bound to the Organization of the route, after the caller was authenticated, the
// Organization was found, the caller was allowed to use it and the request was checked against the contract.
func HandleOrg[In, Out any](r *Registry, operationID string, fn func(ctx context.Context, call *OrgCall, in In) (Out, error)) error {
	run := func(ctx context.Context, oc *OrgCall, body []byte, hasBody bool) (any, error) {
		in, err := decodeInput[In](body, hasBody)
		if err != nil {
			return nil, err
		}
		return fn(ctx, oc, in)
	}
	return bind[In, Out](r, operationID, "organization", run)
}

// HandlePart is HandleOrg for an operation of a kernel part, whose handler is given a PartCall (rule part-call).
func HandlePart[In, Out any](r *Registry, operationID string, fn func(ctx context.Context, call *PartCall, in In) (Out, error)) error {
	run := func(ctx context.Context, oc *OrgCall, body []byte, hasBody bool) (any, error) {
		in, err := decodeInput[In](body, hasBody)
		if err != nil {
			return nil, err
		}
		return fn(ctx, &PartCall{OrgCall: oc, Tx: oc.Unit.Tx(), Scope: oc.scope}, in)
	}
	return bind[In, Out](r, operationID, "organization", run)
}

// Bytes is the body of a request of an operation of bytes (class bytes, x-launchway-body: bytes): the bytes as they arrived, within the
// class's size, and their SHA-256 in lower-case hexadecimal, which the server has checked against the bytes before the handler runs.
type Bytes struct {
	Data   []byte
	SHA256 string
}

// HandlePartBytes is HandlePart for an operation of bytes, whose handler is given the body as Bytes and the answer is JSON. The
// handler decides in its unit, and may have the server run the move of the bytes after the unit has ended (Later).
func HandlePartBytes[Out any](r *Registry, operationID string, fn func(ctx context.Context, call *PartCall, in Bytes) (Out, error)) error {
	run := func(ctx context.Context, oc *OrgCall, body []byte, _ bool) (any, error) {
		return fn(ctx, &PartCall{OrgCall: oc, Tx: oc.Unit.Tx(), Scope: oc.scope}, Bytes{Data: body, SHA256: oc.values["bytes:sha256"]})
	}
	if err := bind[Bytes, Out](r, operationID, "organization", run); err != nil {
		return err
	}
	r.bindings[operationID].raw = true
	return nil
}

// bodyFits checks that the handler takes the body as the contract says it is sent. An Upload is a member's: it is kept outside
// memory, and a Station's and a role server's bytes are bound to their credential, which reads them whole.
func (b *binding) bodyFits(op contract.Operation) error {
	switch {
	case b.raw != (op.Body != nil && op.Body.Raw):
		return errors.New("the handler and the contract disagree on whether the body is bytes")
	case b.upload && (op.Credential == CredentialStation || op.Credential == CredentialRole):
		return errors.New("an upload is for a member: a Station's bytes are bound to its credential, which reads them whole")
	}
	return nil
}

// Upload is the body of an upload to an operation of bytes: its size, which the server bounded before it read the first byte, its
// SHA-256 in lower-case hexadecimal, which the server has checked against all of it before the handler runs, and its content, which
// is kept outside memory and is gone when the request ends.
type Upload struct {
	Size    int64
	SHA256  string
	content io.ReaderAt
}

// Reader reads the content from its start.
func (u Upload) Reader() io.Reader { return io.NewSectionReader(u.content, 0, u.Size) }

// HandleOrgUpload binds an operation of bytes of an Organization, for a member, whose handler reads the content rather than being
// handed it, so that no handler holds a whole file.
func HandleOrgUpload[Out any](r *Registry, operationID string, fn func(ctx context.Context, call *OrgCall, in Upload) (Out, error)) error {
	run := func(ctx context.Context, oc *OrgCall, _ []byte, _ bool) (any, error) {
		return fn(ctx, oc, oc.upload)
	}
	if err := bind[Upload, Out](r, operationID, "organization", run); err != nil {
		return err
	}
	r.bindings[operationID].raw = true
	r.bindings[operationID].upload = true
	return nil
}

// Later has the server run fn once the unit of the call has ended and committed, and answer with what it returns in place of what the
// handler returned. It is for the work that must not hold the unit's transaction: bytes moving to or from the store. fn is run
// under the class's time and the call's context; its error is the call's. It is a function of the kernel, not a method of Call, so a
// module does not reach it.
func Later(c *Call, fn func(ctx context.Context) (any, error)) { c.later = fn }

// KeepAndRefuse has the server answer with the error once the unit of the call has committed. An error a handler returns undoes what the unit
// wrote; this one keeps it, such as the entry of a refusal. The handler then returns no error.
func KeepAndRefuse(c *OrgCall, err error) { c.refusal = err }

// LaterUnitTime is how long the second unit of a call may take (LaterUnit).
const LaterUnitTime = 10 * time.Second

// LaterUnit is Later for work whose end is to be recorded: once the unit of the call has committed, the server runs away with no transaction
// open, and then record in a second unit of the same call, and answers with what record returns in place of what the handler returned. It is
// for a change that is made outside the database (a ref of Git), which can neither be made in a transaction nor be left without its record.
//
// What record may assume. The first unit committed, and away returned no error. Its unit is of the same Organization, module, principal and
// request as the first, so its entries carry them. The permission the request was given stands and is not asked for again: what away did is
// done, and is to be recorded even if the principal lost the right meanwhile; an away that waits asks for itself before it does it. What the first unit read may have changed since: record reads it
// again, under the locks it needs. It may be run again from the start when the database asks for it, so it does database work only.
//
// When the caller has gone. away has the context of the request, which ends with the caller and with the time of the operation's class; what
// must not be cut in the middle is for away to protect. Once away has returned nil the caller's leaving ends nothing: record runs to its end,
// for LaterUnitTime at most, and only the answer is lost. A server that is stopped does not wait
// for a request whose caller left.
//
// It is not a promise. An error of away is the answer and record is not run; and a server that stops, a database that does not answer and an
// Organization that is suspended or deleted in between all leave away done and nothing recorded. So the first unit always commits a job that
// is run later, that finds out by itself whether away was done, and that does all of what record does: the job alone is enough, and record is
// the same work done sooner. The first of the two to run ends the other's.
//
// The operation changes something, belongs to an Organization and declares x-launchway-idempotency: none, as the answer is not known in the
// unit that would keep it: the server refuses to answer any other. Neither step may leave more work for later. record can take back what the
// first unit left and still answer why (KeepAndRefuse).
func LaterUnit(c *OrgCall, away func(ctx context.Context) error, record func(ctx context.Context, call *OrgCall) (any, error)) {
	c.away, c.record = away, record
}

// LastLook gives a call that used LaterUnit one more look at the database right before away: look runs in a short read-only unit of the same
// Organization, module, principal and request, and away starts when it ends. It is for a change outside the database that something may have
// come to forbid since the first unit read it, such as a rule for the ref that is to be moved. What look finds it keeps for away and record,
// which decide; an error of look is the answer, and neither of them is run. It does not close the gap, it makes it as small as the step from
// one to the other.
func LastLook(c *OrgCall, look func(ctx context.Context, u *work.Unit) error) { c.look = look }

// decodeInput reads the body into the handler's input type; the body has already been checked against the contract.
func decodeInput[In any](body []byte, hasBody bool) (In, error) {
	var in In
	if hasBody {
		if err := decodeStrict(body, &in); err != nil {
			return in, badRequest("The body does not fit the contract.", nil).WithCause(err)
		}
	}
	return in, nil
}

func bind[In, Out any](r *Registry, operationID, scope string, run invoker) error {
	if operationID == "" {
		return fmt.Errorf("%w: an operation id is needed", ErrRegistry)
	}
	if _, taken := r.bindings[operationID]; taken {
		return fmt.Errorf("%w: operation %s already has a handler", ErrRegistry, operationID)
	}
	r.bindings[operationID] = &binding{
		module: r.module, scope: scope, run: run,
		checkIn:  func(example any) error { var in In; return readExample(example, &in, false) },
		checkOut: func(example any) error { var out Out; return readExample(example, &out, true) },
	}
	return nil
}

// readExample writes an example as JSON and reads it into the Go type strictly (an unknown field is an error). With
// roundTrip, what the type writes back must be the example again, so a field the type has no place for, or writes under
// another name, or fails to write, is found.
func readExample[T any](example any, into *T, roundTrip bool) error {
	text, err := json.Marshal(example)
	if err != nil {
		return fmt.Errorf("the example cannot be written: %w", err)
	}
	if derr := decodeStrict(text, into); derr != nil {
		return derr
	}
	if !roundTrip {
		return nil
	}
	back, merr := json.Marshal(into)
	if merr != nil {
		return fmt.Errorf("the type cannot be written: %w", merr)
	}
	if canonical(text) != canonical(back) {
		return errors.New("the type does not write the example back as it is")
	}
	return nil
}

// canonical writes JSON with sorted keys, so two documents with the same content compare equal.
func canonical(data []byte) string {
	var v any
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return string(data)
	}
	out, err := json.Marshal(v)
	if err != nil {
		return string(data)
	}
	return string(out)
}

// operationIDs lists the registered operation ids, sorted.
func (r *Registry) operationIDs() []string {
	out := make([]string, 0, len(r.bindings))
	for id := range r.bindings {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// MismatchKind says how a handler and the contract disagree.
type MismatchKind string

// The kinds of mismatch between the contract and the handlers.
const (
	// MismatchNoHandler: an operation of the contract has no handler.
	MismatchNoHandler MismatchKind = "no-handler"
	// MismatchNoOperation: a handler is bound to an operation id the contract does not have.
	MismatchNoOperation MismatchKind = "no-operation"
	// MismatchScope: the handler is bound as global and the operation is in an Organization, or the other way round.
	MismatchScope MismatchKind = "scope"
	// MismatchOwner: the handler is bound by a module other than the one whose part of the contract declares the operation.
	MismatchOwner MismatchKind = "owner"
	// MismatchStream: the operation is a stream in the contract and its handler is not, or the other way round.
	MismatchStream MismatchKind = "stream"
	// MismatchRequestExample: a request example of the contract cannot be read by the handler's input type.
	MismatchRequestExample MismatchKind = "request-example"
	// MismatchResponseExample: a response example of the contract does not survive being read and written by the handler's output type.
	MismatchResponseExample MismatchKind = "response-example"
)

// Mismatch is one disagreement between the contract and a handler.
type Mismatch struct {
	// Kind says what disagrees.
	Kind MismatchKind
	// Operation is the operation id.
	Operation string
	// Err is what the Go type said about the example, for the example kinds. It is reached with errors.Unwrap and errors.As,
	// never through the text of the mismatch.
	Err error
}

// Error describes the mismatch.
func (m *Mismatch) Error() string { return m.describe() }

func (m *Mismatch) describe() string { return "operation " + m.Operation + ": " + string(m.Kind) }

// Unwrap returns what the Go type said.
func (m *Mismatch) Unwrap() error { return m.Err }

// MismatchError is the refusal to start a server whose handlers and contract disagree. It lists every mismatch, so one run
// shows them all, and it is an ErrRegistry.
type MismatchError struct {
	// Items are the mismatches, in the order of the contract.
	Items []*Mismatch
}

// Error lists the mismatches.
func (e *MismatchError) Error() string {
	parts := make([]string, len(e.Items))
	for i, m := range e.Items {
		parts[i] = m.describe()
	}
	return ErrRegistry.Error() + ": " + strings.Join(parts, "; ")
}

// Is reports that a MismatchError is an ErrRegistry.
func (*MismatchError) Is(target error) bool { return target == ErrRegistry }

// verify proves that the handlers and the contract agree, route by route: no operation without a handler, no handler without
// an operation, the handler's class matching the operation's scope, and every example of the contract readable by the
// handler's Go types (a request example must be read, a response example must be written back unchanged). The handler of an
// operation must be bound by the module that owns it (owners), so a module cannot serve another's operation under its own unit.
func (r *Registry) verify(doc *contract.Document, owners map[string]string) error {
	var found []*Mismatch
	seen := map[string]bool{}
	for _, op := range doc.Operations() {
		seen[op.ID] = true
		b, ok := r.bindings[op.ID]
		if !ok {
			found = append(found, &Mismatch{Kind: MismatchNoHandler, Operation: op.ID})
			continue
		}
		if b.module != owners[op.ID] {
			found = append(found, &Mismatch{Kind: MismatchOwner, Operation: op.ID})
		}
		found = append(found, checkBinding(op, b)...)
	}
	for _, id := range r.operationIDs() {
		if !seen[id] {
			found = append(found, &Mismatch{Kind: MismatchNoOperation, Operation: id})
		}
	}
	if len(found) > 0 {
		return &MismatchError{Items: found}
	}
	return nil
}

func checkBinding(op contract.Operation, b *binding) []*Mismatch {
	var out []*Mismatch
	if b.scope != op.Scope {
		out = append(out, &Mismatch{Kind: MismatchScope, Operation: op.ID})
	}
	if b.stream != (op.Stream != nil) {
		return append(out, &Mismatch{Kind: MismatchStream, Operation: op.ID})
	}
	if b.file != op.BytesAnswer {
		out = append(out, &Mismatch{Kind: MismatchResponseExample, Operation: op.ID, Err: errors.New("the handler and the contract disagree on whether the answer is a file")})
	}
	if err := b.bodyFits(op); err != nil {
		out = append(out, &Mismatch{Kind: MismatchRequestExample, Operation: op.ID, Err: err})
	}
	if b.stream {
		return out
	}
	if op.Body != nil {
		for _, ex := range op.Body.Examples {
			if err := b.checkIn(ex); err != nil {
				out = append(out, &Mismatch{Kind: MismatchRequestExample, Operation: op.ID, Err: err})
			}
		}
	}
	for _, status := range sortedStatuses(op.Responses) {
		resp := op.Responses[status]
		if resp.Problem || resp.Schema == nil {
			continue
		}
		for _, ex := range resp.Examples {
			if err := b.checkOut(ex); err != nil {
				out = append(out, &Mismatch{Kind: MismatchResponseExample, Operation: op.ID, Err: err})
			}
		}
	}
	return out
}

func sortedStatuses(m map[int]contract.Response) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}
