package expression

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/cost"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
)

// Times and durations. Everything works on the values the expression is given: nothing here reads a clock
// or a time zone database, and every time is UTC. Parsing is the standard timestamp("...") (RFC 3339) and
// duration("...") conversions, adding and subtracting is the + and - operators, and the difference of two
// timestamps is a duration; this file adds formatting, truncation and calendar months.
// timeDocs documents one group of functions.
func timeDocs() []FuncDoc {
	return []FuncDoc{
		doc("formatTime", "time", "Writes a timestamp as text in UTC using % codes: %Y year, %y two-digit year, %m month, %d day, %H hour, %M minute, %S second, %L milliseconds, %j day of year, %a and %A weekday, %b and %B month name, %p AM/PM, %I hour 1-12, %s seconds since 1970, %z and %Z the zone (always +0000 and UTC), %F date, %T time, %% a percent sign. Any other code is an error.",
			ex("timestamp('2024-03-01T09:05:07Z').formatTime('%Y-%m-%d %H:%M')", "'2024-03-01 09:05'"), ex("timestamp('2024-03-01T09:05:07Z').formatTime('%a %b %e')", "'Fri Mar 1'"),
			ex("timestamp('2024-03-01T09:05:07Z').formatTime('%F %T')", "'2024-03-01 09:05:07'"), bad("timestamp(0).formatTime('%Q')", "unknown code")),
		doc("truncate", "time", "Rounds a timestamp down to a whole multiple of a duration, counted from midnight UTC on 1 January of year 1 (so 1h, 24h and 1m give the hour, day and minute starts). The duration must be above zero.",
			ex("timestamp('2024-03-01T09:05:07Z').truncate(duration('1h')) == timestamp('2024-03-01T09:00:00Z')", "true"),
			ex("timestamp('2024-03-01T09:05:07Z').truncate(duration('24h')) == timestamp('2024-03-01T00:00:00Z')", "true"), bad("timestamp(0).truncate(duration('0s'))", "above zero")),
		doc("addMonths", "time", "Adds calendar months (negative to subtract), keeping the day of the month and the time; when the new month is shorter, the day becomes its last one.",
			ex("timestamp('2024-01-31T10:00:00Z').addMonths(1) == timestamp('2024-02-29T10:00:00Z')", "true"), ex("timestamp('2024-03-15T00:00:00Z').addMonths(-3) == timestamp('2023-12-15T00:00:00Z')", "true"),
			bad("timestamp('9999-12-01T00:00:00Z').addMonths(1)", "outside")),
	}
}

// maxMonths is the most months addMonths may move a timestamp.
const maxMonths = 120000

func timeFamily(l Limits) []cel.EnvOption {
	var out []cel.EnvOption
	for _, group := range [][]cel.EnvOption{
		function("formatTime", overload("timestamp_formatTime_string", true, ts(cel.TimestampType, cel.StringType), cel.StringType, func(a []ref.Val) (any, error) {
			t, err := timeArg("formatTime", a[0])
			if err != nil {
				return nil, err
			}
			layout, err := textArg("formatTime", a[1])
			if err != nil {
				return nil, err
			}
			return strftime(layout, t, l.TextBytes)
		}, builds(cost.Scale(cost.Arg(0), longestCode), cost.Arg(0)))),
		function("truncate", overload("timestamp_truncate_duration", true, ts(cel.TimestampType, cel.DurationType), cel.TimestampType, func(a []ref.Val) (any, error) {
			t, err := timeArg("truncate", a[0])
			if err != nil {
				return nil, err
			}
			d, ok := a[1].(types.Duration)
			if !ok || d.Duration <= 0 {
				return nil, errf("truncate", "the duration must be above zero")
			}
			return t.Truncate(d.Duration), nil
		}, constant())),
		function("addMonths", overload("timestamp_addMonths_int", true, ts(cel.TimestampType, cel.IntType), cel.TimestampType, func(a []ref.Val) (any, error) {
			t, err := timeArg("addMonths", a[0])
			if err != nil {
				return nil, err
			}
			n, err := intArg("addMonths", a[1])
			if err != nil {
				return nil, err
			}
			return addMonths(t, n)
		}, constant())),
	} {
		out = append(out, group...)
	}
	return out
}

// longestCode is the most bytes one % code of formatTime writes ("Wednesday", "September").
const longestCode = 9

func timeArg(fn string, v ref.Val) (time.Time, error) {
	if t, ok := v.(types.Timestamp); ok {
		return t.UTC(), nil
	}
	return time.Time{}, errf(fn, "needs a timestamp, and got %s", kindName(v))
}

func addMonths(t time.Time, n int64) (time.Time, error) {
	if n < -maxMonths || n > maxMonths {
		return time.Time{}, errf("addMonths", "%d months is more than the %d allowed", n, maxMonths)
	}
	year, month, day := t.Date()
	total := int64(year)*12 + int64(month-1) + n
	newYear, newMonth := int(total/12), time.Month(total%12+1)
	if total < 0 || newYear < 1 || newYear > 9999 {
		return time.Time{}, errf("addMonths", "the result is outside the years 1 to 9999")
	}
	last := time.Date(newYear, newMonth+1, 0, 0, 0, 0, 0, time.UTC).Day()
	return time.Date(newYear, newMonth, min(day, last), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC), nil
}

// timeCode writes one % code of formatTime, and says whether the code exists.
func timeCode(c byte, t time.Time) (string, bool) {
	const codes = "YymdHIMSaAbBpFT"
	layouts := [...]string{"2006", "06", "01", "02", "15", "03", "04", "05", "Mon", "Monday", "Jan", "January", "PM", "2006-01-02", "15:04:05"}
	if i := strings.IndexByte(codes, c); i >= 0 {
		return t.Format(layouts[i]), true
	}
	switch c {
	case 'e':
		return strconv.Itoa(t.Day()), true
	case 'L':
		return fmt.Sprintf("%03d", t.Nanosecond()/1e6), true
	case 'j':
		return fmt.Sprintf("%03d", t.YearDay()), true
	case 's':
		return strconv.FormatInt(t.Unix(), 10), true
	case 'z':
		return "+0000", true
	case 'Z':
		return "UTC", true
	case '%':
		return "%", true
	}
	return "", false
}

func strftime(layout string, t time.Time, limit int) (string, error) {
	if len(layout)*longestCode > limit {
		return "", tooLong("formatTime", "the layout", limit/longestCode)
	}
	var out strings.Builder
	for i := 0; i < len(layout); i++ {
		if layout[i] != '%' {
			out.WriteByte(layout[i])
			continue
		}
		if i+1 >= len(layout) {
			return "", errf("formatTime", "the layout ends with a lone %%")
		}
		i++
		text, ok := timeCode(layout[i], t)
		if !ok {
			return "", hinted(errf("formatTime", "unknown code %%%c in the layout", layout[i]), "write %% for a percent sign")
		}
		out.WriteString(text)
	}
	return out.String(), nil
}
