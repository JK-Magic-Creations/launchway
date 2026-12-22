package mirror

import (
	"net/netip"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

// The ranges a request of the server is refused to are refused to a mirror too.
func TestAMirrorIsRefusedEveryRangeThatIsNotPublic(t *testing.T) {
	for _, address := range []string{"192.88.99.1", "2001::1", "fec0::1"} {
		if !httpclient.Blocked(netip.MustParseAddr(address)) {
			t.Errorf("%s is taken for a public address", address)
		}
	}
}
