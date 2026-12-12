package expression

import (
	"math"
	"sort"
	"strings"
	"time"

	"cel.dev/cel-go/cel"
	celast "cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/cost"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
)

// Averages, a loop that carries a value along, reading a time from text, and the distance between two times.

func statsDocs() []FuncDoc {
	return []FuncDoc{
		doc("mean", "lists", "The average of a list of numbers, as a decimal number. An empty list is an error (there is no average of nothing), and so is a list with a number that is not finite.",
			ex("[1, 2, 6].mean()", "3.0"), ex("[0.5, 1.5].mean()", "1.0"), bad("[].mean()", "empty list")),
		doc("median", "lists", "The middle value of a list of numbers, as a decimal number: the middle one of the sorted values, or the average of the two middle ones when there is an even number of them. An empty list is an error.",
			ex("[5, 1, 3].median()", "3.0"), ex("[1, 2, 3, 10].median()", "2.5"), bad("[].median()", "empty list")),
		doc("fold", "loops", "Carries a value along a list or map: the name given first holds the value so far, starting at the second argument; for each item (named by the third argument) the last argument gives the next value; the answer is the value at the end. It visits each item once, in order (a map in key order), so its cost is bounded by the size of the list and the limits apply to the value it builds.",
			ex("[1, 2, 3].fold(total, 0, n, total + n)", "6"), ex("['a', 'b'].fold(s, '', x, s + x)", "'ab'"), ex("[3, 1, 2].fold(best, 0, n, n > best ? n : best)", "3")).sig("list.fold(total, start, item, next)"),
		doc("parseTime", "time", "Reads text written in a layout into a timestamp in UTC. The layout uses the codes of formatTime that can be read back: %Y (4 digits), %m, %d, %H, %M, %S (2 digits each), %L (3 digits, milliseconds), %b and %B (English month name), %z (Z, +hh:mm or +hhmm), %F, %T and %%. The year, month and day are required; the time of day defaults to midnight. Every character must match, the whole text must be used, and a day that does not exist (30 February) is an error.",
			ex("'2024-03-01 09:05'.parseTime('%Y-%m-%d %H:%M') == timestamp('2024-03-01T09:05:00Z')", "true"), ex("'01 Mar 2024'.parseTime('%d %b %Y') == timestamp('2024-03-01T00:00:00Z')", "true"),
			ex("'2024-03-01T09:05:00+02:00'.parseTime('%FT%T%z') == timestamp('2024-03-01T07:05:00Z')", "true"), bad("'2024-02-30'.parseTime('%F')", "no 30th"), bad("'2024-03-01 x'.parseTime('%F')", "more after"), bad("'2024/03/01'.parseTime('%F')", "does not match")),
		doc("hoursBetween", "time", "The whole hours from one timestamp to another (negative when the second is earlier), cutting off the part of an hour that is left.",
			ex("timestamp('2024-03-01T00:00:00Z').hoursBetween(timestamp('2024-03-02T06:30:00Z'))", "30"), ex("timestamp('2024-03-02T00:00:00Z').hoursBetween(timestamp('2024-03-01T22:30:00Z'))", "-1")),
		doc("daysBetween", "time", "The whole days (24 hours each) from one timestamp to another (negative when the second is earlier), cutting off the part of a day that is left.",
			ex("timestamp('2024-03-01T00:00:00Z').daysBetween(timestamp('2024-03-11T23:00:00Z'))", "10"), ex("timestamp('2024-03-11T00:00:00Z').daysBetween(timestamp('2024-03-01T00:00:00Z'))", "-10")),
	}
}

func statsFamily(l Limits) []cel.EnvOption {
	var out []cel.EnvOption
	for _, group := range [][]cel.EnvOption{
		function("mean", numberListOverloads("mean", func(x []float64) float64 { return average(x) }, false, l)...),
		function("median", numberListOverloads("median", median, true, l)...),
		{cel.Macros(cel.ReceiverMacro("fold", 4, foldMacro))},
		function("parseTime", overload("string_parseTime_string", true, ts(cel.StringType, cel.StringType), cel.TimestampType, func(a []ref.Val) (any, error) {
			text, err := textArg("parseTime", a[0])
			if err != nil {
				return nil, err
			}
			layout, err := textArg("parseTime", a[1])
			if err != nil {
				return nil, err
			}
			return parseTime(text, layout, l.PatternBytes)
		}, reads(cost.Target(), cost.Arg(0)))),
		function("hoursBetween", overload("timestamp_hoursBetween_timestamp", true, ts(cel.TimestampType, cel.TimestampType), cel.IntType, func(a []ref.Val) (any, error) {
			return secondsBetween("hoursBetween", a, 3600)
		}, constant())),
		function("daysBetween", overload("timestamp_daysBetween_timestamp", true, ts(cel.TimestampType, cel.TimestampType), cel.IntType, func(a []ref.Val) (any, error) {
			return secondsBetween("daysBetween", a, 86400)
		}, constant())),
	} {
		out = append(out, group...)
	}
	return out
}

