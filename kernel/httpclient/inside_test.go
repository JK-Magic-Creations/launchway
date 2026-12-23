package httpclient_test

import (
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

// An address that hands out a cloud's identity is never in-house, whichever range it lies in: nothing may be chosen to be sent to it.
func TestNoMetadataAddressIsInside(t *testing.T) {
	for _, addr := range httpclient.MetadataAddresses() {
		if httpclient.Inside(addr) {
			t.Errorf("Inside(%s) is true", addr)
		}
	}
}
