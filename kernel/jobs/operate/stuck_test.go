package operate

import (
	"context"
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

var errDiskGone = errors.New("the disk is gone")

// refusingEraser is a participant that fails at erasing until it is let through.
type refusingEraser struct{ broken *bool }

func (refusingEraser) Name() string                                { return "refusing" }
func (refusingEraser) Refuse(context.Context, tenancy.Scope) error { return nil }
func (r refusingEraser) Erase(context.Context, *tenancy.Erasure) (bool, error) {
	if *r.broken {
		return false, errDiskGone
	}
	return true, nil
}

// A deletion that cannot go on says which Organization is stuck and why, holds back no other, and goes on at a later run.
func TestADeletionThatFailsSaysSoAndGoesOnLater(t *testing.T) {
	broken := true
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: []tenancy.Participant{crypttest.New(t).Participant(), refusingEraser{&broken}}})
	o, err := cell.Create(t.Context(), admin.CreateParams{Slug: "stuck"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = cell.BeginDeletion(t.Context(), o.ID()); err != nil {
		t.Fatal(err)
	}
	err = sweepDeleting(t.Context(), cell)
	var stuck *stuckDeletion
	if !errors.As(err, &stuck) || stuck.org != o.ID() || !errors.Is(err, errDiskGone) {
		t.Fatalf("the run: %v", err)
	}
	broken = false
	if err = sweepDeleting(t.Context(), cell); err != nil {
		t.Fatal(err)
	}
	if res, rerr := cell.Sweep(t.Context(), o.ID(), admin.SweepOptions{}); rerr != nil || !res.Done {
		t.Errorf("after the run that could go on: %+v, %v", res, rerr)
	}
}
