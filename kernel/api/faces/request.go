package faces

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// UsageError is a command line that does not fit the command: a missing argument, a flag of the wrong type, a body that is not
// JSON. Its text names the argument or the flag, never a value the caller typed.
//
// Message is in the words of the command line (flags and arguments). Kind, Source, Wire and Expect say the same thing without those words,
// so another face can say it in its own: Wire is the name of the input in the request (the query parameter, the body property, the path
// parameter), Source says where it goes, and Expect is what it must be.
type UsageError struct {
	Message string
	Kind    UsageKind
	Source  Source
	Wire    string
	Expect  string
}

// UsageKind says what is wrong with a command line.
type UsageKind string

// The kinds of a usage error.
const (
	// UsageRequired: an input that is needed was not given. Wire names it; Source is query, header or body, or empty for the whole body.
	UsageRequired UsageKind = "required"
	// UsageValue: an input has a value that is not of its type or not one of its choices. Expect says what is wanted.
	UsageValue UsageKind = "value"
	// UsageArgument: a path argument is empty or holds a character a path segment cannot hold. Wire names it.
	UsageArgument UsageKind = "argument"
	// UsageBody: the body is not JSON, or not an object where flags are laid over it.
	UsageBody UsageKind = "body"
	// UsageKey: the idempotency key is not one the operation takes (Expect "none") or is not a usable key (Expect "valid").
	UsageKey UsageKind = "key"
	// UsageETag: the ETag is for an operation that has nothing to match (Expect "none") or is not usable (Expect "valid").
	UsageETag UsageKind = "etag"
	// UsageOther is any other refusal.
	UsageOther UsageKind = "other"
)

func (e *UsageError) Error() string { return e.Message }

func usage(format string, args ...any) error {
	return &UsageError{Message: fmt.Sprintf(format, args...), Kind: UsageOther}
}

func usageOf(kind UsageKind, src Source, wire, expect, format string, args ...any) error {
	return &UsageError{Message: fmt.Sprintf(format, args...), Kind: kind, Source: src, Wire: wire, Expect: expect}
}

// Input is what a command line gave a command.
type Input struct {
	// Organization is the slug for {organization}; it is required when the command is inside an Organization.
	Organization string
	// Args are the positional arguments, in the order of Command.Positionals.
	Args []string
	// Flags holds the value of each flag that was given, by flag name. A list flag holds its items separated by commas.
	Flags map[string]string
	// Body is the JSON from --body; nil when none was given.
	Body []byte
	// IdempotencyKey is the key to send again after a lost answer; empty when none was given. IfMatch is the ETag of what an update
	// changes, as the server gave it; empty when none was given.
	IdempotencyKey, IfMatch string
}

// Request is the HTTP request a command makes, without the server's address and without any credential.
type Request struct {
	Method string
	// Path is escaped, as it goes on the wire, and starts with /v1.
	Path   string
	Query  url.Values
	Header http.Header
	Body   []byte
}

// Request builds the request of the command for an input, refusing an input that does not fit with a *UsageError.
func (c Command) Request(in Input) (Request, error) {
	path, err := c.path(in)
	if err != nil {
		return Request{}, err
	}
	req := Request{Method: c.Operation.Method, Path: path, Query: url.Values{}, Header: http.Header{}}
	fields := map[string]any{}
	given := false
	for _, f := range c.Flags {
		raw, set := in.Flags[f.Name]
		if !set {
			// The key and the ETag have their own inputs (--idempotency-key, --if-match): concurrency asks for them.
			if f.Required && f.Source != FromBody && !c.concurrencyFlag(f) {
				return Request{}, usageOf(UsageRequired, f.Source, f.Wire, "", "--%s is required", f.Name)
			}
			continue
		}
		values, verr := f.values(raw)
		if verr != nil {
			return Request{}, verr
		}
		switch f.Source {
		case FromQuery:
			for _, v := range values {
				req.Query.Add(f.Wire, fmt.Sprint(v))
			}
		case FromHeader:
			req.Header.Set(f.Wire, fmt.Sprint(values[0]))
		case FromBody:
			fields[f.Wire], given = values[0], true
		}
	}
	req.Body, err = c.body(in, fields, given)
	if err != nil {
		return Request{}, err
	}
	if err = c.concurrency(in, &req); err != nil {
		return Request{}, err
	}
	return req, nil
}

