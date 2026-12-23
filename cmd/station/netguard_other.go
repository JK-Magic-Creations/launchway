//go:build !linux

package main

import "io"

// netguard runs in a Linux container only.
func netguard(_, stderr io.Writer) int {
	return say(stderr, exitFailed, "launchway-guard: needs Linux\n")
}
