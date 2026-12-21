package kubernetes

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// manifestOf is the digest the registry's manifest has, which Pull must return.
func manifestOf(body []byte) string {
	sum := sha256.Sum256(body)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// pullFrom returns an executor whose registry is the test server, over https on the loopback address.
func pullFrom(t *testing.T, srv *httptest.Server) *Executor {
	t.Helper()
	e, _, _ := testExecutor(t, nil, newFakeHost(t), nil)
	e.registry = registryClient(t, srv)
	e.registryBase = func(string) string { return srv.URL }
	return e
}

func TestPullReturnsTheDigestOfTheManifestTheTagNames(t *testing.T) {
	manifest := []byte(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.index.v1+json"}`)
	srv := registryServer(t, manifest, false)
	got, err := pullFrom(t, srv).Pull(t.Context(), "registry.test/team/app:1.0")
	if err != nil {
		t.Fatal(err)
	}
	if got != manifestOf(manifest) {
		t.Errorf("digest %s: want the digest of the manifest %s", got, manifestOf(manifest))
	}
}

func TestPullGetsAnAnonymousTokenWhenTheRegistryAsksForOne(t *testing.T) {
	manifest := []byte(`{"schemaVersion":2}`)
	srv := registryServer(t, manifest, true)
	got, err := pullFrom(t, srv).Pull(t.Context(), "registry.test/team/app:1.0")
	if err != nil {
		t.Fatal(err)
	}
	if got != manifestOf(manifest) {
		t.Errorf("digest %s: want the digest of the manifest", got)
	}
}

func TestAnImageGivenWithADigestIsItsOwnDigest(t *testing.T) {
	digest := "sha256:" + strings.Repeat("c", 64)
	e, _, _ := testExecutor(t, nil, newFakeHost(t), nil)
	got, err := e.Pull(t.Context(), "registry.test/team/app@"+digest)
	if err != nil || got != digest {
		t.Errorf("got %s (%v): want the digest given, with no request to a registry", got, err)
	}
}

func TestARegistryDigestThatIsNotTheManifestsIsAnError(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.Header().Set("Docker-Content-Digest", "sha256:"+strings.Repeat("d", 64))
		respond(t, w, []byte(`{"schemaVersion":2}`))
	}))
	t.Cleanup(srv.Close)
	if _, err := pullFrom(t, srv).Pull(t.Context(), "registry.test/team/app:1.0"); !errors.Is(err, ErrPull) {
		t.Errorf("err %v: want the mismatch refused", err)
	}
}

func TestARegistryThatNeedsALoginAndGivesNoAnonymousTokenIsRefused(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="private"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)
	_, err := pullFrom(t, srv).Pull(t.Context(), "registry.test/team/app:1.0")
	if !errors.Is(err, ErrPull) || !errors.Is(err, ErrRegistryLogin) || errors.Is(err, ErrRegistryUnreachable) {
		t.Errorf("err %v: want a refusal that names the login and does not say the registry was unreachable", err)
	}
}

func TestDockerHubNamesResolveToTheHubRegistryAndLibrary(t *testing.T) {
	cases := map[string][2]string{
		"alpine":                   {"registry-1.docker.io", "library/alpine"},
		"docker.io/library/alpine": {"registry-1.docker.io", "library/alpine"},
		"docker.io/team/app":       {"registry-1.docker.io", "team/app"},
		"ghcr.io/team/app":         {"ghcr.io", "team/app"},
		"localhost:5000/team/app":  {"localhost:5000", "team/app"},
	}
	for name, want := range cases {
		host, repo := registryName(name)
		if host != want[0] || repo != want[1] {
			t.Errorf("%s: got %s %s, want %s %s", name, host, repo, want[0], want[1])
		}
	}
}

// TestARegistryReachedOverPlainHTTPIsRefused checks that a registry the executor would reach over http is refused before any request.
func TestARegistryReachedOverPlainHTTPIsRefused(t *testing.T) {
	e, _, _ := testExecutor(t, nil, newFakeHost(t), nil)
	e.registryBase = func(host string) string { return "http://" + host }
	if _, err := e.Pull(t.Context(), "registry.test/team/app:1.0"); !errors.Is(err, errNotHTTPS) {
		t.Errorf("err %v: want ErrPull for a registry reached over http", err)
	}
}

// TestATokenServiceReachedOverPlainHTTPIsRefused checks that a registry which names an http token service is refused.
func TestATokenServiceReachedOverPlainHTTPIsRefused(t *testing.T) {
	srv := challengeServer(t, `Bearer realm="http://127.0.0.1:9/token",service="registry.test"`)
	_, err := pullFrom(t, srv).Pull(t.Context(), "registry.test/team/app:1.0")
	if !errors.Is(err, ErrPull) || !errors.Is(err, errNotHTTPS) {
		t.Errorf("err %v: want ErrPull for a token service over http", err)
	}
}

