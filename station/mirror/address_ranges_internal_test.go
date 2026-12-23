package mirror

import (
	"net/netip"
	"strings"
	"testing"
)

// The ranges a request of the server is refused to are refused to a mirror's push too, by the Station that makes it, whether the
// address is written in the mirror's URL or is what a name resolved to.
func TestAMirrorIsRefusedEveryRangeThatIsNotPublic(t *testing.T) {
	h := &Handler{}
	for _, address := range []string{"192.88.99.1", "2001::1", "fec0::1", "fec0::1%lo", "64:ff9b::a9fe:a9fe%lo", "::ffff:0:a9fe:a9fe", "3fff::1", "2001:2::1", "5f00::1"} {
		if !refusedAddress(netip.MustParseAddr(address), true) {
			t.Errorf("%s is taken for an address a mirror may push to", address)
		}
		host := address
		if strings.Contains(host, ":") {
			host = "[" + strings.Replace(host, "%", "%25", 1) + "]"
		}
		if _, err := h.checkedPins(t.Context(), "https://"+host+"/acme/app.git", false); err == nil {
			t.Errorf("a push to %s is let through", host)
		}
	}
}
