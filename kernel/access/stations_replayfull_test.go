package access_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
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
	f := newAPIWorld(t, wall.Pool{})
	st := f.join(f.issue(f.owner, f.slug, f.pool.ID, nil, 1).Code)
	f.s.svc.BoundReplays(100, 100)
	stationsMemory, _ := f.s.svc.ReplayMemories()
	now := f.w.clk.Now()
	for i := range 100 {
		stationsMemory.Take("others", fmt.Sprint(i), now.Add(time.Minute), now)
	}
	got := f.as(st, http.MethodPut, "/v1/organizations/"+f.slug+"/station-losses", map[string]any{})
	if got.status != 503 || got.header.Get("Retry-After") == "" {
		t.Errorf("a request with the memory full: %d %s, Retry-After %q", got.status, got.body, got.header.Get("Retry-After"))
	}

	cl, err := client.New(client.Config{Server: f.ts.URL, Organization: f.slug, Clock: f.w.clk, Key: st.key,
		OrganizationID: st.joined.Organization, Station: st.joined.Station, KeyVersion: int(st.joined.KeyVersion)})
	if err != nil {
		t.Fatal(err)
	}
	item := f.enqueue(f.pool.ID)
	srv := heard{Client: cl, said: make(chan error, 1), finished: make(chan error, 1)}
	a, err := agent.New(agent.Config{Server: srv, Client: cl, Clock: f.w.clk, Slots: 1, Jitter: func(time.Duration) time.Duration { return 10 * time.Millisecond }})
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
	f.w.clk.Advance(2 * time.Minute) // the ids that filled the memory expire
	soon, stop := context.WithTimeout(t.Context(), 30*time.Second)
	defer stop()
	for f.s.item(t, f.scope, item).State != "succeeded" {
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

// Forgetting is done under the memory's lock, which every request of a Station waits for, so one call drops no more than a few: what
// expired together is forgotten over the calls that follow.
func TestOneRequestForgetsOnlySomeOfWhatExpired(t *testing.T) {
	m := access.NewReplayMemory(1000, 1000)
	now := time.Unix(1000, 0)
	for i := range 200 {
		m.Take("loud", fmt.Sprint(i), now.Add(time.Minute), now)
	}
	later := now.Add(2 * time.Minute)
	for i, want := range []int{137, 74, 11, 4} {
		if !m.Take("loud", fmt.Sprint("new", i), later.Add(time.Minute), later) || m.Held() != want {
			t.Errorf("after call %d: %d ids, want %d", i+1, m.Held(), want)
		}
	}
}
