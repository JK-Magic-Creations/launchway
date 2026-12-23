package main

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// heard is the Station's client, telling the test what each of its first calls and finishes was answered.
type heard struct {
	*client.Client
	said, finished chan error
}

func (h heard) DropEarlier(ctx context.Context, own bool) error {
	err := h.Client.DropEarlier(ctx, own)
	if !own {
		offerAnswer(h.said, err)
	}
	return err
}

func (h heard) Finish(ctx context.Context, item uuid.UUID, fence int64, outcome, code string) (bool, error) {
	done, err := h.Client.Finish(ctx, item, fence, outcome, code)
	offerAnswer(h.finished, err)
	return done, err
}

func offerAnswer(ch chan error, err error) {
	select {
	case ch <- err:
	default:
	}
}

type succeeds struct{}

func (succeeds) Handle(context.Context, agent.Work) (agent.Result, error) {
	return agent.Result{Outcome: "succeeded", Code: "ok"}, nil
}

// A server whose memory of assertion ids is full cannot take a Station's request now. It says so, and not what it says to a revoked
// Station: the program goes on and does its work once there is room.
func TestAStationLivesThroughAFullReplayMemory(t *testing.T) {
	const room = 40
	w, servers := startStationsWired(t, 1, func(int) bool { return true }, wiring{stationLimits: access.StationLimits{ReplayMemory: room, ReplayShare: room}})
	r := servers[0]
	pool, code := w.pool(r, "acme", "builders", 1)
	st := joinProgram(t, w, r, "acme", code)
	// Another Station's requests fill the memory.
	other, _ := w.joinedPool(r, "acme", "others")
	const losses = "/v1/organizations/acme/station-losses"
	for i := range room {
		if status, body := other.do(r, http.MethodPut, losses, map[string]any{}); status >= 300 {
			t.Fatalf("request %d of the other Station: %d %s", i+1, status, body)
		}
	}
	other.exchange(r, other.token(http.MethodPut, losses, map[string]any{}), http.MethodPut, losses, map[string]any{}, nil, func(res *http.Response) {
		if res.StatusCode != 503 || res.Header.Get("Retry-After") == "" {
			t.Errorf("a request with the memory full: %d, Retry-After %q", res.StatusCode, res.Header.Get("Retry-After"))
		}
	})

	item := w.stationQueue(0, "acme", pool, "linux")
	srv := heard{Client: st.cl, said: make(chan error, 1), finished: make(chan error, 1)}
	a, err := agent.New(agent.Config{Server: srv, Client: st.cl, Clock: w.clk, Slots: 1, Jitter: func(time.Duration) time.Duration { return 10 * time.Millisecond }})
	if err != nil {
		t.Fatal(err)
	}
	a.Register("test.step", succeeds{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ended := make(chan error, 1)
	go func() { ended <- a.Run(ctx) }()

	if first := <-srv.said; !errors.Is(first, client.ErrUnavailable) || errors.Is(first, client.ErrRefused) {
		t.Fatalf("the first call with the memory full was answered %v, want unavailable", first)
	}
	w.clk.Advance(10 * time.Minute) // the ids that filled the memory expire
	soon, stop := context.WithTimeout(t.Context(), 30*time.Second)
	defer stop()
	for w.item(0, "acme", item).State != "succeeded" {
		select {
		case err = <-ended:
			t.Fatalf("the program ended with %v", err)
		case <-soon.Done():
			t.Fatal("the item was not finished")
		case ferr := <-srv.finished:
			if ferr != nil {
				t.Logf("a finish: %v", ferr)
			}
		}
	}
	cancel()
	if err = <-ended; err != nil {
		t.Fatalf("the program ended with %v", err)
	}
}
