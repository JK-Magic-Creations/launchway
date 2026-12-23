package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

// errGuardOff is the refusal to switch the guard off on a Station that has a cloud identity of its own.
var errGuardOff = errors.New("this Station is set to use a cloud identity, so its steps must be kept from the metadata service: --block-metadata cannot be off")

// guardProgram decides whether the steps of a container Station are kept from the cloud metadata service, and gives the program that
// does so, or "" for none. mode is --block-metadata; identity says the Station itself is set to use a cloud identity. auto is on. Only
// the operator switches it off: when try shows that no holder can run here the Station does not start, as it cannot tell that the machine
// has no role to lose. A runtime that does not answer is not that, so the guard stays on and steps wait or fail rather than run unguarded.
func guardProgram(ctx context.Context, mode string, identity bool, try func(context.Context, string) error, log *slog.Logger) (string, error) {
	if mode == "off" {
		if identity {
			return "", errGuardOff
		}
		log.Warn("steps can reach this machine's cloud metadata service, if it has one, and with it the machine's cloud identity: --block-metadata is off")
		log.Warn("only the container runtime's firewall keeps steps from each other: with Podman and no nftables firewall, run one step at a time (--max-items 1)")
		return "", nil
	}
	program, err := os.Executable()
	if err != nil {
		return "", err
	}
	switch err := try(ctx, program); {
	case err == nil:
		log.Info("steps are kept from the cloud metadata service")
	case errors.Is(err, container.ErrNetwork):
		// The trial needs a network as a step does. The Station still starts, as networks an earlier run left are removed only after it.
		log.Warn("a step's network could not be made: steps fail until it can be", "error", err)
	case !errors.Is(err, container.ErrCannotGuard):
		log.Warn("the guard of the metadata service could not be tried yet: steps run only once it can be had", "error", err)
	case identity:
		return "", fmt.Errorf("steps cannot be kept from the cloud metadata service here: %w", err)
	default:
		return "", fmt.Errorf("steps cannot be kept from the cloud metadata service here: %w. To run them without the guard, start with --block-metadata off, but only where no step can take a role of this machine from that service", err)
	}
	return program, nil
}
