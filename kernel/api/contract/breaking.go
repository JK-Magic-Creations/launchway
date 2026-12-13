package contract

import (
	"fmt"
	"sort"
)

// Change is one break of a promise an earlier version of the contract made.
type Change struct {
	// Key names the change in a way that does not move when the text of the message does: an override names it.
	Key string
	// Message says what changed, for the person who reads the gate's output.
	Message string
}

// Override is a reviewed permission to break one promise: the key of the change and the reason it was allowed.
type Override struct {
	Key    string `json:"key"`
	Reason string `json:"reason"`
}

// Breaking compares the contract with the one it replaces and returns what no longer holds for a client written against
// the old one: an operation removed or moved, a parameter or field removed or narrowed, a request field that became
// required, a response field that went away or became optional, a response type that widened, an error code removed, a
// route class that lost room. Additions are not breaking: a new operation, a new optional request field, a new response
// field, a new error code. The result is in a stable order.
func Breaking(base, next *Document) []Change {
	c := &comparer{base: base, next: next}
	c.operations()
	c.catalogue()
	c.classes()
	sort.SliceStable(c.out, func(i, j int) bool { return c.out[i].Key < c.out[j].Key })
	return c.out
}

// Unreviewed returns the changes no override allows, and the overrides that allow nothing (they are stale and must be
// removed, so the list never grows into a general permission).
func Unreviewed(changes []Change, overrides []Override) (remaining []Change, stale []Override) {
	used := map[string]bool{}
	allowed := map[string]bool{}
	for _, o := range overrides {
		allowed[o.Key] = true
	}
	for _, ch := range changes {
		if allowed[ch.Key] {
			used[ch.Key] = true
			continue
		}
		remaining = append(remaining, ch)
	}
	for _, o := range overrides {
		if !used[o.Key] {
			stale = append(stale, o)
		}
	}
	return remaining, stale
}

type comparer struct {
	base, next *Document
	op         string
	out        []Change
}

func (c *comparer) add(kind, where, format string, args ...any) {
	key := c.op + ":" + kind
	if where != "" {
		key += ":" + where
	}
	c.out = append(c.out, Change{Key: key, Message: fmt.Sprintf("%s: %s", c.opName(), fmt.Sprintf(format, args...))})
}

func (c *comparer) opName() string {
	if c.op == "" {
		return "the contract"
	}
	return "operation " + c.op
}

func (c *comparer) operations() {
	for _, old := range c.base.ops {
		c.op = old.ID
		cur, ok := c.next.Operation(old.ID)
		if !ok {
			c.add("removed-operation", "", "was removed")
			continue
		}
		if cur.Method != old.Method || cur.Path != old.Path {
			c.add("moved-operation", "", "moved from %s %s to %s %s", old.Method, old.Path, cur.Method, cur.Path)
		}
		c.rules(old, cur)
		c.params(old, cur)
		c.body(old, cur)
		c.streaming(old, cur)
		c.responses(old, cur)
	}
	c.op = ""
}

func rank(mode string) int {
	switch mode {
	case "required":
		return 2
	case "optional":
		return 1
	}
	return 0
}

func (c *comparer) rules(old, cur Operation) {
	if old.Scope != cur.Scope {
		c.add("changed-scope", "", "changed scope from %s to %s", old.Scope, cur.Scope)
	}
	if old.Auth == "none" && cur.Auth != "none" {
		c.add("authentication-added", "", "now needs authentication")
	}
	if rank(cur.Idempotency) > rank(old.Idempotency) && cur.Idempotency == "required" {
		c.add("idempotency-key-required", "", "now requires an idempotency key")
	}
	if old.Concurrency != "etag" && cur.Concurrency == "etag" {
		c.add("if-match-required", "", "now requires If-Match")
	}
}

func (c *comparer) streaming(old, cur Operation) {
	if (old.Stream == nil) != (cur.Stream == nil) {
		c.add("changed-streaming", "", "the operation changed between a stream and an ordinary request and response")
		return
	}
	if old.Stream == nil {
		return
	}
	for _, name := range old.Stream.Events {
		if !containsString(cur.Stream.Events, name) {
			c.add("removed-event", name, "the stream no longer sends the event %s", name)
		}
	}
}

