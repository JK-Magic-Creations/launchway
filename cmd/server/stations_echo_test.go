package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/ping"
	"github.com/jk-magic-creations/launchway-kernel/modules/ping/pingdb"
)

// The Station echoes are the ping module's work for Stations: ping queues an echo for a pool, a Station claims it, and the Station
// finishes it through ping's own route. The module records its own entries, and the queue records none of them. These tests run on the
// real server.

// echoAnswer is the answer of the queuing of an echo.
type echoAnswer struct {
	ID   string `json:"id"`
	Item string `json:"item"`
}

// queueEcho queues an echo for the pool as a member of the Organization and returns the echo and the item.
func (w *stationWorld) queueEcho(r *running, slug string, pool uuid.UUID) (uuid.UUID, uuid.UUID) {
	w.t.Helper()
	status, body := w.asAlice(r, "POST", "/v1/organizations/"+slug+"/station-echoes", map[string]string{"pool": pool.String()})
	var ans echoAnswer
	if err := json.Unmarshal(body, &ans); status != 200 || err != nil {
		w.t.Fatalf("queue an echo: %d %s", status, body)
	}
	echo, err := uuid.Parse(ans.ID)
	if err != nil {
		w.t.Fatal(err)
	}
	item, err := uuid.Parse(ans.Item)
	if err != nil {
		w.t.Fatal(err)
	}
	return echo, item
}

// A queued echo is claimed, read and finished by a Station through ping's routes; the finish is recorded once by the module, and its
// replay changes nothing. The queue records no entry of its own for an item of the module's kind.
func TestAStationEchoIsQueuedClaimedAndFinishedThroughPingOnTheRealServer(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	st, pool := w.joined(r, "acme")
	_, item := w.queueEcho(r, "acme", pool)
	status, claimed := st.claim(r, "?wait=0")
	if status != 200 || len(claimed) != 1 || claimed[0].Item != item || claimed[0].Kind != "ping.station_echo" {
		t.Fatalf("claimed %d %v, want the echo's item %v", status, claimed, item)
	}
	fence := claimed[0].Fence
	base := "/v1/organizations/acme/station-echoes/" + item.String()
	if status, body := st.do(r, "PUT", base+"/held", map[string]int64{"fence": fence}); status != 200 || !strings.Contains(string(body), `"attempt":1`) {
		t.Fatalf("read the echo: %d %s", status, body)
	}
	finish := map[string]any{"fence": fence, "outcome": "succeeded", "code": "ok"}
	if status, body := st.do(r, "PUT", base+"/result", finish); status != 200 || !strings.Contains(string(body), `"replayed":false`) {
		t.Fatalf("finish: %d %s", status, body)
	}
	if status, body := st.do(r, "PUT", base+"/result", finish); status != 200 || !strings.Contains(string(body), `"replayed":true`) {
		t.Fatalf("finish again: %d %s", status, body)
	}
	if status, body := st.do(r, "PUT", base+"/held", map[string]int64{"fence": fence}); status != 409 {
		t.Errorf("read after the finish: %d %s, want 409", status, body)
	}
	r.stop()
	<-r.done
}

// The kernel's own finish route refuses an item of a module's kind, and the item stays with its holder.
func TestTheGenericFinishRouteRefusesAModulesItemOnTheRealServer(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	st, pool := w.joined(r, "acme")
	_, item := w.queueEcho(r, "acme", pool)
	status, claimed := st.claim(r, "?wait=0")
	if status != 200 || len(claimed) != 1 || claimed[0].Item != item {
		t.Fatalf("claimed %d %v", status, claimed)
	}
	fence := claimed[0].Fence
	status, body := st.do(r, "PUT", "/v1/organizations/acme/station-items/"+item.String()+"/result", map[string]any{"fence": fence, "outcome": "succeeded", "code": "ok"})
	if status != 422 || !strings.Contains(string(body), "finished through its owner's route") {
		t.Errorf("the kernel's finish of a module's item: %d %s", status, body)
	}
	if status, body = st.do(r, "PUT", "/v1/organizations/acme/station-echoes/"+item.String()+"/result", map[string]any{"fence": fence, "outcome": "succeeded", "code": "ok"}); status != 200 {
		t.Errorf("the owner's finish after the refusal: %d %s", status, body)
	}
	r.stop()
	<-r.done
}

