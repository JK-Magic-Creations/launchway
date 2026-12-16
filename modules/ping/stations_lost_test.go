package ping

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/ping/pingdb"
)

// queuedEcho queues an echo for a pool in a unit of the module and returns the echo's id.
func queuedEcho(t *testing.T, w *world, se stationEchoes) uuid.UUID {
	t.Helper()
	var echo uuid.UUID
	inUnit(t, w, func(ctx context.Context, call *api.OrgCall) error {
		out, err := se.queue(ctx, call, StationEchoQueue{Pool: uuid.New().String()})
		echo = mustParse(t, out.ID)
		return err
	})
	return echo
}

// echoRow reads the echo's state and result code in a read-only unit of the module.
func echoRow(t *testing.T, w *world, echo uuid.UUID) pingdb.GetStationEchoRow {
	t.Helper()
	var row pingdb.GetStationEchoRow
	if err := w.units.Do(t.Context(), w.scope, true, func(ctx context.Context, u *work.Unit) error {
		var err error
		row, err = pingdb.New(u.Tx()).GetStationEcho(ctx, pingdb.GetStationEchoParams{OrgID: u.Organization(), ID: echo})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return row
}

// runLost runs the lost job of the module with the payload given, in a unit of the module, and says what it returned.
func runLost(t *testing.T, w *world, se stationEchoes, in echoLost) error {
	t.Helper()
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return w.units.Do(t.Context(), w.scope, false, func(ctx context.Context, u *work.Unit) error {
		return se.lost(ctx, u, raw)
	})
}

// A queued echo whose item the queue lost is ended as failed with the code lost, and the loss is recorded by the module in the job's
// unit. A second run finds it final and changes nothing, and records nothing.
func TestTheLostJobFailsAQueuedEchoAsLostOnce(t *testing.T) {
	w := newWorld(t)
	se := stationEchoesFor(t, w)
	echo := queuedEcho(t, w, se)
	in := echoLost{Version: echoLostVersion, Kind: KindStationEcho, Subject: echo, Attempt: 3, Fence: 4}
	if err := runLost(t, w, se, in); err != nil {
		t.Fatalf("the lost job: %v", err)
	}
	if row := echoRow(t, w, echo); row.State != "failed" || row.ResultCode.String != CodeLost || !row.FinishedAt.Valid {
		t.Errorf("the echo after the loss: %+v, want failed with the code lost", row)
	}
	if got := echoEntries(w); len(got) != 2 || got[1] != KindStationEchoLost {
		t.Errorf("the module's entries: %v, want the queuing then the loss", got)
	}
	if err := runLost(t, w, se, in); err != nil {
		t.Fatalf("the lost job again: %v", err)
	}
	if got := echoEntries(w); len(got) != 2 {
		t.Errorf("the second run recorded an entry: %v", got)
	}
}

// The lost job refuses a payload of another version or kind, and an echo it is not given changes nothing.
func TestTheLostJobRefusesAPayloadItDoesNotRead(t *testing.T) {
	w := newWorld(t)
	se := stationEchoesFor(t, w)
	echo := queuedEcho(t, w, se)
	for name, in := range map[string]echoLost{
		"another version": {Version: 2, Kind: KindStationEcho, Subject: echo, Attempt: 1, Fence: 1},
		"another kind":    {Version: echoLostVersion, Kind: "ping.other", Subject: echo, Attempt: 1, Fence: 1},
	} {
		if err := runLost(t, w, se, in); err == nil {
			t.Errorf("%s: the lost job took the payload", name)
		}
	}
	if row := echoRow(t, w, echo); row.State != "queued" {
		t.Errorf("a refused payload changed the echo to %s", row.State)
	}
}
