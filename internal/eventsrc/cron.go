package eventsrc

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
)

// Calendar and cron windows: a time is a message too. In "tick" mode the source offers one message at each time the
// cron expression fires; in "window" mode it offers an opening at each firing and a closing after the duration, so a
// pipeline can start when a release window opens or a freeze begins. The message ID is the time, so two servers
// running the same source offer the same IDs and the dedupe memory keeps one.

func init() { Register(cronAdapter{}) }

type cronAdapter struct{}

func (cronAdapter) Schema() Schema {
	return Schema{Kind: "cron", Summary: "Times from a cron expression, or the opening and closing of a window",
		Fields: []Field{
			{Name: "cron", Help: "five-field cron expression or @hourly, @daily, @weekly", Required: true},
			{Name: "timezone", Help: "a time zone name such as America/Chicago", Default: "UTC"},
			{Name: "mode", Help: "tick (one message per firing) or window (opens at each firing, closes after the duration)", Default: "tick"},
			{Name: "duration", Help: "how long a window stays open, such as 2h (window mode)", Default: "1h"},
		}, Ordered: true}
}

type cronConsumer struct {
	mu      sync.Mutex
	c       *pipeline.Cron
	loc     *time.Location
	window  bool
	dur     time.Duration
	last    time.Time
	closes  []time.Time
	pending []Message
	now     func() time.Time
}

func (cronAdapter) Open(_ context.Context, cfg Config) (Consumer, error) {
	c, err := pipeline.ParseCron(cfg.Settings["cron"])
	if err != nil {
		return nil, fmt.Errorf("cron: %w", err)
	}
	loc, err := time.LoadLocation(cfg.Setting("timezone", "UTC"))
	if err != nil {
		return nil, fmt.Errorf("timezone: %w", err)
	}
	cc := &cronConsumer{c: c, loc: loc, window: cfg.Setting("mode", "tick") == "window", now: time.Now}
	if cfg.Setting("mode", "tick") != "tick" && !cc.window {
		return nil, fmt.Errorf("mode is tick or window")
	}
	if cc.dur, err = time.ParseDuration(cfg.Setting("duration", "1h")); err != nil || cc.dur <= 0 {
		return nil, fmt.Errorf("duration: a positive time such as 2h")
	}
	cc.last = cc.now()
	return cc, nil
}

func (c *cronConsumer) msg(kind string, at time.Time) Message {
	return Message{ID: kind + "@" + at.UTC().Format(time.RFC3339), At: at, Token: kind + strconv.FormatInt(at.Unix(), 10),
		Body:    []byte(fmt.Sprintf(`{"event":%q,"at":%q}`, kind, at.UTC().Format(time.RFC3339))),
		Headers: map[string]string{"kind": kind}}
}

func (c *cronConsumer) Poll(_ context.Context, max int) ([]Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for range 1000 {
		n := c.c.Next(c.last, c.loc)
		if n.IsZero() || n.After(now) {
			break
		}
		c.last = n
		if c.window {
			c.pending = append(c.pending, c.msg("window.open", n))
			c.closes = append(c.closes, n.Add(c.dur))
		} else {
			c.pending = append(c.pending, c.msg("tick", n))
		}
	}
	rest := c.closes[:0]
	for _, t := range c.closes {
		if !t.After(now) {
			c.pending = append(c.pending, c.msg("window.close", t))
		} else {
			rest = append(rest, t)
		}
	}
	c.closes = rest
	n := min(max, len(c.pending))
	return append([]Message(nil), c.pending[:n]...), nil
}

func (c *cronConsumer) Ack(_ context.Context, msgs []Message) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	gone := map[string]bool{}
	for _, m := range msgs {
		gone[m.Token] = true
	}
	kept := c.pending[:0]
	for _, m := range c.pending {
		if !gone[m.Token] {
			kept = append(kept, m)
		}
	}
	c.pending = kept
	return nil
}

func (c *cronConsumer) Health(context.Context) error { return nil }
func (c *cronConsumer) Close() error                 { return nil }
