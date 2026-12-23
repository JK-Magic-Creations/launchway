package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"

	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

// metadataAddresses are where a cloud gives the machine's or the pod's identity, or its settings, to whoever asks from there: instance
// metadata (AWS, and the address Azure and Google use too, and Google's IPv6 one), EKS Pod Identity, ECS task credentials, Alibaba
// Cloud, Azure's platform address, and the IPv6 addresses of the AWS two. Only these: their neighbours hold the cloud's resolver and
// time service.
func metadataAddresses() []netip.Addr {
	out := []netip.Addr{}
	for _, a := range []string{"169.254.169.254", "169.254.170.23", "169.254.170.2", "100.100.100.200", "168.63.129.16", "fd00:ec2::254", "fd00:ec2::23", "fd20:ce::254"} {
		out = append(out, netip.MustParseAddr(a))
	}
	return out
}

// servesNames says the address is also the cloud's resolver (Azure's), where only what is not a question for a name is dropped.
func servesNames(a netip.Addr) bool { return a == netip.MustParseAddr("168.63.129.16") }

// errGuardOff is the refusal to switch the guard off on a Station that has a cloud identity of its own.
var errGuardOff = errors.New("this Station is set to use a cloud identity, so its steps must be kept from the metadata service: --block-metadata cannot be off")

// guardProgram decides whether the steps of a container Station are kept from the cloud metadata service, and gives the program that
// does so, or "" for none. mode is --block-metadata; identity says the Station itself is set to use a cloud identity. auto is on. It
// goes off only when try shows that no holder can run here and there is no identity; a runtime that does not answer is not that, so
// it stays on and steps wait or fail rather than run unguarded.
func guardProgram(ctx context.Context, mode string, identity bool, try func(context.Context, string) error, log *slog.Logger) (string, error) {
	if mode == "off" {
		if identity {
			return "", errGuardOff
		}
		log.Warn("steps can reach this machine's cloud metadata service, if it has one, and with it the machine's cloud identity: --block-metadata is off")
		return "", nil
	}
	program, err := os.Executable()
	if err != nil {
		return "", err
	}
	switch err := try(ctx, program); {
	case err == nil:
		log.Info("steps are kept from the cloud metadata service")
	case !errors.Is(err, container.ErrCannotGuard):
		log.Warn("the guard of the metadata service could not be tried yet: steps run only once it can be had", "error", err)
	case mode == "on" || identity:
		return "", fmt.Errorf("steps cannot be kept from the cloud metadata service here: %w", err)
	default:
		log.Warn("STEPS ARE NOT KEPT FROM THE CLOUD METADATA SERVICE: the guard cannot run on this runtime, and this Station has no cloud identity of its own. On a cloud machine a step can take the machine's role", "error", err)
		return "", nil
	}
	return program, nil
}
