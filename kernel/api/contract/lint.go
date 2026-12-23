package contract

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Finding is one way the document is not good enough to build an explorer on, or does not hold together.
type Finding struct {
	// Operation is the operation id, or "" for a finding about the document.
	Operation string
	// Rule is the short name of the rule.
	Rule string
	// Message says what to change.
	Message string
}

func (f Finding) String() string {
	if f.Operation == "" {
		return fmt.Sprintf("%s: %s", f.Rule, f.Message)
	}
	return fmt.Sprintf("%s: %s: %s", f.Operation, f.Rule, f.Message)
}

type linter struct {
	doc *Document
	out []Finding
}

func (l *linter) add(op, rule, format string, args ...any) {
	l.out = append(l.out, Finding{Operation: op, Rule: rule, Message: fmt.Sprintf(format, args...)})
}

// Lint checks that the document is complete enough to build an explorer on: every operation has an id, a summary, a
// description, a class, a scope, an authentication, examples for the request and the response that fit their schemas, and
// declared errors that are in the catalogue; every request object refuses unknown fields; every path parameter and query
// parameter is bounded; every list declares its sorts and its page size; every reference exists. It returns the findings in
// a stable order; an empty list is a pass.
func (d *Document) Lint() []Finding {
	l := &linter{doc: d}
	l.document()
	ids := map[string]bool{}
	for _, op := range d.ops {
		l.operation(op, ids)
	}
	l.ceremoniesOnce()
	l.catalogue()
	l.references(d.root, "#")
	l.schemas()
	l.schemaKeys()
	sort.SliceStable(l.out, func(i, j int) bool {
		a, b := l.out[i], l.out[j]
		if a.Operation != b.Operation {
			return a.Operation < b.Operation
		}
		if a.Rule != b.Rule {
			return a.Rule < b.Rule
		}
		return a.Message < b.Message
	})
	return l.out
}

func (l *linter) document() {
	root := l.doc.root
	if !strings.HasPrefix(getString(root, "openapi"), "3.1") {
		l.add("", "openapi-version", "the document must be OpenAPI 3.1")
	}
	info := getNode(root, "info")
	for _, k := range []string{"title", "version", "description"} {
		if getString(info, k) == "" {
			l.add("", "info", "info.%s is missing", k)
		}
	}
	if _, ok := l.doc.classes["default"]; !ok {
		l.add("", "classes", "the class \"default\" is missing")
	}
	if getNode(getNode(getNode(root, "components"), "schemas"), "Problem") == nil {
		l.add("", "problem-schema", "components.schemas.Problem is missing")
	}
	for _, e := range l.doc.ErrorCodes() {
		if e.Title == "" || e.Description == "" {
			l.add("", "error-catalogue", "error code %s needs a title and a description", e.Code)
		}
	}
	if len(l.doc.codes) == 0 {
		l.add("", "error-catalogue", "the catalogue of error codes is empty")
	}
}

func idPattern() *regexp.Regexp { return regexp.MustCompile(`^[a-z][a-zA-Z0-9]*$`) }

func (l *linter) operation(op Operation, ids map[string]bool) {
	id := op.ID
	if id == "" {
		l.add(op.Method+" "+op.Path, "operation-id", "the operation has no operationId")
		id = op.Method + " " + op.Path
	} else if !idPattern().MatchString(id) {
		l.add(id, "operation-id", "must be lowerCamelCase letters and digits")
	}
	if ids[id] {
		l.add(id, "operation-id", "is used by another operation")
	}
	ids[id] = true
	l.texts(id, op)
	l.classification(id, op)
	l.pathParams(id, op)
	l.queryParams(id, op)
	l.body(id, op)
	l.responses(id, op)
	l.errorsDeclared(id, op)
	l.list(id, op)
	l.concurrency(id, op)
	l.stream(id, op)
	l.access(id, op)
	l.permission(id, op)
	l.credential(id, op)
	l.bearer(id, op)
	l.marks(id, op)
	l.delegation(id, op)
	l.recordedRead(id, op)
}

func (l *linter) texts(id string, op Operation) {
	if op.Summary == "" || len(op.Summary) > 80 {
		l.add(id, "summary", "needs a summary of at most 80 characters")
	}
	if len(op.Description) < 20 {
		l.add(id, "description", "needs a description of at least 20 characters")
	}
	tags := getList(l.doc.rawOperation(op), "tags")
	if len(tags) == 0 {
		l.add(id, "tags", "needs at least one tag")
	}
}

func (d *Document) rawOperation(op Operation) node {
	return getNode(getNode(getNode(d.root, "paths"), op.Path), strings.ToLower(op.Method))
}

func (l *linter) classification(id string, op Operation) {
	if _, ok := l.doc.classes[op.Class]; !ok {
		l.add(id, "class", "x-launchway-class %q is not a declared class", op.Class)
	}
	if op.Scope != "organization" && op.Scope != "global" {
		l.add(id, "scope", "x-launchway-scope must be organization or global")
	}
	if op.Auth != "required" && op.Auth != "none" {
		l.add(id, "auth", "x-launchway-auth must be required or none")
	}
	if op.Auth == "none" && !op.Safe() && op.Ceremony == "" {
		// A caller no one authenticated may read what is public; it never changes anything, in an Organization or in the installation.
		// The one exception is a step of a passkey ceremony, which the rule ceremony holds to its one shape.
		l.add(id, "auth", "a route that changes something needs authentication")
	}
	_, hasOrg := op.Param("path", "organization")
	if op.Scope == "organization" && (!hasOrg || op.Auth != "required") {
		l.add(id, "scope", "an organization route needs the path parameter {organization} and authentication")
	}
	if op.Scope == "global" && hasOrg {
		l.add(id, "scope", "a global route may not take {organization}")
	}
	l.idempotency(id, op)
}

