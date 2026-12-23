package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

// auto is on, whatever the machine answers. It goes off only when a holder cannot run and there is no cloud identity to lose; a runtime
// that does not answer yet leaves it on; and a Station with an identity refuses off.
func TestWhenTheGuardIsOn(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	cannot := fmt.Errorf("%w: no packet filter", container.ErrCannotGuard)
	for name, c := range map[string]struct {
		mode     string
		identity bool
		trial    error
		on, fail bool
	}{
		"auto":                            {mode: "auto", on: true},
		"auto, the runtime is not up":     {mode: "auto", trial: errors.New("connection refused"), on: true},
		"auto, no holder can run":         {mode: "auto", trial: cannot},
		"auto, no holder can run, a role": {mode: "auto", identity: true, trial: cannot, fail: true},
		"on, no holder can run":           {mode: "on", trial: cannot, fail: true},
		"off":                             {mode: "off"},
		"off, a role":                     {mode: "off", identity: true, fail: true},
	} {
		t.Run(name, func(t *testing.T) {
			program, err := guardProgram(t.Context(), c.mode, c.identity, func(context.Context, string) error { return c.trial }, log)
			if (program != "") != c.on || (err != nil) != c.fail {
				t.Errorf("program %q, error %v", program, err)
			}
		})
	}
}
