package definition

import (
	"slices"
	"strings"
	"testing"
)

func TestConditionsAreChecked(t *testing.T) {
	cases := []struct {
		name string
		body string
		want []want
	}{
		{"a typo in a key of flight", "when: { if: \"flight.‹brnch == 'main'\" }",
			[]want{{code: CodeExpression, path: "steps.s.when.if", msg: `did you mean "branch"?`}}},
		{"a key that is far from every key", "when: { if: \"flight.‹zzzzzz == 'a'\" }",
			[]want{{code: CodeExpression, path: "steps.s.when.if", msg: "the keys of flight are branch, commit, event, ref, short_commit, tag"}}},
		{"a key in brackets", "when: { if: \"flight['‹bran'] == 'a'\" }",
			[]want{{code: CodeExpression, path: "steps.s.when.if", msg: `did you mean "branch"?`}}},
		{"a name that does not exist", "when: { if: \"flight.branch == ‹main\" }",
			[]want{{code: CodeExpression, path: "steps.s.when.if", msg: "write it in quotes"}}},
		{"a result that is not true or false", "when: { if: ‹\"flight.branch\" }",
			[]want{{code: CodeExpression, path: "steps.s.when.if", msg: "true or false is needed here"}}},
		{"a single equals sign", "when: { if: \"flight.branch ‹= 'main'\" }",
			[]want{{code: CodeExpression, path: "steps.s.when.if", msg: "a single = does not compare"}}},
		{"an expression that stops", "when: { if: \"flight.branch ==‹\" }",
			[]want{{code: CodeExpression, path: "steps.s.when.if", msg: "stops where a value is needed"}}},
		{"empty", "when: { if: ‹\"\" }", []want{{code: CodeExpression, path: "steps.s.when.if", msg: "the expression is empty"}}},
		{"a condition that is text", "when: ‹flight.branch == 'main'",
			[]want{{code: CodeValue, path: "steps.s.when", msg: `when: { if: "flight.branch == 'main'" }`}}},
		{"when with nothing", "when: ‹{}", []want{{code: CodeRequired, path: "steps.s.when", msg: "no condition"}}},
		{"a block of text, the position is in the block", "when:\n  if: |\n    flight.branch == 'main' &&\n    flight.‹tagg == ''",
			[]want{{code: CodeExpression, path: "steps.s.when.if", msg: `did you mean "tag"?`}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := step("image: " + okImage + "\nrun: x\n" + c.body)
			expect(t, src, c.want...)
		})
	}
}

func TestConditionsThatAreRight(t *testing.T) {
	for _, expr := range []string{
		`flight.branch == 'main'`,
		`flight.branch == 'main' || flight.event == 'schedule'`,
		`flight.tag != '' && flight.tag.startsWith('v')`,
		`flight.branch in ['main', 'release']`,
		`flight.branch.matches('^release/')`,
		`has(flight.tag) && size(flight.commit) > 6`,
		`flight.short_commit == "abc" // a comment about flight.nothing`,
		`flight.branch == 'a flight.nothing b'`,
		`flight.branch == r'flight.nothing'`,
		`flight.branch == '''flight.nothing'''`,
		`flight['branch'] == "x"`,
		`flight.event == 'push' ? true : false`,
	} {
		d := valid(t, step("image: "+okImage+"\nrun: x\nwhen: { if: "+yamlQuote(expr)+" }"))
		got := d.Steps[0].When
		if got == nil || got.If != expr || got.Language < 1 {
			t.Errorf("%s: got %+v", expr, got)
		}
	}
}

func yamlQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func TestAConditionIsBounded(t *testing.T) {
	t.Run("too long", func(t *testing.T) {
		long := "flight.branch == '" + strings.Repeat("a", 1100) + "'"
		r := parseText(step("image: " + okImage + "\nrun: x\nwhen: { if: " + yamlQuote(long) + " }"))
		if len(r.Problems) != 1 || r.Problems[0].Code != CodeExpression || !strings.Contains(r.Problems[0].Message, "the longest allowed is 1024") {
			t.Fatalf("got %v", r.Problems)
		}
	})
	t.Run("too costly", func(t *testing.T) {
		costly := `flight.branch.split('').map(a, flight.branch.split('').map(b, flight.branch.split('').map(c, c))).size() > 0`
		r := parseText(step("image: " + okImage + "\nrun: x\nwhen: { if: " + yamlQuote(costly) + " }"))
		if len(r.Problems) != 1 || r.Problems[0].Code != CodeExpression {
			t.Fatalf("got %v", r.Problems)
		}
		if msg := r.Problems[0].Message + r.Problems[0].Suggestion; !strings.Contains(msg, "in the worst case") {
			t.Fatalf("the problem does not say it is the cost: %s", msg)
		}
	})
}

func TestTheSurfaceIsDeclaredOnce(t *testing.T) {
	s, err := ConditionSurface()
	if err != nil {
		t.Fatal(err)
	}
	if s.Name() != ConditionSurfaceName || s.Limits().SourceBytes != 1024 || s.Limits().CheckCost != 100_000 {
		t.Fatalf("got %q %+v", s.Name(), s.Limits())
	}
}

func TestFlightReadsSkipQuotedText(t *testing.T) {
	cases := []struct {
		text string
		want []flightRead
	}{
		{"flight.branch", []flightRead{{key: "branch", line: 1, column: 8}}},
		{"flight . tag", []flightRead{{key: "tag", line: 1, column: 10}}},
		{"flight.?tag.orValue('')", []flightRead{{key: "tag", line: 1, column: 9}}},
		{"x.flight.branch", nil},
		{"myflight.branch", nil},
		{"'flight.branch'", nil},
		{`"flight.branch \" flight.tag"`, nil},
		{"flight.branch // flight.tag", []flightRead{{key: "branch", line: 1, column: 8}}},
		{"flight['tag']", []flightRead{{key: "tag", line: 1, column: 9}}},
		{"flight.a &&\nflight.b", []flightRead{{key: "a", line: 1, column: 8}, {key: "b", line: 2, column: 8}}},
		{"r'flight.tag' == flight.ref", []flightRead{{key: "ref", line: 1, column: 25}}},
		{"flight", []flightRead{{bad: true, line: 1, column: 1}}},
		{"(flight).x", []flightRead{{bad: true, line: 1, column: 2}}},
	}
	for _, c := range cases {
		if got := flightReads(c.text); !slices.Equal(got, c.want) {
			t.Errorf("%q: got %+v, want %+v", c.text, got, c.want)
		}
	}
}
