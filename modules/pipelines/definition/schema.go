package definition

import "slices"

// Schema returns the JSON Schema (draft 2020-12) of the definition file, for an editor to complete keys and
// underline the ones that do not exist before the file is saved. It is generated from the same key tables the
// parser reads (PIPE-21), so a key is in the schema exactly when the parser accepts it. A key that is
// recognized but not supported yet is not in the properties, so an editor flags it, and it is listed with its
// explanation under x-not-yet-supported. The schema says which keys exist and the shape of their values; the
// parser stays the judge of values, and says exactly what is wrong.
func Schema(l Limits) ([]byte, error) {
	l = l.filled()
	g := theGrammar()
	defs := map[string]any{}
	for _, o := range g.objects() {
		defs[o.id] = objectSchema(o, l)
	}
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
	if req := requiredKeys(o.id); len(req) > 0 {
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

// Keys lists the keys of each kind of mapping the parser accepts, by the name the schema gives the mapping
// (pipeline, on, push, pull_request, checkout, defaults, step, when, secret, artifact). It is for tests and for
// the reference page, which must list exactly these.
func Keys() map[string][]string {
	out := map[string][]string{}
	for _, o := range theGrammar().objects() {
		keys := o.supported()
		slices.Sort(keys)
		out[o.id] = keys
	}
	return out
}

// NotYetSupported lists the keys that are recognized and refused, by the same names as Keys.
func NotYetSupported() map[string][]string {
	out := map[string][]string{}
	for _, o := range theGrammar().objects() {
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
