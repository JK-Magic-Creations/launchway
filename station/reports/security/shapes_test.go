package security

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/credshape"
)

// What a report shows is masked by patterns of its own. Whatever the rest of the product takes for a credential, they hide.
func TestMaskHidesEveryCredentialShape(t *testing.T) {
	for _, s := range credshape.Shapes() {
		got := Mask("found " + s.Sample + " here")
		if strings.Contains(got, s.Sample) || credshape.Looks(strings.ReplaceAll(got, Masked, "$")) {
			t.Errorf("%s is shown: %q", s.Kind, got)
		}
	}
}
