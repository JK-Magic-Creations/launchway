//go:build !linux

package proc_test

import (
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
)

func TestStreamRefusesWhereTheLifetimeGuaranteeIsUnavailable(t *testing.T) {
	c := validStreamCommand(t)
	if _, err := proc.Stream(t.Context(), c); !errors.Is(err, proc.ErrNoGroup) {
		t.Fatalf("got %v, want ErrNoGroup", err)
	}
}
