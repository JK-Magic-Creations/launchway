package api

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/forwarded"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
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
	// op is the operation of the contract that is served: the kernel's to read (the cookies it may set, the sorts of its pages).
	op contract.Operation

	values   map[string]string
	status   int
	etag     string
	location string
	codec    *CursorCodec
	clk      clock.Clock
	filter   string
	org      string
	platform func(ctx context.Context, fn func(ctx context.Context, tx tenancy.Tx) error) error
	cookies  []string
	address  string
	// delegation is the delegation that covers the request, when one does.
	delegation *Delegation
	reading    forwarded.Reading
	rule       string
	read       entry.Ref
	readFacts  map[string]any
	// later, when set (Later), is run after the unit of the call has ended and gives the answer.
	later func(ctx context.Context) (any, error)
	// refusal, when set (KeepAndRefuse), is the answer once the unit of the call has committed.
	refusal error
	// away and record are the two steps LaterUnit left for after the unit.
	away   func(ctx context.Context) error
	record func(ctx context.Context, call *OrgCall) (any, error)
	// look, when set (LastLook), is run in a read-only unit of its own right before away.
	look func(ctx context.Context, u *work.Unit) error
	// may answers, for each operation the call's operation asks about (AlsoAsks), whether the caller could call it (May).
	may map[string]bool
	// stepped is, for each of those operations, what its step-up says of the caller (SteppedUp).
	stepped map[string]*Error
	// holds answers, for each permission the call's operation asks about (AlsoHolds), whether the caller holds it (Holds).
	holds map[string]bool
	// kept, when set, is what an idempotency key keeps of the answer instead of the answer's body (KeepAnswerAs).
	kept []byte
}

// KeepAnswerAs says what the retry record of an idempotency key keeps of this call's answer: v, in place of the body the handler
// returns, so that an answer that holds a secret shown once is never kept where a retry could read it again. The first answer is
// the handler's own; a retry under the same key gets v. It is a function of the kernel, not a method of Call, so a module does not
// reach it. Without a key nothing is kept and this does nothing.
func KeepAnswerAs(c *Call, v any) error {
	text, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.kept = text
	return nil
}

// ClientAddress is the address the request is counted against by the rate limits: the peer of the connection, or, only when that
// peer is one of Config.TrustedProxies, the client X-Forwarded-For names; an IPv6 address as its /64. A forwarded header from
// any other peer is ignored.
func (c *Call) ClientAddress() string { return c.address }

// ReadingOf is how the call's address was read: who connected, what X-Forwarded-For held and who the client was taken to be.
// It is a function and no method because it is the kernel's: a module is told the client's address and no more.
func ReadingOf(c *Call) forwarded.Reading { return c.reading }

// ProxyRuleOf says in words how this server reads forwarded requests; the kernel's, like ReadingOf.
func ProxyRuleOf(c *Call) string { return c.rule }

// SetReadTarget names what a recorded read (x-launchway-recorded-read) read, for its entry: the entry the caller opened, say. A read
// that names nothing is recorded against its Organization. It has no effect on any other operation.
func (c *Call) SetReadTarget(kind string, id uuid.UUID) { c.read = entry.Ref{Kind: kind, ID: id} }

// SetReadFacts says what a recorded read searched, for its entry: facts of KindRead (ReadFields), ids and declared values only. A
// fact the kind does not declare makes the entry, and so the read, fail.
func (c *Call) SetReadFacts(facts map[string]any) { c.readFacts = facts }

// ErrNoPlatform is what CallPlatform returns on a route that cannot change anything outside an Organization: a safe operation, or a
// server that was given no Config.Platform.
var ErrNoPlatform = errors.New("api: this route has no transaction outside an Organization")

// CallPlatform runs fn in a transaction bound to no Organization, for a global route of the kernel that changes something (an unsafe
// method). It is the only way a global handler reaches the database. The record of the work, which names the caller and the
// operation, is written in the same transaction, so the work and its record commit or fail together and the handler cannot leave
// the record out. It is a function, not a method of the call, so that a module handed a call cannot reach it without naming it;
// the rule call-platform keeps it to the kernel's API part.
func CallPlatform(ctx context.Context, c *Call, fn func(ctx context.Context, tx tenancy.Tx) error) error {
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

// Cookie returns a cookie the contract declares as a parameter of the operation, and says whether the request sent it once. A
// cookie the contract does not declare is not available to a handler, and only the identity part's operations declare any.
func (c *Call) Cookie(name string) (string, bool) {
	v, ok := c.values["cookie:"+name]
	return v, ok
}

// ErrCookie is what SetCookie returns for a cookie the operation does not declare (x-launchway-sets-cookies), or a value that is
// not plain URL-safe text.
var ErrCookie = errors.New("api: the operation does not set this cookie, or its value is not plain")

// SetCookie sets a cookie the operation declares, for life (zero or less removes it). The server chooses every attribute: the
// cookie is sent only over a secure connection (Secure), is out of reach of scripts (HttpOnly), is sent only with requests that
// start on this site (SameSite=Strict), and is the origin's alone (the __Host- name the contract holds it to, the whole path,
// no Domain). The value is URL-safe base64 text of at most 2048 characters: a sealed ceremony is longer than a session's token.
func (c *Call) SetCookie(name, value string, life time.Duration) error {
	if !slices.Contains(c.op.SetsCookies, name) || len(value) > maxCookieValue || !cookieValue().MatchString(value) {
		return ErrCookie
	}
	seconds := int64(max(life, 0) / time.Second)
	if seconds == 0 {
		value = ""
	}
	c.cookies = append(c.cookies, name+"="+value+"; Path=/; Max-Age="+strconv.FormatInt(seconds, 10)+"; Secure; HttpOnly; SameSite=Strict")
	return nil
}

// maxCookieValue is the longest value SetCookie sets.
const maxCookieValue = 2048

// cookieValue is the grammar of a value SetCookie sets: URL-safe base64 and dots.
func cookieValue() *regexp.Regexp { return regexp.MustCompile(`^[A-Za-z0-9_.-]*$`) }
