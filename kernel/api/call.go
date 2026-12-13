package api

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Call is what a handler is told about the request it serves: who made it, which operation it is, the parameters the
// contract declared (already checked against their schemas), and the means to set the status, the ETag and the Location of
// the answer. It carries no http.Request and no ResponseWriter: a handler returns a value and the server writes the answer,
// so a handler that ignores cancellation or panics cannot corrupt a response that was already sent.
type Call struct {
	// RequestID is the id of the request, as sent back in X-Request-Id.
	RequestID string
	// Principal is the verified caller; it is the zero value on a route that needs no authentication.
	Principal Principal
	// Operation is the operation of the contract that is served.
	Operation contract.Operation

	values   map[string]string
	status   int
	etag     string
	location string
	codec    *CursorCodec
	clk      clock.Clock
	filter   string
	org      string
	platform func(ctx context.Context, fn func(ctx context.Context, tx tenancy.Tx) error) error
}

// ErrNoPlatform is what Platform returns on a route that cannot change anything outside an Organization: a safe operation, or a
// server that was given no Config.Platform.
var ErrNoPlatform = errors.New("api: this route has no transaction outside an Organization")

// Platform runs fn in a transaction bound to no Organization, for a global route that changes something (an unsafe method). It is
// the only way a global handler reaches the database. The record of the work, which names the caller and the operation, is written
// in the same transaction, so the work and its record commit or fail together and the handler cannot leave the record out.
func (c *Call) Platform(ctx context.Context, fn func(ctx context.Context, tx tenancy.Tx) error) error {
	if c.platform == nil {
		return ErrNoPlatform
	}
	return c.platform(ctx, fn)
}

// Now is the time, from the clock the server was given.
func (c *Call) Now() time.Time { return c.clk.Now() }

// Path returns a path parameter of the route; it has been checked against its schema.
func (c *Call) Path(name string) string { return c.values["path:"+name] }

// Query returns a query parameter and says whether the request sent it.
func (c *Call) Query(name string) (string, bool) {
	v, ok := c.values["query:"+name]
	return v, ok
}

// QueryInt returns an integer query parameter and says whether the request sent it.
func (c *Call) QueryInt(name string) (int, bool) {
	v, ok := c.values["query:"+name]
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(v)
	return n, err == nil
}

// Header returns a header the contract declares as a parameter, and says whether the request sent it. A header the
// contract does not declare is not available to a handler.
func (c *Call) Header(name string) (string, bool) {
	v, ok := c.values["header:"+strings.ToLower(name)]
	return v, ok
}

// SetStatus sets the status of the answer. It must be a 2xx status the operation declares; the default is the operation's
// lowest 2xx.
func (c *Call) SetStatus(status int) { c.status = status }

// SetETag sets the ETag of the answer, a quoted opaque version of what the answer shows (see ETagOf). On a GET the server
// answers 304 with no body when the request's If-None-Match names it.
func (c *Call) SetETag(etag string) { c.etag = etag }

// SetLocation sets the Location header of the answer, for an operation that creates something.
func (c *Call) SetLocation(location string) { c.location = location }
