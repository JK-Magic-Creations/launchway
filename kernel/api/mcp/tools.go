package mcp

import (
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

// toolSet is the tools of one contract.
type toolSet struct {
	ordered []*tool
	byName  map[string]*tool
}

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
	return faces.Ineligible(op) == "" && op.Safety != contract.SafetyDecision
}

// buildTools makes the tools of a contract (JSON or YAML). An operation whose parameters would take the name of the body or of the
// confirmation is no tool.
func buildTools(text []byte) (*toolSet, error) {
	cat, err := faces.Build(text)
	if err != nil {
		return nil, err
	}
	set := &toolSet{byName: map[string]*tool{}}
	for _, cmd := range cat.Commands {
		if !hasTool(cmd.Operation) {
			continue
		}
		t, ok := makeTool(cat.Document(), cmd)
		if !ok || set.byName[t.name] != nil {
			continue
		}
		set.byName[t.name] = t
		set.ordered = append(set.ordered, t)
	}
	sort.Slice(set.ordered, func(i, j int) bool { return set.ordered[i].name < set.ordered[j].name })
	return set, nil
}

func makeTool(doc *contract.Document, cmd faces.Command) (*tool, bool) {
	op := cmd.Operation
	t := &tool{name: toolName(op.ID), cmd: cmd, op: op, flags: map[string]faces.Flag{}}
	props := map[string]any{}
	var required []string
	for _, p := range cmd.Positionals {
		props[p.Name] = map[string]any{"type": "string", "description": p.Description}
		required = append(required, p.Name)
	}
	for _, f := range cmd.Flags {
		name, ok := inputName(f)
		if !ok {
			continue
		}
		if _, taken := props[name]; taken || name == inputBody || name == inputConfirm {
			return nil, false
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
	return t, true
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
