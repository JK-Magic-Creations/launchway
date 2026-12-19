package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// Options are what the endpoint is made with. Everything has a default except the clock.
type Options struct {
	Clock clock.Clock
	// Name is what the server calls itself in the protocol; the default is launchway.
	Name string
	// Origins are the origins a browser may call from: a request with an Origin header that is not in the list is refused (a program
	// sends none). The default is no origin.
	Origins []string
	// PerToken is how many calls one token may have in progress (4), and Ceiling how many one server instance may (32). Both count in
	// the process that serves the call: each instance of the server has its own.
	PerToken, Ceiling int
	// MaxAnswer is the most of the answer of an operation that is kept (1 MiB, the size of a request the door takes): a larger answer
	// is refused, and the caller is told to ask for less. AnswerBudget is how many bytes of answers the calls in progress of this
	// instance may reserve between them (Ceiling times MaxAnswer).
	MaxAnswer, AnswerBudget int64
	// ListTTL is how long the tools a token may list are kept (30 seconds), and ListCap how many such lists are kept (4096).
	ListTTL time.Duration
	ListCap int
}

// Endpoint is the tools endpoint: it implements api.MCPEndpoint.
type Endpoint struct {
	opts  Options
	gate  *gate
	cache *listCache

	// set is the tools of the contract the server runs, made when the server started (Prepare) and read by every request with no lock.
	set atomic.Pointer[toolSet]
	// rebuild serialises the making of a set for a contract the endpoint was not prepared for, which only a test does.
	rebuild sync.Mutex
}

var (
	_ api.MCPEndpoint = (*Endpoint)(nil)
	_ api.MCPPreparer = (*Endpoint)(nil)
)

// New makes the endpoint.
func New(opts Options) *Endpoint {
	if opts.Name == "" {
		opts.Name = "launchway"
	}
	if opts.PerToken <= 0 {
		opts.PerToken = 4
	}
	if opts.Ceiling <= 0 {
		opts.Ceiling = 32
	}
	if opts.MaxAnswer <= 0 {
		opts.MaxAnswer = 1 << 20
	}
	if opts.AnswerBudget <= 0 {
		opts.AnswerBudget = int64(opts.Ceiling) * opts.MaxAnswer
	}
	if opts.ListTTL <= 0 {
		opts.ListTTL = 30 * time.Second
	}
	if opts.ListCap <= 0 {
		opts.ListCap = 4096
	}
	return &Endpoint{opts: opts, gate: newGate(opts.PerToken, opts.Ceiling, opts.MaxAnswer, opts.AnswerBudget), cache: newListCache(opts.Clock, opts.ListTTL, opts.ListCap)}
}

// Prepare makes the tools of the contract once, when the server is made. It fails, and the server does not start, on a contract that
// cannot be made into tools (ErrTools).
func (e *Endpoint) Prepare(text []byte, version string) error {
	set, err := buildTools(text, version)
	if err != nil {
		return err
	}
	e.set.Store(set)
	return nil
}

// tools returns the tools of the contract the server runs. A request takes no lock: the set was made by Prepare.
func (e *Endpoint) tools(in *api.Inner) (*toolSet, error) {
	if set := e.set.Load(); set != nil && set.version == in.ContractVersion() {
		return set, nil
	}
	e.rebuild.Lock()
	defer e.rebuild.Unlock()
	text, err := in.Contract()
	if err != nil {
		return nil, err
	}
	if err = e.Prepare(text, in.ContractVersion()); err != nil {
		return nil, err
	}
	return e.set.Load(), nil
}

// refusedEdge refuses a request that a browser made for another site or with its cookies: the endpoint takes a bearer token alone.
func (e *Endpoint) refusedEdge(edge api.Edge) *api.Error {
	switch {
	case edge.Cookies:
		return api.NewError("invalid_request", "Cookies are not accepted on this endpoint. Use an Authorization header alone.")
	case edge.Origins > 1 || (edge.Origins == 1 && !slices.Contains(e.opts.Origins, edge.Origin)):
		return api.NewError("forbidden", "This origin may not use this endpoint.")
	}
	return nil
}

// Serve answers one message.
func (e *Endpoint) Serve(ctx context.Context, in *api.Inner, body []byte) (int, []byte, error) {
	if refusal := e.refusedEdge(in.Edge()); refusal != nil {
		return 0, nil, refusal
	}
	release, limited := e.gate.enter(in.Principal().TokenRef.String())
	if limited != nil {
		return 0, nil, limited
	}
	defer release()
	m, k, bad := read(body)
	if bad != nil {
		return reply(http.StatusOK, *bad)
	}
	if k != kindRequest {
		return http.StatusAccepted, nil, nil
	}
	status, a := e.dispatch(ctx, in, m)
	if status == http.StatusBadRequest {
		// The specification asks for 400 on a version it does not speak; the door writes it, as it writes every refusal.
		return 0, nil, api.NewError("invalid_request", a.Error.Message)
	}
	return reply(status, a)
}

func reply(status int, a answer) (int, []byte, error) {
	out, err := json.Marshal(a)
	if err != nil {
		return 0, nil, api.NewError("internal_error", "The answer could not be written.").WithCause(err)
	}
	return status, out, nil
}

// dispatch finds the version of a request and answers its method.
func (e *Endpoint) dispatch(ctx context.Context, in *api.Inner, m message) (int, answer) {
	cv := in.ContractVersion()
	if m.Method == "initialize" {
		if h := in.Edge().ProtocolVersion; h != "" && !slices.Contains(versions(), h) {
			return http.StatusBadRequest, fail(m.ID, codeInvalidRequest, "The protocol version is not supported.")
		}
		return http.StatusOK, e.initialize(m, cv)
	}
	v, status, bad := versionOf(m, in.Edge().ProtocolVersion)
	if bad != nil {
		return status, *bad
	}
	switch m.Method {
	case "ping":
		return http.StatusOK, succeed(m.ID, e.finish(v, cv, map[string]any{}))
	case "server/discover":
		return http.StatusOK, e.discover(m, v, cv)
	case "tools/list", "tools/call":
		return http.StatusOK, e.tool(ctx, in, m, v, cv)
	}
	return http.StatusOK, fail(m.ID, codeNoMethod, "The method is not known.")
}

func (e *Endpoint) tool(ctx context.Context, in *api.Inner, m message, v, cv string) answer {
	set, err := e.tools(in)
	if err != nil {
		return fail(m.ID, codeInternal, "The tools could not be made.")
	}
	if m.Method == "tools/call" {
		return e.call(ctx, in, set, m, v, cv)
	}
	tools, err := e.listed(ctx, in, set)
	if err != nil {
		return fail(m.ID, codeInternal, "The tools could not be listed.")
	}
	return e.listResult(m, v, tools, cv)
}
