package engine

import (
	"fmt"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// needOrganization refuses a Runner whose Organization the caller did not say: it is never served as some other
// Organization's, and never answered as "no work", which would hide the mistake.
//
// It also refuses every Organization but the default one. The tables the take calls read (runs, steps, leases, the command and
// inspection queues) carry no Organization until the Flight tables get base_id (stage S2.2), so a Runner of another
// Organization would be offered the default Organization's work if a caller ever reached the engine without the API's own
// check (noWorkHere). The engine says no itself until then; S2.2, which makes those reads Organization-scoped, lifts this.
func (e *Engine) needOrganization(r RunnerInfo) error {
	if !r.Scope.Valid() {
		return fmt.Errorf("%w: the runner has no Organization (RunnerInfo.Scope)", ErrInvalid)
	}
	if r.Scope != e.scope0() {
		return fmt.Errorf("%w: the Flight engine serves only the default Organization's work until its tables carry an Organization", ErrInvalid)
	}
	return nil
}

// How the engine learns the Organization (docs/development/the-wall.md, "The engine knows the Organization"). The carrier is
// an explicit store.Scope, and every entry point has one of five sources, so that nothing is looked up on the hot paths:
//
//   - An API request: the engine method takes the request's Scope as its first parameter (the handler passes s.baseScope(r)).
//   - A Runner call: RunnerInfo.Scope, set by the server from how the Runner authenticated (callerInfo); the calls a Runner
//     makes by lease ID (Start, Heartbeat, Finish, ...) take the Scope its request was routed to.
//   - Intake of an event or a push: the Scope of the source (the forge's, the event source's) is the parameter.
//   - A schedule tick or a background sweep: eachFlightScope, which walks the Organizations whose Flights the sweep reaches.
//   - A continuation inside a command: the command's own Scope (cmd.scope), which its transaction was bound to when it began.
//
// Until the Flight tables carry base_id (stage S2.2) every Flight is the default Organization's, so the Flight sweeps walk that
// one Organization. That is the single place S2.2 changes to ForEachBase; nothing else that sweeps needs to learn it.

// eachFlightScope calls fn for each Organization that has Flights this server must look after.
func (e *Engine) eachFlightScope(fn func(sc store.Scope)) {
	fn(e.scope0())
}
