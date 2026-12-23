package definition

import (
	"slices"
	"strings"
)

// Schema returns the JSON Schema (draft 2020-12) of the definition file, for an editor to complete keys and
// underline the ones that do not exist before the file is saved. It is generated from the same key tables the
// parser reads (PIPE-21), so a key is in the schema exactly when the parser accepts it. A key that is
// recognized but not supported yet is not in the properties, so an editor flags it, and it is listed with its
// explanation under x-not-yet-supported. The schema says which keys exist and the shape of their values; the
// parser stays the judge of values, and says exactly what is wrong.
func Schema(l Limits) ([]byte, error) {
	return schemaOf(theGrammar(), l)
}

func schemaOf(g grammar, l Limits) ([]byte, error) {
	l = l.filled()
	defs := map[string]any{}
	for _, o := range g.running() {
		defs[o.id] = objectSchema(o, l)
	}
	addStepList(defs, l)
	dropUndefined(defs, defs)
	root := map[string]any{
		"$schema":     "https://json-schema.org/draft/2020-12/schema",
		"title":       "Pipeline definition",
		"description": "A pipeline definition file: " + DefaultPath + ", or a file in " + PipelinesDir + ".",
		"$ref":        "#/$defs/pipeline",
		"$defs":       defs,
	}
	return marshal(root)
}

func objectSchema(o object, l Limits) map[string]any {
	props := map[string]any{}
	later := map[string]any{}
	for _, k := range o.keys {
		if k.later != "" {
			later[k.name] = k.later
			continue
		}
		shape := k.shape(l)
		shape["description"] = k.doc
		props[k.name] = shape
	}
	s := map[string]any{
		"type":                 "object",
		"description":          o.title,
		"properties":           props,
		"additionalProperties": false,
	}
	req := requiredKeys(o.id)
	for _, k := range o.keys {
		if k.required && k.later == "" {
			req = append(req, k.name)
		}
	}
	slices.Sort(req)
	if len(req) > 0 {
		s["required"] = req
	}
	if len(later) > 0 {
		s["x-not-yet-supported"] = later
	}
	return s
}

// requiredKeys are the keys a mapping must have. The pipeline name is required only in the default file, which
// the schema cannot know, so it is left to the parser.
func requiredKeys(id string) []string {
	switch id {
	case "pipeline":
		return []string{"steps"}
	case "step":
		return []string{"run"}
	case "secret":
		return []string{"key", "store"}
	case "artifact":
		return []string{"name", "paths"}
	case "output":
		return []string{"path", "type"}
	}
	return nil
}

func ref(id string) func(Limits) map[string]any {
	return func(Limits) map[string]any { return map[string]any{"$ref": "#/$defs/" + id} }
}

func stringShape(pattern string, maxLen int) map[string]any {
	return map[string]any{"type": "string", "pattern": pattern, "maxLength": maxLen}
}

func patternList() func(Limits) map[string]any {
	return func(l Limits) map[string]any {
		item := map[string]any{"type": "string", "minLength": 1, "maxLength": l.PatternBytes}
		return map[string]any{"oneOf": []any{item, map[string]any{"type": "array", "items": item, "maxItems": l.Patterns}}}
	}
}

// pathList is a patternList that holds at least one path.
func pathList() func(Limits) map[string]any {
	return func(l Limits) map[string]any {
		shape := patternList()(l)
		alts, ok := shape["oneOf"].([]any)
		if !ok {
			return shape
		}
		for _, alt := range alts {
			if m, isMap := alt.(map[string]any); isMap && m["type"] == "array" {
				m["minItems"] = 1
			}
		}
		return shape
	}
}

// containerNameShape is the name of a container of the file.
func containerNameShape() func(Limits) map[string]any {
	return func(Limits) map[string]any { return stringShape(containerNamePattern, 40) }
}

