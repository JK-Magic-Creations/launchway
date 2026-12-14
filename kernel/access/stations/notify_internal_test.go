package stations

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// signals is a channel between servers in memory: every notifier made on it hears what any sends.
type signals struct {
	mu        sync.Mutex
	sent      []string
	fail      error
	heard     []func(string)
	listening []func()
}

func (s *signals) Signal(_ context.Context, text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	s.sent = append(s.sent, text)
	for _, h := range s.heard {
		h(text)
	}
	return nil
}

func (s *signals) Listen(_ context.Context, heard func(string), listening func()) error {
	s.mu.Lock()
	s.heard = append(s.heard, heard)
	s.listening = append(s.listening, listening)
	s.mu.Unlock()
	listening()
	return nil
}

func notifierOn(t *testing.T, s *signals, r *registry, l NotifyLimits) *Notifier {
	t.Helper()
	n, err := NewNotifier(s, r.Waiters, l, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = n.Hear(t.Context()); err != nil {
		t.Fatal(err)
	}
	return n
}

// Work queued many times on one server in one period is one signal for each pool, with the count of its items.
func TestAPeriodsWorkIsOneSignalForEachPool(t *testing.T) {
	s, r := &signals{}, newRegistry()
	n := notifierOn(t, s, r, NotifyLimits{})
	other := uuid.New()
	for range 100 {
		n.Queued(r.org, r.pool, nil)
	}
	n.Queued(r.org, other, nil)
	n.flush(t.Context())
	slices.Sort(s.sent)
	want := []string{n.self + " " + r.org.String() + " " + r.pool.String() + " 100", n.self + " " + r.org.String() + " " + other.String() + " 1"}
	slices.Sort(want)
	if !slices.Equal(s.sent, want) {
		t.Fatalf("sent %q", s.sent)
	}
	n.flush(t.Context())
	if len(s.sent) != 2 {
		t.Fatalf("a period with no work sent %q", s.sent[2:])
	}
}

// At most MaxPools pools are signalled in a period; the work of the others is the sweep's.
func TestAPeriodSignalsAtMostItsPools(t *testing.T) {
	s, r := &signals{}, newRegistry()
	n := notifierOn(t, s, r, NotifyLimits{MaxPools: 2})
	for range 5 {
		n.Queued(r.org, uuid.New(), nil)
	}
	n.flush(t.Context())
	if len(s.sent) != 2 {
		t.Fatalf("sent %d signals", len(s.sent))
	}
}

// A signal of another server wakes as many waiters of its pool as items it counts, up to MaxWake; a server's own signal, and a
// text that is not a signal, wake none.
func TestAnotherServersSignalWakesItsPoolsWaiters(t *testing.T) {
	s, here, there := &signals{}, newRegistry(), newRegistry()
	there.org, there.pool = here.org, here.pool
	sender := notifierOn(t, s, there, NotifyLimits{})
	notifierOn(t, s, here, NotifyLimits{MaxWake: 2})
	a, b, c := here.waiting("linux"), here.waiting("linux"), here.waiting("linux")
	own := there.waiting("linux")
	for range 3 {
		sender.Queued(here.org, here.pool, nil)
	}
	sender.flush(t.Context())
	if !woke(a) || !woke(b) || woke(c) || woke(own) {
		t.Fatal("a signal woke the wrong waiters")
	}
	for _, text := range []string{"", "x", "a b c d", uuid.NewString() + " " + here.org.String() + " " + here.pool.String() + " 0"} {
		if err := s.Signal(t.Context(), text); err != nil {
			t.Fatal(err)
		}
	}
	if here.Waiting() != 3 || woke(c) {
		t.Fatal("a text that is no signal woke a waiter")
	}
}

// Each time a server begins to listen again it sweeps its waiters, for the signals it missed meanwhile; a signal that cannot be
// sent is reported.
func TestListeningAgainSweepsAndAFailedSignalIsReported(t *testing.T) {
	s, r := &signals{}, newRegistry()
	me := r.waiting()
	var reported []error
	n, err := NewNotifier(s, r.Waiters, NotifyLimits{}, func(err error) { reported = append(reported, err) })
	if err != nil {
		t.Fatal(err)
	}
	if err = n.Hear(t.Context()); err != nil || !woke(me) {
		t.Fatalf("listening did not sweep: %v", err)
	}
	away := errors.New("the database is away")
	s.fail = away
	n.Queued(r.org, r.pool, nil)
	n.flush(t.Context())
	if len(reported) != 1 || !errors.Is(reported[0], away) {
		t.Fatalf("reported %v", reported)
	}
	if _, err = NewNotifier(nil, r.Waiters, NotifyLimits{}, nil); !errors.Is(err, ErrNotifier) {
		t.Fatalf("a notifier without signals: %v", err)
	}
}
