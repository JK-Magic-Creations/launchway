package main

import (
	"net/http"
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
	want := w.must(t, local, "", "rev-parse", "HEAD")

	prefixed := "http://" + w.addr + "/git/acme/shop.git"
	if got := w.must(t, local, w.owner.Text, "ls-remote", prefixed, "refs/heads/main"); !strings.HasPrefix(got, want) {
		t.Fatalf("the repository at the prefixed address: %q, want %q", got, want)
	}
	// The token of another Organization is answered as the repository not being there, at the prefix as at the bare address: 404 and no more.
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, prefixed+"/info/refs?service=git-upload-pack", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+w.stranger.Text)
	res, err := w.client.Do(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if cerr := res.Body.Close(); cerr != nil {
		t.Fatal(cerr)
	}
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("the token of another Organization at the prefixed address: %d, want 404", res.StatusCode)
	}
}
