package contract_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

func decode(t *testing.T, text string) any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func schemaOf(t *testing.T, text string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestValidateAcceptsAndRefusesByTheSchema(t *testing.T) {
	doc := build(t)
	thing := "#/components/schemas/NewThing"
	cases := []struct {
		name   string
		schema string
		value  string
		bad    string // the pointer of the first violation, or "-" for none
	}{
		{"a thing with a name", `{"$ref":"` + thing + `"}`, `{"name":"x"}`, "-"},
		{"a missing required field", `{"$ref":"` + thing + `"}`, `{}`, "/name"},
		{"an unknown field", `{"$ref":"` + thing + `"}`, `{"name":"x","other":1}`, "/other"},
		{"a name too long", `{"$ref":"` + thing + `"}`, `{"name":"` + strings.Repeat("x", 41) + `"}`, "/name"},
		{"a name too short", `{"$ref":"` + thing + `"}`, `{"name":""}`, "/name"},
		{"the wrong type", `{"$ref":"` + thing + `"}`, `{"name":5}`, "/name"},
		{"not an object", `{"$ref":"` + thing + `"}`, `[]`, ""},
		{"a dangling reference", `{"$ref":"#/components/schemas/Nope"}`, `1`, ""},
		{"an enum member", `{"enum":["a","b"]}`, `"a"`, "-"},
		{"outside the enum", `{"enum":["a","b"]}`, `"c"`, ""},
		{"a constant", `{"const":3}`, `3`, "-"},
		{"another constant", `{"const":3}`, `4`, ""},
		{"an integer", `{"type":"integer","minimum":1,"maximum":5}`, `5`, "-"},
		{"an integer written as a fraction", `{"type":"integer"}`, `1.5`, ""},
		{"too small", `{"type":"integer","minimum":1}`, `0`, ""},
		{"too large", `{"type":"integer","maximum":1}`, `2`, ""},
		{"not below the exclusive maximum", `{"type":"number","exclusiveMaximum":1}`, `1`, ""},
		{"not above the exclusive minimum", `{"type":"number","exclusiveMinimum":1}`, `1`, ""},
		{"a number for a number", `{"type":"number"}`, `1.5`, "-"},
		{"a type list", `{"type":["string","null"]}`, `null`, "-"},
		{"a type list that does not match", `{"type":["string","null"]}`, `1`, ""},
		{"a boolean", `{"type":"boolean"}`, `true`, "-"},
		{"a uuid", `{"type":"string","format":"uuid"}`, `"0192f6c2-7c4a-7b1e-9d1a-3f8f0e2a4b10"`, "-"},
		{"not a uuid", `{"type":"string","format":"uuid"}`, `"nope"`, ""},
		{"a time", `{"type":"string","format":"date-time"}`, `"2026-01-02T03:04:05Z"`, "-"},
		{"not a time", `{"type":"string","format":"date-time"}`, `"yesterday"`, ""},
		{"a date", `{"type":"string","format":"date"}`, `"2026-01-02"`, "-"},
		{"not a date", `{"type":"string","format":"date"}`, `"2026-13-02"`, ""},
		{"a pattern", `{"type":"string","pattern":"^a+$"}`, `"aaa"`, "-"},
		{"against the pattern", `{"type":"string","pattern":"^a+$"}`, `"b"`, ""},
		{"a pattern that is not a pattern", `{"type":"string","pattern":"("}`, `"b"`, ""},
		{"an array of integers", `{"type":"array","items":{"type":"integer"},"minItems":1,"maxItems":2}`, `[1,2]`, "-"},
		{"an item of the wrong type", `{"type":"array","items":{"type":"integer"}}`, `[1,"x"]`, "/1"},
		{"too few items", `{"type":"array","minItems":1}`, `[]`, ""},
		{"too many items", `{"type":"array","maxItems":1}`, `[1,2]`, ""},
		{"all of", `{"allOf":[{"type":"integer"},{"minimum":3}]}`, `2`, ""},
		{"any of", `{"anyOf":[{"type":"integer"},{"type":"string"}]}`, `true`, ""},
		{"any of, matched", `{"anyOf":[{"type":"integer"},{"type":"string"}]}`, `"x"`, "-"},
		{"one of, matched twice", `{"oneOf":[{"type":"integer"},{"type":"number"}]}`, `1`, ""},
		{"one of, matched once", `{"oneOf":[{"type":"integer"},{"type":"string"}]}`, `1`, "-"},
		{"extra properties of a schema", `{"type":"object","additionalProperties":{"type":"integer"}}`, `{"a":1,"b":"x"}`, "/b"},
		{"extra properties allowed", `{"type":"object"}`, `{"a":1}`, "-"},
		{"a pointer that needs escaping", `{"type":"object","additionalProperties":false}`, `{"a/b":1}`, "/a~1b"},
	}
	for _, c := range cases {
		got := doc.Validate(schemaOf(t, c.schema), decode(t, c.value))
		switch {
		case c.bad == "-" && len(got) != 0:
			t.Errorf("%s: refused: %v", c.name, got)
		case c.bad != "-" && len(got) == 0:
			t.Errorf("%s: accepted", c.name)
		case c.bad != "-" && got[0].Pointer != c.bad:
			t.Errorf("%s: the first violation is at %q, want %q", c.name, got[0].Pointer, c.bad)
		}
	}
}

func TestAViolationNeverRepeatsTheValue(t *testing.T) {
	doc := build(t)
	secret := "s3cr3t-value-that-must-not-come-back"
	for _, v := range doc.Validate(schemaOf(t, `{"type":"object","additionalProperties":false,"properties":{"a":{"type":"integer"}}}`), decode(t, `{"a":"`+secret+`","`+secret+`":1}`)) {
		if strings.Contains(v.Message, secret) {
			t.Errorf("the message repeats the value: %q", v.Message)
		}
	}
}

func TestValidateStopsAtAFewFindingsAndAtADepth(t *testing.T) {
	doc := build(t)
	many := "[" + strings.Repeat(`"x",`, 100) + `"x"]`
	if got := doc.Validate(schemaOf(t, `{"type":"array","items":{"type":"integer"}}`), decode(t, many)); len(got) != 20 {
		t.Errorf("%d findings, want 20", len(got))
	}
}

func TestAReferenceThatLoopsIsStopped(t *testing.T) {
	loop := contract.Fragment{Name: "loop", Data: []byte("components:\n  schemas:\n    Loop:\n      $ref: \"#/components/schemas/Loop\"\n")}
	doc, err := contract.Merge(core(t), loop)
	if err != nil {
		t.Fatal(err)
	}
	got := doc.Validate(schemaOf(t, `{"$ref":"#/components/schemas/Loop"}`), decode(t, `1`))
	if len(got) == 0 || !strings.Contains(got[0].Message, "does not exist or loops") {
		t.Errorf("a loop of references was not stopped: %v", got)
	}
}