// A Station of one Organization reading or finishing an echo of another gets exactly the answer it gets for an item that is not there.
func TestAStationOfAnotherOrganizationGetsTheAnswerForAMissingEchoOnTheRealServer(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	acme, acmePool := w.joined(r, "acme")
	globex, _ := w.joined(r, "globex")
	_, item := w.queueEcho(r, "acme", acmePool)
	status, claimed := acme.claim(r, "?wait=0")
	if status != 200 || len(claimed) != 1 || claimed[0].Item != item {
		t.Fatalf("claimed %d %v", status, claimed)
	}
	fence := claimed[0].Fence
	for _, c := range []struct {
		name   string
		method string
		tail   string
		body   any
	}{
		{"a read", "PUT", "/held", map[string]int64{"fence": fence}},
		{"a finish", "PUT", "/result", map[string]any{"fence": fence, "outcome": "succeeded", "code": "ok"}},
	} {
		path := func(slug string, id uuid.UUID) string {
			return "/v1/organizations/" + slug + "/station-echoes/" + id.String() + c.tail
		}
		foreign, foreignBody := globex.do(r, c.method, path("globex", item), c.body)
		absent, absentBody := globex.do(r, c.method, path("globex", uuid.New()), c.body)
		check(t, foreign, foreignBody, 409, c.name+" of another Organization's echo")
		sameProblem(t, c.name+" of another Organization's echo", foreign, foreignBody, absent, absentBody)
	}
	if status, body := acme.do(r, "PUT", "/v1/organizations/acme/station-echoes/"+item.String()+"/held", map[string]int64{"fence": fence}); status != 200 {
		t.Errorf("the holder's read after the other's attempts: %d %s", status, body)
	}
	r.stop()
	<-r.done
}

// A finish replayed to the other server of the cell changes nothing: it answers replayed, and the module records one finish.
func TestAnEchoFinishReplayedToTheOtherServerHasNoSecondEffect(t *testing.T) {
	w, servers := startStations(t, 2)
	a, b := servers[0], servers[1]
	st, pool := w.joined(a, "acme")
	_, item := w.queueEcho(a, "acme", pool)
	status, claimed := st.claim(a, "?wait=0")
	if status != 200 || len(claimed) != 1 || claimed[0].Item != item {
		t.Fatalf("claimed %d %v", status, claimed)
	}
	path := "/v1/organizations/acme/station-echoes/" + item.String() + "/result"
	body := map[string]any{"fence": claimed[0].Fence, "outcome": "succeeded", "code": "ok"}
	token := st.token("PUT", path, body)
	if status, one := st.send(a, token, "PUT", path, body); status != 200 || !strings.Contains(string(one), `"replayed":false`) {
		t.Fatalf("the finish: %d %s", status, one)
	}
	if status, two := st.send(b, token, "PUT", path, body); status != 200 || !strings.Contains(string(two), `"replayed":true`) {
		t.Errorf("the replay on the other server: %d %s", status, two)
	}
	for _, r := range servers {
		r.stop()
		<-r.done
	}
}

// A member cancels a queued echo, which no Station then claims. A cancel of a leased echo refuses its holder's read, finish and renewal,
// and a second cancel changes nothing.
func TestACanceledEchoIsRefusedToItsHolderOnTheRealServer(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	st, pool := w.joined(r, "acme")
	_, queued := w.queueEcho(r, "acme", pool)
	cancel := func(item uuid.UUID) (int, string) {
		status, body := w.asAlice(r, "POST", "/v1/organizations/acme/station-echoes/"+item.String()+"/cancel", nil)
		return status, string(body)
	}
	if status, body := cancel(queued); status != 200 || !strings.Contains(body, `"canceled":true`) {
		t.Fatalf("cancel of a queued echo: %d %s", status, body)
	}
	if status, body := cancel(queued); status != 200 || !strings.Contains(body, `"canceled":false`) {
		t.Errorf("cancel of a final echo: %d %s", status, body)
	}
	if status, items := st.claim(r, "?wait=0"); status != 200 || len(items) != 0 {
		t.Errorf("a claim after the cancel of the only echo: %d %v", status, items)
	}

	_, leased := w.queueEcho(r, "acme", pool)
	status, claimed := st.claim(r, "?wait=0")
	if status != 200 || len(claimed) != 1 || claimed[0].Item != leased {
		t.Fatalf("claimed %d %v, want %v", status, claimed, leased)
	}
	fence := claimed[0].Fence
	if status, body := cancel(leased); status != 200 || !strings.Contains(body, `"canceled":true`) {
		t.Fatalf("cancel of a leased echo: %d %s", status, body)
	}
	base := "/v1/organizations/acme/station-echoes/" + leased.String()
	if status, body := st.do(r, "PUT", base+"/held", map[string]int64{"fence": fence}); status != 409 {
		t.Errorf("the holder's read after the cancel: %d %s", status, body)
	}
	if status, body := st.do(r, "PUT", base+"/result", map[string]any{"fence": fence, "outcome": "succeeded", "code": "ok"}); status != 409 {
		t.Errorf("the holder's finish after the cancel: %d %s", status, body)
	}
	if status, body := st.do(r, "PUT", "/v1/organizations/acme/station-items/"+leased.String()+"/lease", map[string]int64{"fence": fence}); status != 409 {
		t.Errorf("the holder's renewal after the cancel: %d %s", status, body)
	}
	r.stop()
	<-r.done
}

