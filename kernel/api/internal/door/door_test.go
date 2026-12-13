package door_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/internal/door"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

func caller(request string) door.Caller {
	return door.Caller{
		Actor: entry.Actor{Kind: entry.ActorPerson, Ref: uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60"), Via: entry.ViaToken},
		Call:  entry.Call{Operation: "makeThing", Method: "POST", Request: request},
	}
}

// The door ends a call that can change something with one entry when it changed something and none when it did not, in its
// transaction: not for a read, not for work no request asked for, and not when the work fails (the whole transaction is gone). The
// entry names the caller and the call the door put in the context.
func TestOrgEndsTheCallInItsTransactionAndOnlyThen(t *testing.T) {
	cell := wall.NewCell(t)
	scope := wall.NewOrganization(t, cell, "acme")
	boom := errors.New("the work failed")
	cases := []struct {
		name       string
		readOnly   bool
		withCaller bool
		changed    bool
		err        error
		want       int
	}{
		{"a change", false, true, true, nil, 1},
		{"a read", true, true, true, nil, 0},
		{"work that changed nothing", false, true, false, nil, 0},
		{"work of the server's own", false, false, true, nil, 0},
		{"work that failed", false, true, true, boom, 0},
	}
	for i, c := range cases {
		rec := entry.Memory()
		request := uuid.NewSHA1(uuid.NameSpaceURL, []byte{byte(i)}).String()
		var who *door.Caller
		if c.withCaller {
			cl := caller(request)
			who = &cl
		}
		var seen entry.Actor
		err := door.Org(t.Context(), scope, c.readOnly, rec, who, func(ctx context.Context, _ tenancy.Tx) (bool, error) {
			seen, _ = entry.ActorFrom(ctx)
			return c.changed, c.err
		})
		if !errors.Is(err, c.err) {
			t.Errorf("%s: %v", c.name, err)
		}
		got := rec.Entries()
		if len(got) != c.want {
			t.Errorf("%s left %d entries, want %d", c.name, len(got), c.want)
			continue
		}
		if c.withCaller && seen != caller(request).Actor {
			t.Errorf("%s: the work ran as %+v", c.name, seen)
		}
		if c.want == 1 && (got[0].Kind != entry.CallKind || got[0].Request != request || got[0].Operation != "makeThing" || got[0].Actor != caller(request).Actor || got[0].OrgID != scope.Organization().ID()) {
			t.Errorf("%s: the entry is %+v", c.name, got[0])
		}
	}
}

// A refused entry fails the work: the change and its entry stand or fall together.
func TestOrgFailsTheWorkWhenTheEntryIsRefused(t *testing.T) {
	cell := wall.NewCell(t)
	scope := wall.NewOrganization(t, cell, "acme")
	rec := entry.Memory()
	full := errors.New("the ledger refuses")
	rec.FailWith(full)
	cl := caller("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a61")
	err := door.Org(t.Context(), scope, false, rec, &cl, func(context.Context, tenancy.Tx) (bool, error) { return true, nil })
	if !errors.Is(err, full) {
		t.Errorf("the work went on without its entry: %v", err)
	}
	if err = door.Org(t.Context(), scope, false, nil, &cl, func(context.Context, tenancy.Tx) (bool, error) { return true, nil }); !errors.Is(err, door.ErrNoRecorder) {
		t.Errorf("a change with no recorder: %v", err)
	}
}

// Record writes one entry in a transaction of its own, in the caller's name.
func TestRecordWritesOneEntryInTheCallersName(t *testing.T) {
	cell := wall.NewCell(t)
	scope := wall.NewOrganization(t, cell, "acme")
	rec := entry.Memory()
	if err := rec.Registry().Declare("api", entry.Spec{Kind: "api.denied", Explain: "A caller was refused."}); err != nil {
		t.Fatal(err)
	}
	cl := caller("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a62")
	org := scope.Organization().ID()
	if err := door.Record(t.Context(), scope, rec, cl, entry.Entry{Kind: "api.denied", Target: entry.TargetOfCall(org), Outcome: entry.Denied}); err != nil {
		t.Fatal(err)
	}
	got := rec.Entries()
	if len(got) != 1 || got[0].Outcome != entry.Denied || got[0].Actor != cl.Actor || got[0].Request != cl.Call.Request || got[0].OrgID != org {
		t.Errorf("the entries: %+v", got)
	}
}
