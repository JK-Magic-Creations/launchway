package git_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// eventLog stands where the kernel's signals stand for the module: it keeps the signals the module sent, as the payload of the job of its
// subscription is made, so a test can say what a push told the other parts of the server and run the subscriber when it chooses, in any
// order and more than once, as the queue may.
type eventLog struct {
	mu     sync.Mutex
	events [][]byte
}

func (l *eventLog) Send(_ context.Context, _ *work.Unit, signal string, id uuid.UUID, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	body, err := json.Marshal(module.SignalBody{Version: 1, Signal: signal, ID: id, Payload: raw})
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, body)
	return nil
}

// all lists the signals sent so far, of every kind, in the order they were sent.
func (l *eventLog) all() [][]byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([][]byte(nil), l.events...)
}

// ofRefs lists the signals of ref moves that were sent since the last time it was asked, and forgets them.
func (l *eventLog) take() [][]byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := l.events
	l.events = nil
	return out
}

// refEvent is the payload of a signal of a ref move, read.
func refEvent(t *testing.T, raw []byte) git.RefUpdatedSignal {
	t.Helper()
	var body module.SignalBody
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	var ev git.RefUpdatedSignal
	if err := json.Unmarshal(body.Payload, &ev); err != nil {
		t.Fatal(err)
	}
	return ev
}

// follow runs the subscriber of the pull requests for each signal given, in the order given, each in a unit of its own that ends before the next
// begins (so every signal is a job of its own, as the queue runs them).
func follow(t *testing.T, h *git.Hosting, do func(fn func(ctx context.Context, u *work.Unit) error) error, events [][]byte) {
	t.Helper()
	for _, raw := range events {
		if err := do(func(ctx context.Context, u *work.Unit) error { return h.FollowPush(ctx, u, raw) }); err != nil {
			t.Fatal(err)
		}
	}
}
