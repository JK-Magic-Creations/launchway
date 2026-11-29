package hosting

import "testing"

func TestSSHCloneAddressIsBuiltFromTheParts(t *testing.T) {
	for _, c := range []struct{ prefix, user, want string }{
		{"git@git.example.com:", "git+acme", "git+acme@git.example.com:ops/web.git"},
		{"ssh://git@git.example.com:2222/", "git+acme", "ssh://git+acme@git.example.com:2222/ops/web.git"},
		{"git.example.com:", "git+acme", ""},
		{"ssh://git.example.com:2222/", "git+acme", ""},
		{"", "git+acme", ""},
		{"git@git.example.com:", "", ""},
	} {
		if got := sshCloneAddress(c.prefix, c.user, "ops/web"); got != c.want {
			t.Errorf("%q: %q, want %q", c.prefix, got, c.want)
		}
	}
}
