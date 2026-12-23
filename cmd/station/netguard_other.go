//go:build !linux

package main

import (
	"io"

	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

// netguard runs in a Linux container only.
func netguard(_, stderr io.Writer) int {
	return say(stderr, exitFailed, container.GuardVoice+"needs Linux\n")
}