// concurrency sets the two headers a caller controls, and refuses the ones the operation does not take. A key is optional or required
// where the operation says so (the program makes a fresh one for a required key); an ETag is required where the operation is an update.
func (c Command) concurrency(in Input, req *Request) error {
	if in.IdempotencyKey != "" {
		if c.Idempotency == "none" || c.Idempotency == "" {
			return usageOf(UsageKey, FromHeader, "Idempotency-Key", "none", "%s takes no idempotency key", c.Name())
		}
		if bad(in.IdempotencyKey) {
			return usageOf(UsageKey, FromHeader, "Idempotency-Key", "valid", "--idempotency-key is empty or holds a slash, a backslash or a control character")
		}
		req.Header.Set("Idempotency-Key", in.IdempotencyKey)
	}
	switch {
	case in.IfMatch != "" && !c.NeedsIfMatch:
		return usageOf(UsageETag, FromHeader, "If-Match", "none", "%s takes no --if-match: it is not an update of something with an ETag", c.Name())
	case in.IfMatch != "":
		if strings.ContainsFunc(in.IfMatch, func(r rune) bool { return r < ' ' || r == 0x7f }) {
			return usageOf(UsageETag, FromHeader, "If-Match", "valid", "--if-match holds a control character")
		}
		req.Header.Set("If-Match", in.IfMatch)
	case c.NeedsIfMatch && req.Header.Get("If-Match") == "":
		return usageOf(UsageRequired, FromHeader, "If-Match", "", "%s changes something that has an ETag: give --if-match with the ETag you read%s", c.Name(), fetchHint(c))
	}
	return nil
}

// concurrencyFlag says whether the flag is the header of the key or of the ETag, which Input.IdempotencyKey and Input.IfMatch fill.
func (Command) concurrencyFlag(f Flag) bool {
	return f.Source == FromHeader && (strings.EqualFold(f.Wire, "If-Match") || strings.EqualFold(f.Wire, "Idempotency-Key"))
}

func fetchHint(c Command) string {
	if c.HasReader {
		return ", or --fetch-etag to read it first"
	}
	return ""
}

// ReadRequest is the GET of what an update changes, whose ETag the update needs. It is the same address with the same arguments.
func (c Command) ReadRequest(in Input) (Request, error) {
	if !c.HasReader {
		return Request{}, usage("%s has nothing to read the ETag from: give --if-match", c.Name())
	}
	path, err := c.path(in)
	if err != nil {
		return Request{}, err
	}
	return Request{Method: http.MethodGet, Path: path, Query: url.Values{}, Header: http.Header{}}, nil
}

func (c Command) path(in Input) (string, error) {
	if len(in.Args) != len(c.Positionals) {
		names := make([]string, len(c.Positionals))
		for i, p := range c.Positionals {
			names[i] = "<" + Kebab(p.Name) + ">"
		}
		return "", usage("%s takes %d argument(s): %s", c.Name(), len(c.Positionals), strings.Join(names, " "))
	}
	path := c.Operation.Path
	if c.InOrganization {
		if in.Organization == "" {
			return "", usage("this command works inside an Organization: give --org, or sign in with a profile that names one")
		}
		path = strings.Replace(path, "{organization}", escapeSegment(in.Organization), 1)
	}
	for i, p := range c.Positionals {
		if bad(in.Args[i]) {
			return "", usageOf(UsageArgument, "", p.Name, "", "the argument <%s> is empty or holds a slash, a backslash or a control character", Kebab(p.Name))
		}
		path = strings.Replace(path, "{"+p.Name+"}", escapeSegment(in.Args[i]), 1)
	}
	if c.InOrganization && bad(in.Organization) {
		return "", usage("the Organization is empty or holds a slash, a backslash or a control character")
	}
	values := map[string]string{"organization": in.Organization}
	for i, p := range c.Positionals {
		values[p.Name] = in.Args[i]
	}
	if name := c.reaches(values); name != "" {
		return "", usageOf(UsageArgument, "", name, "", "the argument <%s> has the name of another command's route, so the request would reach that command: rename what it names, or use its id", Kebab(name))
	}
	return path, nil
}

