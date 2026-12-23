package git

import (
	"testing"
)

// The ranges a request of the server is refused to are refused to a mirror too, when its address is checked before it is stored: a
// zone or another way of writing an address does not pass it.
func TestAMirrorIsRefusedEveryRangeThatIsNotPublic(t *testing.T) {
	for _, address := range []string{"192.88.99.1", "[2001::1]", "[fec0::1]", "[fec0::1%25lo]", "[64:ff9b::a9fe:a9fe%25lo]", "[::ffff:0:a9fe:a9fe]", "[3fff::1]", "[2001:2::1]", "[5f00::1]"} {
		for _, internal := range []bool{false, true} {
			if err := validMirrorURL("https://"+address+"/acme/app.git", internal); err == nil {
				t.Errorf("%s is taken for an address a mirror may push to (internal %v)", address, internal)
			}
		}
	}
	for _, host := range []string{"fec0::1%lo", "64:ff9b::a9fe:a9fe%lo"} {
		if validTargetHost(host, false) == nil {
			t.Errorf("%s is taken for a public host", host)
		}
	}
}
