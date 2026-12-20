package mcp

import (
	"errors"
	"slices"
	"sort"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
)

// tool is one operation of the contract as a tool.
type tool struct {
	name        string
	cmd         faces.Command
	op          contract.Operation
	input       map[string]any
	output      map[string]any
	annotations map[string]any
	// flags maps the name of an input to the flag of the command it fills.
	flags map[string]faces.Flag
}

// toolSet is the tools of one contract, made once when the server starts and never changed after: a request reads it with no lock.
type toolSet struct {
	version string
	ordered []*tool
	byName  map[string]*tool
	// groups are the tools whose operations the Authorizer cannot tell apart: the same permission and the same safety. The Authorizer
	// judges a caller by who they are, which Organization, the permission, the safety and whether the call came through the endpoint,
	// so one answer serves the whole group.
	groups []*group
}

type group struct {
	op    contract.Operation
	tools []*tool
}

// ErrTools means the contract cannot be made into tools: two operations would take one name, or an operation has an input that takes
// the name of one the endpoint adds. A server with such a contract does not start.
var ErrTools = errors.New("mcp: the contract cannot be made into tools")

// ToolsError is ErrTools with what it is about: the operation that could not be made a tool and, when it is one input's name, the input.
type ToolsError struct {
	Operation, Input, Reason string
}

func (e *ToolsError) Error() string { return ErrTools.Error() + ": " + e.Reason }

// Unwrap makes errors.Is(err, ErrTools) true.
func (*ToolsError) Unwrap() error { return ErrTools }

// reserved are the names of the inputs the endpoint adds to a tool, which no input of an operation may take.
func reserved() []string { return []string{inputBody, inputConfirm, inputKey, inputMatch} }

const (
	inputBody    = "body"
	inputConfirm = "confirm"
	inputKey     = "idempotency_key"
	inputMatch   = "if_match"
)

// toolName is the name of a tool: the operation id in snake case.
func toolName(operationID string) string {
	return strings.ReplaceAll(faces.Kebab(operationID), "-", "_")
}

// hasTool says whether an operation is a tool: the one rule of the command line (faces.Ineligible), and never a decision, for any
// caller.
func hasTool(op contract.Operation) bool {
	return faces.AgentIneligible(op) == "" && op.Safety != contract.SafetyDecision
}

// buildTools makes the tools of a contract (JSON or YAML). It refuses a contract in which two operations take one tool name, or an
// operation takes an input name that is the body's, the confirmation's or one of the two headers' (nothing is dropped or overwritten
// quietly: the tool an agent would call would not be the operation its name says).
func buildTools(text []byte, version string) (*toolSet, error) {
	cat, err := faces.Build(text)
	if err != nil {
		return nil, err
	}
	// An operation that lost its name to another (the command line gives a name to neither) would be a tool called the same: it is an error
	// here, not a tool missing without a word.
	ops := map[string]contract.Operation{}
	for _, op := range cat.Document().Operations() {
		ops[op.ID] = op
	}
	for _, s := range cat.Skipped {
		if op, ok := ops[s.OperationID]; ok && strings.HasPrefix(s.Reason, "ambiguous") && hasTool(op) {
			return nil, &ToolsError{Operation: s.OperationID, Reason: s.Reason}
		}
	}
	set := &toolSet{version: version, byName: map[string]*tool{}}
	for _, cmd := range cat.Commands {
		if !hasTool(cmd.Operation) {
			continue
		}
		t, err := makeTool(cat.Document(), cmd)
		if err != nil {
			return nil, err
		}
		if other := set.byName[t.name]; other != nil {
			return nil, &ToolsError{Operation: t.op.ID, Reason: other.op.ID + " and " + t.op.ID + " are both the tool " + t.name}
		}
		set.byName[t.name] = t
		set.ordered = append(set.ordered, t)
	}
	sort.Slice(set.ordered, func(i, j int) bool { return set.ordered[i].name < set.ordered[j].name })
	byKey := map[string]*group{}
	for _, t := range set.ordered {
		key := t.op.Permission + "\x00" + t.op.Safety
		g := byKey[key]
		if g == nil {
			g = &group{op: t.op}
			byKey[key] = g
			set.groups = append(set.groups, g)
		}
		g.tools = append(g.tools, t)
	}
	return set, nil
}

