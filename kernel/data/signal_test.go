package data_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

// heard is what a listener was told, as channels a test reads in order.
type heard struct {
	texts     chan string
	listening chan struct{}
}

func listen(t *testing.T, pool *data.Pool, channel string) *heard {
	t.Helper()
	h := &heard{texts: make(chan string, 16), listening: make(chan struct{}, 16)}
	ctx, cancel := context.WithCancel(t.Context())
	task := spawn.Go(ctx, "test listener", func(ctx context.Context) error {
		return pool.Listen(ctx, channel, data.Listening{
			Heard:     func(text string) { h.texts <- text },
			Listening: func() { h.listening <- struct{}{} },
		})
	})
	t.Cleanup(func() {
		cancel()
		if err := task.Wait(context.Background()); !errors.Is(err, context.Canceled) {
			t.Errorf("the listener ended with %v", err)
		}
	})
	<-h.listening
	return h
}

// A signal sent on a channel reaches every listener of that channel, in the order sent, and no listener of another.
func TestASignalReachesEveryListenerOfItsChannel(t *testing.T) {
	pool := openPool(t, data.Config{})
	a, b, other := listen(t, pool, "test_work"), listen(t, pool, "test_work"), listen(t, pool, "test_other")
	for _, text := range []string{"one", "two"} {
		if err := pool.Signal(t.Context(), "test_work", text); err != nil {
			t.Fatal(err)
		}
	}
	for _, h := range []*heard{a, b} {
		if got := []string{<-h.texts, <-h.texts}; got[0] != "one" || got[1] != "two" {
			t.Errorf("heard %v", got)
		}
	}
	if err := pool.Signal(t.Context(), "test_other", "three"); err != nil {
		t.Fatal(err)
	}
	if got := <-other.texts; got != "three" {
		t.Errorf("the other channel heard %q first", got)
	}
}

// A listener whose connection is lost connects again, says it listens again, and hears what is sent from then on.
func TestAListenerThatLosesItsConnectionListensAgain(t *testing.T) {
	pool := openPool(t, data.Config{})
	h := listen(t, pool, "test_lost")
	conn, err := pgx.Connect(t.Context(), testlib.DatabaseURL(t, fixture.Source()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := conn.Close(t.Context()); cerr != nil {
			t.Error(cerr)
		}
	}()
	var ended bool
	if err = conn.QueryRow(t.Context(), "SELECT bool_or(pg_terminate_backend(pid)) FROM pg_stat_activity WHERE query = 'LISTEN \"test_lost\"'").Scan(&ended); err != nil || !ended {
		t.Fatalf("end the listener's session: %v %v", ended, err)
	}
	<-h.listening
	if err = pool.Signal(t.Context(), "test_lost", "after"); err != nil {
		t.Fatal(err)
	}
	if got := <-h.texts; got != "after" {
		t.Errorf("heard %q", got)
	}
}

// A channel that is not a plain lower-case name, and a signal that is empty or too long, are refused before anything is sent.
func TestABadChannelOrSignalIsRefused(t *testing.T) {
	pool := openPool(t, data.Config{})
	for _, c := range []struct{ channel, text string }{
		{"Work", "x"}, {"work;drop", "x"}, {"", "x"}, {strings.Repeat("a", 64), "x"}, {"work", ""}, {"work", strings.Repeat("x", data.MaxSignalBytes+1)},
	} {
		if err := pool.Signal(t.Context(), c.channel, c.text); !errors.Is(err, data.ErrSignal) {
			t.Errorf("%q %d bytes: %v", c.channel, len(c.text), err)
		}
	}
	if err := pool.Listen(t.Context(), "Work", data.Listening{Heard: func(string) {}, Listening: func() {}}); !errors.Is(err, data.ErrSignal) {
		t.Errorf("listen on a bad channel: %v", err)
	}
}
