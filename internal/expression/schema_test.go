package expression

import (
	"strings"
	"testing"
)

func TestSchemaChecksBodiesAndNeverFetches(t *testing.T) {
	s, err := CompileSchema(`{"type":"object","required":["version"],"properties":{"version":{"type":"string","pattern":"^v[0-9]+$"},"n":{"type":"integer","minimum":1}},"additionalProperties":false}`)
	if err != nil || s == nil {
		t.Fatal(err)
	}
	if p := s.Check([]byte(`{"version":"v3","n":2}`)); p != nil {
		t.Fatalf("%v", p)
	}
	p := s.Check([]byte(`{"version":"3","n":0,"extra":1}`))
	if len(p) < 3 {
		t.Fatalf("%v", p)
	}
	if p := s.Check([]byte(`not json`)); len(p) != 1 || !strings.Contains(p[0], "not JSON") {
		t.Fatalf("%v", p)
	}
	if _, err := CompileSchema(`{"$ref":"https://example.test/s.json"}`); err == nil || !strings.Contains(err.Error(), "may not refer") {
		t.Fatalf("%v", err)
	}
	if s, err := CompileSchema("  "); s != nil || err != nil {
		t.Fatal("an empty text is no schema")
	}
	if _, err := CompileSchema(`{"type":`); err == nil {
		t.Fatal("broken JSON accepted")
	}
	var nilSchema *Schema
	if nilSchema.Check([]byte("{}")) != nil {
		t.Fatal("no schema checks nothing")
	}
}
