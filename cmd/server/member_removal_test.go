package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// removedWithin is how long a removed person's access may go on.
const removedWithin = 2 * time.Second

// stuckClones runs the real Git and, once it is told to, lets no pack out: a clone goes on until the server ends it.
type stuckClones struct {
	gitRunner
	stuck   atomic.Bool
	started chan struct{}
	ended   chan time.Time
}

func (s *stuckClones) Run(ctx context.Context, p role.Process) error {
	if !s.stuck.Load() || p.Stdout == nil {
		return s.gitRunner.Run(ctx, p)
	}
	out := &noPack{ctx: ctx, to: p.Stdout, stuck: s}
	p.Stdout = out
	return s.gitRunner.Run(ctx, p)
}

type noPack struct {
	ctx   context.Context //nolint:containedctx // a writer has no context of its own, and this one stops when the transfer does
	to    io.Writer
	stuck *stuckClones
}

func (n *noPack) Write(b []byte) (int, error) {
	if !bytes.Contains(b, []byte("PACK")) {
		return n.to.Write(b)
	}
	n.stuck.started <- struct{}{}
	<-n.ctx.Done()
	n.stuck.ended <- time.Now()
	return 0, context.Cause(n.ctx)
}

// invited invites a person as the Owner of the browser and returns the browser of who accepts, and their member.
func (r *running) invited(t *testing.T, owner map[string]string, slug, name, memberRole string) (*ownerSession, access.MemberMe) {
	t.Helper()
	status, body := r.browse(owner, "POST", "/v1/organizations/"+slug+"/invitations", map[string]string{"name": name, "role": memberRole})
	var issued access.IssuedMemberInvitation
	if err := json.Unmarshal(body, &issued); status != 201 || err != nil {
		t.Fatalf("invite: %d %s", status, body)
	}
	o := whoAccepts(t, r, issued.Link)
	return o, r.member(t, o)
}

func (r *running) member(t *testing.T, o *ownerSession) (me access.MemberMe) {
	t.Helper()
	status, body := r.browse(o.cookies, "GET", "/v1/access/member/me", nil)
	if err := json.Unmarshal(body, &me); status != 200 || err != nil {
		t.Fatalf("who am I: %d %s", status, body)
	}
	return me
}

// signsIn says whether the person's passkey signs a new browser in to the Organization.
func (r *running) signsIn(t *testing.T, o *ownerSession, slug string) bool {
	t.Helper()
	fresh := map[string]string{}
	status, body := r.browse(fresh, "POST", "/v1/access/member/sign-in/start", map[string]string{"organization": slug})
	var options access.RequestOptions
	if err := json.Unmarshal(body, &options); status != 200 || err != nil {
		t.Fatalf("start the sign-in: %d %s", status, body)
	}
	as, err := o.auth.Assert(options.Challenge, o.passkey)
	if err != nil {
		t.Fatal(err)
	}
	status, _ = r.browse(fresh, "POST", "/v1/access/member/sign-in/finish", map[string]any{"credential": as})
	return status == 204
}

// leaver is a member with everything a person can hold: a session, a passkey, a token and an SSH key.
type leaver struct {
	w       *sshWorld
	o       *ownerSession
	me      access.MemberMe
	token   string
	keyFile string
}

func (l *leaver) overHTTPS(ctx context.Context, dir string, args ...string) (string, error) {
	return l.w.gitIn(ctx, dir, l.w.keyFile, append([]string{"-c", "http.extraHeader=Authorization: Bearer " + l.token}, args...)...)
}

