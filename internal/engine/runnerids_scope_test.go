package engine

import "testing"

// An enrolled runner's Info carries the Organization its identity was found in, not one the runner said.
func TestIdentityInfoCarriesTheIdentitysOrganization(t *testing.T) {
	id := &RunnerIdentity{ID: "r", Name: "n", Kind: PoolBuild, Scope: testScope}
	if got := id.Info(RunnerInfo{}); got.Scope != testScope {
		t.Fatalf("Info scope = %v, want %v", got.Scope, testScope)
	}
}
