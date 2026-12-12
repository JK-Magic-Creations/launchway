package expression

import "testing"

func TestTimeFunctions(t *testing.T) {
	const ts = "timestamp('2024-03-01T09:05:07.123Z')"
	evalCases(t, newSurface(t, ResultAny, Limits{}), [][2]string{
		{ts + ".formatTime('%Y|%y|%m|%d|%e|%H|%I|%M|%S|%L')", "2024|24|03|01|1|09|09|05|07|123"},
		{ts + ".formatTime('%j|%a|%A|%b|%B|%p|%s|%z|%Z|%F|%T|%%')", "061|Fri|Friday|Mar|March|AM|1709283907|+0000|UTC|2024-03-01|09:05:07|%"},
		{"timestamp('2024-03-01T21:00:00Z').formatTime('%I %p')", "09 PM"}, {ts + ".formatTime('plain')", "plain"}, {ts + ".formatTime('')", ""},
		{ts + ".formatTime('%')", "!lone %"}, {ts + ".formatTime('%Q')", "!unknown code %Q"}, {"dyn(1).formatTime('%Y')", "!cannot use"},
		{ts + ".truncate(duration('1h')) == timestamp('2024-03-01T09:00:00Z')", "true"}, {ts + ".truncate(duration('1s')) == timestamp('2024-03-01T09:05:07Z')", "true"},
		{ts + ".truncate(duration('-1s'))", "!above zero"}, {ts + ".truncate(duration('0s'))", "!above zero"},
		{"timestamp('2024-01-31T10:00:00Z').addMonths(1) == timestamp('2024-02-29T10:00:00Z')", "true"},
		{"timestamp('2023-01-31T10:00:00Z').addMonths(1) == timestamp('2023-02-28T10:00:00Z')", "true"},
		{"timestamp('2024-11-30T00:00:00Z').addMonths(3) == timestamp('2025-02-28T00:00:00Z')", "true"},
		{"timestamp('2024-03-15T00:00:00Z').addMonths(-3) == timestamp('2023-12-15T00:00:00Z')", "true"},
		{"timestamp('2024-03-15T00:00:00Z').addMonths(0) == timestamp('2024-03-15T00:00:00Z')", "true"},
		{"timestamp('2024-03-15T00:00:00Z').addMonths(24) == timestamp('2026-03-15T00:00:00Z')", "true"},
		{"timestamp('0001-01-15T00:00:00Z').addMonths(-1)", "!outside"}, {"timestamp('9999-12-01T00:00:00Z').addMonths(1)", "!outside"},
		{"timestamp('2024-03-15T00:00:00Z').addMonths(120001)", "!more than the 120000"},
		{"timestamp('2024-03-15T00:00:00Z').addMonths(-120001)", "!more than the 120000"},
		// the operators and standard conversions the documentation points to
		{"timestamp('2024-03-01T10:00:00Z') - timestamp('2024-03-01T08:30:00Z')", `"1h30m0s"`},
		{"(timestamp('2024-03-01T00:00:00Z') + duration('36h')) == timestamp('2024-03-02T12:00:00Z')", "true"},
		{"timestamp('2024-03-01T10:00:00Z') < timestamp('2024-03-01T10:00:01Z')", "true"},
		{"timestamp('2024-03-01 10:00')", "!does not check: line 1, column 11: this is not a time that can be read"}, {"duration('1 day')", "!does not check: line 1, column 10: this is not a length of time that can be read"}, {"timestamp(dyn('x'))", "!this is not a time that can be read"}, {"duration(dyn('x'))", "!this is not a length of time that can be read"},
		{"timestamp('2024-03-01T10:00:00+02:00') == timestamp('2024-03-01T08:00:00Z')", "true"},
	})
}

func TestTimeFunctionsRefuseWrongKinds(t *testing.T) {
	if _, err := timeArg("f", nil2()); err == nil {
		t.Error("a non-timestamp was accepted")
	}
}
