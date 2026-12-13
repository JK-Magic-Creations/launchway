package ping

import (
	"context"
	_ "embed"
	"errors"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
)

//go:embed contract.yaml
var contractYAML []byte

// Module is the ping module: hand it to the server's set of modules (module.Load).
type Module struct{}

// Manifest says what the module brings: its part of the contract, and nothing else.
func (Module) Manifest() module.Manifest {
	return module.Manifest{
		Name:     "ping",
		Explain:  "Answers the simplest calls, so a client can check it reaches the server, who it is and which Organization it is in.",
		Contract: contractYAML,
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
	Message      string `json:"message"`
	Organization string `json:"organization"`
	Principal    string `json:"principal"`
}

// Start binds the handlers to the operations of the contract.
func (Module) Start(_ context.Context, kit *module.Kit) error {
	r := kit.API()
	return errors.Join(
		api.Handle(r, "ping", func(context.Context, *api.Call, api.None) (Pong, error) { return Pong{Message: "pong"}, nil }),
		api.HandleOrg(r, "whoami", whoami),
		api.HandleOrg(r, "echo", echo),
		api.HandleOrgStream(r, "watch", watch),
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

func echo(_ context.Context, call *api.OrgCall, in EchoRequest) (Echo, error) {
	return Echo{Message: in.Message, Organization: call.Unit.Slug(), Principal: call.Principal.ID.String()}, nil
}
