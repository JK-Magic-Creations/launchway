package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// countingPlatform counts the work it is asked to run, and runs none.
type countingPlatform struct{ asked *int }

func (c countingPlatform) Work(context.Context, string, *PlatformCaller, func(context.Context, tenancy.Tx) error) error {
	*c.asked++
	return nil
}

// The transaction outside every Organization is handed only to a caller the server authenticated, whatever the contract says of
// the route: a call with no principal gets none.
func TestOnlyAnAuthenticatedCallerIsGivenTheInstallation(t *testing.T) {
	asked := 0
	s := &Server{cfg: Config{Platform: countingPlatform{asked: &asked}, Clock: clock.NewFake(time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC))}}
	rt := &route{op: contract.Operation{ID: "pingWidgets", Method: "POST", Scope: "global"}, globalKind: "api.ping_widgets"}
	noop := func(context.Context, tenancy.Tx) error { return nil }
	for _, c := range []struct {
		name string
		who  Principal
		want int
	}{
		{"no principal", Principal{}, 0},
		{"an authenticated operator", Principal{ID: uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a73"), Kind: entry.ActorOperator, Via: entry.ViaToken, Operator: true}, 1},
	} {
		asked = 0
		p := &pipe{s: s, rq: &reqState{id: "req-00000001", route: rt}, rt: rt, principal: c.who, values: map[string]string{}}
		err := p.newCall().Platform(t.Context(), noop)
		if asked != c.want || (c.want == 0) != errors.Is(err, ErrNoPlatform) {
			t.Errorf("%s: the platform was asked %d times, %v", c.name, asked, err)
		}
	}
}