func secondsBetween(fn string, a []ref.Val, unit int64) (any, error) {
	from, err := timeArg(fn, a[0])
	if err != nil {
		return nil, err
	}
	to, err := timeArg(fn, a[1])
	if err != nil {
		return nil, err
	}
	return (to.Unix() - from.Unix()) / unit, nil
}

// numberListOverloads declares a function of a list of whole, unsigned or decimal numbers that gives a decimal number.
func numberListOverloads(name string, f func([]float64) float64, sorts bool, l Limits) []fnDef {
	charge := reads(cost.Length(cost.Target()))
	if sorts {
		charge = reads(cost.Scale(cost.Length(cost.Target()), sortFactor))
	}
	var out []fnDef
	for _, elem := range []*cel.Type{cel.IntType, cel.UintType, cel.DoubleType} {
		out = append(out, overload("list_"+elem.String()+"_"+name, true, ts(cel.ListType(elem)), cel.DoubleType, func(a []ref.Val) (any, error) {
			xs, err := numbersOf(name, a[0], l.TextBytes)
			if err != nil {
				return nil, err
			}
			result := f(xs)
			if math.IsInf(result, 0) || math.IsNaN(result) {
				return nil, errf(name, "the result is too large for a decimal number")
			}
			return result, nil
		}, charge))
	}
	return out
}

// numbersOf reads a list of numbers as decimal numbers, refusing an empty list and a number that is not finite.
func numbersOf(fn string, v ref.Val, limit int) ([]float64, error) {
	l, err := listArg(fn, v)
	if err != nil {
		return nil, err
	}
	n := sizeOf(l)
	if n == 0 {
		return nil, hinted(errf(fn, "this is an empty list, which has no %s", fn), "test the size first")
	}
	if err := refuseBigger(fn, n, 0, limit); err != nil {
		return nil, err
	}
	out := make([]float64, 0, n)
	for i := int64(0); i < n; i++ {
		switch x := l.Get(types.Int(i)).(type) {
		case types.Int:
			out = append(out, float64(x))
		case types.Uint:
			out = append(out, float64(x))
		case types.Double:
			if math.IsInf(float64(x), 0) || math.IsNaN(float64(x)) {
				return nil, errf(fn, "the list has a number that is not finite")
			}
			out = append(out, float64(x))
		default:
			return nil, errf(fn, "needs numbers, and the list has %s", kindName(x))
		}
	}
	return out, nil
}

func average(xs []float64) float64 {
	total := 0.0
	for _, x := range xs {
		total += x
	}
	return total / float64(len(xs))
}

func median(xs []float64) float64 {
	sort.Float64s(xs)
	if n := len(xs); n%2 == 1 {
		return xs[n/2]
	}
	n := len(xs)
	return xs[n/2-1]/2 + xs[n/2]/2
}

// foldMacro turns list.fold(total, start, item, next) into a loop over the list with total as the value carried.
func foldMacro(h cel.MacroExprFactory, target celast.Expr, args []celast.Expr) (celast.Expr, *cel.Error) {
	if args[0].Kind() != celast.IdentKind || args[2].Kind() != celast.IdentKind {
		return h.NewCall("@misuse_fold_names", args...), nil
	}
	total, item := args[0].AsIdent(), args[2].AsIdent()
	if total == item {
		return h.NewCall("@misuse_fold_same", args...), nil
	}
	return h.NewComprehension(target, item, total, args[1], h.NewLiteral(types.True), args[3], h.NewIdent(total)), nil
}

// timeParts is what parseTime has read so far.
type timeParts struct {
	year, month, day, hour, minute, second, milli int
	offset                                        int // seconds east of UTC
	seen                                          map[byte]bool
}

func monthNames() []string {
	return []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
}

