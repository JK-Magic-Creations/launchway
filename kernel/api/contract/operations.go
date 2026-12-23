package contract

import (
	"fmt"
	"strconv"
	"strings"
)

// Operation is one operation of the contract, as the server serves it.
type Operation struct {
	// ID is the operation id, the name a handler is registered under.
	ID string
	// Method is the HTTP method, upper case.
	Method string
	// Path is the path template, such as /v1/organizations/{organization}/notes/{note}.
	Path string
	// Summary and Description are the texts of the explorer.
	Summary     string
	Description string
	// Class names the route class (limits). Scope is "organization" or "global". Auth is "required" or "none".
	// Idempotency is "none", "optional" or "required". Concurrency is "none" or "etag" (an update that needs If-Match).
	Class       string
	Scope       string
	Auth        string
	Idempotency string
	Concurrency string
	// ErrorCodes are the codes the operation declares, besides the universal ones.
	ErrorCodes []string
	// Params are the parameters of the path, the query and the headers.
	Params []Param
	// Body is the request body, nil when the operation takes none.
	Body *Body
	// Responses are the declared responses, by status.
	Responses map[int]Response
	// List is set for an operation that returns a page of a list.
	List *ListSpec
	// BytesAnswer says the operation gives a file, not JSON (x-launchway-answer: bytes): its success answer is bytes, in one of the
	// two safe media types, with a Content-Length, and it may be asked for a range of them (a Range header) and is answered 206.
	BytesAnswer bool
	// Stream is set for a long-lived streaming operation (x-launchway-stream); nil for an ordinary request and response.
	Stream *StreamSpec
	// Wait is set for an operation whose answer may say the thing is not there yet (x-launchway-wait): a command line reads the answer's
	// Location again until it no longer does.
	Wait *WaitSpec
	// Ceremony names the step of a passkey ceremony the operation is (x-launchway-ceremony): one of CeremonySteps, the only
	// operations that change something and need no authentication. It is "" for every other operation. Only the identity part's
	// fragment may declare one.
	Ceremony string
	// StepUp is how recent, in seconds, the caller's last passkey assertion must be for the operation to run
	// (x-launchway-step-up); 0 when the operation asks for none.
	StepUp int
	// Delegation says whether a delegation may stand in for the person the operation asks for (x-launchway-delegation); nil for
	// an operation that says nothing, which none may stand in for.
	Delegation *DelegationMark
	// SetsCookies are the cookies the operation may set (x-launchway-sets-cookies); only the identity part's fragment may
	// declare any, and the server sets their attributes.
	SetsCookies []string
	// Permission is the permission the caller needs (x-launchway-permission), in the words <resource>.<verb>, such as audit.read.
	// The server hands it to the Authorizer with every request of the operation; empty when the operation declares none.
	Permission string
	// RecordedRead (x-launchway-recorded-read) says that a read of the operation is itself recorded in the Organization's
	// ledger, in the read's own transaction, and how: RecordedEach writes one entry for every read; RecordedWindowed writes one for
	// each of the first reads of a caller and operation in a minute and one count for the rest of the minute. Empty when the reads
	// are not recorded.
	RecordedRead string
	// Credential is the kind of credential the operation accepts: on a route outside any Organization that needs authentication,
	// x-launchway-credential (operator or person); on a route inside an Organization, a person's unless it says station. Empty for a
	// route open to all.
	Credential string
	// Bearer (x-launchway-bearer) says the route also accepts the bearer token of the credential's kind: an API token on a route of an
	// Organization, a host-issued credential on an operator's route outside any Organization. The session cookie is accepted as before.
	Bearer bool
	// IssuesCredential (x-launchway-issues-credential) says the operation hands out or registers a secret a caller can come in with
	// later: a session, a passkey, a join code, an invitation, a Station's identity, an API token. No such operation accepts a bearer
	// token, whatever else the contract says of it: a credential never makes another.
	IssuesCredential bool
	// SessionReason (x-launchway-session) says why a route that no rule already keeps from a token takes a signed-in person and no
	// token. A route without Bearer that nothing explains has neither a command nor a tool by oversight, and a test fails on it.
	SessionReason string
	// Safety (x-launchway-safety) says how much harm a call can do: SafetyRead, SafetyChange, SafetyDestructive or SafetyDecision.
	// The server hands it to the Authorizer with every request, and the faces use it to say what a call does. Required on every
	// operation (the lint refuses an operation without one).
	Safety string
	// NoUnit (x-launchway-unit: none) says the handler runs without the unit of work the door opens for an operation inside an
	// Organization. Only the operations of UnitlessOperations may say it.
	NoUnit bool
	// MCPHidden (x-launchway-mcp with expose false) keeps the operation from being a tool of an agent's endpoint, for the reason
	// in MCPReason. Whether an operation is a tool is otherwise computed from the rest of the contract, never asserted.
	MCPHidden bool
	// MCPReason says why the operation is no tool.
	MCPReason string
	// Records (x-launchway-records) lists the kinds of the ledger the operation writes for what it changes, besides the one entry
	// the server writes for every call that changes something. RecordsDeclared says the mark is there: it may be the empty list,
	// which needs RecordsReason (x-launchway-records-reason), the words for why the operation records nothing of its own.
	Records         []string
	RecordsDeclared bool
	RecordsReason   string
	// RoleStanding (x-launchway-role-standing) is StandingLimited or StandingFull on a route a replica calls; ReplayGate
	// (x-launchway-replay-gate) names the database gate that makes a replay of such a route that changes something do nothing.
	RoleStanding, ReplayGate string
}

