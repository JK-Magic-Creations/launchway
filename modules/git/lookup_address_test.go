package git_test

import (
	"context"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// An address of the server's own Git is known as one, in each form it is given in, and leads to the live repository of the Organization that asks. One
// that leads to nothing there, or to another Organization, says no more than that the server answers it.
func TestAnAddressOfTheServersOwnGitLeadsToItsRepository(t *testing.T) {
	w := newWorldOf(t, git.Config{CloneBase: "https://example.com/git", SSHAddress: "ssh.example.com:2222"})
	r := w.mustCreate(t, w.a, "Payments")
	slug := ""
	find := func(address string) (found module.Found, own bool) {
		t.Helper()
		if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
			slug = u.Slug()
			found, own, err = w.h.LookupAddress(ctx, u, address)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return found, own
	}
	find("https://elsewhere.example.org/x")
	for _, address := range []string{
		"https://example.com/git/" + slug + "/Payments.git", "https://example.com/git/" + slug + "/payments", "HTTPS://Example.com/git/" + slug + "/Payments/",
		"ssh://git@ssh.example.com:2222/" + slug + "/Payments.git",
	} {
		if found, own := find(address); !own || found.Attributes[git.AttributeRepository] != r.ID.String() || found.DefaultBranch != "main" || found.Address != "https://example.com/git/"+slug+"/Payments" {
			t.Errorf("%s: %+v, %v", address, found, own)
		}
	}
	for _, address := range []string{
		"https://example.com/git/" + slug + "/nothing.git", "https://example.com/git/other-organization/Payments.git", "https://example.com/git/" + slug + "/Payments/more",
	} {
		if found, own := find(address); !own || found.Name != "" || len(found.Attributes) != 0 {
			t.Errorf("%s: %+v, %v", address, found, own)
		}
	}
	for _, address := range []string{
		"https://example.com/other/" + slug + "/Payments.git", "https://example.com.evil.example.org/git/" + slug + "/Payments.git", "https://evil.example.org/https://example.com/git/" + slug + "/Payments.git",
		"git@ssh.example.com:" + slug + "/Payments.git", "https://example.com/git/", "",
	} {
		if found, own := find(address); own || found.Name != "" {
			t.Errorf("%s: %+v, %v", address, found, own)
		}
	}
}
