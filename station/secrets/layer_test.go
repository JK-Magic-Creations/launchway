package secrets

import (
	"context"
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
)

// spyReader answers every key with a fixed fake value and counts the reads.
type spyReader struct{ reads int }

func (s *spyReader) Read(context.Context, string, string) (string, error) {
	s.reads++
	return "test-only-not-a-secret", nil
}

func gitRequest(store, key, host, path string, entry ...string) Request {
	return Request{Ref: keys.SecretRef{Store: store, Key: key}, Use: UseGit, Host: host, Port: "443", Path: path, Hosts: entry}
}

func mustCeiling(t *testing.T, rules ...Rule) Ceiling {
	t.Helper()
	c, err := NewCeiling(rules)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestARefusedRequestReadsNothing(t *testing.T) {
	ceiling := mustCeiling(t, Rule{Stores: []string{"files"}, Keys: []string{"deploy-*"}, Uses: []Use{UseGit, UseEnv}, Hosts: []string{"git.example.invalid/acme"}})
	cases := []struct {
		name string
		req  Request
		want error
	}{
		{"no store", gitRequest("", "deploy-a", "git.example.invalid", "/acme/x", "git.example.invalid"), ErrInvalidReference},
		{"a store that is not configured", gitRequest("other", "deploy-a", "git.example.invalid", "/acme/x", "git.example.invalid"), ErrUnknownStore},
		{"a key outside the ceiling", gitRequest("files", "admin", "git.example.invalid", "/acme/x", "git.example.invalid"), ErrNotAllowed},
		{"a key below a slash", gitRequest("files", "deploy-a/b", "git.example.invalid", "/acme/x", "git.example.invalid"), ErrNotAllowed},
		{"a use the ceiling lacks", Request{Ref: keys.SecretRef{Store: "files", Key: "deploy-a"}, Use: UseRegistry, Host: "git.example.invalid", Port: "443", Hosts: []string{"git.example.invalid"}}, ErrNotAllowed},
		{"a use that is not one", Request{Ref: keys.SecretRef{Store: "files", Key: "deploy-a"}, Use: "other"}, ErrInvalidUse},
		{"no address for a sent credential", Request{Ref: keys.SecretRef{Store: "files", Key: "deploy-a"}, Use: UseGit, Hosts: []string{"git.example.invalid"}}, ErrNoDestination},
		{"a host outside the ceiling", gitRequest("files", "deploy-a", "evil.example.invalid", "/acme/x", "evil.example.invalid"), ErrNotAllowed},
		{"a path outside the ceiling's prefix", gitRequest("files", "deploy-a", "git.example.invalid", "/other/x", "git.example.invalid"), ErrNotAllowed},
		{"an address the entry's list lacks", gitRequest("files", "deploy-a", "git.example.invalid", "/acme/x", "another.example.invalid"), ErrDestination},
		{"an entry with no list", gitRequest("files", "deploy-a", "git.example.invalid", "/acme/x"), ErrDestination},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spy := &spyReader{}
			_, err := NewLayer(map[string]Reader{"files": spy}, ceiling).Resolve(t.Context(), tc.req)
			if !errors.Is(err, tc.want) || !errors.Is(err, ErrRefused) {
				t.Fatalf("expected the refusal %v, got %v", tc.want, err)
			}
			if spy.reads != 0 {
				t.Fatalf("a refused request reached a reader %d times", spy.reads)
			}
		})
	}
}

func TestTheCeilingRefusesAKeyThePlatformAllowed(t *testing.T) {
	spy := &spyReader{}
	layer := NewLayer(map[string]Reader{"files": spy}, mustCeiling(t, Rule{Stores: []string{"files"}, Keys: []string{"ci/*"}, Uses: []Use{UseEnv}}))
	env := func(key string) Request {
		return Request{Ref: keys.SecretRef{Store: "files", Key: key}, Use: UseEnv}
	}
	if _, err := layer.Resolve(t.Context(), env("ci/token")); err != nil {
		t.Fatalf("a key the ceiling lists is read: %v", err)
	}
	// The same answer for a key that exists and one that does not: the refusal says nothing about the secret.
	for _, key := range []string{"prod/token", "ci/deep/token", "missing"} {
		if _, err := layer.Resolve(t.Context(), env(key)); !errors.Is(err, ErrNotAllowed) {
			t.Fatalf("%q must be refused by the ceiling alone, got %v", key, err)
		}
	}
	if spy.reads != 1 {
		t.Fatalf("only the allowed key was read, got %d reads", spy.reads)
	}
}

