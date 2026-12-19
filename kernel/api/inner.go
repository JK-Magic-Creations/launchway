package api

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"sync"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// MCPEndpoint is the protocol side of the tools endpoint (the operation mcpCall), which the package kernel/api/mcp implements.
// The door has authenticated the caller, counted the request, found the Organization and asked the Authorizer for the permission
// mcp.use before Serve is called, with the message that was sent. It answers with the status and the body of the HTTP answer: a
// body of nil with the status 202 is no body. An error is answered as the door answers any error.
type MCPEndpoint interface {
	Serve(ctx context.Context, in *Inner, message []byte) (status int, body []byte, err error)
}

// MCPPreparer is an endpoint that makes what it needs from the contract once, when the server is made, so that no request does and a
// contract it cannot make tools from stops the server from starting. document is the served contract as JSON.
type MCPPreparer interface {
	Prepare(document []byte, version string) error
}

// innerFact is what a request that the endpoint made in process carries in its context, and nothing outside the process can put
// there: the way the call came in (MCP), the tool and what the client said of itself. A header cannot say any of it.
type innerFact struct {
	tool, client, address string
	// operation is the operation the call was made for: the route that answers must be this one.
	operation string
}

type innerFactKey struct{}

func innerFactOf(ctx context.Context) (innerFact, bool) {
	f, ok := ctx.Value(innerFactKey{}).(innerFact)
	return f, ok
}

type innerKey struct{}

func innerOf(ctx context.Context) *Inner {
	in, ok := ctx.Value(innerKey{}).(*Inner)
	if !ok {
		return nil
	}
	return in
}

// Inner is what the handler of the tools endpoint is given to run a tool: the caller's own credential stays inside it, so no code
// that has it can read, keep or send the token anywhere else. Do runs a request through the whole door again, as the caller, so
// nothing the door does is skipped: authentication, the limits, the Organization, the Authorizer, the unit of work and the ledger.
type Inner struct {
	s             *Server
	authorization string
	address       string
	principal     Principal
	org           tenancy.Organization
	slug          string
	edge          Edge
	once          sync.Once
	text          []byte
	err           error
}

// Edge is the little of the endpoint's own request that the protocol needs: the Origin header, the MCP-Protocol-Version header and
// whether the request carries any cookie. The credential is not among them.
type Edge struct {
	Origin, ProtocolVersion string
	Origins                 int
	Cookies                 bool
}

// Edge is what the endpoint's own request said about itself.
func (in *Inner) Edge() Edge { return in.edge }

// Principal is the caller of the endpoint.
func (in *Inner) Principal() Principal { return in.principal }

// Organization is the id of the Organization of the endpoint's path, and Slug its name in the path.
func (in *Inner) Organization() string { return in.org.ID().String() }

// Slug is the name of the Organization in the path of the endpoint.
func (in *Inner) Slug() string { return in.slug }

// Contract is the contract this server serves, as JSON, and ContractVersion says which one it is: the tools are made from it.
func (in *Inner) Contract() ([]byte, error) {
	in.once.Do(func() { in.text, in.err = in.s.doc.JSON() })
	return in.text, in.err
}

// ContractVersion is a short name of the contract the server runs, which changes whenever the contract does.
func (in *Inner) ContractVersion() string { return in.s.contractVersion() }

// May asks the server's own Authorizer, with the caller, whether the operation may be called in the Organization. A decision is
// never allowed to a call made through MCP, whatever the Authorizer below would say. An error is a failure to find out.
func (in *Inner) May(ctx context.Context, op contract.Operation) (bool, error) {
	err := in.s.cfg.Authorizer.Authorize(ctx, AuthzRequest{Principal: in.principal, OperationID: op.ID, Method: op.Method, Permission: op.Permission, Safety: op.Safety, Organization: in.org, MCP: true})
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, ErrDenied):
		return false, nil
	}
	return false, err
}

// GroupsAuthorization says whether the Authorizer's answer for one operation holds for every operation with the same permission and
// safety, so that a list of tools may ask once for each such group. An Authorizer that reads anything else says so with
// PerOperationAuthorizer and is asked about each tool.
func (in *Inner) GroupsAuthorization() bool { return !decidesPerOperation(in.s.cfg.Authorizer) }

