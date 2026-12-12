package expression

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// TestNumbersAreWrittenByOneRule: string(x) and a ${{ }} segment give the same text for every number, in
// decimal digits with no exponent.
func TestNumbersAreWrittenByOneRule(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{})
	for _, c := range []struct{ number, want string }{
		{"100000000.0", "100000000"}, {"1e8", "100000000"}, {"0.000001", "0.000001"}, {"1.5", "1.5"}, {"2.0", "2"}, {"-0.25", "-0.25"},
		{"1e21", "1000000000000000000000"}, {"123456789.125", "123456789.125"}, {"0.1 + 0.2", "0.30000000000000004"}, {"-1e-7", "-0.0000001"},
		{"5", "5"}, {"7u", "7"}, {"-9223372036854775808", "-9223372036854775808"},
	} {
		viaString, err := evalText(t, s, "string("+c.number+")")
		if err != nil || viaString.String() != c.want {
			t.Errorf("string(%s) = %v, %v; want %s", c.number, viaString, err, c.want)
		}
		viaTemplate, err := renderTemplate(t, newSurface(t, ResultString, Limits{}), "${{ "+c.number+" }}")
		if err != nil || viaTemplate != c.want {
			t.Errorf("${{ %s }} = %q, %v; want %s", c.number, viaTemplate, err, c.want)
		}
	}
	for _, text := range []string{"string(0.0 / 0.0)", "string(1.0 / 0.0)", "string(-1.0 / 0.0)"} {
		if _, err := evalText(t, s, text); err == nil {
			t.Errorf("%s gave no error", text)
		}
	}
}

func TestTheTimeZoneDatabaseIsInTheProgram(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "tz.go", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, imp := range file.Imports {
		found = found || imp.Path.Value == `"time/tzdata"` && imp.Name != nil && imp.Name.Name == "_"
	}
	if !found {
		t.Error(`tz.go does not import "time/tzdata"`)
	}
	s := newSurface(t, ResultAny, Limits{})
	if v, err := evalText(t, s, "timestamp('2024-03-01T12:00:00Z').getHours('Asia/Kolkata')"); err != nil || v.String() != "17" {
		t.Errorf("getHours in a zone = %v, %v", v, err)
	}
}

// TestOneNameForOneJob: the functions of the libraries that do a job of a function of ours with narrower rules are
// refused with the name to use, and no two available functions are known to be the same job.
func TestOneNameForOneJob(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{})
	for text, use := range map[string]string{"'A'.lowerAscii()": "lower()", "'a'.upperAscii()": "upper()"} {
		_, ps := Check(s, text)
		if len(ps) != 1 || !strings.Contains(ps[0].Message, "use "+use) {
			t.Errorf("%s: problems = %v, want one that says to use %s", text, ps, use)
		}
	}
	available := map[string]bool{}
	for _, f := range s.Describe().Functions {
		available[f.Name] = true
	}
	// Each group is functions that would be one job twice. The list of overlaps that were chosen on purpose is empty.
	intentional := [][]string{}
	for _, group := range [][]string{
		{"lower", "lowerAscii"}, {"upper", "upperAscii"}, {"math.greatest", "max"}, {"math.least", "min"},
		{"sha256", "hash"}, {"json.encode", "toJson"}, {"json.parse", "fromJson"}, {"size", "length"}, {"size", "len"}, {"join", "concat"},
	} {
		n := 0
		for _, name := range group {
			if available[name] {
				n++
			}
		}
		if n > 1 && !containsGroup(intentional, group) {
			t.Errorf("these do one job and are all available: %v", group)
		}
	}
}

func containsGroup(groups [][]string, group []string) bool {
	for _, g := range groups {
		if strings.Join(g, ",") == strings.Join(group, ",") {
			return true
		}
	}
	return false
}

// TestLengthIsCountedInCodePoints: size and the positions of the text functions count code points, and the
// document says so.
func TestLengthIsCountedInCodePoints(t *testing.T) {
	evalCases(t, newSurface(t, ResultAny, Limits{}), [][2]string{
		{"size('héllo')", "5"}, {"size('🙂')", "1"}, {"size('e\\u0301')", "2"}, {"size(bytes('é'))", "2"}, {"'🙂a'.indexOf('a')", "1"},
		{"'🙂ab'.substring(1, 2)", "a"}, {"'🙂ab'.charAt(0)", "🙂"}, {"'é'.padStart(3, '🙂').size()", "3"},
	})
	raw, err := docRoot(t).ReadFile(docFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "Length is counted in code points") {
		t.Error("docs/reference/expressions.md does not say that length is counted in code points")
	}
}