// The values of x-launchway-safety, from the least to the most harm. A decision is a call that settles what a person must settle:
// approving or refusing what waits for a person, changing who may do what, making, rotating or revoking a credential, changing a
// protection rule or a policy, and purging. An agent is refused every decision, whatever face it comes through.
const (
	SafetyRead        = "read"
	SafetyChange      = "change"
	SafetyDestructive = "destructive"
	SafetyDecision    = "decision"
)

// The ways a read is recorded (x-launchway-recorded-read).
const (
	// RecordedEach: every read is its own entry, never counted (the opening of personal data, say).
	RecordedEach = "each"
	// RecordedWindowed: the first reads of a caller and operation in a minute are entries, the rest one count.
	RecordedWindowed = "windowed"
)

// StreamSpec says how a streaming operation is served: a session that stays open and sends events (server-sent events).
// Every time is in milliseconds and every limit is a count; none is optional, so a stream cannot be declared without them.
type StreamSpec struct {
	// Events are the names of the events the stream may send, besides the ones the server itself sends (close, reconnect).
	Events []string
	// HeartbeatMS is how long the stream may be quiet before the server sends a comment line, so a dead connection is found.
	HeartbeatMS int
	// IdleMS ends a stream whose handler has sent nothing and said nothing (Touch) for this long.
	IdleMS int
	// RecheckMS is how often the credential, the Organization and the authorization are checked again.
	RecheckMS int
	// WriteTimeoutMS is how long one write to the client may take before the client is disconnected as too slow.
	WriteTimeoutMS int
	// BufferEvents is the most events that wait for a slow client; one more disconnects it.
	BufferEvents int
	// MaxEventBytes is the largest event data.
	MaxEventBytes int
	// ReconnectMS is what a client is told to wait before it reconnects (the SSE retry field).
	ReconnectMS int
}

// Param is a parameter of an operation.
type Param struct {
	Name     string
	In       string
	Required bool
	Schema   map[string]any
}

// Body is the request body of an operation (JSON only).
type Body struct {
	// Raw says the body is the bytes of an object, application/octet-stream (x-launchway-body: bytes), which only an operation of the
	// class BytesClass may take, with the SHA-256 of the bytes in the header X-Content-SHA256. It has no schema and no example.
	Raw      bool
	Required bool
	Schema   map[string]any
	Examples []any
}

// Response is a declared response of an operation.
type Response struct {
	Status      int
	Description string
	// Schema is nil for a response without a body.
	Schema   map[string]any
	Examples []any
	// Problem says the response is a problem document (application/problem+json).
	Problem bool
	// Events says the response is a stream of events (text/event-stream); Schema then describes the text.
	Events bool
	// Media is the one media type of a response that gives bytes (application/octet-stream or text/plain), for an operation that
	// says x-launchway-answer: bytes; empty for every other response. Such a response has no schema.
	Media string
}

