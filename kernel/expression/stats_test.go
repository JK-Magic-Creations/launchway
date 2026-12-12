package expression

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestMeanMedianFoldAndTimes(t *testing.T) {
	evalCases(t, newSurface(t, ResultAny, Limits{}), [][2]string{
		{"nums.mean()", "2"}, {"[1, 2].mean()", "1.5"}, {"[1u, 2u, 6u].mean()", "3"}, {"[1.0e308, 1.0e308].mean()", "!too large"},
		{"[0.0 / 0.0].mean()", "!not finite"}, {"[1.0 / 0.0].median()", "!not finite"}, {"[7].median()", "7"}, {"[2, 1].median()", "1.5"},
		{"nums.median()", "2"}, {"[].mean()", "!empty list"}, {"[].median()", "!empty list"},
		{"tags.fold(s, '', t, s + t)", "bac"}, {"nums.fold(m, 0, n, n > m ? n : m)", "3"},
		{"{'b': 1, 'a': 2}.fold(s, '', k, s + k)", "ab"}, {"nums.fold(l, [], n, l + [n * 2])", "[6,2,4]"},
		{"nums.fold(n, 0, n, n)", "!different names"}, {"nums.fold(1, 0, n, n)", "!are names"},
		{"'2024-03-01'.parseTime('%F %T')", "!does not match"}, {"'2024-03-01 25:00:00'.parseTime('%F %T')", "!not a real date"},
		{"'2024-03'.parseTime('%Y-%m')", "!year, a month and a day"}, {"'2024-03-01'.parseTime('%q')", "!cannot be used when reading"},
		{"'2024-03-01'.parseTime('%F%')", "!ends with a percent"}, {"'0000-03-01'.parseTime('%F')", "!not a real date"},
		{"'2024-03-01 +0530'.parseTime('%F %z') == timestamp('2024-02-29T18:30:00Z')", "true"}, {"'2024-03-01 -0130'.parseTime('%F %z')", `"2024-03-01T01:30:00Z"`},
		{"'2024-03-01 +9999'.parseTime('%F %z')", "!not a real offset"}, {"'2024-03-01 Q'.parseTime('%F %z')", "!no zone"},
		{"'2024-03-01 +05'.parseTime('%F %z')", "!no zone"}, {"'2024-xxx-01'.parseTime('%F')", "!digits are expected"}, {"'2024-03-0'.parseTime('%F')", "!ends where"},
		{"'Foo 1 2024'.parseTime('%b %d %Y')", "!no English month"}, {"'100%'.parseTime('%%')", "!does not match"}, {"'%'.parseTime('%%')", "!year, a month and a day"},
		{"timestamp('9999-12-31T00:00:00Z').daysBetween(timestamp('0001-01-01T00:00:00Z'))", "-3652058"}, {"nums.fold(a, 0, n, a + n).mean()", "!cannot be used"},
	})
}

// TestFoldCannotBuildWithoutLimit: the loop that carries a value along is stopped by the same limits as every other.
func TestFoldCannotBuildWithoutLimit(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{Timeout: 2 * time.Second})
	for _, text := range []string{"lists.range(60).fold(a, 'x', n, a + a)", "lists.range(100000).fold(a, '', n, a + 'xxxxxxxx')"} {
		c, ps := Check(s, text)
		if len(ps) > 0 {
			continue // refused at save: it could take too many steps
		}
		_, use, err := c.EvalMeasured(context.Background(), testValues())
		var ee *EvalError
		if !errors.As(err, &ee) || !errors.Is(err, ErrLimit) {
			t.Errorf("%s: err = %v, want a limit", text, err)
		}
		if limit := unsigned(DefaultMemoryBytes) + 2*unsigned(DefaultTextBytes); use.MemoryBytes > limit {
			t.Errorf("%s: made %d bytes, the limit is %d", text, use.MemoryBytes, limit)
		}
	}
}
