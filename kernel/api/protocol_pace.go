package api

import (
	"errors"
	"net/http"
	"time"
)

// ErrProtocolTooSlow says a transfer was cut: it ran past its route's longest time, or moved bytes more slowly than the least rate the
// door allows once its grace was over. A client that sends one byte in every idle time keeps a connection, a goroutine and a slot of the
// server for as long as it likes unless the door counts the rate, and not only the pauses.
var ErrProtocolTooSlow = errors.New("api: the protocol transfer is too slow or has gone on too long")

// lane is what has moved in one direction of a request: the bytes, and the time the calls that moved them were inside the connection
// (the time a handler spends between calls, on its own work, is not the client's and is not counted).
type lane struct {
	busy  time.Duration
	bytes int64
}

// slow says the lane has been inside the connection past its grace and has moved bytes below the least rate.
func (l lane) slow(limits ProtocolLimits) bool {
	return limits.MinRate > 0 && l.busy > limits.RateGrace && l.bytes*int64(time.Second) < limits.MinRate*int64(l.busy)
}

// enter is called, with the lock held, before a call goes into the connection. It refuses a request that has run its route's longest
// time or a lane that is already too slow, and gives the longest the call may wait: the idle time, the time left of the route, and the
// time in which the lane could still be fast enough (a call that waits past it would find the rate below the least). A call that waits
// the whole of it and moves nothing is cut by the deadline that has the same value.
func (g *guard) enter(l *lane) (time.Duration, error) {
	limits := g.d.limits
	longest := g.call.route.MaxDuration
	if longest <= 0 {
		longest = limits.MaxDuration
	}
	left := longest - g.d.cfg.Clock.Since(g.start)
	if left <= 0 || l.slow(limits) {
		g.slowed = true
		return 0, ErrProtocolTooSlow
	}
	budget := min(limits.IdleTimeout, left)
	if limits.MinRate > 0 {
		allowed := max(limits.RateGrace, time.Duration(l.bytes*int64(time.Second)/limits.MinRate))
		budget = min(budget, allowed-l.busy+time.Millisecond)
	}
	return max(budget, time.Millisecond), nil
}

// leave is called, with the lock held, after a call moved n bytes in the time since began. It says the lane is too slow, or the request
// has run its longest, even though bytes moved: the bytes are the call's and the error comes with them.
func (g *guard) leave(l *lane, began time.Time, n int) error {
	l.busy += g.d.cfg.Clock.Since(began)
	l.bytes += int64(n)
	longest := g.call.route.MaxDuration
	if longest <= 0 {
		longest = g.d.limits.MaxDuration
	}
	if l.slow(g.d.limits) || g.d.cfg.Clock.Since(g.start) > longest {
		g.slowed = true
		return ErrProtocolTooSlow
	}
	return nil
}

// within gives the connection the time the call may wait, as a deadline, and returns the instant.
func (g *guard) within(set func(time.Time) error, budget time.Duration) time.Time {
	until := g.d.cfg.Clock.Now().Add(budget)
	g.deadline(set, until)
	return until
}

// deadline sets a deadline of the connection, the zero time for none. A writer that cannot (a recorder) has none to give.
func (g *guard) deadline(set func(time.Time) error, at time.Time) {
	if err := set(at); err != nil && !errors.Is(err, http.ErrNotSupported) {
		g.d.cfg.Logger.Debug("the protocol deadline cannot be set", "error", err)
	}
}
