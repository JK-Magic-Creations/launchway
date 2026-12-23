package role

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOneOrganizationCannotReachAnothersRepositoryThroughThePath(t *testing.T) {
	// The authorizer here allows everything, so the only thing between the two Organizations is where the server looks.
	h := newHarness(t)
	h.auth.allowAll = true
	orgA, orgB := newID(t), newID(t)
	repoA, repoB := newID(t), newID(t)
	h.repository(orgA, repoA, "main", policy{})
	h.repository(orgB, repoB, "main", policy{})
	alice := h.client("alice")
	workA := alice.workdir(h.url(orgA, repoA))
	alice.commit(workA, "secret", "A's secret\n", "a")
	alice.must(workA, "push", "--quiet", "origin", "main")
	workB := alice.workdir(h.url(orgB, repoB))
	alice.commit(workB, "secret", "B's secret\n", "b")
	alice.must(workB, "push", "--quiet", "origin", "main")

	// A's repository under B's Organization, and B's under A's: neither is there. This server has no database that could say the
	// repository does not exist, so it answers as for one that is still being made; who may not see it is refused before, with 404.
	for _, u := range []string{h.url(orgB, repoA), h.url(orgA, repoB)} {
		for _, svc := range []string{"git-upload-pack", "git-receive-pack"} {
			if status, _, _ := h.raw(t, "GET", u+"/info/refs?service="+svc, nil, nil); status != 503 {
				t.Errorf("%s %s was answered %d, want 503", u, svc, status)
			}
		}
		if out, err := alice.run(t.TempDir(), "clone", u, "x"); err == nil {
			t.Errorf("a clone of %s succeeded:\n%s", u, out)
		}
		if out, err := alice.run(workA, "push", u, "main:stolen"); err == nil {
			t.Errorf("a push to %s succeeded:\n%s", u, out)
		}
	}
	// Nothing moved.
	for _, tc := range []struct{ url, want string }{{h.url(orgA, repoA), "A's secret\n"}, {h.url(orgB, repoB), "B's secret\n"}} {
		dir := t.TempDir()
		alice.must(dir, "clone", "--quiet", tc.url, "c")
		if data, err := os.ReadFile(filepath.Clean(filepath.Join(dir, "c", "secret"))); err != nil || string(data) != tc.want {
			t.Errorf("%s holds %q (%v), want %q", tc.url, data, err, tc.want)
		}
		if refs := alice.must(dir, "ls-remote", tc.url); strings.Contains(refs, "stolen") {
			t.Errorf("%s was changed by a push through another Organization:\n%s", tc.url, refs)
		}
	}
}

func TestTheSameRepositoryIdInTwoOrganizationsIsTwoRepositories(t *testing.T) {
	h := newHarness(t)
	h.auth.allowAll = true
	orgA, orgB, shared := newID(t), newID(t), newID(t)
	h.repository(orgA, shared, "main", policy{})
	h.repository(orgB, shared, "main", policy{})
	alice := h.client("alice")
	for _, tc := range []struct {
		org  string
		text string
	}{{orgA.String(), "one\n"}, {orgB.String(), "two\n"}} {
		work := alice.workdir(h.http.URL + "/" + tc.org + "/" + shared.String() + ".git")
		alice.commit(work, "f", tc.text, "c")
		alice.must(work, "push", "--quiet", "origin", "main")
	}
	for _, tc := range []struct {
		org  string
		text string
	}{{orgA.String(), "one\n"}, {orgB.String(), "two\n"}} {
		dir := t.TempDir()
		alice.must(dir, "clone", "--quiet", h.http.URL+"/"+tc.org+"/"+shared.String()+".git", "c")
		if data, err := os.ReadFile(filepath.Clean(filepath.Join(dir, "c", "f"))); err != nil || string(data) != tc.text {
			t.Errorf("Organization %s holds %q (%v), want %q", tc.org, data, err, tc.text)
		}
	}
	// Deleting one leaves the other.
	if err := h.storage.Delete(t.Context(), orgA, shared); err != nil {
		t.Fatal(err)
	}
	if ok, err := h.storage.Exists(orgB, shared); err != nil || !ok {
		t.Fatalf("deleting a repository of one Organization removed the other's: %v, %v", ok, err)
	}
}

func TestAddressesThatTryToLeaveTheirPlaceReachNothing(t *testing.T) {
	h := newHarness(t)
	h.auth.allowAll = true
	orgA, orgB, repoA, repoB := newID(t), newID(t), newID(t), newID(t)
	h.repository(orgA, repoA, "main", policy{})
	h.repository(orgB, repoB, "main", policy{})
	for _, p := range []string{
		"/" + orgA.String() + "/../" + orgB.String() + "/" + repoB.String() + ".git/info/refs?service=git-upload-pack",
		"/" + orgA.String() + "/%2e%2e/" + orgB.String() + "/" + repoB.String() + ".git/info/refs?service=git-upload-pack",
		"/" + orgA.String() + "/" + repoA.String() + ".git/../" + repoA.String() + ".git/info/refs?service=git-upload-pack",
		"/" + strings.ToUpper(orgA.String()) + "/" + repoA.String() + ".git/info/refs?service=git-upload-pack",
		"/{" + orgA.String() + "}/" + repoA.String() + ".git/info/refs?service=git-upload-pack",
		"/urn:uuid:" + orgA.String() + "/" + repoA.String() + ".git/info/refs?service=git-upload-pack",
		"/" + orgA.String() + "/" + repoA.String() + "/info/refs?service=git-upload-pack",
		"/" + orgA.String() + "/main.git/info/refs?service=git-upload-pack",
		"/00000000-0000-0000-0000-000000000000/" + repoA.String() + ".git/info/refs?service=git-upload-pack",
		"//" + orgA.String() + "/" + repoA.String() + ".git/info/refs?service=git-upload-pack",
	} {
		if status, _, body := h.raw(t, "GET", h.http.URL+p, nil, nil); status != http.StatusNotFound && status != http.StatusForbidden && status != http.StatusBadRequest {
			t.Errorf("%s was answered %d %q, want a refusal", p, status, body)
		}
	}
}
