package api_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// fnModule is a module made of the things fragment and whatever binding a test gives it.
type fnModule struct {
	frag contract.Fragment
	bind func(r *api.Registry) error
}

func (fnModule) Name() string                  { return "fn" }
func (m fnModule) Contract() contract.Fragment { return m.frag }
func (m fnModule) Register(r *api.Registry) error {
	return m.bind(r)
}

func baseConfig(mods ...api.Module) api.Config {
	return api.Config{
		Modules: mods, Clock: clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		CursorKeys: [][]byte{bytes.Repeat([]byte("k"), 32)}, Organizations: nil, Recorder: recordtest.Memory(),
	}
}

func orgFn[In, Out any](out Out) func(context.Context, *api.OrgCall, In) (Out, error) {
	return func(context.Context, *api.OrgCall, In) (Out, error) { return out, nil }
}

func TestTheServerDoesNotStartWhenTheContractAndTheHandlersDisagree(t *testing.T) {
	frag := (&things{}).Contract()
	type narrow struct {
		Other string `json:"other"`
	}
	cases := []struct {
		name string
		bind func(r *api.Registry) error
		want api.MismatchKind
		op   string
	}{
		{"an operation with no handler", func(*api.Registry) error { return nil }, api.MismatchNoHandler, "listThings"},
		{"a handler with no operation", func(r *api.Registry) error { return api.HandleOrg(r, "nothing", orgFn[api.None](api.None{})) }, api.MismatchNoOperation, "nothing"},
		{"a handler bound in the wrong class", func(r *api.Registry) error {
			return api.Handle(r, "listThings", func(context.Context, *api.Call, api.None) (api.None, error) { return api.None{}, nil })
		}, api.MismatchScope, "listThings"},
		{"a request type that cannot read the example", func(r *api.Registry) error {
			return api.HandleOrg(r, "createThing", orgFn[narrow](thing{}))
		}, api.MismatchRequestExample, "createThing"},
		{"a response type that cannot write the example", func(r *api.Registry) error {
			return api.HandleOrg(r, "createThing", orgFn[newThing](narrow{}))
		}, api.MismatchResponseExample, "createThing"},
		{"a stream handled as a request", func(r *api.Registry) error {
			return api.HandleOrg(r, "watchThings", orgFn[api.None](api.None{}))
		}, api.MismatchStream, "watchThings"},
		{"a request handled as a stream", func(r *api.Registry) error {
			return api.HandleOrgStream(r, "createThing", func(context.Context, *api.StreamCall, *api.Stream) error { return nil })
		}, api.MismatchStream, "createThing"},
		{"an operation bound under another module's name", func(r *api.Registry) error {
			return api.HandleOrg(api.RegistryFor(r, "other"), "createThing", orgFn[newThing](thing{}))
		}, api.MismatchOwner, "createThing"},
	}
	for _, c := range cases {
		cfg := baseConfig(fnModule{frag: frag, bind: c.bind})
		cfg.Organizations = (&world{}).orgsOrNil()
		_, err := api.NewServer(t.Context(), cfg)
		var mm *api.MismatchError
		if !errors.Is(err, api.ErrRegistry) || !errors.As(err, &mm) {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		found := false
		for _, m := range mm.Items {
			found = found || m.Kind == c.want && m.Operation == c.op
		}
		if !found {
			t.Errorf("%s: no mismatch of kind %s for %s among %d", c.name, c.want, c.op, len(mm.Items))
		}
	}
}

func TestAHandlerCannotBeBoundTwiceOrWithoutAnId(t *testing.T) {
	r := api.NewRegistry()
	if err := api.HandleOrg(r, "x", orgFn[api.None](api.None{})); err != nil {
		t.Fatal(err)
	}
	if err := api.HandleOrg(r, "x", orgFn[api.None](api.None{})); !errors.Is(err, api.ErrRegistry) {
		t.Errorf("a second handler: %v", err)
	}
	if err := api.HandleOrg(r, "", orgFn[api.None](api.None{})); !errors.Is(err, api.ErrRegistry) {
		t.Errorf("no id: %v", err)
	}
}

func TestTheConfigIsRefusedWhenItLacksWhatTheServerCannotWorkWithout(t *testing.T) {
	noop := func(*api.Registry) error { return nil }
	noLogger, noKey, shortKey, noRecorder := baseConfig(), baseConfig(), baseConfig(), baseConfig()
	noLogger.Logger = nil
	noRecorder.Recorder = nil
	keysNoCrypt := baseConfig(&things{})
	keysNoCrypt.Organizations = (&world{}).orgsOrNil()
	noKey.CursorKeys = nil
	shortKey.CursorKeys = [][]byte{[]byte("short")}
	taken := fnModule{frag: contract.Fragment{Name: "taken", Data: []byte("paths:\n  /v1/health: {}\n")}, bind: noop}
	unlinted := fnModule{frag: contract.Fragment{Name: "bad", Data: []byte("paths:\n  /v1/bad:\n    get:\n      operationId: bad\n")}, bind: noop}
	cases := map[string]api.Config{
		"no logger":   noLogger,
		"no recorder": noRecorder,
		"idempotency keys and nothing to seal their answers": keysNoCrypt,
		"no cursor key":                            noKey,
		"a short cursor key":                       shortKey,
		"Organization routes and no Organizations": baseConfig(&things{}),
		"a path that is taken":                     baseConfig(taken),
		"a contract that does not lint":            baseConfig(unlinted),
	}
	for name, cfg := range cases {
		if _, err := api.NewServer(t.Context(), cfg); !errors.Is(err, api.ErrConfig) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
