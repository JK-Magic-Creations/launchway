package change

import (
	"fmt"
	"strings"
	"time"
)

// The tiers of an Environment, from the most open to the most protected.
const (
	TierDev        = "dev"
	TierTest       = "test"
	TierStaging    = "staging"
	TierProduction = "production"
)

// Tiers lists the tiers in order.
var Tiers = []string{TierDev, TierTest, TierStaging, TierProduction}

// The change settings of an Environment: none makes no record, record makes one and does not wait, required makes
// one and waits for the Clearance its risk asks for.
const (
	ModeNone     = "none"
	ModeRecord   = "record"
	ModeRequired = "required"
)

// Modes lists the change settings.
var Modes = []string{ModeNone, ModeRecord, ModeRequired}

// TierKnown says whether a name says what tier an Environment is.
func TierKnown(name string) bool {
	n := strings.ToLower(name)
	for _, w := range []string{"production", "prod", "live", "staging", "stage", "stg", "preprod", "uat", "test", "qa", "testing", "dev", "development"} {
		if n == w || strings.HasPrefix(n, w+"-") || strings.HasSuffix(n, "-"+w) || strings.Contains(n, "-"+w+"-") {
			return true
		}
	}
	return false
}

// TierOf is the tier an Environment has when its configuration names none: read from its name, else dev.
func TierOf(name string) string {
	n := strings.ToLower(name)
	has := func(words ...string) bool {
		for _, w := range words {
			if n == w || strings.HasPrefix(n, w+"-") || strings.HasSuffix(n, "-"+w) || strings.Contains(n, "-"+w+"-") {
				return true
			}
		}
		return false
	}
	switch {
	case has("production", "prod", "live"):
		return TierProduction
	case has("staging", "stage", "stg", "preprod", "uat"):
		return TierStaging
	case has("test", "qa", "testing"):
		return TierTest
	}
	return TierDev
}

// ValidTier reports whether the text is one of the tiers.
func ValidTier(t string) bool {
	for _, v := range Tiers {
		if v == t {
			return true
		}
	}
	return false
}

// ValidMode reports whether the text is one of the change settings.
func ValidMode(m string) bool {
	for _, v := range Modes {
		if v == m {
			return true
		}
	}
	return false
}

// ModeFor is the change setting that applies to a Launch: the Environment's own, else record for the production tier
// and none below it. A Project in the scope of card-data rules always has required on the production tier, whatever
// the Environment says (a profile can only add rules).
func ModeFor(tier, setting string, pciScope bool) string {
	m := setting
	if m == "" {
		m = ModeNone
		if tier == TierProduction {
			m = ModeRequired // the production tier asks for the Clearance its risk needs (an Organization of one gets a receipt)
		}
	}
	if pciScope && tier == TierProduction {
		return ModeRequired
	}
	return m
}

// Window says when Launches to an Environment are allowed: on the days, between From and To in the zone. Outside it a
// Launch waits until the window opens (wait, the default) or is refused (refuse).
type Window struct {
	Days    []string `json:"days,omitempty" yaml:"days"`       // mon..sun; none means every day
	From    string   `json:"from,omitempty" yaml:"from"`       // 15:04, 24-hour
	To      string   `json:"to,omitempty" yaml:"to"`           // 15:04; before From means over midnight
	Zone    string   `json:"zone,omitempty" yaml:"zone"`       // an IANA time zone; UTC by default
	Outside string   `json:"outside,omitempty" yaml:"outside"` // wait or refuse
}

var dayNames = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

// Check says what is wrong with the window, in words.
func (w *Window) Check() error {
	if w == nil {
		return nil
	}
	if _, _, err := w.minutes(); err != nil {
		return err
	}
	for _, d := range w.Days {
		if dayIndex(d) < 0 {
			return fmt.Errorf("window: %q is not a day; write mon, tue, wed, thu, fri, sat or sun", d)
		}
	}
	if _, err := w.location(); err != nil {
		return err
	}
	switch w.Outside {
	case "", "wait", "refuse":
	default:
		return fmt.Errorf("window: outside %q: write wait or refuse", w.Outside)
	}
	return nil
}

func dayIndex(d string) int {
	d = strings.ToLower(strings.TrimSpace(d))
	for i, n := range dayNames {
		if d == n || (len(d) > 3 && strings.HasPrefix(d, n)) {
			return i
		}
	}
	return -1
}

func (w *Window) location() (*time.Location, error) {
	if w.Zone == "" {
		return time.UTC, nil
	}
	loc, err := time.LoadLocation(w.Zone)
	if err != nil {
		return nil, fmt.Errorf("window: %q is not a time zone", w.Zone)
	}
	return loc, nil
}

func (w *Window) minutes() (from, to int, err error) {
	parse := func(what, s string, def int) (int, error) {
		if s == "" {
			return def, nil
		}
		t, err := time.Parse("15:04", s)
		if err != nil {
			return 0, fmt.Errorf("window: %s %q is not a time such as 09:00", what, s)
		}
		return t.Hour()*60 + t.Minute(), nil
	}
	if from, err = parse("from", w.From, 0); err != nil {
		return
	}
	to, err = parse("to", w.To, 24*60)
	return
}

// Refuses says whether a Launch outside the window is refused, not made to wait.
func (w *Window) Refuses() bool { return w != nil && w.Outside == "refuse" }

// Open reports whether the window is open at the time. A nil window is always open.
func (w *Window) Open(at time.Time) bool {
	if w == nil {
		return true
	}
	loc, err := w.location()
	if err != nil {
		return false
	}
	from, to, err := w.minutes()
	if err != nil {
		return false
	}
	at = at.In(loc)
	today, now := int(at.Weekday()), at.Hour()*60+at.Minute()
	dayOK := func(d int) bool {
		if len(w.Days) == 0 {
			return true
		}
		for _, n := range w.Days {
			if dayIndex(n) == d {
				return true
			}
		}
		return false
	}
	if from <= to {
		return dayOK(today) && now >= from && now < to
	}
	// Over midnight: the evening part belongs to today, the morning part to the day before.
	return (dayOK(today) && now >= from) || (dayOK((today+6)%7) && now < to)
}

// NextOpen is the first minute at or after the time when the window is open, or the zero time if it never is.
func (w *Window) NextOpen(at time.Time) time.Time {
	if w == nil || w.Open(at) {
		return at
	}
	t := at.Truncate(time.Minute).Add(time.Minute)
	for i := 0; i < 8*24*60; i++ {
		if w.Open(t) {
			return t
		}
		t = t.Add(time.Minute)
	}
	return time.Time{}
}

// Describe says the window in words, for a message.
func (w *Window) Describe() string {
	if w == nil {
		return "always open"
	}
	days := "every day"
	if len(w.Days) > 0 {
		days = strings.Join(w.Days, ", ")
	}
	zone := w.Zone
	if zone == "" {
		zone = "UTC"
	}
	return fmt.Sprintf("%s, %s to %s %s", days, orDefault(w.From, "00:00"), orDefault(w.To, "24:00"), zone)
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}
