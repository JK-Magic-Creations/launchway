package ping

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/stationsfix"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/ping/pingdb"
)

// asStation runs fn in a unit of the module, acting as the Station: the identity part's check holds it for the unit's transaction.
func asStation(t *testing.T, w *world, st stationsfix.Station, fn func(ctx context.Context, u *work.Unit) error) {
	t.Helper()
	ctx := actortest.Station(t.Context(), st.ID, st.TokenRef, uuid.New())
	if err := w.units.Do(ctx, w.scope, false, fn); err != nil {
		t.Fatal(err)
	}
}

// echoEntries are the kinds of the entries of the station echoes the ledger holds, in the order they were written.
func echoEntries(w *world) []entry.Kind {
	var out []entry.Kind
	for _, e := range w.rec.Entries() {
		if strings.HasPrefix(string(e.Kind), "ping.station_echo.") {
			out = append(out, e.Kind)
		}
	}
	return out
}

// heldEcho is a Station's read of the echo under its fence: the echo and the first attempt.
func heldEcho(t *testing.T, w *world, se stationEchoes, st stationsfix.Station, item, echo uuid.UUID, fence int64) {
	t.Helper()
	asStation(t, w, st, func(ctx context.Context, u *work.Unit) error {
		held, err := se.held(ctx, u, item, fence)
		if err != nil || held.ID != echo.String() || held.Attempt != 1 {
			t.Errorf("the held echo: %+v, %v", held, err)
		}
		return err
	})
}

// finishEcho is a Station's finish of the item: the first one is not a replay, a repeat of it is.
func finishEcho(t *testing.T, w *world, se stationEchoes, st stationsfix.Station, item uuid.UUID, finish StationEchoResult, replayed bool) {
	t.Helper()
	asStation(t, w, st, func(ctx context.Context, u *work.Unit) error {
		done, err := se.finished(ctx, u, item, finish)
		if err != nil || done.Replayed != replayed {
			t.Errorf("the finish (replayed %v): %+v, %v", replayed, done, err)
		}
		return err
	})
}

// The success path, through the identity part's real Station: a member queues an echo for a pool, a Station of the pool claims it, reads
// it under its fence, and finishes it; the row is done and the module records the queuing and the finish, once. A replayed finish
// changes nothing.
func TestAStationRepeatsAnEchoThroughItsRoutesAndTheModuleRecordsIt(t *testing.T) {
	w := newWorld(t)
	se := stationEchoesFor(t, w)
	pool, st := w.stations.Provision(t)
	var echo StationEchoQueued
	inUnit(t, w, func(ctx context.Context, call *api.OrgCall) error {
		var err error
		echo, err = se.queue(ctx, call, StationEchoQueue{Pool: pool.String()})
		return err
	})
	echoID, item := mustParse(t, echo.ID), mustParse(t, echo.Item)
	claimed, fence := w.stations.ClaimQueued(t, st)
	if claimed != item {
		t.Fatalf("the Station claimed %v, want the echo's item %v", claimed, item)
	}
	heldEcho(t, w, se, st, item, echoID, fence)
	finish := StationEchoResult{Fence: fence, Outcome: stations.OutcomeSucceeded, Code: "ok"}
	finishEcho(t, w, se, st, item, finish, false)
	finishEcho(t, w, se, st, item, finish, true)
	if got := echoEntries(w); len(got) != 2 || got[0] != KindStationEchoQueued || got[1] != KindStationEchoFinished {
		t.Errorf("the module's entries: %v, want the queuing then the finish, once each", got)
	}
	if err := w.units.Do(t.Context(), w.scope, true, func(ctx context.Context, u *work.Unit) error {
		row, err := pingdb.New(u.Tx()).GetStationEcho(ctx, pingdb.GetStationEchoParams{OrgID: u.Organization(), ID: echoID})
		if err != nil || row.State != "done" || !row.FinishedAt.Valid || row.ResultCode.String != "ok" {
			t.Errorf("the echo's row: %+v, %v", row, err)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
