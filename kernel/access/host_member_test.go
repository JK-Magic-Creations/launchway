package access_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/directory"
)

// hostOwner is acme with the Owner the host's command made, on the owner login, who then registered a passkey with a code of the host:
// their browser has just proven it.
func (w *world) hostOwner(s *server) (tenancy.Scope, *browser) {
	w.t.Helper()
	pool, err := data.OpenOwner(w.t.Context(), data.Config{URL: testlib.OwnerURL(w.t, w.url), Name: "launchway-test-host"}, testlib.OwnerLogin)
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(pool.Close)
	cell, err := admin.New(admin.Config{Name: "wall", Pool: pool, Clock: w.clk, Participants: []tenancy.Participant{access.Participant(w.clk)}})
	if err != nil {
		w.t.Fatal(err)
	}
	served := w.door
	w.door = directory.New(cell)
	host := w.server()
	w.door = served
	scope := s.org("acme")
	member, err := host.svc.CreateHostOwner(w.t.Context(), scope.Organization().ID(), "first run")
	if err != nil {
		w.t.Fatal(err)
	}
	code, err := s.svc.IssuePersonRecoveryCode(w.t.Context(), scope.Organization().ID(), member, access.RecoveryLostPasskeys, "")
	if err != nil {
		w.t.Fatal(err)
	}
	b, a := newBrowser("192.0.2.90"), webauthntest.New(origin, "launchway.test")
	challenge, handle := creation(w.t, must(w.t, s.do(b, "POST", "/v1/access/member/recovery/start", map[string]string{"code": code}), http.StatusOK))
	key, reg, err := a.Register(challenge, handle)
	if err != nil {
		w.t.Fatal(err)
	}
	must(w.t, s.do(b, "POST", "/v1/access/member/recovery/finish", map[string]any{"credential": reg}), http.StatusNoContent)
	must(w.t, s.memberSignIn(b, "acme", a, key), http.StatusNoContent)
	s.memberStepUp(b, a, key)
	return scope, b
}

func TestAnOwnerTheHostMadeDoesAllAnOwnerDoes(t *testing.T) {
	w, s := newProviderWorld(t)
	_, host := w.hostOwner(s)
	_, me := s.memberMe(host)

	second, _, _, sm := s.invited(host, "Second Owner", "owner")
	_, _, _, viewer := s.invited(host, "Sam Example", "viewer")
	must(t, s.do(host, "PUT", "/v1/access/member/name", map[string]string{"name": "Alex Example"}), http.StatusNoContent)
	c := w.connect(s, host, "Example ID")
	must(t, w.link(s, host, c, "sub-alex"), http.StatusOK)
	must(t, s.remove(host, viewer.Member), http.StatusNoContent)

	for name, r := range map[string]reply{
		"another Owner removes them":  s.remove(second, me.Member),
		"another Owner demotes them":  s.do(second, "PUT", members+"/"+me.Member.String()+"/role", map[string]string{"role": "viewer"}),
		"they remove themselves":      s.remove(host, me.Member),
		"they give up their own role": s.do(host, "PUT", members+"/"+me.Member.String()+"/role", map[string]string{"role": "viewer"}),
	} {
		if r.code(t) != "unprocessable" || !strings.Contains(string(r.body), "host") {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}

	// They count as an Owner: with them left, the other Owner may go, and is not the last one.
	must(t, s.remove(second, sm.Member), http.StatusNoContent)
	page := read[access.MemberPage](t, must(t, s.do(host, "GET", members, nil), http.StatusOK))
	if len(page.Items) != 1 || !slices.ContainsFunc(page.Items, func(m access.MemberJSON) bool {
		return m.ID == me.Member && m.Name == "Alex Example" && m.Origin == "host" && m.Role == "owner"
	}) {
		t.Errorf("left are %+v", page.Items)
	}
}

func TestAnInvitedOwnerIsLeftInPlaceByAnOwnerTheHostMade(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	_, host := w.hostOwner(s)
	second, a, key, _ := s.invited(host, "Second Owner", "owner")
	s.memberStepUp(second, a, key)
	third, _, _, _ := s.invited(second, "Third Owner", "owner")
	if _, me := s.memberMe(third); me.Role != "owner" {
		t.Errorf("the third is %+v", me)
	}
	if n := len(s.memberIDs(second)); n != 3 {
		t.Errorf("%d members", n)
	}
}