func (l *linter) idempotency(id string, op Operation) {
	switch op.Idempotency {
	case "none", "optional", "required":
	default:
		l.add(id, "idempotency", "x-launchway-idempotency must be none, optional or required")
		return
	}
	if op.Idempotency != "none" && (op.Safe() || op.Scope != "organization") {
		l.add(id, "idempotency", "only an unsafe organization route may take an idempotency key")
	}
	_, hasKey := op.Param("header", "Idempotency-Key")
	if (op.Idempotency != "none") != hasKey {
		l.add(id, "idempotency", "the Idempotency-Key header must be declared exactly when the route takes a key")
	}
	if (op.Method == "POST" || op.Method == "PATCH") && op.Scope == "organization" && op.Idempotency == "none" && !op.NoUnit {
		l.add(id, "idempotency", "a POST or PATCH organization route takes an idempotency key (optional or required)")
	}
}

func (l *linter) concurrency(id string, op Operation) {
	switch op.Concurrency {
	case "none":
		return
	case "etag":
	default:
		l.add(id, "concurrency", "x-launchway-concurrency must be none or etag")
		return
	}
	if p, ok := op.Param("header", "If-Match"); !ok || !p.Required {
		l.add(id, "concurrency", "an etag route declares the required header If-Match")
	}
	for _, code := range []string{"precondition_failed", "precondition_required"} {
		if !containsString(op.ErrorCodes, code) {
			l.add(id, "concurrency", "an etag route declares the error %s", code)
		}
	}
}

func (l *linter) pathParams(id string, op Operation) {
	inPath := map[string]bool{}
	for _, s := range op.Segments() {
		if s.Param {
			inPath[s.Text] = true
		}
	}
	for _, p := range op.Params {
		if p.In != "path" {
			continue
		}
		if !inPath[p.Name] {
			l.add(id, "path-param", "parameter %s is not in the path", p.Name)
		}
		if !p.Required || getString(p.Schema, "type") != "string" || !bounded(p.Schema) {
			l.add(id, "path-param", "parameter %s must be required, a string, and bounded by a pattern, enum or format and a maxLength", p.Name)
		}
		delete(inPath, p.Name)
	}
	for name := range inPath {
		l.add(id, "path-param", "the path parameter %s is not declared", name)
	}
}

// bounded says whether a text schema limits what it accepts: a pattern, an enum or a format, and a maximum length.
func bounded(s node) bool {
	_, hasMax := getNumber(s, "maxLength")
	shaped := getString(s, "pattern") != "" || len(getList(s, "enum")) > 0 || getString(s, "format") != ""
	return shaped && (hasMax || len(getList(s, "enum")) > 0 || getString(s, "format") == "uuid")
}

func (l *linter) queryParams(id string, op Operation) {
	for _, p := range op.Params {
		if p.In != "query" {
			continue
		}
		switch getString(p.Schema, "type") {
		case "integer":
			_, lo := getNumber(p.Schema, "minimum")
			_, hi := getNumber(p.Schema, "maximum")
			if !lo || !hi {
				l.add(id, "query-param", "integer parameter %s needs a minimum and a maximum", p.Name)
			}
		case "string":
			_, hasMax := getNumber(p.Schema, "maxLength")
			if !hasMax && len(getList(p.Schema, "enum")) == 0 {
				l.add(id, "query-param", "text parameter %s needs a maxLength or an enum", p.Name)
			}
		case "boolean":
		default:
			l.add(id, "query-param", "parameter %s must be an integer, a string or a boolean", p.Name)
		}
	}
}

// permissionGrammar is the form of a permission: a resource and a verb, lower-case words joined by dots.
func permissionGrammar() *regexp.Regexp {
	return regexp.MustCompile(`^[a-z][a-z0-9_]{0,40}(\.[a-z][a-z0-9_]{0,40}){1,3}$`)
}

// permission checks the operation's x-launchway-permission: a permission in its grammar, on a route that authenticates its caller.
func (l *linter) permission(id string, op Operation) {
	raw := l.doc.rawOperation(op)
	if _, declared := raw["x-launchway-permission"]; !declared {
		return
	}
	if !permissionGrammar().MatchString(op.Permission) {
		l.add(id, "permission", "x-launchway-permission must be <resource>.<verb> in lower-case words")
	}
	if op.Auth != "required" {
		l.add(id, "permission", "a route that names a permission needs authentication")
	}
}

// recordedRead checks the operation's x-launchway-recorded-read: a read (a safe method) of an Organization that is not a stream.
func (l *linter) recordedRead(id string, op Operation) {
	raw := l.doc.rawOperation(op)
	v, declared := raw["x-launchway-recorded-read"]
	if !declared {
		return
	}
	if s, ok := v.(string); !ok || (s != RecordedEach && s != RecordedWindowed) {
		l.add(id, "recorded-read", "x-launchway-recorded-read is each, windowed or left out")
	}
	if !op.Safe() || op.Scope != "organization" || op.Stream != nil {
		l.add(id, "recorded-read", "only a read inside an Organization that is not a stream can be a recorded read")
	}
}
