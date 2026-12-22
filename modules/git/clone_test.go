package git_test

import (
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/modules/git"
)

func TestASSHAddressIsAHostWithItsPortAndNothingElse(t *testing.T) {
	for _, good := range []string{"git.example.com", "git.example.com:22", "ssh.example.com:2222", "[2001:db8::1]", "[2001:db8::1]:2222", "localhost"} {
		if err := git.CheckSSHAddress(good); err != nil {
			t.Errorf("%q: %v", good, err)
		}
		if _, err := git.New(git.Config{SSHAddress: good}); err != nil {
			t.Errorf("a module with %q: %v", good, err)
		}
	}
	for _, bad := range []string{
		"", "ssh://git.example.com", "git@git.example.com", "git.example.com/git", "git.example.com:", "git.example.com:0", "git.example.com:65536",
		"git.example.com:x", "git example.com", "-oProxyCommand=x", "a;b", "$(x)", "git.example.com?x", "git.example.com#x", "[fe80::1%25eth0]",
	} {
		if err := git.CheckSSHAddress(bad); err == nil {
			t.Errorf("%q is accepted", bad)
		}
	}
	if _, err := git.New(git.Config{SSHAddress: "ssh://x"}); err == nil {
		t.Error("a module with a bad SSH address is made")
	}
}

// A repository is answered with the addresses it is cloned from, made of what the server was told: with a path prefix over HTTPS,
// another host and port over SSH, and no address for what it was not told. The trash has none.
func TestARepositoryIsAnsweredWithTheAddressesItIsClonedFrom(t *testing.T) {
	for _, c := range []struct {
		name        string
		config      git.Config
		https, over any
	}{
		{"a prefix, and SSH on another host and port", git.Config{CloneBase: "https://example.com/git", SSHAddress: "ssh.example.com:2222"},
			"https://example.com/git/acme/Payments.git", "ssh://git@ssh.example.com:2222/acme/Payments.git"},
		{"SSH on port 22 of another host", git.Config{CloneBase: "https://git.example.com", SSHAddress: "ssh.example.com:22"},
			"https://git.example.com/acme/Payments.git", "git@ssh.example.com:acme/Payments.git"},
		{"an IPv6 host", git.Config{SSHAddress: "[2001:db8::1]"}, nil, "git@[2001:db8::1]:acme/Payments.git"},
		{"SSH off", git.Config{CloneBase: "https://git.example.com/"}, "https://git.example.com/acme/Payments.git", nil},
		{"nothing told", git.Config{}, nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newServerWorldWith(t, git.RecordsOnly(git.Module{Config: c.config}))
			made := w.call(t, "POST", "/repositories", `{"name":"Payments"}`, "Idempotency-Key", key())
			read := w.call(t, "GET", "/repositories/payments", "")
			listed := items(t, w.call(t, "GET", "/repositories", ""))
			if len(listed) != 1 {
				t.Fatalf("listed %v", listed)
			}
			first, ok := listed[0].(map[string]any)
			if !ok {
				t.Fatalf("listed %v", listed)
			}
			for what, body := range map[string]map[string]any{"made": made.body, "read": read.body, "listed": first} {
				if body["clone_https"] != c.https || body["clone_ssh"] != c.over {
					t.Errorf("%s: clone_https %v, clone_ssh %v", what, body["clone_https"], body["clone_ssh"])
				}
			}
		})
	}
}
