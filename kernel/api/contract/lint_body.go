package contract

import (
	"fmt"
	"sort"
	"strings"
)

func (l *linter) body(id string, op Operation) {
	l.bytesAnswer(id, op)
	if l.bytesBody(id, op) {
		return
	}
	raw := getNode(l.doc.rawOperation(op), "requestBody")
	if raw == nil {
		if op.Method == "POST" || op.Method == "PUT" || op.Method == "PATCH" {
			l.add(id, "request-body", "a %s operation declares its request body (use an empty object schema if it takes none)", op.Method)
		}
		return
	}
	if media := getNode(l.doc.resolve(raw), "content"); len(media) != 1 || media["application/json"] == nil {
		l.add(id, "request-body", "the request body must be application/json and nothing else")
		return
	}
	if op.Body == nil || op.Body.Schema == nil {
		l.add(id, "request-body", "the request body needs a schema")
		return
	}
	l.closedObjects(id, op.Body.Schema, "request body")
	if len(op.Body.Examples) == 0 {
		l.add(id, "request-example", "the request body needs an example")
	}
	for i, ex := range op.Body.Examples {
		for _, v := range l.doc.Validate(op.Body.Schema, ex) {
			l.add(id, "request-example", "example %d does not fit the schema: %s %s", i+1, v.Pointer, v.Message)
		}
	}
}

// bytesBody holds the one form of body that is not JSON: raw bytes, application/octet-stream, which an operation of the class bytes
// takes and no other. The operation says x-launchway-body: bytes; the class and the mark go together; the body is required, a binary
// string with no example; the SHA-256 of the bytes comes in the required header X-Content-SHA256, which is checked against the bytes;
// the operation is a PUT or a POST and takes no idempotency key (a part sent again is kept once by what it is checked against). It
// says whether the operation is one of bytes, so the JSON rules do not apply.
func (l *linter) bytesBody(id string, op Operation) bool {
	raw := l.doc.rawOperation(op)
	marked := getString(raw, bodyKey) == bodyBytes
	if getString(raw, bodyKey) != "" && !marked {
		l.add(id, "request-body", "%s says %q, and the only value is %q", bodyKey, getString(raw, bodyKey), bodyBytes)
	}
	if op.Class == BytesClass != (marked || op.BytesAnswer) {
		l.add(id, "request-body", "the class %s goes with the mark %s or the mark %s, and each of them with the class", BytesClass, bodyKey, answerKey)
	}
	if !marked {
		return false
	}
	l.bytesBodyShape(id, raw)
	l.bytesBodyRules(id, op)
	return true
}

// bytesBodyShape holds the body of an operation of bytes to its form: octet-stream and nothing else, a binary string, required.
func (l *linter) bytesBodyShape(id string, raw node) {
	media := getNode(l.doc.resolve(getNode(raw, "requestBody")), "content")
	schema := getNode(getNode(media, "application/octet-stream"), "schema")
	switch {
	case len(media) != 1 || media["application/octet-stream"] == nil:
		l.add(id, "request-body", "the request body of an operation of bytes must be application/octet-stream and nothing else")
	case schema == nil || schema["type"] != "string" || schema["format"] != "binary":
		l.add(id, "request-body", "the schema of a body of bytes is a string of format binary")
	case !getBool(l.doc.resolve(getNode(raw, "requestBody")), "required"):
		l.add(id, "request-body", "the body of an operation of bytes is required")
	}
}

// bytesBodyRules holds the operation of a body of bytes: a PUT or a POST, no idempotency key, and the required header of the digest.
func (l *linter) bytesBodyRules(id string, op Operation) {
	if op.Method != "PUT" && op.Method != "POST" {
		l.add(id, "request-body", "an operation of bytes is a PUT or a POST")
	}
	if op.Idempotency != "none" {
		l.add(id, "request-body", "an operation of bytes takes no Idempotency-Key: a part sent again is kept once")
	}
	hasHeader := false
	for _, p := range op.Params {
		if p.In == "header" && strings.EqualFold(p.Name, BytesHeader) {
			hasHeader = p.Required
		}
	}
	if !hasHeader {
		l.add(id, "request-body", "an operation of bytes declares the required header %s, the SHA-256 of the bytes", BytesHeader)
	}
}

// bytesAnswer holds the operations that answer with a file (x-launchway-answer: bytes): a GET in the class bytes whose success is 200,
// and 206 for a range, each of one media type of AnswerMedia and no other, with no schema; it may take a Range header; a file is
// never given for a method that changes something. Every other operation answers JSON, and says no mark.
func (l *linter) bytesAnswer(id string, op Operation) {
	raw := l.doc.rawOperation(op)
	if v := getString(raw, answerKey); v != "" && v != bodyBytes {
		l.add(id, "answer", "%s says %q, and the only value is %q", answerKey, v, bodyBytes)
	}
	for status, r := range op.Responses {
		if r.Media != "" && !op.BytesAnswer {
			l.add(id, "answer", "response %d gives %s, which an operation says with %s: %s", status, r.Media, answerKey, bodyBytes)
		}
	}
	if !op.BytesAnswer {
		return
	}
	if op.Method != "GET" {
		l.add(id, "answer", "an operation that answers with a file is a GET")
	}
	l.bytesAnswerMedia(id, op)
}

