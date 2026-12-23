package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

// The guard is on unless the operator says off, whatever the machine answers: where a holder cannot run the Station does not start, a
// runtime that does not answer yet leaves it on, and a Station with a cloud identity refuses off.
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
		"auto, no holder can run":         {mode: "auto", trial: cannot, fail: true},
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
			// Only where off is taken does the refusal name it.
			if errors.Is(err, container.ErrCannotGuard) && strings.Contains(err.Error(), "--block-metadata off") == c.identity {
				t.Errorf("the refusal: %v", err)
			}
		})
	}
}