// InnerRequest is a request the endpoint makes for a tool. Path starts with /v1 and is escaped. Only the idempotency key and the
// ETag come from the caller of the tool; nothing else of the client's request is sent on.
type InnerRequest struct {
	// Tool and Client name the tool and what the client called itself, for the log; the client's name is a hint nobody checked.
	Tool, Client string
	// Operation is the id of the operation the tool is. The path is made from the tool's inputs, and a value that equals a literal
	// segment of another route (a pipeline called trash) would reach that route: the door refuses, as not found, a request whose
	// matched route is any other operation.
	Operation      string
	Method, Path   string
	Query          url.Values
	IdempotencyKey string
	IfMatch        string
	Body           []byte
	// MaxAnswer is the most of the answer's body that is kept.
	MaxAnswer int
}

// InnerAnswer is what the door answered: the status, the body up to MaxAnswer (Cut says there was more), the media type and the
// Retry-After the door sent.
type InnerAnswer struct {
	Status     int
	Body       []byte
	Media      string
	RetryAfter string
	Cut        bool
}

// ErrInner means the request could not be built.
var ErrInner = errors.New("api: the request of the tool cannot be made")

// Do runs the request through the whole door and returns its answer. The request is made from nothing here: a method, a path, a
// query and the three headers a tool may set, and the credential the endpoint's own call came with.
func (in *Inner) Do(ctx context.Context, rq InnerRequest) (InnerAnswer, error) {
	if rq.Operation == "" {
		return InnerAnswer{}, ErrInner
	}
	target := rq.Path
	if len(rq.Query) > 0 {
		target += "?" + rq.Query.Encode()
	}
	r, err := http.NewRequestWithContext(context.WithValue(ctx, innerFactKey{}, innerFact{tool: plain(rq.Tool, 64), client: plain(rq.Client, 64), address: in.address, operation: rq.Operation}), rq.Method, target, bytes.NewReader(rq.Body))
	if err != nil {
		return InnerAnswer{}, ErrInner
	}
	r.Header.Set("Authorization", in.authorization)
	r.Header.Set("Accept", "application/json")
	if len(rq.Body) > 0 {
		r.Header.Set("Content-Type", "application/json")
	}
	if rq.IdempotencyKey != "" {
		r.Header.Set("Idempotency-Key", rq.IdempotencyKey)
	}
	if rq.IfMatch != "" {
		r.Header.Set("If-Match", rq.IfMatch)
	}
	rec := &capture{header: http.Header{}, limit: rq.MaxAnswer}
	in.s.ServeHTTP(rec, r)
	return InnerAnswer{Status: rec.status, Body: rec.body.Bytes(), Media: rec.header.Get("Content-Type"), RetryAfter: rec.header.Get("Retry-After"), Cut: rec.cut}, nil
}

// capture is the ResponseWriter of a request made in process: it keeps the first limit bytes of the body.
type capture struct {
	header http.Header
	status int
	body   bytes.Buffer
	limit  int
	cut    bool
}

func (c *capture) Header() http.Header { return c.header }

func (c *capture) WriteHeader(status int) {
	if c.status == 0 {
		c.status = status
	}
}

func (c *capture) Write(p []byte) (int, error) {
	c.WriteHeader(http.StatusOK)
	room := c.limit - c.body.Len()
	switch {
	case room >= len(p):
		c.body.Write(p)
	case room > 0:
		c.body.Write(p[:room])
		c.cut = true
	default:
		c.cut = true
	}
	return len(p), nil
}

func edgeOf(r *http.Request) Edge {
	return Edge{Origin: r.Header.Get("Origin"), Origins: len(r.Header.Values("Origin")), ProtocolVersion: r.Header.Get("MCP-Protocol-Version"), Cookies: len(r.Header.Values("Cookie")) != 0}
}

// plain keeps the printable ASCII of a text, at most n characters: what a client says of itself is shown in a log, and nobody checked it.
func plain(text string, n int) string {
	var out []byte
	for i := 0; i < len(text) && len(out) < n; i++ {
		if c := text[i]; c >= 0x20 && c < 0x7f {
			out = append(out, c)
		}
	}
	return string(out)
}
