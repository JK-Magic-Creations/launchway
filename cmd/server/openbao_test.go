//go:build runtime

package main

// The test of the Station's Vault reader against a real OpenBao server: built with the tag runtime, like the container tests, and run by
// `make openbao-test`, which starts the throwaway server and stops it after. The fake-server tests of the reader stay in station/secrets.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

const baoFake = "test-only-not-a-secret"

// baoServer is the throwaway OpenBao and the client the test sets it up with, as its root.
type baoServer struct {
	t      *testing.T
	addr   string
	client *httpclient.Client
}

func newBao(t *testing.T) *baoServer {
	t.Helper()
	c, err := httpclient.New(10*time.Second, httpclient.WithAllowedRange(httpclient.Range{Name: "test", Prefix: netip.MustParsePrefix("127.0.0.0/8")}))
	if err != nil {
		t.Fatal(err)
	}
	return &baoServer{t: t, addr: testlib.NeedOpenBao(t), client: c}
}

// do calls the API as the root and returns the answer's JSON.
func (s *baoServer) do(ctx context.Context, method, path string, in any) map[string]any {
	s.t.Helper()
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			s.t.Fatal(err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.addr+path, body)
	if err != nil {
		s.t.Fatal(err)
	}
	req.Header.Set("X-Vault-Token", testlib.OpenBaoRootToken)
	resp, err := s.client.Do(ctx, req)
	if err != nil {
		s.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil {
			s.t.Error(cerr)
		}
	}()
	raw, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode/100 != 2 {
		s.t.Fatalf("%s %s: status %d, %v", method, path, resp.StatusCode, err)
	}
	out := map[string]any{}
	if len(raw) > 0 {
		if err = json.Unmarshal(raw, &out); err != nil {
			s.t.Fatal(err)
		}
	}
	return out
}

func baoDig(m map[string]any, path ...string) string {
	for _, p := range path[:len(path)-1] {
		next, ok := m[p].(map[string]any)
		if !ok {
			return ""
		}
		m = next
	}
	s, _ := m[path[len(path)-1]].(string)
	return s
}

// setUp mounts a version 1 engine, writes a secret to each engine and one the policy does not reach, and makes the policy, a token
// and an AppRole that hold it. It returns the files a store's login reads.
func (s *baoServer) setUp(ctx context.Context) (tokenFile, roleIDFile, secretIDFile string) {
	s.t.Helper()
	s.do(ctx, http.MethodPost, "/v1/sys/mounts/kv1", map[string]any{"type": "kv", "options": map[string]string{"version": "1"}})
	s.do(ctx, http.MethodPost, "/v1/secret/data/apps/harbor", map[string]any{"data": map[string]any{"password": baoFake, "count": 3}})
	s.do(ctx, http.MethodPost, "/v1/secret/data/apps/private", map[string]any{"data": map[string]any{"password": baoFake}})
	s.do(ctx, http.MethodPost, "/v1/kv1/apps/harbor", map[string]any{"password": baoFake})
	s.do(ctx, http.MethodPut, "/v1/sys/policies/acl/harbor-reader", map[string]any{
		"policy": `path "secret/data/apps/harbor" { capabilities = ["read"] }
path "kv1/apps/harbor" { capabilities = ["read"] }`})
	tok := s.do(ctx, http.MethodPost, "/v1/auth/token/create", map[string]any{"policies": []string{"harbor-reader"}, "ttl": "1h"})
	s.do(ctx, http.MethodPost, "/v1/sys/auth/approle", map[string]any{"type": "approle"})
	s.do(ctx, http.MethodPost, "/v1/auth/approle/role/ci", map[string]any{"token_policies": []string{"harbor-reader"}, "token_ttl": "1h"})
	roleID := baoDig(s.do(ctx, http.MethodGet, "/v1/auth/approle/role/ci/role-id", nil), "data", "role_id")
	secretID := baoDig(s.do(ctx, http.MethodPost, "/v1/auth/approle/role/ci/secret-id", nil), "data", "secret_id")
	dir := s.t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text+"\n"), 0o600); err != nil {
			s.t.Fatal(err)
		}
		return p
	}
	return write("token", baoDig(tok, "auth", "client_token")), write("role-id", roleID), write("secret-id", secretID)
}

func (s *baoServer) reader(login secrets.VaultLogin, mount string, version int) secrets.Reader {
	s.t.Helper()
	r, err := secrets.NewVaultReader(secrets.VaultConfig{Address: s.addr, Mount: mount, KVVersion: version, Login: login, Client: s.client, Clock: clock.Real()})
	if err != nil {
		s.t.Fatal(err)
	}
	return r
}

// The Station's Vault reader against a real server: both engine versions, both logins, a policy that denies, a missing secret.
func TestTheVaultReaderAgainstARealOpenBao(t *testing.T) {
	s := newBao(t)
	tokenFile, roleIDFile, secretIDFile := s.setUp(t.Context())
	logins := map[string]secrets.VaultLogin{
		"token file": {TokenFile: tokenFile},
		"AppRole":    {RoleIDFile: roleIDFile, SecretIDFile: secretIDFile},
	}
	engines := map[string]struct {
		mount   string
		version int
	}{"KV v2": {"secret", 2}, "KV v1": {"kv1", 1}}
	for lname, login := range logins {
		for ename, e := range engines {
			r := s.reader(login, e.mount, e.version)
			if v, err := r.Read(t.Context(), "apps/harbor", "password"); err != nil || v != baoFake {
				t.Errorf("%s, %s: %q, %v", lname, ename, v, err)
			}
			for _, key := range []string{"apps/private", "apps/absent"} {
				if v, err := r.Read(t.Context(), key, "password"); !errors.Is(err, secrets.ErrReaderNotFound) || v != "" {
					t.Errorf("%s, %s, %s (denied by policy or missing): %q, %v", lname, ename, key, v, err)
				}
			}
			if _, err := r.Read(t.Context(), "apps/harbor", "absent"); !errors.Is(err, secrets.ErrReaderNotFound) {
				t.Errorf("%s, %s, a field that is not there: %v", lname, ename, err)
			}
		}
	}
	if v, err := s.reader(logins["token file"], "secret", 2).Read(t.Context(), "apps/harbor", "count"); err != nil || v != "3" {
		t.Errorf("a number is read as JSON text: %q, %v", v, err)
	}
}

// A token the server does not know is refused by the real server too, and the reader says only that the secret is not found.
func TestARealOpenBaoRefusingTheTokenIsNotFound(t *testing.T) {
	s := newBao(t)
	bad := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(bad, []byte("test-only-no-such-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.reader(secrets.VaultLogin{TokenFile: bad}, "secret", 2).Read(t.Context(), "apps/harbor", "password"); !errors.Is(err, secrets.ErrReaderNotFound) {
		t.Fatalf("a token the server refuses: %v", err)
	}
}