// ways are what the leaver can do in acme, each true while it works.
func (l *leaver) ways(t *testing.T) map[string]func() bool {
	dir := t.TempDir()
	return map[string]func() bool{
		"their session": func() bool {
			status, _ := l.w.r.browse(l.o.cookies, "GET", "/v1/organizations/acme/members", nil)
			return status == 200
		},
		"their passkey": func() bool { return l.w.r.signsIn(t, l.o, "acme") },
		"their token": func() bool {
			status, _, _ := l.w.r.call("GET", "/v1/organizations/acme/members", l.token, "")
			return status == 200
		},
		"Git over HTTPS": func() bool {
			_, err := l.overHTTPS(t.Context(), dir, "ls-remote", "http://"+l.w.overHTTP+"/acme/payments.git")
			return err == nil
		},
		"Git over SSH": func() bool {
			_, err := l.w.git(dir, l.keyFile, "ls-remote", l.w.url("acme/payments.git"))
			return err == nil
		},
	}
}

func newLeaver(t *testing.T, w *sshWorld) *leaver {
	t.Helper()
	l := &leaver{w: w}
	l.o, l.me = w.r.invited(t, w.cookies, "acme", "Sam Example", "owner")
	l.o.stepUp(t, w.r)
	var line string
	l.keyFile, line = ownerKey(t, w.home, "leaver")
	if status, body := w.r.browse(l.o.cookies, "POST", "/v1/access/member/ssh-keys", map[string]string{"name": "laptop", "public_key": line}); status != 201 {
		t.Fatalf("add the key: %d %s", status, body)
	}
	status, body := w.r.browse(l.o.cookies, "POST", "/v1/organizations/acme/tokens", map[string]any{"name": "tool", "role": "viewer"})
	var made access.CreatedToken
	if err := json.Unmarshal(body, &made); status != 201 || err != nil {
		t.Fatalf("make a token: %d %s", status, body)
	}
	l.token = made.Token
	return l
}

