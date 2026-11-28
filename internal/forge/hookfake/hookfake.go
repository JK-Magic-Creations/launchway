// Package hookfake is the webhook list of a fake outside host: what the host
// would remember of the hooks made on one repository, shared by the fakes of
// every provider so that their tests read the same facts (the address, the
// secret the host would sign with, the events asked for).
package hookfake

import (
	"strconv"
	"sync"
)

// Hook is one webhook as the fake host holds it.
type Hook struct {
	ID     string
	URL    string
	Secret string
	Events []string
	Active bool
	Pings  int
}

// List is the hooks of the fake's one repository.
type List struct {
	mu    sync.Mutex
	next  int
	Hooks []*Hook
	// Refuse, when set, is the status every hook call answers (403: the token may not administer hooks).
	Refuse int
}

// Add makes a hook and returns it.
func (l *List) Add(url, secret string, events []string) *Hook {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.next++
	h := &Hook{ID: strconv.Itoa(l.next), URL: url, Secret: secret, Events: events, Active: true}
	l.Hooks = append(l.Hooks, h)
	return h
}

// Find returns the hook with an ID, or nil.
func (l *List) Find(id string) *Hook {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, h := range l.Hooks {
		if h.ID == id {
			return h
		}
	}
	return nil
}

// Remove deletes a hook by ID and says whether it was there.
func (l *List) Remove(id string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, h := range l.Hooks {
		if h.ID == id {
			l.Hooks = append(l.Hooks[:i], l.Hooks[i+1:]...)
			return true
		}
	}
	return false
}

// Snapshot is a copy of the hooks, for a test to read without racing.
func (l *List) Snapshot() []Hook {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]Hook, len(l.Hooks))
	for i, h := range l.Hooks {
		out[i] = *h
	}
	return out
}

// Ping counts a test delivery asked for; false when there is no such hook.
func (l *List) Ping(id string) bool {
	h := l.Find(id)
	if h == nil {
		return false
	}
	l.mu.Lock()
	h.Pings++
	l.mu.Unlock()
	return true
}

// Strings reads a JSON array of strings.
func Strings(v any) []string {
	a, _ := v.([]any)
	out := make([]string, 0, len(a))
	for _, x := range a {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
