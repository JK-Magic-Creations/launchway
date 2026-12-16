package ping

import (
	"context"
	"embed"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/ping/pingdb"
)

//go:embed contract.yaml
var contractYAML []byte

//go:embed migrations/*.sql
var migrations embed.FS

// Name is the module's name: its migration source, its database schema and the prefix of its kinds.
const Name = "ping"

// KindEchoed is the kind of entry of an echo.
const KindEchoed entry.Kind = "ping.echoed"

// TargetEcho is the kind of the target of an entry about an echo.
const TargetEcho = "ping.echo"

// SettingMaxMessage is the setting of the longest message an echo takes, in characters.
const SettingMaxMessage = "max_message"

// eraseBatch is how many echoes one call of the module's erasure removes: the size of a statement, not a limit of anyone's.
const eraseBatch = 500

// Module is the ping module: hand it to the server's set of modules (module.Load).
type Module struct{}

// Manifest says what the module brings: its one table, its part of the contract, its kind of entry and its part in the deletion
// of an Organization.
func (Module) Manifest() module.Manifest {
	return module.Manifest{
		Name:       Name,
		Explain:    "Answers the simplest calls, so a client can check it reaches the server, who it is and which Organization it is in.",
		Migrations: &module.Migrations{FS: migrations},
		Contract:   contractYAML,
		Records: []entry.Spec{
			{Kind: KindEchoed, Explain: "A message was echoed; its length is kept, not its text.", Fields: []entry.Field{{Name: "length", Type: entry.FieldInt}}},
			{Kind: KindStationEchoQueued, Explain: "An echo was queued for the Stations of a pool.",
				Fields: []entry.Field{{Name: "item", Type: entry.FieldUUID}, {Name: "pool", Type: entry.FieldUUID}}},
			{Kind: KindStationEchoFinished, Explain: "A Station finished a queued echo, once: its outcome and the result code it reported.",
				Fields: []entry.Field{{Name: "item", Type: entry.FieldUUID}, {Name: "result", Type: entry.FieldString, Max: 16}, {Name: "result_code", Type: entry.FieldString, Max: 64}}},
			{Kind: KindStationEchoCanceled, Explain: "A queued echo was canceled before a Station finished it.",
				Fields: []entry.Field{{Name: "item", Type: entry.FieldUUID}}},
			{Kind: KindStationEchoLost, Explain: "A queued echo was failed as lost: no Station finished it within its attempts.",
				Fields: []entry.Field{{Name: "attempt", Type: entry.FieldInt}, {Name: "fence", Type: entry.FieldInt}, {Name: "result_code", Type: entry.FieldString, Max: 64}}},
		},
		Jobs: []module.JobKind{{Kind: JobEchoLost, Explain: "Fails a queued echo as lost, once the queue has lost its item: the echo is kept as failed with the code lost."}},
		Items: []module.ItemKind{{Kind: KindStationEcho, Explain: "An echo a Station of the pool repeats back: the Station reports it to ping's result route, which finishes it.",
			OnLost: JobEchoLost}},
		Settings: []module.Setting{{
			Name: SettingMaxMessage, Explain: "The longest message an echo takes, in characters; a longer one is refused.",
			Class: blob.ClassOperational, Type: module.SettingInt, Default: "200", Min: 1, Max: 200, Organization: true,
		}},
		Participant: participant{},
	}
}

// Pong is the answer of ping.
type Pong struct {
	Message string `json:"message"`
}

// Whoami is the answer of whoami.
type Whoami struct {
	Principal    string       `json:"principal"`
	Organization Organization `json:"organization"`
}

// Organization is the Organization of the route, as whoami shows it.
type Organization struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
}

// EchoRequest is the body of echo.
type EchoRequest struct {
	Message string `json:"message"`
}

// Echo is the answer of echo.
type Echo struct {
	ID           string `json:"id"`
	Message      string `json:"message"`
	Organization string `json:"organization"`
	Principal    string `json:"principal"`
}

