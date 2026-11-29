package store

import "testing"

// LowerPathBaseCeilings lets a test of the path bases reach the ceilings without seeding thousands of rows.
func LowerPathBaseCeilings(t *testing.T, read, sweep int) {
	t.Helper()
	r, s := pathBasesReadCeiling, pathBasesSweepCeiling
	pathBasesReadCeiling, pathBasesSweepCeiling = read, sweep
	t.Cleanup(func() { pathBasesReadCeiling, pathBasesSweepCeiling = r, s })
}