func imageShape() func(Limits) map[string]any {
	return func(l Limits) map[string]any {
		return map[string]any{"type": "string", "maxLength": l.ImageBytes,
			"pattern": `^(localhost|[^\s/@]*[.:][^\s/@]*)/\S+[:@]\S+$`}
	}
}

func envShape() func(Limits) map[string]any {
	return func(l Limits) map[string]any {
		return map[string]any{"type": "object", "maxProperties": l.EnvVars,
			"propertyNames":        map[string]any{"pattern": envNamePattern},
			"additionalProperties": map[string]any{"type": []any{"string", "number", "boolean", "null"}}}
	}
}

func durationShape() func(Limits) map[string]any {
	return func(Limits) map[string]any {
		return map[string]any{"type": "string", "pattern": `^([0-9]+h)?([0-9]+m)?([0-9]+s)?$`, "minLength": 2}
	}
}

// dropUndefined removes, from every choice of shapes, the ones that point at a mapping the schema does not have:
// a kind of step that is not run yet is not one a step can be.
func dropUndefined(v any, defs map[string]any) {
	switch x := v.(type) {
	case map[string]any:
		if alts, ok := x["oneOf"].([]any); ok {
			x["oneOf"] = slices.DeleteFunc(alts, func(alt any) bool {
				to, isRef := mapValue(alt)["$ref"].(string)
				_, known := defs[strings.TrimPrefix(to, "#/$defs/")]
				return isRef && !known
			})
		}
		for _, child := range x {
			dropUndefined(child, defs)
		}
	case []any:
		for _, child := range x {
			dropUndefined(child, defs)
		}
	}
}

// Keys lists the keys of each kind of mapping the parser accepts, by the name the schema gives the mapping
// (pipeline, on, push, pull_request, checkout, defaults, step, when, secret, artifact, output). It is for tests and for
// the reference page, which must list exactly these.
func Keys() map[string][]string { return keysOf(theGrammar()) }

func keysOf(g grammar) map[string][]string {
	out := map[string][]string{}
	for _, o := range g.running() {
		keys := o.supported()
		slices.Sort(keys)
		out[o.id] = keys
	}
	return out
}

// NotYetSupported lists the keys that are recognized and refused, by the same names as Keys.
func NotYetSupported() map[string][]string {
	out := map[string][]string{}
	for _, o := range theGrammar().running() {
		var keys []string
		for _, k := range o.keys {
			if k.later != "" {
				keys = append(keys, k.name)
			}
		}
		slices.Sort(keys)
		out[o.id] = keys
	}
	return out
}

// addStepList adds the schema of the list form of steps: an item is a step with a name beside its keys, or a
// block of at least two such steps that run together.
func addStepList(defs map[string]any, l Limits) {
	var alts []any
	for _, id := range append([]string{"step"}, stepKindIDs()...) {
		def, ok := defs[id].(map[string]any)
		if !ok {
			continue
		}
		item := map[string]any{}
		for k, v := range def {
			item[k] = v
		}
		props := map[string]any{"name": stringShape(stepNamePattern, 63)}
		if old, ok := def["properties"].(map[string]any); ok {
			for k, v := range old {
				props[k] = v
			}
		}
		item["properties"] = props
		var req []string
		if r, has := def["required"].([]string); has {
			req = r
		}
		item["required"] = append(slices.Clone(req), "name")
		defs[id+"_item"] = item
		alts = append(alts, ref(id+"_item")(l))
	}
	step := map[string]any{"oneOf": alts}
	defs["step_list_item"] = step
	block := map[string]any{"type": "object", "additionalProperties": false, "required": []string{"parallel"},
		"properties": map[string]any{"parallel": map[string]any{"type": "array", "minItems": 2, "maxItems": l.Steps, "items": ref("step_list_item")(l)}}}
	defs["step_list"] = map[string]any{"type": "array", "minItems": 1, "maxItems": l.Steps,
		"items": map[string]any{"oneOf": []any{ref("step_list_item")(l), block}}}
}