// Start binds the handlers to the operations of the contract.
func (Module) Start(_ context.Context, kit *module.Kit) error {
	r := kit.API()
	e := echoer{settings: kit.Settings()}
	se := stationEchoes{units: kit.Stations()}
	return errors.Join(
		kit.Job(JobEchoLost, se.lost, jobs.KindOptions{}),
		api.Handle(r, "ping", func(context.Context, *api.Call, api.None) (Pong, error) { return Pong{Message: "pong"}, nil }),
		api.HandleOrg(r, "whoami", whoami),
		api.HandleOrg(r, "echo", e.echo),
		api.HandleOrgStream(r, "watch", watch),
		api.HandleOrg(r, "pingQueueStationEcho", se.queue),
		api.HandleOrg(r, "pingGetStationEcho", se.get),
		api.HandleOrg(r, "pingFinishStationEcho", se.finish),
		api.HandleOrg(r, "pingCancelStationEcho", se.cancel),
	)
}

// watch is the example of a streaming handler: it says hello, sends the ticks that were asked for, and then waits for the
// stream to end. It sends nothing more, so the server's heartbeat is what keeps the connection alive.
func watch(ctx context.Context, call *api.StreamCall, st *api.Stream) error {
	count, ok := call.QueryInt("count")
	if !ok {
		count = 3
	}
	type event struct {
		name string
		data any
	}
	events := []event{{"hello", Hello{Principal: call.Principal.ID.String(), Organization: call.OrganizationSlug()}}}
	for n := 1; n <= count; n++ {
		events = append(events, event{"tick", Tick{N: n}})
	}
	for _, e := range events {
		if err := st.Send(e.name, e.data); err != nil {
			return err
		}
	}
	<-ctx.Done()
	return nil
}

// Hello is the data of the hello event.
type Hello struct {
	Principal    string `json:"principal"`
	Organization string `json:"organization"`
}

// Tick is the data of a tick event.
type Tick struct {
	N int `json:"n"`
}

func whoami(_ context.Context, call *api.OrgCall, _ api.None) (Whoami, error) {
	id, slug := call.Unit.Organization().String(), call.Unit.Slug()
	call.SetETag(api.ETagOf(call.Principal.ID.String(), id, slug))
	return Whoami{Principal: call.Principal.ID.String(), Organization: Organization{ID: id, Slug: slug}}, nil
}

// echoer answers echo with the module's settings.
type echoer struct{ settings *module.Settings }

// echo refuses a message longer than the Organization's max_message; it keeps the echo (its length and time, not its message)
// and records it, in the call's unit, so the two commit together.
func (e echoer) echo(ctx context.Context, call *api.OrgCall, in EchoRequest) (Echo, error) {
	u := call.Unit
	most, err := e.settings.Int(ctx, u, SettingMaxMessage)
	if err != nil {
		return Echo{}, err
	}
	var length int32 // in characters
	for range in.Message {
		length++
	}
	if int64(length) > most {
		return Echo{}, api.NewError("unprocessable", fmt.Sprintf("The message has %d characters; this Organization takes at most %d.", length, most))
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Echo{}, err
	}
	if err = pingdb.New(u.Tx()).AddEcho(ctx, pingdb.AddEchoParams{OrgID: u.Organization(), ID: id, MessageLength: length}); err != nil {
		return Echo{}, err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindEchoed, Target: entry.Ref{Kind: TargetEcho, ID: id}, Facts: map[string]any{"length": int64(length)}}); err != nil {
		return Echo{}, err
	}
	return Echo{ID: id.String(), Message: in.Message, Organization: u.Slug(), Principal: call.Principal.ID.String()}, nil
}

// participant is the module's part in the deletion of an Organization: it never refuses, and erases the echoes a batch at a time.
type participant struct{}

func (participant) Refuse(context.Context, *work.Unit) error { return nil }

func (participant) Erase(ctx context.Context, e *work.Erasure) (done bool, err error) {
	err = e.Do(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		n, eraseErr := pingdb.New(tx).EraseEchoes(ctx, pingdb.EraseEchoesParams{OrgID: e.Organization(), Batch: eraseBatch})
		if eraseErr != nil {
			return eraseErr
		}
		m, eraseErr := pingdb.New(tx).EraseStationEchoes(ctx, pingdb.EraseStationEchoesParams{OrgID: e.Organization(), Batch: eraseBatch})
		done = n < eraseBatch && m < eraseBatch
		return eraseErr
	})
	return done, err
}
