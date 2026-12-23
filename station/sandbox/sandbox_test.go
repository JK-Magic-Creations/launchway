package sandbox_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/station/sandbox"
)

func TestOnlyAMapThatNeverReachesTheMachinesRootAllowsInstalls(t *testing.T) {
	for name, c := range map[string]struct {
		text string
		ok   bool
	}{
		"rootless podman":                  {"         0       1000          1\n         1     524288      65536\n", true},
		"a pod's user namespace":           {"0 1441792 65536\n", true},
		"the machine's own":                {"0 0 4294967295\n", false},
		"a later line reaches root":        {"0 100000 1000\n1000 0 1\n", false},
		"empty":                            {"", false},
		"not numbers":                      {"0 x 1\n", false},
		"a line short":                     {"0 1000\n", false},
		"a second line that is no mapping": {"0 1000 1\nnonsense\n", false},
	} {
		err := sandbox.CheckUIDMap(c.text)
		if (err == nil) != c.ok || err != nil && !errors.Is(err, sandbox.ErrRootReachable) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestNoCapabilityOfAStepReachesTheNetworkOrTheMachine(t *testing.T) {
	for _, never := range []string{"NET_ADMIN", "NET_RAW", "SYS_ADMIN", "SYS_PTRACE", "SYS_MODULE", "MKNOD", "SYS_CHROOT", "SETPCAP"} {
		if slices.Contains(sandbox.Capabilities(), never) {
			t.Errorf("a step is given %s", never)
		}
	}
}
