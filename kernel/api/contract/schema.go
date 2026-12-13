package contract

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Violation is one way a value does not fit a schema. The message says what is wrong and never repeats the value, so it is
// safe to send back to the caller.
type Violation struct {
	// Pointer is the JSON pointer to the part of the value ("" is the whole value).
	Pointer string `json:"pointer"`
	// Message says what is wrong.
	Message string `json:"message"`
}

const (
	maxViolations = 20
	maxDepth      = 48
)

// Validate checks a value against a schema of the document and returns what is wrong, at most twenty findings. The value is
// what encoding/json decodes into an any (with UseNumber or without). It understands the parts of JSON Schema the contract
// uses: $ref, allOf, anyOf, oneOf, type (also a list), enum, const, format (uuid, date-time, date), pattern, the length,
// range and size bounds, items, properties, required and additionalProperties.
func (d *Document) Validate(schema map[string]any, value any) []Violation {
	v := &validator{doc: d}
	v.check(schema, value, "", 0)
	return v.out
}

type validator struct {
	doc *Document
	out []Violation
}

func (v *validator) add(ptr, msg string) {
	if len(v.out) < maxViolations {
		v.out = append(v.out, Violation{Pointer: ptr, Message: msg})
	}
}

func (v *validator) check(s node, val any, ptr string, depth int) {
	if s == nil || len(v.out) >= maxViolations {
		return
	}
	if depth > maxDepth {
		v.add(ptr, "is nested too deeply")
		return
	}
	if ref := getString(s, "$ref"); ref != "" {
		target := v.doc.resolve(s)
		if target == nil {
			v.add(ptr, "refers to a schema that does not exist or loops")
			return
		}
		v.check(target, val, ptr, depth+1)
	}
	v.combine(s, val, ptr, depth)
	if !v.typeOK(s, val, ptr) {
		return
	}
	v.values(s, val, ptr)
	switch t := val.(type) {
	case []any:
		v.array(s, t, ptr, depth)
	case map[string]any:
		v.object(s, t, ptr, depth)
	}
}

func (v *validator) combine(s node, val any, ptr string, depth int) {
	for _, sub := range getList(s, "allOf") {
		if n, ok := sub.(node); ok {
			v.check(n, val, ptr, depth+1)
		}
	}
	if subs := getList(s, "anyOf"); len(subs) > 0 && v.matching(subs, val, depth) == 0 {
		v.add(ptr, "does not match any of the allowed shapes")
	}
	if subs := getList(s, "oneOf"); len(subs) > 0 && v.matching(subs, val, depth) != 1 {
		v.add(ptr, "does not match exactly one of the allowed shapes")
	}
}

func (v *validator) matching(subs []any, val any, depth int) int {
	matches := 0
	for _, sub := range subs {
		n, ok := sub.(node)
		if !ok {
			continue
		}
		inner := &validator{doc: v.doc}
		inner.check(n, val, "", depth+1)
		if len(inner.out) == 0 {
			matches++
		}
	}
	return matches
}

func jsonType(val any) string {
	switch t := val.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case string:
		return "string"
	case json.Number, float64:
		if isIntegral(t) {
			return "integer"
		}
		return "number"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return "unknown"
}

func isIntegral(val any) bool {
	switch t := val.(type) {
	case json.Number:
		_, err := t.Int64()
		return err == nil
	case float64:
		return t == math.Trunc(t) && math.Abs(t) < 1<<53
	}
	return false
}

func (v *validator) typeOK(s node, val any, ptr string) bool {
	var want []string
	switch t := s["type"].(type) {
	case string:
		want = []string{t}
	case []any:
		for _, e := range t {
			if str, ok := e.(string); ok {
				want = append(want, str)
			}
		}
	}
	if len(want) == 0 {
		return true
	}
	got := jsonType(val)
	for _, w := range want {
		if w == got || (w == "number" && got == "integer") {
			return true
		}
	}
	v.add(ptr, "must be of type "+strings.Join(want, " or "))
	return false
}