// TestATokenServiceThatIsNotTrustedIsRefused checks that a registry cannot send the Station to a token service on another host, unless
// the pair is trusted.
func TestATokenServiceThatIsNotTrustedIsRefused(t *testing.T) {
	srv := challengeServer(t, `Bearer realm="https://evil.example.test/token",service="registry.test"`)
	_, err := pullFrom(t, srv).Pull(t.Context(), "registry.test/team/app:1.0")
	if !errors.Is(err, ErrPull) || !errors.Is(err, errUntrusted) {
		t.Errorf("err %v: want ErrPull for a token service the Station does not trust", err)
	}
}

// TestTheTokenServicesTheStationTrusts checks the pairs: a registry's own host, the built-in Docker Hub pair, and the configured pairs.
func TestTheTokenServicesTheStationTrusts(t *testing.T) {
	e, _, _ := testExecutor(t, nil, newFakeHost(t), func(c *Config) {
		c.TokenServices = []TokenService{{Registry: "registry.test", AuthHost: "auth.test"}}
	})
	cases := []struct {
		registry, token string
		want            bool
	}{
		{"registry.test", "registry.test", true},
		{"registry-1.docker.io", "auth.docker.io", true},
		{"registry.test", "auth.test", true},
		{"registry.test", "auth.docker.io", false},
		{"other.test", "auth.test", false},
		{"registry.test", "evil.example.test", false},
	}
	for _, c := range cases {
		if got := e.tokenServiceAllowed(c.registry, c.token); got != c.want {
			t.Errorf("registry %s, token service %s: allowed %v, want %v", c.registry, c.token, got, c.want)
		}
	}
}

// challengeServer is a registry over https that asks every request for a login with the challenge given.
func challengeServer(t *testing.T, challenge string) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", challenge)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestPullTellsWhatToDoWhenTheRegistryCannotBeReached(t *testing.T) {
	srv := registryServer(t, []byte(`{}`), false)
	e := pullFrom(t, srv)
	srv.Close()
	_, err := e.Pull(t.Context(), "registry.test/team/app:1.0")
	if !errors.Is(err, ErrPull) {
		t.Fatalf("error %v: want ErrPull", err)
	}
	if !errors.Is(err, ErrRegistryUnreachable) {
		t.Errorf("error %v: want ErrRegistryUnreachable, which tells what to do", err)
	}
}

// statusRegistry is a registry over https that asks for a token, whose token service answers tokenStatus, and whose manifest endpoint
// answers manifestStatus to a request that carries the token.
func statusRegistry(t *testing.T, tokenStatus, manifestStatus int) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/v2/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="`+srv.URL+`/token",service="registry.test"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(manifestStatus)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
		if tokenStatus != http.StatusOK {
			w.WriteHeader(tokenStatus)
			return
		}
		respond(t, w, []byte(`{"token":"t"}`))
	})
	srv = httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// Only a 401 or 403 means the registry wants a login. A token service that is overloaded or broken (429, 5xx) is a registry that could
// not be asked, which the operator may retry or allow, and not one that refuses the Station.
func TestOnlyAnAnswerOf401Or403FromTheTokenServiceIsALoginRefusal(t *testing.T) {
	for status, login := range map[int]bool{401: true, 403: true, 429: false, 500: false, 502: false, 503: false} {
		_, err := pullFrom(t, statusRegistry(t, status, 200)).Pull(t.Context(), "registry.test/team/app:1.0")
		if !errors.Is(err, ErrPull) || errors.Is(err, ErrRegistryLogin) != login || errors.Is(err, ErrRegistryUnreachable) == login {
			t.Errorf("token service %d: error %v: login %v, want %v and the other fault otherwise", status, err, errors.Is(err, ErrRegistryLogin), login)
		}
	}
}

// A registry that gives a token and then refuses the manifest with 401 or 403 wants a login too; any other status is a plain refusal.
func TestAManifestRefusedWith401Or403AfterATokenIsALoginRefusal(t *testing.T) {
	for status, login := range map[int]bool{401: true, 403: true, 404: false, 500: false} {
		_, err := pullFrom(t, statusRegistry(t, 200, status)).Pull(t.Context(), "registry.test/team/app:1.0")
		if !errors.Is(err, ErrPull) || errors.Is(err, ErrRegistryLogin) != login {
			t.Errorf("manifest %d: error %v: login %v, want %v", status, err, errors.Is(err, ErrRegistryLogin), login)
		}
	}
}
