package mcp

import (
	"sync"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// gate caps the calls being served by this server instance: how many one token may have at once, how many the instance may, and how
// many bytes of answers they may hold between them. A call past a cap is refused at once and told to try again; none waits. The caps
// are per instance: a second instance of the server has its own, and nothing here is shared between them.
//
// The memory bound: each admitted call reserves the most of an answer the endpoint keeps (maxAnswer), and a call that would take the
// reserved bytes past the budget is refused. So the buffers of the answers in flight are at most min(ceiling, budget/maxAnswer) times
// maxAnswer (32 MiB with the defaults), and the encoded replies being written are at most as many again.
type gate struct {
	mu       sync.Mutex
	perToken int
	ceiling  int
	reserve  int64
	budget   int64
	total    int
	held     int64
	byToken  map[string]int
}

func newGate(perToken, ceiling int, reserve, budget int64) *gate {
	return &gate{perToken: perToken, ceiling: ceiling, reserve: reserve, budget: budget, byToken: map[string]int{}}
}

// enter counts a call of a token and returns what gives it back.
func (g *gate) enter(token string) (func(), *api.Error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case g.total >= g.ceiling:
		return nil, api.NewError("unavailable", "The server is serving as many tool calls as it takes at once. Try again.").WithRetryAfter(1)
	case g.held+g.reserve > g.budget:
		return nil, api.NewError("unavailable", "The server is holding as many answers of tool calls as it takes at once. Try again.").WithRetryAfter(1)
	case g.byToken[token] >= g.perToken:
		return nil, api.NewError("rate_limited", "This token has as many tool calls in progress as it may have. Try again when one is done.").WithRetryAfter(1)
	}
	g.total++
	g.held += g.reserve
	g.byToken[token]++
	var once sync.Once
	return func() {
		once.Do(func() {
			g.mu.Lock()
			defer g.mu.Unlock()
			g.total--
			g.held -= g.reserve
			if g.byToken[token]--; g.byToken[token] <= 0 {
				delete(g.byToken, token)
			}
		})
	}, nil
}

// heldBytes is how many bytes of answers the calls in progress may hold.
func (g *gate) heldBytes() int64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.held
}