func parseTime(text, layout string, limit int) (any, error) {
	const longest = 256
	switch {
	case len(text) > longest:
		return nil, tooLong("parseTime", "the text", longest)
	case len(layout) > limit:
		return nil, tooLong("parseTime", "the layout", limit)
	}
	layout = strings.NewReplacer("%F", "%Y-%m-%d", "%T", "%H:%M:%S").Replace(layout)
	p := &timeParts{seen: map[byte]bool{}}
	for i := 0; i < len(layout); i++ {
		var err error
		if layout[i] != '%' {
			text, err = expectByte(text, layout[i])
		} else if i+1 >= len(layout) {
			err = errf("parseTime", "the layout ends with a percent sign and no code after it")
		} else {
			i++
			text, err = p.read(text, layout[i])
		}
		if err != nil {
			return nil, err
		}
	}
	if text != "" {
		return nil, errf("parseTime", "the text has more after the part the layout describes: %q", text)
	}
	return p.build()
}

func expectByte(text string, want byte) (string, error) {
	if text == "" || text[0] != want {
		return "", hinted(errf("parseTime", "the text does not match the layout where %q is expected", string(want)), "check the text against the layout, character by character")
	}
	return text[1:], nil
}

// read takes the part of the text that one code of the layout describes.
func (p *timeParts) read(text string, code byte) (string, error) {
	p.seen[code] = true
	switch code {
	case '%':
		return expectByte(text, '%')
	case 'Y':
		return digits(text, 4, &p.year)
	case 'm':
		return digits(text, 2, &p.month)
	case 'd':
		return digits(text, 2, &p.day)
	case 'H':
		return digits(text, 2, &p.hour)
	case 'M':
		return digits(text, 2, &p.minute)
	case 'S':
		return digits(text, 2, &p.second)
	case 'L':
		return digits(text, 3, &p.milli)
	case 'b', 'B':
		return p.monthName(text, code == 'b')
	case 'z':
		return p.zone(text)
	}
	return "", hinted(errf("parseTime", "the code %%%c cannot be used when reading a time", code), "the codes that can be read are %Y %m %d %H %M %S %L %b %B %z %F %T and %%")
}

func digits(text string, n int, into *int) (string, error) {
	if len(text) < n {
		return "", errf("parseTime", "the text ends where %d digits are expected", n)
	}
	v := 0
	for i := 0; i < n; i++ {
		if text[i] < '0' || text[i] > '9' {
			return "", errf("parseTime", "the text has %q where %d digits are expected", text[:n], n)
		}
		v = v*10 + int(text[i]-'0')
	}
	*into = v
	return text[n:], nil
}

func (p *timeParts) monthName(text string, short bool) (string, error) {
	for i, name := range monthNames() {
		if short {
			name = name[:3]
		}
		if strings.HasPrefix(text, name) {
			p.month = i + 1
			return text[len(name):], nil
		}
	}
	return "", errf("parseTime", "the text has no English month name where one is expected")
}

func (p *timeParts) zone(text string) (string, error) {
	if strings.HasPrefix(text, "Z") {
		return text[1:], nil
	}
	if len(text) < 5 || text[0] != '+' && text[0] != '-' {
		return "", errf("parseTime", "the text has no zone (Z, +hh:mm or +hhmm) where one is expected")
	}
	var hh, mm int
	rest, err := digits(text[1:], 2, &hh)
	if err != nil {
		return "", err
	}
	rest = strings.TrimPrefix(rest, ":")
	rest, err = digits(rest, 2, &mm)
	if err != nil {
		return "", err
	}
	if hh > 23 || mm > 59 {
		return "", errf("parseTime", "the zone is not a real offset")
	}
	p.offset = (hh*60 + mm) * 60
	if text[0] == '-' {
		p.offset = -p.offset
	}
	return rest, nil
}

func (p *timeParts) build() (any, error) {
	if !p.seen['Y'] || !p.seen['m'] && !p.seen['b'] && !p.seen['B'] || !p.seen['d'] {
		return nil, hinted(errf("parseTime", "the layout must have a year, a month and a day"), "for example %Y-%m-%d")
	}
	if p.year < 1 || p.month < 1 || p.month > 12 || p.day < 1 || p.hour > 23 || p.minute > 59 || p.second > 59 {
		return nil, errf("parseTime", "the text is not a real date and time")
	}
	t := time.Date(p.year, time.Month(p.month), p.day, p.hour, p.minute, p.second, p.milli*int(time.Millisecond), time.UTC)
	if t.Day() != p.day {
		return nil, errf("parseTime", "there is no %dth day in %s %d, so that is not a real date", p.day, monthNames()[p.month-1], p.year)
	}
	return t.Add(-time.Duration(p.offset) * time.Second), nil
}
