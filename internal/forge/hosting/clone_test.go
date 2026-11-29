package hosting

import (
	"testing"

	"github.com/jk-magic-creations/launchway/internal/forge"
)

func TestSSHCloneAddressIsBuiltFromTheParts(t *testing.T) {
	for _, c := range []struct{ prefix, user, want string }{
		{"ssh://git@git.example.com/", "git+acme", "ssh://git+acme@git.example.com/ops/web.git"},
		{"ssh://git@git.example.com:2222/", "git+acme", "ssh://git+acme@git.example.com:2222/ops/web.git"},
		{"ssh://git.example.com:2222/", "git+acme", ""},
		{"git@git.example.com:", "git+acme", ""}, // the short form is not a prefix anything makes any more
		{"", "git+acme", ""},
		{"ssh://git@git.example.com/", "", ""},
	} {
		got := sshCloneAddress(c.prefix, c.user, "ops/web")
		if got != c.want {
			t.Errorf("%q: %q, want %q", c.prefix, got, c.want)
		}
		if got != "" { // what an Organization is shown is always an address the store accepts
			if err := (forge.CloneAddresses{SSH: got}).Validate(); err != nil {
				t.Errorf("%q: %v", got, err)
			}
		}
	}
}