// bytesAnswerMedia holds the answers of a file: a 200, a 206 only of the same type, each of a safe media type and no schema.
func (l *linter) bytesAnswerMedia(id string, op Operation) {
	for _, status := range []int{200, 206} {
		r, ok := op.Responses[status]
		switch {
		case !ok && status == 200:
			l.add(id, "answer", "an operation that answers with a file answers 200")
		case ok && (r.Media == "" || r.Events || r.Problem):
			l.add(id, "answer", "response %d of an operation that answers with a file is one of %s, with no schema", status, strings.Join(AnswerMedia(), ", "))
		}
	}
	if r, ok := op.Responses[206]; ok && r.Media != op.Responses[200].Media {
		l.add(id, "answer", "response 206 is of the media type of response 200")
	}
}

// closedObjects requires every object schema reachable from s to say additionalProperties: false.
func (l *linter) closedObjects(id string, s node, where string) {
	seen := map[string]bool{}
	var walk func(n node, at string)
	walk = func(n node, at string) {
		if n == nil || len(at) > 200 {
			return
		}
		if ref := getString(n, "$ref"); ref != "" {
			if seen[ref] {
				return
			}
			seen[ref] = true
			walk(l.doc.resolve(n), at+" via "+ref)
			return
		}
		if isObject(n) && !closed(n) && !l.mayBeOpen(id, n, where) {
			l.add(id, "closed-object", "an object in the %s (%s) must set additionalProperties: false", where, at)
		}
		for _, name := range sortedKeys(getNode(n, "properties")) {
			walk(getNode(getNode(n, "properties"), name), at+"."+name)
		}
		walk(getNode(n, "items"), at+"[]")
		for _, kw := range []string{"allOf", "anyOf", "oneOf"} {
			for _, sub := range getList(n, kw) {
				if sn, ok := sub.(node); ok {
					walk(sn, at)
				}
			}
		}
	}
	walk(s, "root")
}

// mayBeOpen says whether an object that is not closed is allowed: only in a response of an operation named by
// openResponseReason, and only with a reason in the schema.
func (l *linter) mayBeOpen(id string, n node, where string) bool {
	if where == "request body" || getString(n, openKey) == "" {
		return false
	}
	if _, listed := openResponseReason(id); !listed {
		l.add(id, "closed-object", "%s is allowed only on the responses the core lists (openResponseReason)", openKey)
		return false
	}
	return true
}

// closed says whether an object schema says additionalProperties: false.
func closed(n node) bool {
	b, ok := n["additionalProperties"].(bool)
	return ok && !b
}

func isObject(n node) bool {
	if n["type"] == "object" {
		return true
	}
	return getNode(n, "properties") != nil
}

func (l *linter) responses(id string, op Operation) {
	if op.Success() == 0 {
		l.add(id, "responses", "needs a 2xx response")
	}
	for _, status := range sortedStatuses(op.Responses) {
		r := op.Responses[status]
		if r.Description == "" {
			l.add(id, "responses", "response %d needs a description", status)
		}
		if status >= 400 && !r.Problem {
			l.add(id, "responses", "response %d must be application/problem+json", status)
		}
		if r.Schema == nil {
			if status < 300 && status != 204 && status != 304 && r.Media == "" && (status != 202 || !op.NoUnit) {
				l.add(id, "responses", "response %d needs a schema (204 is the one with no body, and 202 on the one operation that has no unit)", status)
			}
			continue
		}
		l.closedObjects(id, r.Schema, fmt.Sprintf("response %d", status))
		l.responseExamples(id, status, r)
	}
}

func sortedStatuses(m map[int]Response) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}

func (l *linter) responseExamples(id string, status int, r Response) {
	if len(r.Examples) == 0 {
		l.add(id, "response-example", "response %d needs an example", status)
	}
	for i, ex := range r.Examples {
		for _, v := range l.doc.Validate(r.Schema, ex) {
			l.add(id, "response-example", "response %d example %d does not fit the schema: %s %s", status, i+1, v.Pointer, v.Message)
		}
	}
}

func (l *linter) errorsDeclared(id string, op Operation) {
	if len(op.ErrorCodes) == 0 && (len(op.Params) > 0 || op.Body != nil || op.Scope == "organization") {
		l.add(id, "errors", "declare the error codes it can answer in x-launchway-error-codes")
	}
	for _, code := range op.ErrorCodes {
		spec, ok := l.doc.codes[code]
		if !ok {
			l.add(id, "errors", "error code %q is not in the catalogue", code)
			continue
		}
		if r, has := op.Responses[spec.Status]; !has || !r.Problem {
			l.add(id, "errors", "error code %s is answered with %d: declare that response as application/problem+json", code, spec.Status)
		}
	}
}

