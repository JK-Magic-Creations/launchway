package main

import (
	"strings"
	"testing"

	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// An installation whose Git is served under a path prefix gives a Station a source address with that prefix, and the address serves: the
// repository is read at the prefix, in the form the module writes (CloneBase/organization/repository), with a token of the Organization,
// and the token of another Organization is refused there.
func TestTheSourceAddressWithAPrefixServesTheRepository(t *testing.T) {
	w := newGitTokenWorldWith(t, "https://example.com/git", "-git-address-prefix", "/git")
	w.repository(t, "shop", gitmodule.Private)
	local, _ := w.local(t)
	w.must(t, local, w.owner.Text, "push", "-q", w.url("acme", "shop"), "main")
	want := strings.TrimPrefix(w.must(t, local, "", "rev-parse", "HEAD"), "")

	prefixed := "http://" + w.addr + "/git/acme/shop.git"
	if got := w.must(t, local, w.owner.Text, "ls-remote", prefixed, "refs/heads/main"); !strings.HasPrefix(got, want) {
		t.Fatalf("the repository at the prefixed address: %q, want %q", got, want)
	}
	if out, err := w.git(t, local, w.stranger.Text, "ls-remote", prefixed); err == nil {
		t.Fatalf("a token of another Organization read the repository at the prefixed address: %s", out)
	}
}
