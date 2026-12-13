package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

func TestThePauseWaitsOnePeriodOfItsPacerAndEndsWithItsContext(t *testing.T) {
	p := wait.NewFakePacer()
	pause := everyPause(p)
	done := make(chan error, 1)
	go func() { done <- pause(t.Context(), time.Minute) }()
	for p.Beats() == 0 {
		select {
		case err := <-done:
			t.Fatalf("the pause ended before its time: %v", err)
		default:
		}
	}
	p.Advance(time.Minute)
	if err := <-done; err != nil {
		t.Errorf("a full wait returned %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	go func() { done <- pause(ctx, time.Minute) }()
	for p.Beats() == 0 {
		select {
		case err := <-done:
			t.Fatalf("the pause ended before its time: %v", err)
		default:
		}
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("a wait cut short returned %v, want the context's error", err)
	}
}
