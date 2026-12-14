package wall

import (
	"context"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// Signals is one server's channel to the other servers of a test's cell, on a pool of its own as a server process has: the
// shape of stations.Signals, on data.Pool's Signal and Listen. Listening receives once each time it (again) begins to listen.
type Signals struct {
	pool      *data.Pool
	channel   string
	Listening chan struct{}
}

// NewSignals opens a pool of two connections on the cell's address for the signals of one server on the channel.
func NewSignals(ctx context.Context, t testing.TB, url, channel string) *Signals {
	t.Helper()
	p, err := data.Open(ctx, data.Config{URL: url, Name: "launchway-signals", MaxConns: 2})
	if err != nil {
		t.Fatalf("wall: open the pool of the signals: %v", err)
	}
	t.Cleanup(p.Close)
	return &Signals{pool: p, channel: channel, Listening: make(chan struct{}, 16)}
}

// Signal sends text to every server listening.
func (s *Signals) Signal(ctx context.Context, text string) error {
	return s.pool.Signal(ctx, s.channel, text)
}

// Listen hands what it hears to heard until ctx ends, and calls listening, then tells Listening, each time it listens.
func (s *Signals) Listen(ctx context.Context, heard func(string), listening func()) error {
	return s.pool.Listen(ctx, s.channel, data.Listening{Heard: heard, Listening: func() {
		listening()
		select {
		case s.Listening <- struct{}{}:
		default:
		}
	}})
}
