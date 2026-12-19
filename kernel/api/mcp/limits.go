package mcp

import (
	"sync"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// gate caps the calls being served: how many one token may have at once, and how many the whole cell may. A call past a cap is
// refused at once and told to try again; none waits.
type gate struct {
	mu       sync.Mutex
	perToken int
	ceiling  int
	total    int
	byToken  map[string]int
}

func newGate(perToken, ceiling int) *gate {
	return &gate{perToken: perToken, ceiling: ceiling, byToken: map[string]int{}}
}

// enter counts a call of a token and returns what gives it back.
func (g *gate) enter(token string) (func(), *api.Error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case g.total >= g.ceiling:
		return nil, api.NewError("unavailable", "The server is serving as many tool calls as it takes at once. Try again.").WithRetryAfter(1)
	case g.byToken[token] >= g.perToken:
		return nil, api.NewError("rate_limited", "This token has as many tool calls in progress as it may have. Try again when one is done.").WithRetryAfter(1)
	}
	g.total++
	g.byToken[token]++
	var once sync.Once
	return func() {
		once.Do(func() {
			g.mu.Lock()
			defer g.mu.Unlock()
			g.total--
			if g.byToken[token]--; g.byToken[token] <= 0 {
				delete(g.byToken, token)
			}
		})
	}, nil
}
