package secrets

import (
	"context"
	"errors"
	"slices"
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

// wideCeiling is a ceiling that allows every store, key, use and destination, for the tests that are about something else.
func wideCeiling(t *testing.T) Ceiling {
	t.Helper()
	return mustCeiling(t, Rule{Stores: []string{"*"}, Keys: []string{"*"}, Uses: []Use{UseEnv, UseGit, UseRegistry}, Hosts: []string{"*"}})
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
		{"a store the ceiling does not name", gitRequest("other", "deploy-a", "git.example.invalid", "/acme/x", "git.example.invalid"), ErrNotAllowed},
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

// oneKeyReader holds exactly one key, so a test can tell a refusal that says nothing about the key from an answer that does.
type oneKeyReader struct {
	key   string
	reads int
}

func (r *oneKeyReader) Read(_ context.Context, key, _ string) (string, error) {
	r.reads++
	if key != r.key {
		return "", ErrReaderNotFound
	}
	return "test-only-not-a-secret", nil
}

func TestTheCeilingRefusesAKeyThePlatformAllowed(t *testing.T) {
	reader := &oneKeyReader{key: "prod/token"}
	layer := NewLayer(map[string]Reader{"files": reader}, mustCeiling(t, Rule{Stores: []string{"files"}, Keys: []string{"ci/*"}, Uses: []Use{UseEnv}}))
	env := func(key string) Request {
		return Request{Ref: keys.SecretRef{Store: "files", Key: key}, Use: UseEnv}
	}
	// "prod/token" is the one key the store holds and "prod/missing" is not there: the ceiling gives the same answer for both, so the
	// answer says nothing about what exists. Neither reaches the reader.
	for _, key := range []string{"prod/token", "prod/missing", "ci/deep/token"} {
		if _, err := layer.Resolve(t.Context(), env(key)); !slices.Contains([]error{ErrNotAllowed}, err) { // the exact refusal, not one that wraps it
			t.Fatalf("%q must be refused by the ceiling alone, got %v", key, err)
		}
	}
	if reader.reads != 0 {
		t.Fatalf("a refused request reached the reader %d times", reader.reads)
	}
	// A key the ceiling allows is read, and a missing one then says so.
	if _, err := layer.Resolve(t.Context(), env("ci/token")); !errors.Is(err, ErrNotFound) || reader.reads != 1 {
		t.Fatalf("an allowed key is asked for: %v, reads %d", err, reader.reads)
	}
}

func TestTheCeilingComesBeforeTheCheckThatAStoreExists(t *testing.T) {
	reader := &oneKeyReader{key: "k"}
	layer := NewLayer(map[string]Reader{"files": reader}, mustCeiling(t, Rule{Stores: []string{"files", "absent"}, Keys: []string{"*"}, Uses: []Use{UseEnv}}))
	req := func(store string) Request { return Request{Ref: keys.SecretRef{Store: store, Key: "k"}, Use: UseEnv} }
	// A store the ceiling does not name looks the same whether or not this Station has it.
	for _, store := range []string{"files-two", "other"} {
		if _, err := layer.Resolve(t.Context(), req(store)); !errors.Is(err, ErrNotAllowed) {
			t.Fatalf("%q: %v", store, err)
		}
	}
	if _, err := layer.Resolve(t.Context(), req("absent")); !errors.Is(err, ErrUnknownStore) || reader.reads != 0 {
		t.Fatalf("a store the ceiling names and the Station lacks is unknown: %v", err)
	}
}

func TestACredentialCannotBeAskedForAsAnEnvironmentValueToSkipTheDestinationCheck(t *testing.T) {
	reader := &oneKeyReader{key: "deploy"}
	layer := NewLayer(map[string]Reader{"files": reader}, mustCeiling(t, Rule{Stores: []string{"files"}, Keys: []string{"deploy"}, Uses: []Use{UseGit}, Hosts: []string{"git.example.invalid"}}))
	for _, use := range []Use{UseEnv, UseRegistry} {
		_, err := layer.Resolve(t.Context(), Request{Ref: keys.SecretRef{Store: "files", Key: "deploy"}, Use: use, Host: "git.example.invalid", Port: "443", Hosts: []string{"git.example.invalid"}})
		if !errors.Is(err, ErrNotAllowed) || reader.reads != 0 {
			t.Fatalf("use %s is not the use the ceiling gave the key: %v, reads %d", use, err, reader.reads)
		}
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

func TestAWideCeilingStillHoldsTheEntrysList(t *testing.T) {
	spy := &spyReader{}
	layer := NewLayer(map[string]Reader{"files": spy}, wideCeiling(t))
	if _, err := layer.Resolve(t.Context(), gitRequest("files", "k", "git.example.invalid", "/a", "git.example.invalid")); err != nil {
		t.Fatalf("the entry's own list allows it: %v", err)
	}
	if _, err := layer.Resolve(t.Context(), gitRequest("files", "k", "evil.example.invalid", "/a", "git.example.invalid")); !errors.Is(err, ErrDestination) {
		t.Fatalf("a credential still goes nowhere its list does not name: %v", err)
	}
}

func TestACeilingRuleThatIsIncompleteIsRefused(t *testing.T) {
	for name, r := range map[string]Rule{
		"no stores":                 {Keys: []string{"*"}, Uses: []Use{UseEnv}},
		"no keys":                   {Stores: []string{"*"}, Uses: []Use{UseEnv}},
		"no use":                    {Stores: []string{"*"}, Keys: []string{"*"}},
		"a use that is not one":     {Stores: []string{"*"}, Keys: []string{"*"}, Uses: []Use{"x"}},
		"git without hosts":         {Stores: []string{"*"}, Keys: []string{"*"}, Uses: []Use{UseGit}},
		"a host that is no host":    {Stores: []string{"*"}, Keys: []string{"*"}, Uses: []Use{UseGit}, Hosts: []string{"a b"}},
		"a glob that is broken":     {Stores: []string{"["}, Keys: []string{"*"}, Uses: []Use{UseEnv}},
		"a wildcard host name":      {Stores: []string{"*"}, Keys: []string{"*"}, Uses: []Use{UseGit}, Hosts: []string{"*.example.invalid"}},
		"a host with an underscore": {Stores: []string{"*"}, Keys: []string{"*"}, Uses: []Use{UseGit}, Hosts: []string{"a_b.example.invalid"}},
	} {
		if _, err := NewCeiling([]Rule{r}); !errors.Is(err, ErrBadRule) {
			t.Errorf("%s: expected ErrBadRule, got %v", name, err)
		}
	}
}