func makeTool(doc *contract.Document, cmd faces.Command) (*tool, error) {
	op := cmd.Operation
	t := &tool{name: toolName(op.ID), cmd: cmd, op: op, flags: map[string]faces.Flag{}}
	props := map[string]any{}
	var required []string
	taken := func(name string) error {
		if _, dup := props[name]; dup || slices.Contains(reserved(), name) {
			return &ToolsError{Operation: op.ID, Input: name, Reason: op.ID + " has an input called " + name + ", which is taken"}
		}
		return nil
	}
	for _, p := range cmd.Positionals {
		if err := taken(p.Name); err != nil {
			return nil, err
		}
		props[p.Name] = map[string]any{"type": "string", "description": p.Description}
		required = append(required, p.Name)
	}
	for _, f := range cmd.Flags {
		name, ok := inputName(f)
		if !ok {
			continue
		}
		if err := freeName(op.ID, name, props, taken); err != nil {
			return nil, err
		}
		props[name] = flagSchema(f)
		t.flags[name] = f
		if f.Required {
			required = append(required, name)
		}
	}
	if op.Idempotency == "required" {
		required = append(required, inputKey)
	}
	if cmd.TakesBody {
		props[inputBody] = bodySchema(doc, op)
		if cmd.BodyRequired {
			required = append(required, inputBody)
		}
	}
	if op.Safety == contract.SafetyDestructive {
		props[inputConfirm] = map[string]any{"type": "string", "enum": []any{t.name}, "description": "Set to the name of this tool to confirm that it removes something."}
		required = append(required, inputConfirm)
	}
	slices.Sort(required)
	t.input = map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		t.input["required"] = toAny(required)
	}
	t.output = outputSchema(doc, op)
	t.annotations = annotationsOf(op)
	return t, nil
}

// freeName says whether an input may take name: the key and the ETag of the endpoint are the flags' own and only a second one is a clash,
// any other name must not be taken by the endpoint's inputs or by another.
func freeName(op, name string, props map[string]any, taken func(string) error) error {
	if name != inputKey && name != inputMatch {
		return taken(name)
	}
	if _, dup := props[name]; dup {
		return &ToolsError{Operation: op, Input: name, Reason: op + " has two inputs called " + name}
	}
	return nil
}

func toAny(list []string) []any {
	out := make([]any, len(list))
	for i, s := range list {
		out[i] = s
	}
	return out
}

// inputName names the input a flag fills: the wire name of a query parameter, and for a header only the two a tool may set. A flag
// of the body is not an input: the body is one input.
func inputName(f faces.Flag) (string, bool) {
	switch {
	case f.Source == faces.FromQuery:
		return f.Wire, true
	case f.Source == faces.FromHeader && strings.EqualFold(f.Wire, "Idempotency-Key"):
		return inputKey, true
	case f.Source == faces.FromHeader && strings.EqualFold(f.Wire, "If-Match"):
		return inputMatch, true
	}
	return "", false
}

func flagSchema(f faces.Flag) map[string]any {
	one := map[string]any{"type": f.Type}
	if len(f.Enum) > 0 {
		one["enum"] = toAny(f.Enum)
	}
	if f.Description != "" {
		one["description"] = f.Description
	}
	if f.List {
		return map[string]any{"type": "array", "items": one, "description": f.Description}
	}
	return one
}

func bodySchema(doc *contract.Document, op contract.Operation) any {
	if op.Body == nil || op.Body.Schema == nil {
		return map[string]any{"type": "object"}
	}
	return inline(doc, op.Body.Schema, 0)
}

// outputSchema is the response schema of the operation's success, when it is an object a client can be told to expect.
func outputSchema(doc *contract.Document, op contract.Operation) map[string]any {
	r, ok := op.Responses[op.Success()]
	if !ok || r.Schema == nil {
		return nil
	}
	out, ok := inline(doc, r.Schema, 0).(map[string]any)
	if !ok || out["type"] != "object" {
		return nil
	}
	return out
}

const maxRefDepth = 6

// inline writes a schema with every $ref replaced by what it names, so that the schema of a tool stands alone. A reference deeper than
// maxRefDepth, or that cannot be found, is left as a schema that allows anything.
func inline(doc *contract.Document, s any, depth int) any {
	switch v := s.(type) {
	case map[string]any:
		if ref, ok := v["$ref"].(string); ok {
			target, found := doc.Schema(ref)
			if !found || depth >= maxRefDepth {
				return map[string]any{}
			}
			return inline(doc, target, depth+1)
		}
		out := make(map[string]any, len(v))
		for k, x := range v {
			out[k] = inline(doc, x, depth)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = inline(doc, x, depth)
		}
		return out
	}
	return s
}

// annotationsOf says what a client may rely on of a tool: it is read-only when the operation is a read, and destructive when it
// removes something. They come from the mark of the contract, never from the method. A change is neither.
func annotationsOf(op contract.Operation) map[string]any {
	read := op.Safety == contract.SafetyRead
	a := map[string]any{"title": op.Summary, "readOnlyHint": read, "openWorldHint": false}
	if !read {
		a["destructiveHint"] = op.Safety == contract.SafetyDestructive
		a["idempotentHint"] = op.Idempotency != "none"
	}
	return a
}

const maxDescription = 1200

func (t *tool) description() string {
	text := strings.TrimSpace(t.op.Summary + ". " + t.op.Description)
	if len(text) > maxDescription {
		text = text[:maxDescription]
	}
	return text
}

// listed is the tool as tools/list shows it to a client of a version.
func (t *tool) listed(version string) map[string]any {
	out := map[string]any{"name": t.name, "description": t.description(), "inputSchema": t.input, "annotations": t.annotations}
	if structured(version) {
		out["title"] = t.op.Summary
		if t.output != nil {
			out["outputSchema"] = t.output
		}
	}
	return out
}