func escapeSegment(s string) string { return url.PathEscape(s) }

func bad(s string) bool {
	return s == "" || strings.ContainsAny(s, "/\\") || strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r == 0x7f })
}

// values converts what the command line said into typed values (one, or the items of a list flag) and checks them against the enum.
func (f Flag) values(raw string) ([]any, error) {
	items := []string{raw}
	if f.List {
		items = strings.Split(raw, ",")
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if len(f.Enum) > 0 && !slices.Contains(f.Enum, item) {
			return nil, usageOf(UsageValue, f.Source, f.Wire, "one of: "+strings.Join(f.Enum, ", "), "--%s takes one of: %s", f.Name, strings.Join(f.Enum, ", "))
		}
		v, err := typed(f.Type, item)
		if err != nil {
			return nil, usageOf(UsageValue, f.Source, f.Wire, article(f.Type), "--%s takes %s", f.Name, article(f.Type))
		}
		out = append(out, v)
	}
	return out, nil
}

func article(t string) string {
	if t == "integer" {
		return "a whole number"
	}
	if t == "number" {
		return "a number"
	}
	if t == "boolean" {
		return "true or false"
	}
	return "text"
}

var errNotTyped = errors.New("faces: the text is not of the type")

func typed(t, text string) (any, error) {
	switch t {
	case "integer":
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return nil, errNotTyped
		}
		return n, nil
	case "number":
		n, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil, errNotTyped
		}
		return n, nil
	case "boolean":
		b, err := strconv.ParseBool(text)
		if err != nil {
			return nil, errNotTyped
		}
		return b, nil
	}
	return text, nil
}

// body makes the JSON body: the file's object (or, with no flag of the body given, whatever JSON the file holds) with the flags laid
// over it.
func (c Command) body(in Input, fields map[string]any, given bool) ([]byte, error) {
	if !c.TakesBody {
		if in.Body != nil {
			return nil, usage("%s takes no body", c.Name())
		}
		return nil, nil
	}
	if in.Body == nil && !given {
		if c.BodyRequired {
			return nil, usageOf(UsageRequired, "", "body", "", "%s needs a body: give its flags, or --body FILE (- for standard input)", c.Name())
		}
		return nil, nil
	}
	if in.Body != nil && !given {
		if !json.Valid(in.Body) {
			return nil, usageOf(UsageBody, "", "body", "", "the body is not JSON")
		}
		return bytes.TrimSpace(in.Body), nil
	}
	object, err := laid(in.Body, fields)
	if err != nil {
		return nil, err
	}
	for _, f := range c.Flags {
		if _, ok := object[f.Wire]; f.Source == FromBody && f.Required && !ok {
			return nil, usageOf(UsageRequired, FromBody, f.Wire, "", "--%s is required (or the body must hold %q)", f.Name, f.Wire)
		}
	}
	out, err := json.Marshal(object)
	if err != nil {
		return nil, usageOf(UsageBody, "", "body", "", "the body cannot be written as JSON")
	}
	return out, nil
}

// laid is the object of the body file (empty when there is none) with the fields of the flags laid over it.
func laid(file []byte, fields map[string]any) (map[string]any, error) {
	object := map[string]any{}
	if file != nil {
		dec := json.NewDecoder(bytes.NewReader(file))
		dec.UseNumber()
		if err := dec.Decode(&object); err != nil {
			return nil, usageOf(UsageBody, "", "body", "an object", "the body is not a JSON object, so flags cannot be laid over it")
		}
	}
	for k, v := range fields {
		object[k] = v
	}
	return object, nil
}
