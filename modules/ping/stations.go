package ping

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/ping/pingdb"
)

// The Station echoes: ping queues an echo for a pool's Stations, a Station claims it and reports it back to ping's own routes, and
// ping finishes it in the same unit of work that records the finish. A member may also cancel a queued echo. Each change records its
// entry here, because the queue records none of a module's own items.

// KindStationEcho is the kind of Station work ping queues.
const KindStationEcho = "ping.station_echo"

// The entries of the Station echoes.
const (
	KindStationEchoQueued   entry.Kind = "ping.station_echo.queued"
	KindStationEchoFinished entry.Kind = "ping.station_echo.finished"
	KindStationEchoCanceled entry.Kind = "ping.station_echo.canceled"
	// KindStationEchoLost: the queue lost the item (no Station finished it within its attempts) and the module failed the echo.
	KindStationEchoLost entry.Kind = "ping.station_echo.lost"
)

// JobEchoLost is the kind of job the queue's loss of a Station echo is handed to (the item kind's OnLost).
const JobEchoLost = "ping.echo_lost"

// TargetStationEcho is the kind of the target of an entry about a Station echo.
const TargetStationEcho = "ping.station_echo"

// stationEchoes binds the Station echoes' operations to the module's units of work and the queue of its kind of item.
type stationEchoes struct{ units *stations.Units }

// echoLostVersion is the version of the payload of the lost job that this module reads (the kernel writes access.LostPayload).
const echoLostVersion = 1

// echoLost is the payload of the lost job: the kind of the item, the echo it is for (its subject), the attempts and the fence of the loss.
type echoLost struct {
	Version int       `json:"v"`
	Kind    string    `json:"kind"`
	Subject uuid.UUID `json:"subject"`
	Attempt int       `json:"attempt"`
	Fence   int64     `json:"fence"`
}

// lost is the job of a Station echo the queue lost: the echo is kept as failed with the code lost, and the loss recorded, in the job's
// unit. An echo no longer queued (a finish or a cancel reached it first) is left as it is.
func (stationEchoes) lost(ctx context.Context, u *work.Unit, raw []byte) error {
	var in echoLost
	if err := json.Unmarshal(raw, &in); err != nil {
		return fmt.Errorf("the payload of a lost echo: %w", err)
	}
	if in.Version != echoLostVersion || in.Kind != KindStationEcho {
		return fmt.Errorf("the payload of a lost echo is version %d of %q, not one this module reads", in.Version, in.Kind)
	}
	db := pingdb.New(u.Tx())
	row, err := db.GetStationEcho(ctx, pingdb.GetStationEchoParams{OrgID: u.Organization(), ID: in.Subject})
	if err != nil {
		return fmt.Errorf("the echo of a lost item: %w", err)
	}
	if row.State != "queued" {
		return nil
	}
	if _, err = db.FinishStationEcho(ctx, pingdb.FinishStationEchoParams{OrgID: u.Organization(), ID: in.Subject, State: "failed", ResultCode: CodeLost, Now: u.Now()}); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindStationEchoLost, Target: entry.Ref{Kind: TargetStationEcho, ID: in.Subject}, Facts: map[string]any{
		"attempt": int64(in.Attempt), "fence": in.Fence, "result_code": CodeLost,
	}})
}

// StationEchoQueue is the body of the queuing of an echo: the pool whose Stations may claim it.
type StationEchoQueue struct {
	Pool string `json:"pool"`
}

// StationEchoQueued is the answer of the queuing: the echo the module keeps, and the item the queue holds.
type StationEchoQueued struct {
	ID   string `json:"id"`
	Item string `json:"item"`
}

// StationEchoFence is the body of a Station's read of an item it holds: the fence of its claim.
type StationEchoFence struct {
	Fence int64 `json:"fence"`
}

// StationEchoHeld is the answer of a Station's read of an item it holds: the echo and the attempt it has.
type StationEchoHeld struct {
	ID      string `json:"id"`
	Attempt int    `json:"attempt"`
}

