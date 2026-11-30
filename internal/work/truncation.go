package work

import (
	"context"
	"log/slog"
	"slices"
	"sync"
)

// A read of the work tables has a ceiling (see internal/store: comments and links of one item, scopes, planning rows and the
// history of a scope). A list cut at its ceiling without saying so is a wrong answer, so the store says "more" and this package
// records where it happened: always in the log, and, when the caller asked for it with WithCuts, in a list the caller shows.

type cutsKey struct{}

// Cuts collects what a call read only in part.
type Cuts struct {
	mu   sync.Mutex
	what []string
}

// WithCuts returns a context whose reads report their truncation to the returned Cuts.
func WithCuts(ctx context.Context) (context.Context, *Cuts) {
	c := &Cuts{}
	return context.WithValue(ctx, cutsKey{}, c), c
}

// List is what was cut short, once each and in order.
func (c *Cuts) List() []string {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.what)
}

// cut records that a read of what stopped at its ceiling.
func (s *Store) cut(ctx context.Context, what string) {
	slog.Warn("a read of the work tables stopped at its ceiling; the answer is partial", "read", what)
	if c, ok := ctx.Value(cutsKey{}).(*Cuts); ok {
		c.mu.Lock()
		if !slices.Contains(c.what, what) {
			c.what = append(c.what, what)
		}
		c.mu.Unlock()
	}
}

// cutIf records the truncation when more is set.
func (s *Store) cutIf(ctx context.Context, more bool, what string) {
	if more {
		s.cut(ctx, what)
	}
}
