package fixture_test

import (
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

func TestTheFixtureIsAValidMigrationSource(t *testing.T) {
	ms, err := data.Load(fixture.Source())
	if err != nil || len(ms) == 0 || ms[0].Source != "fixture" {
		t.Fatalf("got %v, %v", ms, err)
	}
}