// StationEchoResult is the body of a Station's finish of an item.
type StationEchoResult struct {
	Fence   int64  `json:"fence"`
	Outcome string `json:"outcome"`
	Code    string `json:"code"`
}

// StationEchoFinished is the answer of a finish: Replayed says the same finish was made before, and nothing changed now.
type StationEchoFinished struct {
	Replayed bool `json:"replayed"`
}

// StationEchoCanceled is the answer of a cancel: Canceled says the item was queued or leased and is now canceled.
type StationEchoCanceled struct {
	Canceled bool `json:"canceled"`
}

// stationEchoError answers a failure of the queue: a Station's item it does not hold under the fence is a conflict, as the kernel's
// Station routes answer it, and an item that is not there is not found.
func stationEchoError(err error) error {
	switch {
	case errors.Is(err, stations.ErrFence), errors.Is(err, stations.ErrConflict):
		return api.NewError("conflict", "The Station does not hold this item under that fence.")
	case errors.Is(err, stations.ErrNotFound):
		return api.NewError("not_found", "There is no such item.")
	case errors.Is(err, stations.ErrOutcome):
		return api.NewError("unprocessable", "The request cannot be applied.")
	}
	return err
}

// itemOf reads the item of the path; an id that is not one is the conflict a Station's route answers, and not found otherwise.
func itemOf(call *api.Call, answer error) (uuid.UUID, error) {
	id, err := uuid.Parse(call.Path("item"))
	if err != nil {
		return uuid.Nil, answer
	}
	return id, nil
}

// CodeLost is the result code of an echo the queue lost: no Station finished it within its attempts.
const CodeLost = "lost"

// The answers of the routes for a request the queue does not name (the same answers stationEchoError gives).
func notHeld() error {
	return api.NewError("conflict", "The Station does not hold this item under that fence.")
}
func noItem() error { return api.NewError("not_found", "There is no such item.") }
func badRequest() error {
	return api.NewError("unprocessable", "The request cannot be applied.")
}

// queue queues an echo for the pool: the echo the module keeps (queued, its state and time) and the item the queue holds, in the unit.
func (s stationEchoes) queue(ctx context.Context, call *api.OrgCall, in StationEchoQueue) (StationEchoQueued, error) {
	u := call.Unit
	pool, err := uuid.Parse(in.Pool)
	if err != nil {
		return StationEchoQueued{}, badRequest()
	}
	id, err := uuid.NewV7()
	if err != nil {
		return StationEchoQueued{}, err
	}
	if err = pingdb.New(u.Tx()).AddStationEcho(ctx, pingdb.AddStationEchoParams{OrgID: u.Organization(), ID: id, PoolID: pool}); err != nil {
		return StationEchoQueued{}, err
	}
	item, err := s.units.EnqueueIn(ctx, u, stations.Item{Pool: pool, Kind: KindStationEcho, Subject: id})
	if err != nil {
		return StationEchoQueued{}, err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindStationEchoQueued, Target: entry.Ref{Kind: TargetStationEcho, ID: id}, Facts: map[string]any{
		"item": item, "pool": pool,
	}}); err != nil {
		return StationEchoQueued{}, err
	}
	return StationEchoQueued{ID: id.String(), Item: item.String()}, nil
}

// get is a Station's read of an item it holds under the fence it names: the echo and the attempt. Anything else is the conflict. It is a
// write route (PUT), not a read: the Station is held for the read in the unit's transaction, which a read-only unit cannot do.
func (s stationEchoes) get(ctx context.Context, call *api.OrgCall, in StationEchoFence) (StationEchoHeld, error) {
	item, err := itemOf(call.Call, notHeld())
	if err != nil {
		return StationEchoHeld{}, err
	}
	return s.held(ctx, call.Unit, item, in.Fence)
}

