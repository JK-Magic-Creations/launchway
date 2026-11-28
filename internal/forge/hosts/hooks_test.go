package hosts_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/forge/hosts"
	"github.com/jk-magic-creations/launchway/internal/forge/providers/github/githubfake"
)

// rowSealer is a stand-in for the root key's box: it binds a value to its row, as the real one does.
type rowSealer struct{ off bool }

func (r rowSealer) Enabled() bool { return !r.off }
func (rowSealer) Seal(_ context.Context, row string, plain []byte) (string, error) {
	return row + ":" + base64.StdEncoding.EncodeToString(plain), nil
}
func (rowSealer) Open(_ context.Context, row, stored string) ([]byte, error) {
	v, ok := strings.CutPrefix(stored, row+":")
	if !ok {
		return nil, fmt.Errorf("sealed for another row")
	}
	return base64.StdEncoding.DecodeString(v)
}

func hookSetup(t *testing.T) (*hosts.Service, *githubfake.Host) {
	s, h := setup(t)
	s.PublicURL = "https://launchway.example.com"
	s.SetHookSealer(rowSealer{})
	s.Jitter = 0
	add(t, s, h)
	return s, h
}

// deliver is the host calling Launchway: what the fake holds, signed with the secret it holds.
func deliver(t *testing.T, s *hosts.Service, hookURL, secret, event string) error {
	t.Helper()
	body := []byte(`{"zen":"ping"}`)
	if event == "push" {
		body = []byte(`{"ref":"refs/heads/main","before":"` + strings.Repeat("0", 40) + `","after":"` + strings.Repeat("a", 40) + `","repository":{"full_name":"acme/app"},"sender":{"login":"bob"}}`)
	}
	i := strings.Index(hookURL, "/api/")
	r, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://x"+hookURL[i:], bytes.NewReader(body))
	r.Header.Set("X-GitHub-Event", event)
	r.Header.Set("X-GitHub-Delivery", fmt.Sprintf("d-%s-%d", event, time.Now().UnixNano()))
	r.Header.Set("X-Hub-Signature-256", githubfake.Sign([]byte(secret), body))
	_, err := s.Webhook(t.Context(), "gh", r)
	return err
}

func TestAttachMakesTheHookAndTheFirstSignedDeliveryProvesIt(t *testing.T) {
	s, h := hookSetup(t)
	ctx := t.Context()
	if _, err := s.Attach(ctx, "shop", "gh", "acme/app"); err != nil {
		t.Fatal(err)
	}
	hooks := h.Hooks.Snapshot()
	if len(hooks) != 1 || hooks[0].Pings != 1 || !strings.Contains(hooks[0].URL, "/api/v1/outside-hosts/gh/webhook?hook=hok_") {
		t.Fatalf("the host holds %+v", hooks)
	}
	if got := strings.Join(hooks[0].Events, ","); got != "push,pull_request,pull_request_review,issue_comment,pull_request_review_comment,release" {
		t.Errorf("the events asked for are %s, the least that triggers read", got)
	}
	st, err := s.HookOfFlight(ctx, "shop")
	if err != nil || st.State != hosts.HookWaiting || st.Mode != "polling" {
		t.Fatalf("before a delivery: %+v %v", st, err)
	}
	if err := deliver(t, s, hooks[0].URL, "not-the-secret", "ping"); err == nil {
		t.Fatal("a delivery signed with another secret is accepted")
	}
	if st, _ = s.HookOfFlight(ctx, "shop"); st.State != hosts.HookWaiting {
		t.Fatalf("a refused delivery proved the hook: %+v", st)
	}
	if err := deliver(t, s, hooks[0].URL, hooks[0].Secret, "ping"); err != nil {
		t.Fatal(err)
	}
	st, _ = s.HookOfFlight(ctx, "shop")
	if st.State != hosts.HookActive || st.Mode != "webhook" || st.VerifiedAt == 0 {
		t.Fatalf("after the test delivery: %+v", st)
	}
	if v, err := s.View(ctx, "shop"); err != nil || v.Webhook == nil || v.Webhook.State != hosts.HookActive {
		t.Fatalf("the Repository's view: %+v %v", v.Webhook, err)
	}
	if err := deliver(t, s, hooks[0].URL, hooks[0].Secret, "push"); err != nil {
		t.Errorf("a push through the hook: %v", err)
	}
	if len(h.Violations) > 0 {
		t.Errorf("violations: %v", h.Violations)
	}
}

func TestDetachRemovesTheHookWithTheLastFlight(t *testing.T) {
	s, h := hookSetup(t)
	ctx := t.Context()
	for _, p := range []string{"shop", "shop2"} {
		if _, err := s.Attach(ctx, p, "gh", "acme/app"); err != nil {
			t.Fatal(err)
		}
	}
	if len(h.Hooks.Snapshot()) != 1 {
		t.Fatalf("two Repositories of one repository share one hook: %d", len(h.Hooks.Snapshot()))
	}
	if err := s.Detach(ctx, "shop"); err != nil || len(h.Hooks.Snapshot()) != 1 {
		t.Fatalf("the hook goes only with the last Repository: %v %d", err, len(h.Hooks.Snapshot()))
	}
	if err := s.Detach(ctx, "shop2"); err != nil || len(h.Hooks.Snapshot()) != 0 {
		t.Fatalf("detach: %v, %d hooks left", err, len(h.Hooks.Snapshot()))
	}
	hs, _ := s.Hooks(ctx, "gh")
	if len(hs) != 0 {
		t.Errorf("rows left: %+v", hs)
	}
}

