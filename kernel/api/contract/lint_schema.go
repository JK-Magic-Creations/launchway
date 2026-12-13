package contract

import (
	"fmt"
	"strings"
)

// schemaKeywords are the keys a schema object may hold: the keywords of JSON Schema 2020-12 and the few OpenAPI 3.1 adds. Any
// other key is a mistake, such as a misspelt keyword or a word a one-line mapping split off a description at a comma; an
// extension starts with "x-".
func schemaKeywords() map[string]bool {
	out := map[string]bool{}
	for _, k := range []string{
		"$ref", "$schema", "$id", "$defs", "$comment", "$anchor", "$dynamicRef", "$dynamicAnchor",
		"type", "format", "title", "description", "enum", "const", "default", "examples", "example", "deprecated", "readOnly",
		"writeOnly", "properties", "additionalProperties", "patternProperties", "propertyNames", "required", "minProperties",
		"maxProperties", "dependentRequired", "dependentSchemas", "unevaluatedProperties", "items", "prefixItems", "minItems",
		"maxItems", "uniqueItems", "contains", "minContains", "maxContains", "unevaluatedItems", "minLength", "maxLength", "pattern",
		"minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum", "multipleOf", "allOf", "anyOf", "oneOf", "not", "if", "then",
		"else", "discriminator", "xml", "externalDocs", "contentMediaType", "contentEncoding", "contentSchema",
	} {
		out[k] = true
	}
	return out
}

// valueKeys are the keys whose values are data, not structure: a null there is a value the document means.
func valueKeys() map[string]bool {
	return map[string]bool{"example": true, "examples": true, "default": true, "const": true, "enum": true}
}

// schemaKeys refuses a key of a schema object that is not a schema keyword or an extension, and a key anywhere in the document
// whose value is null outside the values of examples, defaults, constants and enumerations.
func (l *linter) schemaKeys() {
	w := keyWalker{l: l, keywords: schemaKeywords(), values: valueKeys()}
	w.document(l.doc.root, "#")
	for _, name := range sortedKeys(getNode(getNode(l.doc.root, "components"), "schemas")) {
		w.schema(getNode(getNode(l.doc.root, "components"), "schemas")[name], "#/components/schemas/"+name)
	}
}

type keyWalker struct {
	l        *linter
	keywords map[string]bool
	values   map[string]bool
}

// document walks what is not a schema, looking for null values and for the schemas it holds under "schema".
func (w keyWalker) document(v any, at string) {
	switch t := v.(type) {
	case node:
		for _, k := range sortedKeys(t) {
			where := at + "/" + escapePointer(k)
			switch {
			case t[k] == nil:
				w.l.add("", "schema-key", "%s has no value", where)
			case w.values[k]:
			case k == "schema":
				w.schema(t[k], where)
			case at == "#/components" && k == "schemas":
			default:
				w.document(t[k], where)
			}
		}
	case []any:
		for i, e := range t {
			w.document(e, fmt.Sprintf("%s/%d", at, i))
		}
	}
}

// schema walks one schema object and the schemas inside it.
func (w keyWalker) schema(v any, at string) {
	s, ok := v.(node)
	if !ok {
		return
	}
	for _, k := range sortedKeys(s) {
		where := at + "/" + escapePointer(k)
		switch {
		case s[k] == nil:
			w.l.add("", "schema-key", "%s has no value", where)
			continue
		case !w.keywords[k] && !strings.HasPrefix(k, "x-"):
			w.l.add("", "schema-key", "%s is not a schema keyword or an x- extension", where)
			continue
		}
		switch k {
		case "properties", "patternProperties", "$defs", "dependentSchemas":
			sub := getNode(s, k)
			for _, name := range sortedKeys(sub) {
				w.schema(sub[name], where+"/"+escapePointer(name))
			}
		case "items", "additionalProperties", "not", "if", "then", "else", "contains", "propertyNames", "unevaluatedItems",
			"unevaluatedProperties", "contentSchema":
			w.schema(s[k], where)
		case "allOf", "anyOf", "oneOf", "prefixItems":
			for i, e := range getList(s, k) {
				w.schema(e, fmt.Sprintf("%s/%d", where, i))
			}
		}
	}
}
