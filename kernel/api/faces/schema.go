package faces

import (
	"slices"
	"sort"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

// resolve follows the "$ref" of a schema to the schema it names, a few steps at most.
func resolve(doc *contract.Document, s map[string]any) map[string]any {
	for range 8 {
		ref, ok := s["$ref"].(string)
		if !ok {
			return s
		}
		next, found := doc.Schema(ref)
		if !found {
			return nil
		}
		s = next
	}
	return nil
}

// scalarType returns the scalar type of a schema (string, integer, number or boolean), or "" for an object, an array or a schema that
// says no type. A type of "null" beside another is ignored.
func scalarType(s map[string]any) string {
	var types []string
	switch t := s["type"].(type) {
	case string:
		types = []string{t}
	case []any:
		for _, e := range t {
			if text, ok := e.(string); ok && text != "null" {
				types = append(types, text)
			}
		}
	}
	if len(types) != 1 {
		return ""
	}
	switch types[0] {
	case "string", "integer", "number", "boolean":
		return types[0]
	}
	return ""
}

func enumOf(s map[string]any) []string {
	list, _ := s["enum"].([]any)
	var out []string
	for _, e := range list {
		if text, ok := e.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func describe(s map[string]any) string {
	d, _ := s["description"].(string)
	return d
}

// paramFlag makes the flag of a query or header parameter. A header that is the server's own bookkeeping, and a cookie, are not flags.
func paramFlag(doc *contract.Document, p contract.Param) (Flag, bool) {
	if p.In != "query" && p.In != "header" {
		return Flag{}, false
	}
	if strings.HasPrefix(strings.ToLower(p.Name), "x-launchway-") {
		return Flag{}, false
	}
	s := resolve(doc, p.Schema)
	f := Flag{Name: Kebab(p.Name), Wire: p.Name, Source: Source(p.In), Required: p.Required, Description: describe(s)}
	if f.Description == "" {
		f.Description = describe(p.Schema)
	}
	if t := scalarType(s); t != "" {
		f.Type, f.Enum = t, enumOf(s)
		return f, true
	}
	if items, ok := s["items"].(map[string]any); ok && p.In == "query" {
		if t := scalarType(resolve(doc, items)); t != "" {
			f.Type, f.List, f.Enum = t, true, enumOf(resolve(doc, items))
			return f, true
		}
	}
	return Flag{}, false
}

// bodyFlags makes a flag of each top-level property of the body that is a scalar.
func bodyFlags(doc *contract.Document, schema map[string]any) []Flag {
	s := resolve(doc, schema)
	props, _ := s["properties"].(map[string]any)
	required := stringList(s["required"])
	var out []Flag
	for name, v := range props {
		prop, ok := v.(map[string]any)
		if !ok {
			continue
		}
		prop = resolve(doc, prop)
		t := scalarType(prop)
		if t == "" {
			continue
		}
		out = append(out, Flag{Name: Kebab(name), Wire: name, Source: FromBody, Type: t, Required: slices.Contains(required, name), Description: describe(prop), Enum: enumOf(prop)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Wire < out[j].Wire })
	return out
}

func stringList(v any) []string {
	list, _ := v.([]any)
	var out []string
	for _, e := range list {
		if text, ok := e.(string); ok {
			out = append(out, text)
		}
	}
	return out
}
