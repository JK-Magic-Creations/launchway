package access_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
)

// A server whose memory of assertion ids is full tells a Station to try again (503 with Retry-After), and not what it tells a revoked
// one, and takes its requests once the ids expired. What the Station program makes of it is tested in cmd/server.
func TestAStationsRequestWithTheReplayMemoryFullIsToTryAgain(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	st := f.join(f.issue(f.owner, f.slug, f.pool.ID, nil, 1).Code)
	f.s.svc.BoundReplays(100, 100)
	stationsMemory, _ := f.s.svc.ReplayMemories()
	now := f.w.clk.Now()
	for i := range 100 {
		stationsMemory.Take("others", fmt.Sprint(i), now.Add(time.Minute), now)
	}
	losses := "/v1/organizations/" + f.slug + "/station-losses"
	got := f.as(st, http.MethodPut, losses, map[string]any{})
	if got.status != 503 || got.header.Get("Retry-After") == "" {
		t.Errorf("a request with the memory full: %d %s, Retry-After %q", got.status, got.body, got.header.Get("Retry-After"))
	}
	f.w.clk.Advance(2 * time.Minute)
	if got = f.as(st, http.MethodPut, losses, map[string]any{}); got.status >= 300 {
		t.Errorf("a request once the ids expired: %d %s", got.status, got.body)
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