func (l *linter) list(id string, op Operation) {
	if op.List == nil {
		return
	}
	spec := op.List
	if op.Method != "GET" {
		l.add(id, "list", "a list operation is a GET")
	}
	if len(spec.Sorts) == 0 || !containsString(spec.Sorts, spec.DefaultSort) {
		l.add(id, "list", "x-launchway-list needs sorts and a default-sort that is one of them")
	}
	if spec.MaxLimit < 1 || spec.MaxLimit > 200 || spec.DefaultLimit < 1 || spec.DefaultLimit > spec.MaxLimit {
		l.add(id, "list", "x-launchway-list needs 1 <= default-limit <= max-limit <= 200")
	}
	limit, hasLimit := op.Param("query", "limit")
	if top, ok := getNumber(limit.Schema, "maximum"); !hasLimit || !ok || int(top) != spec.MaxLimit {
		l.add(id, "list", "the query parameter limit must declare maximum equal to max-limit")
	}
	if _, ok := op.Param("query", "cursor"); !ok {
		l.add(id, "list", "the query parameter cursor is not declared")
	}
	if sorter, ok := op.Param("query", "sort"); !ok || strings.Join(getStrings(sorter.Schema, "enum"), ",") != strings.Join(spec.Sorts, ",") {
		l.add(id, "list", "the query parameter sort must be an enum of exactly the sorts of x-launchway-list")
	}
	l.pageShape(id, op)
}

func (l *linter) pageShape(id string, op Operation) {
	r, ok := op.Responses[op.Success()]
	if !ok || r.Schema == nil {
		return
	}
	s := l.doc.resolve(r.Schema)
	props := getNode(s, "properties")
	if getNode(props, "items") == nil || getNode(props, "next_cursor") == nil {
		l.add(id, "list", "the response is a page: an object with the properties items and next_cursor")
	}
}

// references checks that every "$ref" of the document names something that exists.
func (l *linter) references(v any, at string) {
	switch t := v.(type) {
	case node:
		if ref := getString(t, "$ref"); ref != "" {
			if _, ok := l.doc.pointer(ref); !ok {
				l.add("", "reference", "%s refers to %s, which does not exist", at, ref)
			}
		}
		for _, k := range sortedKeys(t) {
			l.references(t[k], at+"/"+k)
		}
	case []any:
		for i, e := range t {
			l.references(e, fmt.Sprintf("%s/%d", at, i))
		}
	}
}

// schemas requires the explorer's texts: every named schema and every property of one says what it is.
func (l *linter) schemas() {
	all := getNode(getNode(l.doc.root, "components"), "schemas")
	for _, name := range sortedKeys(all) {
		s, ok := all[name].(node)
		if !ok {
			continue
		}
		if getString(s, "description") == "" {
			l.add("", "schema-description", "schema %s needs a description", name)
		}
		props := getNode(s, "properties")
		for _, p := range sortedKeys(props) {
			sub, isNode := props[p].(node)
			if isNode && getString(sub, "description") == "" && getString(sub, "$ref") == "" {
				l.add("", "schema-description", "property %s.%s needs a description", name, p)
			}
		}
	}
}

// stream checks the operation's x-launchway-stream: a stream is a GET with no body whose success response is a stream of events,
// and its times and limits are all declared and ordered.
func (l *linter) stream(id string, op Operation) {
	st := op.Stream
	events := 0
	for _, r := range op.Responses {
		if r.Events {
			events++
		}
	}
	if st == nil {
		if events > 0 {
			l.add(id, "stream", "a text/event-stream response needs x-launchway-stream")
		}
		return
	}
	if op.Method != "GET" || op.Body != nil || op.Idempotency != "none" || op.Concurrency != "none" {
		l.add(id, "stream", "a stream is a GET with no body, no idempotency key and no ETag")
	}
	if r, ok := op.Responses[200]; !ok || !r.Events || events != 1 {
		l.add(id, "stream", "a stream answers 200 with text/event-stream, and has no other event response")
	}
	l.streamLimits(id, op)
}

// streamLimits checks the times and limits of a stream and the errors it declares.
func (l *linter) streamLimits(id string, op Operation) {
	st := op.Stream
	if len(st.Events) == 0 {
		l.add(id, "stream", "x-launchway-stream needs events: the names of the events it sends")
	}
	if st.HeartbeatMS < 1 || st.IdleMS <= st.HeartbeatMS || st.RecheckMS < st.HeartbeatMS {
		l.add(id, "stream", "x-launchway-stream needs heartbeat-ms >= 1, idle-ms > heartbeat-ms and recheck-ms >= heartbeat-ms")
	}
	if st.WriteTimeoutMS < 1 || st.ReconnectMS < 1 || st.BufferEvents < 1 || st.BufferEvents > 10000 || st.MaxEventBytes < 1 || st.MaxEventBytes > 1<<20 {
		l.add(id, "stream", "x-launchway-stream needs write-timeout-ms and reconnect-ms >= 1, 1 <= buffer-events <= 10000 and 1 <= max-event-bytes <= 1048576")
	}
	for _, code := range []string{"rate_limited", "unavailable"} {
		if !containsString(op.ErrorCodes, code) {
			l.add(id, "stream", "a stream declares the error %s (the cap on streams, and a server that is shutting down)", code)
		}
	}
}
