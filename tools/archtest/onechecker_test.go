package archtest

import "github.com/jk-magic-creations/launchway-kernel/internal/testlib/onechecker"

// The tests here load packages with their types: one is checked at a time (see package onechecker).
func init() { onechecker.Restore() }