func (v *validator) values(s node, val any, ptr string) {
	if enum := getList(s, "enum"); len(enum) > 0 {
		found := false
		for _, e := range enum {
			found = found || sameValue(e, val)
		}
		if !found {
			v.add(ptr, "is not one of the allowed values")
		}
	}
	if c, ok := s["const"]; ok && !sameValue(c, val) {
		v.add(ptr, "is not the allowed value")
	}
	switch t := val.(type) {
	case string:
		v.text(s, t, ptr)
	case json.Number, float64:
		v.number(s, t, ptr)
	}
}

func sameValue(a, b any) bool {
	fa, okA := asFloat(a)
	fb, okB := asFloat(b)
	if okA || okB {
		return okA && okB && fa == fb
	}
	return fmt.Sprintf("%T:%v", a, a) == fmt.Sprintf("%T:%v", b, b)
}

func asFloat(val any) (float64, bool) {
	switch t := val.(type) {
	case float64:
		return t, true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	}
	return 0, false
}

func (v *validator) text(s node, str string, ptr string) {
	n := utf8.RuneCountInString(str)
	if m, ok := getNumber(s, "minLength"); ok && float64(n) < m {
		v.add(ptr, fmt.Sprintf("must be at least %d characters", int(m)))
	}
	if m, ok := getNumber(s, "maxLength"); ok && float64(n) > m {
		v.add(ptr, fmt.Sprintf("must be at most %d characters", int(m)))
	}
	if p := getString(s, "pattern"); p != "" && !matches(p, str) {
		v.add(ptr, "does not have the required form")
	}
	if f := getString(s, "format"); f != "" && !formatOK(f, str) {
		v.add(ptr, "is not a valid "+f)
	}
}

func matches(pattern, str string) bool {
	re, err := compile(pattern)
	return err == nil && re.MatchString(str)
}

func compile(pattern string) (*regexp.Regexp, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf("contract: pattern: %w", err)
	}
	return re, nil
}

func formatOK(format, str string) bool {
	switch format {
	case "uuid":
		_, err := uuid.Parse(str)
		return err == nil && len(str) == 36
	case "date-time":
		_, err := time.Parse(time.RFC3339, str)
		return err == nil
	case "date":
		_, err := time.Parse(time.DateOnly, str)
		return err == nil
	}
	return true
}

func (v *validator) number(s node, val any, ptr string) {
	f, _ := asFloat(val)
	if m, ok := getNumber(s, "minimum"); ok && f < m {
		v.add(ptr, fmt.Sprintf("must be at least %v", m))
	}
	if m, ok := getNumber(s, "maximum"); ok && f > m {
		v.add(ptr, fmt.Sprintf("must be at most %v", m))
	}
	if m, ok := getNumber(s, "exclusiveMinimum"); ok && f <= m {
		v.add(ptr, fmt.Sprintf("must be more than %v", m))
	}
	if m, ok := getNumber(s, "exclusiveMaximum"); ok && f >= m {
		v.add(ptr, fmt.Sprintf("must be less than %v", m))
	}
}

func (v *validator) array(s node, arr []any, ptr string, depth int) {
	if m, ok := getNumber(s, "minItems"); ok && float64(len(arr)) < m {
		v.add(ptr, fmt.Sprintf("must hold at least %d items", int(m)))
	}
	if m, ok := getNumber(s, "maxItems"); ok && float64(len(arr)) > m {
		v.add(ptr, fmt.Sprintf("must hold at most %d items", int(m)))
	}
	items := getNode(s, "items")
	for i, e := range arr {
		v.check(items, e, fmt.Sprintf("%s/%d", ptr, i), depth+1)
	}
}

func escapePointer(name string) string {
	return strings.ReplaceAll(strings.ReplaceAll(name, "~", "~0"), "/", "~1")
}

func (v *validator) object(s node, obj map[string]any, ptr string, depth int) {
	props := getNode(s, "properties")
	for _, req := range getStrings(s, "required") {
		if _, ok := obj[req]; !ok {
			v.add(ptr+"/"+escapePointer(req), "is required")
		}
	}
	for _, name := range sortedKeys(obj) {
		at := ptr + "/" + escapePointer(name)
		if sub, ok := props[name].(node); ok {
			v.check(sub, obj[name], at, depth+1)
			continue
		}
		switch extra := s["additionalProperties"].(type) {
		case bool:
			if !extra {
				v.add(at, "is not allowed")
			}
		case node:
			v.check(extra, obj[name], at, depth+1)
		}
	}
}