// ListSpec says how an operation pages a list: the sorts it offers and the bounds of a page.
type ListSpec struct {
	Sorts        []string
	DefaultSort  string
	DefaultLimit int
	MaxLimit     int
}

// Success returns the status an operation answers with when nothing is wrong: its lowest 2xx response.
func (o Operation) Success() int {
	best := 0
	for status := range o.Responses {
		if status >= 200 && status < 300 && (best == 0 || status < best) {
			best = status
		}
	}
	return best
}

// Safe says whether the method only reads.
func (o Operation) Safe() bool {
	return o.Method == "GET" || o.Method == "HEAD" || o.Method == "OPTIONS"
}

// Reads says whether the operation only reads, by its mark: x-launchway-safety is read. A GET is not always one (see
// SafeMethodExceptions): a face that decides what a call may do by whether it changes something asks this, not Safe.
func (o Operation) Reads() bool { return o.Safety == SafetyRead }

// Param finds a declared parameter.
func (o Operation) Param(in, name string) (Param, bool) {
	for _, p := range o.Params {
		if p.In == in && p.Name == name {
			return p, true
		}
	}
	return Param{}, false
}

// Segments splits the path template into its parts. A part that is a parameter is returned as its name, with param true.
func (o Operation) Segments() []Segment { return Segments(o.Path) }

// Segment is a part of a path template.
type Segment struct {
	Text  string
	Param bool
}

// Segments splits a path template such as /v1/things/{id}.
func Segments(path string) []Segment {
	var out []Segment
	for _, part := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if name, ok := strings.CutPrefix(part, "{"); ok && strings.HasSuffix(name, "}") {
			out = append(out, Segment{Text: strings.TrimSuffix(name, "}"), Param: true})
			continue
		}
		out = append(out, Segment{Text: part})
	}
	return out
}

func methods() []string {
	return []string{"get", "put", "post", "patch", "delete", "head", "options"}
}

func (d *Document) readOperations() ([]Operation, error) {
	paths := getNode(d.root, "paths")
	var out []Operation
	for _, path := range sortedKeys(paths) {
		item, ok := paths[path].(node)
		if !ok {
			return nil, fmt.Errorf("%w: path %s is not an object", ErrDocument, path)
		}
		for _, m := range methods() {
			raw, has := item[m].(map[string]any)
			if !has {
				continue
			}
			op, err := d.readOperation(strings.ToUpper(m), path, item, raw)
			if err != nil {
				return nil, err
			}
			out = append(out, op)
		}
	}
	return out, nil
}

func (d *Document) readOperation(method, path string, item, raw node) (Operation, error) {
	op := Operation{
		ID: getString(raw, "operationId"), Method: method, Path: path,
		Summary: getString(raw, "summary"), Description: getString(raw, "description"),
		Class: getString(raw, "x-launchway-class"), Scope: getString(raw, "x-launchway-scope"),
		Auth: getString(raw, "x-launchway-auth"), Idempotency: getString(raw, "x-launchway-idempotency"),
		Concurrency: getString(raw, "x-launchway-concurrency"), ErrorCodes: getStrings(raw, "x-launchway-error-codes"),
		Permission: getString(raw, "x-launchway-permission"), RecordedRead: getString(raw, "x-launchway-recorded-read"),
		Responses: map[int]Response{},
	}
	op.Params = d.readParams(append(getList(item, "parameters"), getList(raw, "parameters")...))
	if body := getNode(raw, "requestBody"); body != nil {
		op.Body = readBody(d.resolve(body))
		if getString(raw, bodyKey) == bodyBytes && getNode(getNode(d.resolve(body), "content"), "application/octet-stream") != nil {
			op.Body = &Body{Raw: true, Required: getBool(d.resolve(body), "required")}
		}
	}
	if err := d.readResponses(&op, getNode(raw, "responses")); err != nil {
		return Operation{}, err
	}
	if list := getNode(raw, "x-launchway-list"); list != nil {
		op.List = readList(list)
	}
	if st := getNode(raw, "x-launchway-stream"); st != nil {
		op.Stream = readStream(st)
	}
	op.Ceremony = getString(raw, ceremonyKey)
	if v, ok := getNumber(raw, stepUpKey); ok && v == float64(int(v)) {
		op.StepUp = int(v)
	}
	op.SetsCookies = getStrings(raw, setsCookiesKey)
	op.Credential = getString(raw, acceptsKey)
	op.Bearer = getBool(raw, bearerKey)
	op.IssuesCredential = getBool(raw, issuesKey)
	op.SessionReason = getString(raw, sessionKey)
	readMarks(&op, raw)
	op.BytesAnswer = getString(raw, answerKey) == bodyBytes
	op.RoleStanding, op.ReplayGate = getString(raw, "x-launchway-role-standing"), getString(raw, "x-launchway-replay-gate")
	if op.Scope == "organization" && op.Auth == "required" && op.Credential == "" {
		op.Credential = CredentialPerson
	}
	return op, nil
}

