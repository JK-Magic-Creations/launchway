package flight

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// writeAll makes each of the four writes of an item's objects once, and returns the first error.
func writeAll(obj Objects) error {
	ctx, item := context.Background(), uuid.New()
	if _, err := obj.AppendObject(ctx, item, logName, 7, 0, []byte("a")); err != nil {
		return err
	}
	if _, _, err := obj.StartObject(ctx, item, "output-1", 7, 1); err != nil {
		return err
	}
	if err := obj.UploadObjectPart(ctx, item, "output-1", 7, 1, []byte("a")); err != nil {
		return err
	}
	_, err := obj.CommitObject(ctx, item, "output-1", 7, 1, "ca978112ca1bbdcafac1231b39a47d8ed4f5bc1b7c1b6c6b0b5d5b8f1f0e0c1a")
	return err
}

// A write of an object that the server refuses with a conflict is made once more after one renewal of the lease that worked: the server
// refuses the objects of an item whose lease passed, and the item is still this Station's.
func TestAWriteRefusedForALeaseThatPassedIsMadeAgainAfterARenewal(t *testing.T) {
	objs := newFakeObjects()
	isPassed := true
	objs.failFor = func(sent) error {
		if isPassed {
			return &client.Error{Status: http.StatusConflict}
		}
		return nil
	}
	renewals := 0
	obj := heldBy(objs, agent.Work{Renew: func(context.Context, uuid.UUID, int64) error {
		renewals++
		isPassed = false
		return nil
	}})
	if err := writeAll(obj); err != nil {
		t.Fatalf("the writes after a renewal that worked: %v", err)
	}
	if renewals != 1 || len(objs.calls) != 5 {
		t.Fatalf("%d renewals and %d calls, want one renewal and the first write made twice", renewals, len(objs.calls))
	}
}

// A conflict stays a refusal for good when the server refuses the renewal too, or refuses the write again after it; a renewal the server
// did not answer is trouble, which is waited for; and any other answer is passed on with no renewal asked.
func TestAConflictOnAWriteIsFinalOnlyWhenTheLeaseIsGoneToo(t *testing.T) {
	conflict := &client.Error{Status: http.StatusConflict}
	for name, c := range map[string]struct {
		answer, renewed   error
		isFinal           bool
		renewals, appends int
	}{
		"the renewal is refused":      {conflict, &client.Error{Status: http.StatusConflict}, true, 1, 1},
		"the item is not there":       {conflict, &client.Error{Status: http.StatusNotFound}, true, 1, 1},
		"refused again after renewal": {conflict, nil, true, 1, 2},
		"the renewal is not answered": {conflict, &client.Unreached{Status: http.StatusBadGateway}, false, 1, 1},
		"another answer":              {&client.Error{Status: http.StatusServiceUnavailable}, nil, false, 0, 1},
	} {
		t.Run(name, func(t *testing.T) {
			objs := newFakeObjects()
			objs.failFor = func(sent) error { return c.answer }
			renewals := 0
			obj := heldBy(objs, agent.Work{Renew: func(context.Context, uuid.UUID, int64) error {
				renewals++
				return c.renewed
			}})
			_, err := obj.AppendObject(context.Background(), uuid.New(), logName, 7, 0, []byte("a"))
			if err == nil || errors.Is(err, client.ErrConflict) != c.isFinal || client.MayTryAgain(err) == c.isFinal {
				t.Fatalf("the write: %v; a conflict %v, may be tried again %v", err, errors.Is(err, client.ErrConflict), client.MayTryAgain(err))
			}
			if renewals != c.renewals || len(objs.calls) != c.appends {
				t.Fatalf("%d renewals and %d writes, want %d and %d", renewals, len(objs.calls), c.renewals, c.appends)
			}
		})
	}
}

// With no way to renew, the Objects are the client's own.
func TestWithNoRenewalTheWritesGoStraight(t *testing.T) {
	objs := newFakeObjects()
	if got := heldBy(objs, agent.Work{}); got != Objects(objs) {
		t.Fatalf("got %T", got)
	}
	if got := heldBy(nil, agent.Work{Renew: func(context.Context, uuid.UUID, int64) error { return nil }}); got != nil {
		t.Fatalf("got %T for no Objects", got)
	}
}