// pushed gives the repository a commit, so that a clone has a pack to send.
func (w *sshWorld) pushed(t *testing.T) {
	t.Helper()
	w.waitRepository()
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "README"), []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init"}, {"add", "README"}, {"commit", "-m", "readme"}, {"push", w.url("acme/payments.git"), "HEAD:refs/heads/main"}} {
		if out, err := w.git(work, w.keyFile, args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

// Everything a removed person held opens nothing of the Organization within two seconds on the real server: their session, passkey,
// token, SSH key, and Git over both ways; and a clone that was running, over each, is stopped. The Owner who removed them goes on.
func TestARemovedPersonOpensNothingWithinTwoSeconds(t *testing.T) {
	git := &stuckClones{gitRunner: gitRunner{clk: gitDoorClock{}}, started: make(chan struct{}, 2), ended: make(chan time.Time, 2)}
	w := startSSHWorldRunning(t, new(atomic.Bool), nil, git)
	w.pushed(t)
	l := newLeaver(t, w)
	ways := l.ways(t)
	for name, works := range ways {
		if !works() {
			t.Fatalf("%s does not work before the removal", name)
		}
	}

	git.stuck.Store(true)
	type clone struct {
		out string
		err error
	}
	clones := make(chan clone, 2)
	into := t.TempDir()
	go func() {
		out, err := l.overHTTPS(t.Context(), into, "clone", "http://"+w.overHTTP+"/acme/payments.git", "https")
		clones <- clone{out, err}
	}()
	go func() {
		out, err := w.git(into, l.keyFile, "clone", w.url("acme/payments.git"), "ssh")
		clones <- clone{out, err}
	}()
	for range 2 {
		select {
		case <-git.started:
		case c := <-clones:
			t.Fatalf("a clone ended before it was stopped: %v\n%s", c.err, c.out)
		}
	}
	if status, body := w.call("DELETE", "/v1/organizations/acme/members/"+l.me.Member.String(), nil); status != 204 {
		t.Fatalf("remove: %d %s", status, body)
	}
	removed := time.Now()
	for range 2 {
		if after := (<-git.ended).Sub(removed); after > removedWithin {
			t.Errorf("a clone was stopped %s after the removal", after)
		}
		if c := <-clones; c.err == nil {
			t.Errorf("a clone finished: %s", c.out)
		}
	}
	git.stuck.Store(false)
	wantClosed(t, ways, removed)
	if out, err := w.git(into, w.keyFile, "clone", w.url("acme/payments.git"), "owner"); err != nil {
		t.Errorf("the Owner's clone: %v\n%s", err, out)
	}
	wantSaidOfTheRemoved(t, w, l)
}

// wantClosed wants every way closed within two seconds of the removal.
func wantClosed(t *testing.T, ways map[string]func() bool, removed time.Time) {
	t.Helper()
	if left := time.Until(removed.Add(removedWithin)); left > 0 {
		if err := wait.For(t.Context(), "the time a removed person's access may go on", left); err != nil {
			t.Fatal(err)
		}
	}
	for name, works := range ways {
		if works() {
			t.Errorf("%s still works %s after the removal", name, time.Since(removed))
		}
	}
}

// wantSaidOfTheRemoved wants the name kept for the Owners, and the audit trail without it.
func wantSaidOfTheRemoved(t *testing.T, w *sshWorld, l *leaver) {
	t.Helper()
	if status, body := w.call("GET", "/v1/organizations/acme/former-members", nil); status != 200 || !strings.Contains(string(body), "Sam Example") {
		t.Errorf("the former members: %d %s", status, body)
	}
	status, body := w.call("GET", "/v1/organizations/acme/audit-trail?target="+l.me.Member.String(), nil)
	if status != 200 || !strings.Contains(string(body), l.me.Member.String()) || strings.Contains(string(body), "Sam Example") {
		t.Errorf("the audit trail: %d %s", status, body)
	}
}

// A second Organization with an Owner of its own, who invites a third person: neither sees anything of the first Organization, nor the
// first Owner anything of theirs.
func TestASecondOrganizationAndItsInvitedMemberSeeNothingOfTheFirst(t *testing.T) {
	s := newSetup(t)
	r := startOn(t, s, wiring{})
	operator := map[string]string{}
	r.registerWith(operator, hostCodeOf(t, s))
	acme := aNamedOrganizationWithItsOwner(t, r, operator, "acme")
	beta := aNamedOrganizationWithItsOwner(t, r, operator, "beta")
	third, me := r.invited(t, beta.cookies, "beta", "Third Person", "viewer")
	inAcme := r.member(t, acme)
	if me.Organization.Slug != "beta" || me.Role != "viewer" || me.Name != "Third Person" {
		t.Fatalf("the third person is %+v", me)
	}
	sees := func(o *ownerSession, own, other, stranger string) {
		t.Helper()
		if status, body := r.browse(o.cookies, "GET", "/v1/organizations/"+own+"/members", nil); status != 200 || strings.Contains(string(body), stranger) {
			t.Errorf("%s lists its members as %d %s", own, status, body)
		}
		for _, path := range []string{"", "/members", "/invitations", "/former-members", "/members/" + stranger + "/made", "/audit-trail", "/git/repositories", "/tokens"} {
			if status, body := r.browse(o.cookies, "GET", "/v1/organizations/"+other+path, nil); status != 404 && status != 403 && status != 401 || strings.Contains(string(body), stranger) {
				t.Errorf("a member of %s asks for %s of %s: %d %s", own, path, other, status, body)
			}
		}
		if status, _ := r.browse(o.cookies, "DELETE", "/v1/organizations/"+other+"/members/"+stranger, nil); status == 204 {
			t.Errorf("a member of %s removed one of %s", own, other)
		}
		if status, _ := r.browse(o.cookies, "DELETE", "/v1/organizations/"+own+"/members/"+stranger, nil); status == 204 {
			t.Errorf("a member of %s removed one of %s by the address of their own", own, other)
		}
	}
	sees(beta, "beta", "acme", inAcme.Member.String())
	sees(third, "beta", "acme", inAcme.Member.String())
	sees(acme, "acme", "beta", me.Member.String())
	if again := r.member(t, third); again.Member != me.Member {
		t.Errorf("the third person is %+v", again)
	}
	r.stop()
	<-r.done
}