func (d *Document) readParams(list []any) []Param {
	var out []Param
	for _, e := range list {
		n, ok := e.(node)
		if !ok {
			continue
		}
		n = d.resolve(n)
		out = append(out, Param{Name: getString(n, "name"), In: getString(n, "in"), Required: getBool(n, "required"), Schema: getNode(n, "schema")})
	}
	return out
}

func jsonMedia(content node) node { return getNode(content, "application/json") }

func readBody(n node) *Body {
	media := jsonMedia(getNode(n, "content"))
	return &Body{Required: getBool(n, "required"), Schema: getNode(media, "schema"), Examples: examplesOf(media)}
}

func examplesOf(media node) []any {
	var out []any
	if v, ok := media["example"]; ok {
		out = append(out, v)
	}
	ex := getNode(media, "examples")
	for _, k := range sortedKeys(ex) {
		if e, ok := ex[k].(node); ok {
			if v, has := e["value"]; has {
				out = append(out, v)
			}
		}
	}
	return out
}

func (d *Document) readResponses(op *Operation, responses node) error {
	for _, key := range sortedKeys(responses) {
		status, err := strconv.Atoi(key)
		if err != nil || status < 100 || status > 599 {
			return fmt.Errorf("%w: operation %s has a response %q that is not a status", ErrDocument, op.ID, key)
		}
		raw, ok := responses[key].(node)
		if !ok {
			return fmt.Errorf("%w: operation %s response %s is not an object", ErrDocument, op.ID, key)
		}
		n := d.resolve(raw)
		content := getNode(n, "content")
		r := Response{Status: status, Description: getString(n, "description")}
		if media := jsonMedia(content); media != nil {
			r.Schema, r.Examples = getNode(media, "schema"), examplesOf(media)
		}
		if media := getNode(content, "text/event-stream"); media != nil {
			r.Events, r.Schema, r.Examples = true, getNode(media, "schema"), examplesOf(media)
		}
		for _, m := range AnswerMedia() {
			if getNode(content, m) != nil && r.Schema == nil {
				r.Media = m
			}
		}
		if media := getNode(content, "application/problem+json"); media != nil {
			r.Problem, r.Schema, r.Examples = true, getNode(media, "schema"), examplesOf(media)
		}
		op.Responses[status] = r
	}
	return nil
}

func readList(n node) *ListSpec {
	l := &ListSpec{Sorts: getStrings(n, "sorts"), DefaultSort: getString(n, "default-sort")}
	if v, ok := getNumber(n, "default-limit"); ok {
		l.DefaultLimit = int(v)
	}
	if v, ok := getNumber(n, "max-limit"); ok {
		l.MaxLimit = int(v)
	}
	return l
}

func readStream(n node) *StreamSpec {
	number := func(key string) int {
		v, _ := getNumber(n, key)
		return int(v)
	}
	return &StreamSpec{
		Events: getStrings(n, "events"), HeartbeatMS: number("heartbeat-ms"), IdleMS: number("idle-ms"), RecheckMS: number("recheck-ms"),
		WriteTimeoutMS: number("write-timeout-ms"), BufferEvents: number("buffer-events"), MaxEventBytes: number("max-event-bytes"),
		ReconnectMS: number("reconnect-ms"),
	}
}

// WaitSpec is what an operation's answer is waited for by: while the answer's string field Field is While, the thing is not there yet.
type WaitSpec struct {
	Field, While string
}
