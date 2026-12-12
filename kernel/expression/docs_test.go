package expression

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// docSurface is the surface the examples run on: no values, any result.
func docSurface(t testing.TB) *Surface {
	t.Helper()
	s, err := NewSurface("examples", "where the documentation examples run", ResultAny, nil, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// runExample checks and runs one example on s and returns what is wrong with it, or "".
func runExample(s *Surface, e Example) string {
	text := e.Expr
	if e.Fails == "" {
		text = "(" + e.Expr + ") == (" + e.Want + ")"
	}
	c, ps := Check(s, text)
	if len(ps) > 0 {
		return refusedOutcome(e, ps)
	}
	v, err := c.Eval(context.Background(), nil)
	return exampleOutcome(e, v, err)
}

// refusedOutcome says what is wrong with an example that the check refused: nothing when it is meant to fail and
// the problem says what the example expects (an expression that could never run is refused when saved), and the
// problem otherwise.
func refusedOutcome(e Example, ps []Problem) string {
	if e.Fails != "" && strings.Contains(strings.ToLower(ps[0].Message+" "+ps[0].Suggestion), strings.ToLower(e.Fails)) {
		return ""
	}
	return "does not check: " + ps[0].String()
}

// exampleOutcome says what is wrong with the result of running an example, or "".
func exampleOutcome(e Example, v Value, err error) string {
	if e.Fails != "" {
		var ee *EvalError
		if !errors.As(err, &ee) {
			return "should fail with " + e.Fails + " but gave " + v.String()
		}
		if !strings.Contains(strings.ToLower(ee.Message+" "+ee.Hint), strings.ToLower(e.Fails)) {
			return "failed with \"" + ee.Message + "\", want a message with " + e.Fails
		}
		return ""
	}
	if err != nil {
		return "fails with an error that is not an EvalError"
	}
	if b, _ := v.Bool(); !b {
		return "does not equal " + e.Want
	}
	return ""
}

func TestEveryFunctionIsDocumentedWithAnExample(t *testing.T) {
	s := docSurface(t)
	described := map[string]bool{}
	for _, f := range s.Describe().Functions {
		described[f.Name] = true
		if f.Family == "undocumented" || f.Summary == "" {
			t.Errorf("%s has no documentation line", f.Name)
		}
		if len(f.Examples) == 0 {
			t.Errorf("%s has no example", f.Name)
		}
		if len(f.Signatures) == 0 {
			t.Errorf("%s has no signature", f.Name)
		}
	}
	for _, d := range allDocs() {
		if !described[d.Name] {
			t.Errorf("documentation for %s, which the library does not have", d.Name)
		}
	}
}

func TestEveryDocumentedExampleChecksAndRuns(t *testing.T) {
	s := docSurface(t)
	seen := map[string]bool{}
	for _, d := range allDocs() {
		if seen[d.Name] {
			t.Errorf("%s is documented twice", d.Name)
		}
		seen[d.Name] = true
		for _, e := range d.Examples {
			if msg := runExample(s, e); msg != "" {
				t.Errorf("%s: example %q %s", d.Name, e.Expr, msg)
			}
		}
	}
}

func TestDescriptionIsJSONWithValuesLimitsAndFunctions(t *testing.T) {
	s := newSurface(t, ResultBool, Limits{})
	d := s.Describe()
	raw, err := d.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var back Description
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.Surface != "test surface" || back.Result != "true or false" || len(back.Values) != len(testVars()) || back.Limits.RunCost != DefaultRunCost {
		t.Errorf("description = %+v", back)
	}
	found := map[string]FunctionInfo{}
	for _, f := range back.Functions {
		found[f.Name] = f
	}
	if f := found["size"]; len(f.Signatures) < 3 || !strings.Contains(strings.Join(f.Signatures, "|"), "list(A).size() -> int") {
		t.Errorf("size = %+v", f)
	}
	if f := found["cel.bind"]; f.Signatures[0] != "cel.bind(name, value, expression)" {
		t.Errorf("cel.bind = %+v", f)
	}
	if f := found["getHours"]; !strings.Contains(strings.Join(f.Signatures, "|"), "timestamp.getHours() -> int") {
		t.Errorf("getHours = %+v", f)
	}
	if d.Values[0].Doc == "" && d.Values[0].Name == "branch" {
		t.Error("the doc of a value was lost")
	}
}

func TestNamespacesCannotNameValues(t *testing.T) {
	names := Namespaces()
	for _, want := range []string{"math", "base64", "regex", "sets", "strings", "lists", "optional", "cel"} {
		if !contains(names, want) {
			t.Errorf("%s is not among the namespaces %v", want, names)
		}
	}
	for _, n := range names {
		_, err := NewSurface("s", "", ResultAny, []Var{{Name: n, Type: IntType()}}, Limits{})
		var de *DeclarationError
		if !errors.As(err, &de) || !strings.Contains(de.Message, "group of functions") {
			t.Errorf("a value called %s was allowed: %v", n, err)
		}
	}
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
