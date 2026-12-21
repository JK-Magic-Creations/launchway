package access_test

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

func basic(user, password string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+password))
}

// A Git client sends a token as a Bearer credential or as the password of a Basic one with any user name (the form that puts the token in
// the user name and leaves the password empty or another is not accepted); both name the holder by
// the token, in the token's Organization. No header is the anonymous caller, and every other header, a token that is not good or
// has ended, or one that is too long is refused alike.
func TestTheTransportAcceptsATokenAsBearerOrAsABasicPassword(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.member, "owner", access.PersonalLife)
	p, _ := access.ParseAPIToken(m.Text)
	want := api.Principal{ID: tw.member.ID, Kind: entry.ActorPerson, Via: entry.ViaToken, TokenRef: p.ID, Organization: tw.org.String()}
	for _, header := range []string{"Bearer " + m.Text, "bearer " + m.Text, "BEARER " + m.Text, "bEaReR " + m.Text, basic("git", m.Text), basic("", m.Text), "basic " + strings.TrimPrefix(basic("x", m.Text), "Basic ")} {
		got, err := tw.a.svc.AuthenticateTransport(t.Context(), header)
		if err != nil || got != want {
			t.Errorf("%.20s: %+v %v", header, got, err)
		}
	}
	if got, err := tw.a.svc.AuthenticateTransport(t.Context(), ""); err != nil || !got.IsZero() {
		t.Errorf("no header: %+v %v", got, err)
	}
	service := tw.mint(t, tw.a, tw.service, "developer", access.ServiceLife)
	if got, err := tw.a.svc.AuthenticateTransport(t.Context(), basic("ci", service.Text)); err != nil || got.Kind != entry.ActorService || got.ID != tw.service.ID {
		t.Errorf("a service account's token: %+v %v", got, err)
	}
	flipped := m.Text[:len(m.Text)-1] + map[bool]string{true: "0", false: "1"}[m.Text[len(m.Text)-1] != '0']
	for name, header := range map[string]string{
		"a wrong token":                                "Bearer " + flipped,
		"a wrong password":                             basic("git", flipped),
		"a user name with a colon":                     basic("a:b", m.Text),
		"no password":                                  basic("git", ""),
		"the token as the user name, no password":      basic(m.Text, ""),
		"the token as the user name, another password": basic(m.Text, "x"),
		"no colon":                                     "Basic " + base64.StdEncoding.EncodeToString([]byte(m.Text)),
		"not base64":                                   "Basic !!!!",
		"another scheme":                               "Token " + m.Text,
		"two tokens":                                   "Bearer " + m.Text + " " + m.Text,
		"a header too long":                            basic(strings.Repeat("u", 600), m.Text),
		"a password with a space":                      basic("git", m.Text+" x"),
	} {
		if got, err := tw.a.svc.AuthenticateTransport(t.Context(), header); !errors.Is(err, api.ErrUnauthenticated) || !got.IsZero() {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
	tw.revoke(t, tw.a, p.ID)
	if _, err := tw.a.svc.AuthenticateTransport(t.Context(), basic("git", m.Text)); !errors.Is(err, api.ErrUnauthenticated) {
		t.Errorf("a revoked token: %v", err)
	}
	tw.w.clk.Advance(access.ServiceLife + time.Hour)
	if _, err := tw.a.svc.AuthenticateTransport(t.Context(), basic("ci", service.Text)); !errors.Is(err, api.ErrUnauthenticated) {
		t.Errorf("an expired token: %v", err)
	}
}

// The use of a token at a raw transport is noted as its use at the API door is: from the address of the caller the transport gives
// the identity part, so the token's row says when it was last used and the Organization's ledger holds the entry of the hour it was
// used in, naming the token and its holder and counting the request.
func TestTheUseOfATokenAtTheTransportIsNotedFromTheCallersAddress(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.member, "owner", access.PersonalLife)
	cfg := api.TransportConfig{
		Module: "example", Path: "/git/{org}/{name}", Routes: []string{"info/refs"}, ValidateName: func(string) error { return nil },
		Reserved:      func(word string) bool { return word == "git" },
		Organizations: tw.w.orgs, Authenticator: tw.a.svc, Authorizer: api.DenyAll(), Recorder: tw.w.rec, Units: wall.Checker(t, tw.w.cell),
		Clock: tw.w.clk, Permissions: map[string][]string{api.TransportFetch: {"git.read"}},
		Backend: transportBackend(func(out http.ResponseWriter, _ *http.Request, call api.TransportCall) {
			call.Resolve(t.Context())
			out.WriteHeader(http.StatusOK)
		}),
		Decide: func(context.Context, *work.Unit, string, string, func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
			return uuid.New(), 1, true, nil
		},
	}
	handler, err := api.NewTransport(cfg)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/git/acme/open/info/refs?service=git-upload-pack", nil)
	req.RemoteAddr = "192.0.2.55:4000"
	req.Header.Set("Authorization", "Bearer "+m.Text)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("the fetch with the token was answered %d", res.Code)
	}
	tw.flush(t)
	if got, ok := tw.useOf(t, m.ID); !ok || got.UsesHour != 1 || !got.UsedAt.Equal(tw.w.clk.Now()) {
		t.Fatalf("after the fetch: %+v %v", got, ok)
	}
	tw.w.clk.Advance(time.Hour)
	for range 2 {
		tw.flush(t)
	}
	tw.checkUsedEntry(t, m, 1, 1)
}

type transportBackend func(http.ResponseWriter, *http.Request, api.TransportCall)

func (f transportBackend) ServeTransport(w http.ResponseWriter, r *http.Request, call api.TransportCall) {
	f(w, r, call)
}