func (c *comparer) params(old, cur Operation) {
	for _, p := range old.Params {
		n, ok := cur.Param(p.In, p.Name)
		if !ok {
			c.add("removed-param", p.In+"."+p.Name, "the %s parameter %s was removed", p.In, p.Name)
			continue
		}
		if n.Required && !p.Required {
			c.add("param-now-required", p.In+"."+p.Name, "the %s parameter %s is now required", p.In, p.Name)
		}
		c.schema(p.In+"."+p.Name, p.Schema, n.Schema, true)
	}
	for _, n := range cur.Params {
		if _, had := old.Param(n.In, n.Name); !had && n.Required {
			c.add("new-required-param", n.In+"."+n.Name, "the %s parameter %s was added as required", n.In, n.Name)
		}
	}
}

func (c *comparer) body(old, cur Operation) {
	switch {
	case old.Body == nil && cur.Body != nil && cur.Body.Required:
		c.add("new-required-body", "", "now requires a request body")
	case old.Body != nil && cur.Body == nil:
		c.add("removed-body", "", "no longer takes a request body")
	case old.Body != nil && cur.Body != nil:
		if cur.Body.Required && !old.Body.Required {
			c.add("body-now-required", "", "the request body is now required")
		}
		c.schema("request", old.Body.Schema, cur.Body.Schema, true)
	}
}

func (c *comparer) responses(old, cur Operation) {
	for _, status := range sortedStatuses(old.Responses) {
		o := old.Responses[status]
		n, ok := cur.Responses[status]
		if !ok {
			if status < 300 {
				c.add("removed-response", fmt.Sprint(status), "the %d response was removed", status)
			}
			continue
		}
		if status < 300 && !o.Problem {
			c.schema(fmt.Sprintf("response%d", status), o.Schema, n.Schema, false)
		}
	}
}

func (c *comparer) catalogue() {
	for _, old := range c.base.ErrorCodes() {
		cur, ok := c.next.ErrorCode(old.Code)
		switch {
		case !ok:
			c.add("removed-error-code", old.Code, "the error code %s was removed", old.Code)
		case cur.Status != old.Status:
			c.add("changed-error-status", old.Code, "the error code %s changed status from %d to %d", old.Code, old.Status, cur.Status)
		}
	}
}

func (c *comparer) classes() {
	for _, name := range sortedClassNames(c.base.classes) {
		old := c.base.classes[name]
		cur, ok := c.next.classes[name]
		switch {
		case !ok:
			c.add("removed-class", name, "the route class %s was removed", name)
		case cur.MaxBodyBytes < old.MaxBodyBytes:
			c.add("smaller-body-limit", name, "the route class %s takes smaller bodies", name)
		}
	}
}

func sortedClassNames(m map[string]Class) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// schema compares two schemas. A request schema may only grow (what the old one accepted, the new one accepts); a response
// schema may only shrink (what the new one can send, the old one allowed), and may not lose a property.
func (c *comparer) schema(where string, a, b node, request bool) {
	c.compare(where, c.base.followRef(a), c.next.followRef(b), request, 0)
}

func (d *Document) followRef(n node) node {
	if n == nil {
		return nil
	}
	if getString(n, "$ref") == "" {
		return n
	}
	return d.resolve(n)
}

func (c *comparer) compare(where string, a, b node, request bool, depth int) {
	if depth > 24 || (a == nil && b == nil) {
		return
	}
	if a == nil || b == nil {
		if a != nil {
			c.add("removed-schema", where, "%s lost its schema", where)
		}
		return
	}
	c.kinds(where, a, b, request)
	c.enums(where, a, b, request)
	c.bounds(where, a, b, request)
	c.composition(where, a, b)
	c.members(where, a, b, request, depth)
}

func typeSet(n node) map[string]bool {
	out := map[string]bool{}
	switch t := n["type"].(type) {
	case string:
		out[t] = true
	case []any:
		for _, e := range t {
			if s, ok := e.(string); ok {
				out[s] = true
			}
		}
	}
	return out
}

// covers says whether a set of types accepts every value of the type t.
func covers(set map[string]bool, t string) bool {
	return len(set) == 0 || set[t] || (t == "integer" && set["number"])
}

