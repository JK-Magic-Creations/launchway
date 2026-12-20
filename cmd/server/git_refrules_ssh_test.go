package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// The rules of refs hold a push over SSH as they hold one over HTTPS: a rule of the repository that forbids a direct push, a deletion or
// the forcing of a tag refuses the push in words that name the ref and the rule, nothing of it moves, and the refusal is on the trail.
func TestTheRulesOfRefsHoldEveryPushOverSSH(t *testing.T) {
	w := startSSHWorld(t)
	w.waitRepository()
	work := filepath.Join(t.TempDir(), "work")
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	s := &sshTour{t: t, w: w, work: work, remote: w.url("acme/payments.git")}
	s.must("init")
	s.must("commit", "--allow-empty", "-m", "first")
	s.must("push", s.remote, "HEAD:refs/heads/main")
	for _, rule := range []string{`{"pattern":"refs/heads/frozen","allow_direct":false}`, `{"pattern":"refs/tags/pinned-*","allow_delete":true,"allow_direct":true}`, `{"pattern":"refs/heads/keep","allow_force":true,"allow_direct":true}`} {
		if status, body := w.call("POST", "/v1/organizations/acme/git/repositories/payments/ref-rules", json.RawMessage(rule), "Idempotency-Key", uuid.NewString()); status != 201 {
			t.Fatalf("make the rule %s: %d %s", rule, status, body)
		}
	}
	s.directPushAndDeletion()
	s.pinnedTag()
	status, body := w.call("GET", "/v1/organizations/acme/audit-trail?kind=git.push_refused", nil)
	if status != 200 || strings.Count(string(body), `"kind":"git.push_refused"`) != 3 {
		t.Fatalf("the refused pushes on the trail: %d %s", status, body)
	}
}

// sshTour is a clone the Owner pushes from over SSH.
type sshTour struct {
	t      *testing.T
	w      *sshWorld
	work   string
	remote string
}

func (s *sshTour) must(args ...string) string {
	s.t.Helper()
	out, err := s.w.git(s.work, s.w.keyFile, args...)
	if err != nil {
		s.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return out
}

// refused pushes and fails the test unless the push was refused with the words.
func (s *sshTour) refused(what string, args []string, words ...string) {
	s.t.Helper()
	out, err := s.w.git(s.work, s.w.keyFile, append([]string{"push"}, args...)...)
	if err == nil {
		s.t.Fatalf("%s was taken: %s", what, out)
	}
	for _, word := range words {
		if !strings.Contains(out, word) {
			s.t.Fatalf("%s: the refusal does not say %q:\n%s", what, word, out)
		}
	}
}

func (s *sshTour) directPushAndDeletion() {
	s.refused("a direct push to a protected branch over SSH", []string{s.remote, "HEAD:refs/heads/frozen"}, "refs/heads/frozen", "pushed to directly")
	if got := s.must("ls-remote", s.remote, "refs/heads/frozen"); got != "" {
		s.t.Fatalf("the refused push made a ref: %s", got)
	}
	s.must("push", s.remote, "HEAD:refs/heads/keep")
	s.refused("the deletion of a branch the rule keeps, over SSH", []string{s.remote, ":refs/heads/keep"}, "may not be deleted")
	if got := s.must("ls-remote", s.remote, "refs/heads/keep"); got == "" {
		s.t.Fatal("the refused deletion removed the branch")
	}
}

func (s *sshTour) pinnedTag() {
	s.must("tag", "pinned-1")
	s.must("push", s.remote, "refs/tags/pinned-1")
	pinned := s.must("ls-remote", s.remote, "refs/tags/pinned-1")
	s.must("commit", "--allow-empty", "-m", "second")
	s.must("tag", "-f", "pinned-1")
	s.refused("the forced update of a pinned tag over SSH", []string{"--force", s.remote, "refs/tags/pinned-1"}, "may not be forced")
	if got := s.must("ls-remote", s.remote, "refs/tags/pinned-1"); got != pinned {
		s.t.Fatalf("the pinned tag moved: %s, was %s", got, pinned)
	}
}
