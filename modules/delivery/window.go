package delivery

import (
	"fmt"
	"strings"
	"time"
)

// Window says when launches to an environment are allowed: on the days, between From and To in the zone. Outside it a launch waits until
// the window opens (wait, the default) or is refused (refuse).
type Window struct {
	Days    []string `json:"days,omitempty"`    // mon..sun; none means every day
	From    string   `json:"from,omitempty"`    // 15:04, 24-hour; empty is midnight
	To      string   `json:"to,omitempty"`      // 15:04; before From means over midnight; empty is the end of the day
	Zone    string   `json:"zone,omitempty"`    // an IANA time zone; UTC by default
	Outside string   `json:"outside,omitempty"` // wait or refuse; wait by default
}

const maxZoneBytes = 64

// dayNames are the days of the week as a window writes them, from Sunday as time.Weekday counts.
func dayNames() [7]string { return [7]string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"} }

// compiled is a window read once: the days as a set, the times as minutes, the zone loaded.
type compiled struct {
	days     [7]bool
	from, to int
	loc      *time.Location
	refuse   bool
}

// Check says what is wrong with the window, in words.
func (w *Window) Check() error {
	_, err := w.compile()
	return err
}

func (w *Window) compile() (compiled, error) {
	c := compiled{from: 0, to: 24 * 60, loc: time.UTC}
	if w == nil {
		for i := range c.days {
			c.days[i] = true
		}
		return c, nil
	}
	if len(w.Days) > 14 {
		return c, refuse(ErrInvalid, "a window names at most 14 days")
	}
	if len(w.Days) == 0 {
		for i := range c.days {
			c.days[i] = true
		}
	}
	for _, d := range w.Days {
		i := dayIndex(d)
		if i < 0 {
			return c, refuse(ErrInvalid, fmt.Sprintf("a window's day is mon, tue, wed, thu, fri, sat or sun, not %q", clip(d)))
		}
		c.days[i] = true
	}
	var err error
	if c.from, err = minutesOf("from", w.From, 0); err != nil {
		return c, err
	}
	if c.to, err = minutesOf("to", w.To, 24*60); err != nil {
		return c, err
	}
	if w.Zone != "" {
		if len(w.Zone) > maxZoneBytes {
			return c, refuse(ErrInvalid, "a window's zone is a time zone name such as Europe/Berlin")
		}
		if c.loc, err = time.LoadLocation(w.Zone); err != nil {
			return c, refuse(ErrInvalid, fmt.Sprintf("a window's zone is a time zone name such as Europe/Berlin, not %q", clip(w.Zone)))
		}
	}
	switch w.Outside {
	case "", "wait":
	case "refuse":
		c.refuse = true
	default:
		return c, refuse(ErrInvalid, fmt.Sprintf("a window's outside is wait or refuse, not %q", clip(w.Outside)))
	}
	return c, nil
}

func clip(s string) string {
	if len(s) > 40 {
		return s[:40] + "..."
	}
	return s
}

func dayIndex(d string) int {
	d = strings.ToLower(strings.TrimSpace(d))
	for i, n := range dayNames() {
		if d == n || (len(d) > 3 && strings.HasPrefix(d, n)) {
			return i
		}
	}
	return -1
}

func minutesOf(what, s string, def int) (int, error) {
	if s == "" {
		return def, nil
	}
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, refuse(ErrInvalid, fmt.Sprintf("a window's %s is a time such as 09:00, not %q", what, clip(s)))
	}
	return t.Hour()*60 + t.Minute(), nil
}

// open reports whether the window is open at the time.
func (c compiled) open(at time.Time) bool {
	at = at.In(c.loc)
	today, now := int(at.Weekday()), at.Hour()*60+at.Minute()
	if c.from <= c.to {
		return c.days[today] && now >= c.from && now < c.to
	}
	// Over midnight: the evening part belongs to today, the morning part to the day before.
	return (c.days[today] && now >= c.from) || (c.days[(today+6)%7] && now < c.to)
}

// nextOpen is the first minute after the time when the window is open, or the zero time if it does not open within eight days.
func (c compiled) nextOpen(at time.Time) time.Time {
	t := at.Truncate(time.Minute).Add(time.Minute)
	for i := 0; i < 8*24*60; i++ {
		if c.open(t) {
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
	from, to := w.From, w.To
	if from == "" {
		from = "00:00"
	}
	if to == "" {
		to = "24:00"
	}
	return fmt.Sprintf("%s, %s to %s %s", days, from, to, zone)
}