// A revoked Station is refused by the echo routes, as by every route of a Station.
func TestARevokedStationIsRefusedByTheEchoRoutesOnTheRealServer(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	st, pool := w.joined(r, "acme")
	_, item := w.queueEcho(r, "acme", pool)
	if status, claimed := st.claim(r, "?wait=0"); status != 200 || len(claimed) != 1 {
		t.Fatalf("claimed %d %v", status, claimed)
	}
	if status, body := w.asAlice(r, "DELETE", "/v1/organizations/acme/stations/"+st.id.String(), nil); status != 204 {
		t.Fatalf("revoke: %d %s", status, body)
	}
	if status, body := st.do(r, "PUT", "/v1/organizations/acme/station-echoes/"+item.String()+"/held", map[string]int64{"fence": 1}); status != 401 {
		t.Errorf("a read by a revoked Station: %d %s", status, body)
	}
	r.stop()
	<-r.done
}

// echoStateOf reads an echo of the Organization from ping's table, in a read-only transaction of it.
func (w *stationWorld) echoStateOf(slug string, echo uuid.UUID) pingdb.GetStationEchoRow {
	w.t.Helper()
	scope := w.scopes[slug]
	var row pingdb.GetStationEchoRow
	if err := wall.InOrg(w.t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		row, err = pingdb.New(tx).GetStationEcho(ctx, pingdb.GetStationEchoParams{OrgID: scope.Organization().ID(), ID: echo})
		return err
	}); err != nil {
		w.t.Fatal(err)
	}
	return row
}

// entriesOf counts the entries of a kind the Organization's ledger holds around the present time, which the database stamps them with.
func (w *stationWorld) entriesOf(slug string, kind entry.Kind) int {
	w.t.Helper()
	scope := w.scopes[slug]
	var n int
	if err := wall.InOrg(w.t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		page, err := records.Read(ctx, tx, scope, records.Query{Kind: kind, From: time.Now().Add(-time.Hour), Until: time.Now().Add(time.Hour)})
		n = len(page.Rows)
		return err
	}); err != nil {
		w.t.Fatal(err)
	}
	return n
}

// A queued echo no Station finishes is lost by the queue when its last claim's lease ends: the queue's hand-off gives the loss to ping,
// whose job fails the echo as lost and records it once.
func TestALostEchoIsFailedByPingOnTheRealServer(t *testing.T) {
	w, servers := startStationsEvery(t, 1, time.Second)
	r := servers[0]
	st, pool := w.joined(r, "acme")
	echo, item := w.queueEcho(r, "acme", pool)
	for range 3 {
		status, claimed := st.claim(r, "?wait=0")
		if status != 200 || len(claimed) != 1 || claimed[0].Item != item {
			t.Fatalf("claimed %d %v, want the echo's item %v", status, claimed, item)
		}
		w.clk.Advance(stations.Defaults().Lease + time.Second)
	}
	if status, claimed := st.claim(r, "?wait=0"); status != 200 || len(claimed) != 0 {
		t.Fatalf("the claim after the last lease: %d %v, want none", status, claimed)
	}
	if got := w.item(0, "acme", item); got.State != "failed" || got.Outcome != "lost" {
		t.Fatalf("the item after its last lease: %+v, want failed as lost", got)
	}
	eventually(t, "ping to fail the echo", func() bool { return w.echoStateOf("acme", echo).State == "failed" })
	if row := w.echoStateOf("acme", echo); row.ResultCode.String != ping.CodeLost || !row.FinishedAt.Valid {
		t.Errorf("the echo after the loss: %+v, want the code lost", row)
	}
	eventually(t, "the loss to be recorded", func() bool { return w.entriesOf("acme", ping.KindStationEchoLost) == 1 })
	r.stop()
	<-r.done
}