func (c *comparer) kinds(where string, a, b node, request bool) {
	ta, tb := typeSet(a), typeSet(b)
	wide, narrow := tb, ta
	if !request {
		wide, narrow = ta, tb
	}
	for _, t := range sortedBoolKeys(narrow) {
		if !covers(wide, t) {
			c.add("changed-type", where, "%s: the type %s is no longer compatible", where, t)
		}
	}
	if len(narrow) == 0 && len(wide) > 0 {
		c.add("changed-type", where, "%s: the type became less specific for a response or more specific for a request", where)
	}
	if f := getString(b, "format"); f != getString(a, "format") && (request || getString(a, "format") != "") {
		c.add("changed-format", where, "%s: the format changed", where)
	}
	if p := getString(b, "pattern"); p != getString(a, "pattern") && (request || getString(a, "pattern") != "") {
		c.add("changed-pattern", where, "%s: the pattern changed", where)
	}
}

func sortedBoolKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (c *comparer) enums(where string, a, b node, request bool) {
	old, cur := getList(a, "enum"), getList(b, "enum")
	if request {
		switch {
		case len(old) == 0 && len(cur) > 0:
			c.add("narrowed-enum", where, "%s: now accepts only a list of values", where)
		case len(cur) > 0 && !hasAll(cur, old):
			c.add("changed-enum", where, "%s: a value it accepted is no longer allowed", where)
		}
		return
	}
	switch {
	case len(cur) == 0 && len(old) > 0:
		c.add("widened-enum", where, "%s: no longer limited to its list of values", where)
	case len(old) > 0 && !hasAll(old, cur):
		c.add("widened-enum", where, "%s: now sends a value outside its old list", where)
	}
}

// hasAll says whether every value of want is in list.
func hasAll(list, want []any) bool {
	for _, v := range want {
		if !hasValue(list, v) {
			return false
		}
	}
	return true
}

func hasValue(list []any, v any) bool {
	for _, e := range list {
		if sameValue(e, v) {
			return true
		}
	}
	return false
}

func (c *comparer) bounds(where string, a, b node, request bool) {
	type bound struct {
		key   string
		lower bool
	}
	for _, bd := range []bound{{"minLength", true}, {"minimum", true}, {"minItems", true}, {"exclusiveMinimum", true}, {"maxLength", false}, {"maximum", false}, {"maxItems", false}, {"exclusiveMaximum", false}} {
		va, hadOld := getNumber(a, bd.key)
		vb, hasNew := getNumber(b, bd.key)
		broke := false
		if request {
			broke = hasNew && (!hadOld || (bd.lower && vb > va) || (!bd.lower && vb < va))
		} else {
			broke = hadOld && (!hasNew || (bd.lower && vb < va) || (!bd.lower && vb > va))
		}
		if broke {
			c.add("changed-bound", where+"."+bd.key, "%s: %s changed in a way a client can notice", where, bd.key)
		}
	}
}

func (c *comparer) composition(where string, a, b node) {
	for _, kw := range []string{"allOf", "anyOf", "oneOf"} {
		if fmt.Sprint(a[kw]) != fmt.Sprint(b[kw]) {
			c.add("changed-composition", where+"."+kw, "%s: %s changed", where, kw)
		}
	}
}

func (c *comparer) members(where string, a, b node, request bool, depth int) {
	pa, pb := getNode(a, "properties"), getNode(b, "properties")
	ra, rb := getStrings(a, "required"), getStrings(b, "required")
	for _, name := range sortedKeys(pa) {
		sub, ok := pb[name].(node)
		if !ok {
			c.add("removed-field", where+"."+name, "%s: the field %s was removed", where, name)
			continue
		}
		c.compare(where+"."+name, c.base.followRef(getNode(pa, name)), c.next.followRef(sub), request, depth+1)
	}
	if request {
		for _, name := range rb {
			if !containsString(ra, name) {
				c.add("new-required-field", where+"."+name, "%s: the field %s is now required", where, name)
			}
		}
	} else {
		for _, name := range ra {
			if !containsString(rb, name) {
				c.add("optional-field", where+"."+name, "%s: the field %s is no longer always present", where, name)
			}
		}
	}
	c.compare(where+"[]", c.base.followRef(getNode(a, "items")), c.next.followRef(getNode(b, "items")), request, depth+1)
}