func TestRekeyChangesTheSecretOnTheHostAndHere(t *testing.T) {
	s, h := hookSetup(t)
	ctx := t.Context()
	if _, err := s.Attach(ctx, "shop", "gh", "acme/app"); err != nil {
		t.Fatal(err)
	}
	before := h.Hooks.Snapshot()[0]
	if _, err := s.RekeyHook(ctx, "gh", "acme/app"); err != nil {
		t.Fatal(err)
	}
	after := h.Hooks.Snapshot()[0]
	if after.Secret == before.Secret || after.ID != before.ID || after.URL != before.URL {
		t.Fatalf("re-key kept the secret or moved the hook: %+v -> %+v", before, after)
	}
	if err := deliver(t, s, after.URL, "neither", "push"); err == nil {
		t.Error("an unknown secret works")
	}
	if err := deliver(t, s, after.URL, before.Secret, "push"); err != nil {
		t.Errorf("a delivery signed with the old secret just after a re-key is refused: %v", err)
	}
	if err := deliver(t, s, after.URL, after.Secret, "push"); err != nil {
		t.Errorf("the new secret: %v", err)
	}
	later := time.Now().Add(11 * time.Minute)
	s.SetClock(func() time.Time { return later })
	if err := deliver(t, s, after.URL, before.Secret, "push"); err == nil {
		t.Error("the old secret still works after its grace")
	}
	// The scheduled look changes the secret of a hook older than its period.
	n, err := s.ReconcileHooks(ctx, time.Nanosecond)
	if err != nil || n != 1 || h.Hooks.Snapshot()[0].Secret == after.Secret {
		t.Fatalf("scheduled re-key: %d %v", n, err)
	}
	if n, _ := s.ReconcileHooks(ctx, 0); n != 0 {
		t.Errorf("a fresh hook was changed again: %d", n)
	}
}

func TestWhereAHookCannotBeMadeTheFlightIsPolledAndSaysWhy(t *testing.T) {
	s, h := hookSetup(t)
	ctx := t.Context()
	h.Hooks.Refuse = 403
	if _, err := s.Attach(ctx, "shop", "gh", "acme/app"); err != nil {
		t.Fatalf("a refused hook must not refuse the attachment: %v", err)
	}
	st, _ := s.HookOfFlight(ctx, "shop")
	if st.State != hosts.HookPolling || st.Mode != "polling" || !strings.Contains(st.Reason, "permission to administer webhooks") {
		t.Fatalf("%+v", st)
	}
	if strings.Contains(st.Reason, githubfake.Token) {
		t.Error("the credential is in the reason")
	}
	// The host is fixed; the scheduled look makes the hook once the retry time has passed.
	h.Hooks.Refuse = 0
	if n, _ := s.ReconcileHooks(ctx, 0); n != 0 {
		t.Errorf("retried at once: %d", n)
	}
	now := time.Now().Add(7 * time.Hour)
	s.SetClock(func() time.Time { return now })
	if n, err := s.ReconcileHooks(ctx, 0); err != nil || n != 1 {
		t.Fatalf("retry: %d %v", n, err)
	}
	if st, _ = s.HookOfFlight(ctx, "shop"); st.State != hosts.HookWaiting {
		t.Fatalf("%+v", st)
	}

	s2, h2 := setup(t) // no public address
	s2.SetHookSealer(rowSealer{})
	add(t, s2, h2)
	if _, err := s2.Attach(ctx, "shop", "gh", "acme/app"); err != nil {
		t.Fatal(err)
	}
	if st, _ := s2.HookOfFlight(ctx, "shop"); st.State != hosts.HookPolling || !strings.Contains(st.Reason, "public_url") || len(h2.Hooks.Snapshot()) != 0 {
		t.Errorf("no address: %+v", st)
	}
	s3, h3 := setup(t) // no root key
	s3.PublicURL = "https://launchway.example.com"
	s3.SetHookSealer(rowSealer{off: true})
	add(t, s3, h3)
	if _, err := s3.Attach(ctx, "shop", "gh", "acme/app"); err != nil {
		t.Fatal(err)
	}
	if st, _ := s3.HookOfFlight(ctx, "shop"); st.State != hosts.HookPolling || !strings.Contains(st.Reason, "root key") || len(h3.Hooks.Snapshot()) != 0 {
		t.Errorf("no root key: %+v", st)
	}
}

func TestAHookForAnotherConnectionOrRowIsNotAccepted(t *testing.T) {
	s, h := hookSetup(t)
	if _, err := s.Attach(t.Context(), "shop", "gh", "acme/app"); err != nil {
		t.Fatal(err)
	}
	u := h.Hooks.Snapshot()[0].URL
	bad := strings.Replace(u, "hook=hok_", "hook=hok_x", 1)
	if err := deliver(t, s, bad, h.Hooks.Snapshot()[0].Secret, "ping"); err == nil {
		t.Error("an unknown hook id is accepted")
	}
}

func TestAFailedLookKeepsWhatIsKnownOfTheHookSoItCanStillBeRemoved(t *testing.T) {
	s, h := hookSetup(t)
	ctx := t.Context()
	if _, err := s.Attach(ctx, "shop", "gh", "acme/app"); err != nil {
		t.Fatal(err)
	}
	h.Hooks.Refuse = 403
	if st, _ := s.EnsureHook(ctx, "gh", "acme/app"); st.State != hosts.HookPolling {
		t.Fatalf("%+v", st)
	}
	h.Hooks.Refuse = 0
	if err := s.Detach(ctx, "shop"); err != nil || len(h.Hooks.Snapshot()) != 0 {
		t.Fatalf("the hook that exists on the host was forgotten and left there: %v, %d", err, len(h.Hooks.Snapshot()))
	}
}