func TestACredentialGoesOnlyWhereBothListsAllow(t *testing.T) {
	const host = "git.example.invalid"
	cases := []struct {
		name           string
		ceiling, entry []string
		path           string
		wantErr        error
		wantScope      string
	}{
		{"both name the host", []string{host}, []string{host}, "/a/b", nil, ""},
		{"the ceiling is wider", []string{"*"}, []string{host}, "/a/b", nil, ""},
		{"only the entry names it", []string{"other.example.invalid"}, []string{host}, "/a/b", ErrNotAllowed, ""},
		{"only the ceiling names it", []string{host}, []string{"other.example.invalid"}, "/a/b", ErrDestination, ""},
		{"the ceiling's prefix narrows the scope", []string{host + "/acme"}, []string{host}, "/acme/app", nil, "/acme"},
		{"the entry's prefix narrows the scope", []string{host}, []string{host + "/acme/app"}, "/acme/app/x", nil, "/acme/app"},
		{"the narrower of two prefixes", []string{host + "/acme"}, []string{host + "/acme/app"}, "/acme/app", nil, "/acme/app"},
		{"outside the entry's prefix", []string{"*"}, []string{host + "/acme"}, "/other", ErrDestination, ""},
		{"a sibling of the prefix", []string{host + "/acme"}, []string{host}, "/acme-evil/x", ErrNotAllowed, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spy := &spyReader{}
			layer := NewLayer(map[string]Reader{"files": spy}, mustCeiling(t, Rule{Stores: []string{"*"}, Keys: []string{"*"}, Uses: []Use{UseGit}, Hosts: tc.ceiling}))
			g, err := layer.Resolve(t.Context(), gitRequest("files", "deploy", host, tc.path, tc.entry...))
			if !errors.Is(err, tc.wantErr) || (tc.wantErr == nil && g.Scope != tc.wantScope) || (tc.wantErr != nil && spy.reads != 0) {
				t.Fatalf("expected %v and scope %q, got %v and %q (reads %d)", tc.wantErr, tc.wantScope, err, g.Scope, spy.reads)
			}
		})
	}
}

func TestAllowAllStillHoldsTheEntrysList(t *testing.T) {
	spy := &spyReader{}
	layer := NewLayer(map[string]Reader{"files": spy}, AllowAll())
	if _, err := layer.Resolve(t.Context(), gitRequest("files", "k", "git.example.invalid", "/a", "git.example.invalid")); err != nil {
		t.Fatalf("the entry's own list allows it: %v", err)
	}
	if _, err := layer.Resolve(t.Context(), gitRequest("files", "k", "evil.example.invalid", "/a", "git.example.invalid")); !errors.Is(err, ErrDestination) {
		t.Fatalf("a credential still goes nowhere its list does not name: %v", err)
	}
}

func TestACeilingRuleThatIsIncompleteIsRefused(t *testing.T) {
	for name, r := range map[string]Rule{
		"no stores":              {Keys: []string{"*"}, Uses: []Use{UseEnv}},
		"no keys":                {Stores: []string{"*"}, Uses: []Use{UseEnv}},
		"no use":                 {Stores: []string{"*"}, Keys: []string{"*"}},
		"a use that is not one":  {Stores: []string{"*"}, Keys: []string{"*"}, Uses: []Use{"x"}},
		"git without hosts":      {Stores: []string{"*"}, Keys: []string{"*"}, Uses: []Use{UseGit}},
		"a host that is no host": {Stores: []string{"*"}, Keys: []string{"*"}, Uses: []Use{UseGit}, Hosts: []string{"a b"}},
		"a glob that is broken":  {Stores: []string{"["}, Keys: []string{"*"}, Uses: []Use{UseEnv}},
	} {
		if _, err := NewCeiling([]Rule{r}); !errors.Is(err, ErrBadRule) {
			t.Errorf("%s: expected ErrBadRule, got %v", name, err)
		}
	}
}