// held is get for the item of the path.
func (s stationEchoes) held(ctx context.Context, u *work.Unit, item uuid.UUID, fence int64) (StationEchoHeld, error) {
	held, err := s.units.HeldIn(ctx, u, u.Actor().Ref, item, fence)
	if err != nil {
		return StationEchoHeld{}, stationEchoError(err)
	}
	return StationEchoHeld{ID: held.Subject.String(), Attempt: held.Attempt}, nil
}

// finish is a Station's finish of an item it holds: the echo is ended with the state the outcome gives, and the finish is recorded.
// Its replay changes nothing and answers replayed.
func (s stationEchoes) finish(ctx context.Context, call *api.OrgCall, in StationEchoResult) (StationEchoFinished, error) {
	item, err := itemOf(call.Call, notHeld())
	if err != nil {
		return StationEchoFinished{}, err
	}
	return s.finished(ctx, call.Unit, item, in)
}

// finished is finish for the item of the path.
func (s stationEchoes) finished(ctx context.Context, u *work.Unit, item uuid.UUID, in StationEchoResult) (StationEchoFinished, error) {
	done, err := s.units.FinishIn(ctx, u, u.Actor().Ref, item, in.Fence, in.Outcome, in.Code)
	if err != nil {
		return StationEchoFinished{}, stationEchoError(err)
	}
	if done.Replayed {
		return StationEchoFinished{Replayed: true}, nil
	}
	st, err := s.units.StateIn(ctx, u, item)
	if err != nil {
		return StationEchoFinished{}, stationEchoError(err)
	}
	if err = finalize(ctx, u, item, st.Subject, in); err != nil {
		return StationEchoFinished{}, err
	}
	return StationEchoFinished{Replayed: false}, nil
}

// finalize ends the echo (its row) with the state the outcome gives and the result code, and records the module's entry of the
// finish, in the unit. The queue has already made the finish once (FinishIn).
func finalize(ctx context.Context, u *work.Unit, item, echo uuid.UUID, in StationEchoResult) error {
	state := "failed"
	if in.Outcome == stations.OutcomeSucceeded {
		state = "done"
	}
	if _, err := pingdb.New(u.Tx()).FinishStationEcho(ctx, pingdb.FinishStationEchoParams{OrgID: u.Organization(), ID: echo, State: state, ResultCode: in.Code, Now: u.Now()}); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindStationEchoFinished, Target: entry.Ref{Kind: TargetStationEcho, ID: echo}, Facts: map[string]any{
		"item": item, "result": in.Outcome, "result_code": in.Code,
	}})
}

// cancel cancels a queued or leased echo, if it is not final: the holder is refused from then on, and the echo is recorded as canceled.
// An echo already final is answered canceled false and changes nothing.
func (s stationEchoes) cancel(ctx context.Context, call *api.OrgCall, _ api.None) (StationEchoCanceled, error) {
	item, err := itemOf(call.Call, noItem())
	if err != nil {
		return StationEchoCanceled{}, err
	}
	return s.canceled(ctx, call.Unit, item)
}

// canceled is cancel for the item of the path.
func (s stationEchoes) canceled(ctx context.Context, u *work.Unit, item uuid.UUID) (StationEchoCanceled, error) {
	st, err := s.units.StateIn(ctx, u, item)
	if err != nil {
		return StationEchoCanceled{}, stationEchoError(err)
	}
	changed, err := s.units.CancelIn(ctx, u, item)
	if err != nil {
		return StationEchoCanceled{}, stationEchoError(err)
	}
	if !changed {
		return StationEchoCanceled{Canceled: false}, nil
	}
	if _, err = pingdb.New(u.Tx()).CancelStationEcho(ctx, pingdb.CancelStationEchoParams{OrgID: u.Organization(), ID: st.Subject, Now: u.Now()}); err != nil {
		return StationEchoCanceled{}, err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindStationEchoCanceled, Target: entry.Ref{Kind: TargetStationEcho, ID: st.Subject}, Facts: map[string]any{
		"item": item,
	}}); err != nil {
		return StationEchoCanceled{}, err
	}
	return StationEchoCanceled{Canceled: true}, nil
}
