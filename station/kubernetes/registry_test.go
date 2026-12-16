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

// pullFrom returns an executor whose registry is the test server, over plain http on the loopback address.
func pullFrom(t *testing.T, srv *httptest.Server) *Executor {
	t.Helper()
	e, _, _ := testExecutor(t, nil, newFakeHost(t), nil)
	e.registry = registryClient(t)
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
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="private"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)
	_, err := pullFrom(t, srv).Pull(t.Context(), "registry.test/team/app:1.0")
	if !errors.Is(err, ErrPull) {
		t.Errorf("err %v: want a refusal that names the login", err)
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
