package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// programServer is the Station program's client on the real server, with a count of the renewals the server answered as renewed.
type programServer struct {
	*client.Client
	renews atomic.Int64
}

func (p *programServer) Renew(ctx context.Context, item uuid.UUID, fence int64) (client.Lease, error) {
	at, err := p.Client.Renew(ctx, item, fence)
	if err == nil {
		p.renews.Add(1)
	}
	return at, err
}

// programHandler runs an item until the test lets it finish.
type programHandler struct {
	release chan struct{}
	started chan struct{}
}

func (h programHandler) Handle(ctx context.Context, _ agent.Work) (agent.Result, error) {
	close(h.started)
	select {
	case <-h.release:
		return agent.Result{Outcome: "succeeded", Code: "ok"}, nil
	case <-ctx.Done():
		return agent.Result{}, ctx.Err()
	}
}

// stationProgram is a Station as the program makes it: a key, a join with a code, and a client that signs with the key.
type stationProgram struct {
	key    ed25519.PrivateKey
	cl     *client.Client
	server *running
	slug   string
	id     uuid.UUID
	pool   uuid.UUID
	ver    int
}

// joinProgram joins a pool of an Organization on a server the way the program does, and returns the Station.
func joinProgram(t *testing.T, w *stationWorld, r *running, slug string, code string) *stationProgram {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c, err := client.New(client.Config{Server: r.base, Organization: slug, Clock: w.programClock()})
	if err != nil {
		t.Fatal(err)
	}
	j, err := c.Join(t.Context(), code, key)
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	return withIdentity(t, w, r, slug, key, j.Station, j.OrganizationID, j.Pool, j.KeyVersion)
}

// programClock is the clock of the programs of the world.
func (w *stationWorld) programClock() clock.Clock {
	if w.real != nil {
		return w.real
	}
	return w.clk
}

// withIdentity is the client of a Station with the identity it joined with.
func withIdentity(t *testing.T, w *stationWorld, r *running, slug string, key ed25519.PrivateKey, station, org, pool uuid.UUID, ver int) *stationProgram {
	t.Helper()
	cl, err := client.New(client.Config{
		Server: r.base, Organization: slug, Clock: w.programClock(), Key: key, OrganizationID: org, Station: station, KeyVersion: ver,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &stationProgram{key: key, cl: cl, server: r, slug: slug, id: station, pool: pool, ver: ver}
}

// eventually waits until a condition the server reaches on its own holds, and fails the test when it does not come in a few seconds.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for !cond() {
		if ctx.Err() != nil {
			t.Fatalf("%s did not happen", what)
		}
		runtime.Gosched()
	}
}

// A Station joins with a join code, runs an item of its pool through the program's agent, renews the item's lease and finishes it.
func TestTheStationProgramJoinsRunsRenewsAndFinishesAnItemOnTheRealServer(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	pool, code := w.pool(r, "acme", "builders", 1)
	st := joinProgram(t, w, r, "acme", code)
	if st.pool != pool {
		t.Fatalf("the Station joined pool %v, want %v", st.pool, pool)
	}
	item := w.stationQueue(0, "acme", pool, "linux")

	pacer := wait.NewFakePacer()
	srv := &programServer{Client: st.cl}
	a, err := agent.New(agent.Config{Server: srv, Client: st.cl, Clock: w.clk, Slots: 1, Grace: time.Second, Pacer: pacer})
	if err != nil {
		t.Fatal(err)
	}
	h := programHandler{release: make(chan struct{}), started: make(chan struct{})}
	a.Register("test.step", h)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()

	<-h.started
	eventually(t, "the rhythms of the renewals and of the watch to start", func() bool { return pacer.Beats() == 2 })
	pacer.Advance(30 * time.Second)
	eventually(t, "the renewal", func() bool { return srv.renews.Load() == 1 })
	close(h.release)
	eventually(t, "the finish", func() bool { return w.item(0, "acme", item).State == "succeeded" })
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("the program ended with %v", err)
	}
}

// A second Station of another Organization sees nothing of the first Organization's item, and cannot renew or finish it.
func TestAStationOfAnotherOrganizationSeesNothingOfTheItemOnTheRealServer(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	pool, code := w.pool(r, "acme", "builders", 1)
	acme := joinProgram(t, w, r, "acme", code)
	_, otherCode := w.pool(r, "globex", "builders", 1)
	globex := joinProgram(t, w, r, "globex", otherCode)
	item := w.stationQueue(0, "acme", pool, "linux")

	items, err := globex.cl.Claim(t.Context(), 32, 0)
	if err != nil || len(items) != 0 {
		t.Fatalf("a Station of globex claimed %v, %v", items, err)
	}
	items, err = acme.cl.Claim(t.Context(), 1, 0)
	if err != nil || len(items) != 1 || items[0].Item != item {
		t.Fatalf("the Station of acme claimed %v, %v", items, err)
	}
	if _, err := globex.cl.Renew(t.Context(), item, items[0].Fence); !errors.Is(err, client.ErrConflict) && !errors.Is(err, client.ErrNotFound) {
		t.Fatalf("a Station of globex renewed acme's item: %v", err)
	}
	r.stop()
	<-r.done
}

// A revoked Station's agent stops with the refusal, and a join with a wrong code is answered as an answer of the server.
func TestARevokedStationStopsWithTheRefusalOnTheRealServer(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	_, code := w.pool(r, "acme", "builders", 2)
	st := joinProgram(t, w, r, "acme", code)
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	bad, cerr := client.New(client.Config{Server: r.base, Organization: "acme", Clock: w.clk})
	if cerr != nil {
		t.Fatal(cerr)
	}
	if _, jerr := bad.Join(t.Context(), "lwj_test-only-not-a-code", key); jerr == nil || client.IsNetwork(jerr) {
		t.Fatalf("a join with a wrong code: %v, want an answer of the server", jerr)
	}
	status, body := w.asAlice(r, "DELETE", "/v1/organizations/acme/stations/"+st.id.String(), nil)
	check(t, status, body, 204, "revoke")
	a, err := agent.New(agent.Config{Server: st.cl, Client: st.cl, Clock: w.clk, Slots: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Run(t.Context()); !errors.Is(err, client.ErrRefused) {
		t.Fatalf("a revoked Station's agent ended with %v, want the refusal", err)
	}
	r.stop()
	<-r.done
}

// A Station rotates its key: the new key works under the new version, and the old key is refused.
func TestAStationRotatesItsKeyAndTheOldKeyIsRefusedOnTheRealServer(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	_, code := w.pool(r, "acme", "builders", 1)
	st := joinProgram(t, w, r, "acme", code)
	_, next, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ver, err := st.cl.RotateKey(t.Context(), next)
	if err != nil || ver != 2 {
		t.Fatalf("rotate: version %d, %v", ver, err)
	}
	if _, err := st.cl.Claim(t.Context(), 1, 0); err != nil {
		t.Fatalf("a claim under the new key: %v", err)
	}
	old := withIdentity(t, w, r, "acme", st.key, st.id, w.scopes["acme"].Organization().ID(), st.pool, 1)
	if _, err := old.cl.Claim(t.Context(), 1, 0); !errors.Is(err, client.ErrRefused) {
		t.Fatalf("a claim under the old key: %v, want the refusal", err)
	}
	r.stop()
	<-r.done
}
