package registry_test

import (
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry"
)

func TestTheManifestIsAccepted(t *testing.T) {
	if _, err := module.Load(registry.Module{}); err != nil {
		t.Fatal(err)
	}
}
