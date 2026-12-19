package secrets

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// fakeKube answers the one call of the Kubernetes API the reader makes: a GET of a Secret.
type fakeKube struct {
	mu      sync.Mutex
	paths   []string
	auth    []string
	status  int // when not 0, the answer to every call
	secrets map[string]map[string]string
}

func (f *fakeKube) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paths = append(f.paths, r.URL.EscapedPath())
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	if f.status != 0 {
		serve(w, f.status, `{"kind":"Status","message":"`+vaultMarker+`"}`)
		return
	}
	for path, data := range f.secrets {
		if r.URL.Path != "/api/v1/namespaces/"+path[:strings.Index(path, "/")]+"/secrets/"+path[strings.Index(path, "/")+1:] {
			continue
		}
		enc := make(map[string]string, len(data))
		for k, v := range data {
			enc[k] = base64.StdEncoding.EncodeToString([]byte(v))
		}
		body, err := json.Marshal(map[string]any{"data": enc})
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		serve(w, http.StatusOK, string(body))
		return
	}
	serve(w, http.StatusNotFound, `{"kind":"Status","message":"`+vaultMarker+`"}`)
}

func kubeReader(t *testing.T, f *fakeKube, secrets ...string) (*KubernetesReader, string) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	tok := tokenFile(t, "test-only-service-account-token")
	if len(secrets) == 0 {
		secrets = []string{"ci/harbor"}
	}
	r, err := NewKubernetesReader(KubernetesConfig{Address: strings.Replace(srv.URL, "http://", "https://", 1), TokenFile: tok, Secrets: secrets, Client: loopbackClient(t)})
	if err != nil {
		t.Fatal(err)
	}
	// The fake speaks plain HTTP on loopback, so the reader's https address is rewritten back for the test.
	r.cfg.Address = srv.URL
	return r, tok
}

func TestAKubernetesSecretIsReadWithThePodsTokenAndDecoded(t *testing.T) {
	f := &fakeKube{secrets: map[string]map[string]string{"ci/harbor": {"password": "test-only-not-a-secret", "other": "x"}}}
	r, tok := kubeReader(t, f)
	if v, err := r.Read(t.Context(), "ci/harbor", "password"); err != nil || v != "test-only-not-a-secret" {
		t.Fatalf("%q, %v", v, err)
	}
	if f.paths[0] != "/api/v1/namespaces/ci/secrets/harbor" || f.auth[0] != "Bearer test-only-service-account-token" {
		t.Fatalf("asked %v with %v", f.paths, f.auth)
	}
	// The token is read at every request: Kubernetes rotates it.
	if err := os.WriteFile(tok, []byte("test-only-rotated-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Read(t.Context(), "ci/harbor", "other"); err != nil {
		t.Fatal(err)
	}
	if f.auth[1] != "Bearer test-only-rotated-token" {
		t.Fatalf("a rotated token was not used: %v", f.auth)
	}
}

// Only the Secrets the store entry names are read, and the API is not asked about any other, so the answer does not tell whether it exists.
func TestOnlyTheSecretsOfTheStoreEntryAreRead(t *testing.T) {
	f := &fakeKube{secrets: map[string]map[string]string{
		"ci/harbor": {"password": "test-only-not-a-secret"}, "ci/other": {"password": "test-only-not-a-secret"}, "kube-system/harbor": {"password": "test-only-not-a-secret"},
	}}
	r, _ := kubeReader(t, f)
	for _, k := range []string{"ci/other", "kube-system/harbor", "harbor", "ci/harbor/x", "ci/", "/harbor", "CI/harbor", "ci/../harbor", "ci/%2e%2e", ""} {
		if _, err := r.Read(t.Context(), k, "password"); !sameCause(err, ErrReaderNotFound) {
			t.Errorf("%q: %v", k, err)
		}
	}
	for _, field := range []string{"", "pass/word", "../x", strings.Repeat("a", 300)} {
		if _, err := r.Read(t.Context(), "ci/harbor", field); !sameCause(err, ErrReaderNotFound) {
			t.Errorf("field %q: %v", field, err)
		}
	}
	if len(f.paths) != 0 {
		t.Fatalf("the API was asked about what the list does not hold: %v", f.paths)
	}
}

func TestAMissingKeyAndARefusalAreNotFoundAndAnOutageIsUnavailable(t *testing.T) {
	f := &fakeKube{secrets: map[string]map[string]string{"ci/harbor": {"password": "test-only-not-a-secret"}}}
	r, _ := kubeReader(t, f, "ci/harbor", "ci/absent")
	for _, c := range [][2]string{{"ci/harbor", "nothing"}, {"ci/absent", "password"}} {
		if _, err := r.Read(t.Context(), c[0], c[1]); !sameCause(err, ErrReaderNotFound) {
			t.Errorf("%v: %v", c, err)
		}
	}
	for status, want := range map[int]error{
		http.StatusUnauthorized: ErrReaderUnavailable, http.StatusForbidden: ErrReaderUnavailable, http.StatusNotFound: ErrReaderNotFound,
		http.StatusBadRequest: ErrReaderNotFound, http.StatusTooManyRequests: ErrReaderUnavailable, http.StatusServiceUnavailable: ErrReaderUnavailable,
		http.StatusInternalServerError: ErrReaderUnavailable,
	} {
		g := &fakeKube{status: status}
		rr, _ := kubeReader(t, g)
		if _, err := rr.Read(t.Context(), "ci/harbor", "password"); !sameCause(err, want) {
			t.Errorf("status %d: %v, want exactly %v (no text of the API's answer)", status, err, want)
		}
	}
}

func TestADataKeyThatIsNotBase64OrANonObjectAnswerIsUnavailable(t *testing.T) {
	for name, body := range map[string]string{"not base64": `{"data":{"password":"***"}}`, "trailing bits set": `{"data":{"password":"YR=="}}`, "not json": `nonsense`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { serve(w, http.StatusOK, body) }))
		t.Cleanup(srv.Close)
		r, err := NewKubernetesReader(KubernetesConfig{Address: "https://x.example.invalid", TokenFile: tokenFile(t, "test-only-token-file"), Secrets: []string{"ci/harbor"}, Client: loopbackClient(t)})
		if err != nil {
			t.Fatal(err)
		}
		r.cfg.Address = srv.URL
		if _, err = r.Read(t.Context(), "ci/harbor", "password"); !sameCause(err, ErrReaderUnavailable) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAMissingServiceAccountTokenIsAnUnavailableStore(t *testing.T) {
	f := &fakeKube{}
	r, _ := kubeReader(t, f)
	r.cfg.TokenFile = filepath.Join(t.TempDir(), "missing")
	if _, err := r.Read(t.Context(), "ci/harbor", "password"); !sameCause(err, ErrReaderUnavailable) || len(f.paths) != 0 {
		t.Fatalf("%v, asked %v", err, f.paths)
	}
}

func TestAKubernetesStoreWithTheWrongSettingsIsRefused(t *testing.T) {
	base := KubernetesConfig{Address: "https://kubernetes.example.invalid", Secrets: []string{"ci/harbor"}, Client: loopbackClient(t)}
	for name, mutate := range map[string]func(*KubernetesConfig){
		"no Secrets":                 func(c *KubernetesConfig) { c.Secrets = nil },
		"a Secret with no namespace": func(c *KubernetesConfig) { c.Secrets = []string{"harbor"} },
		"a wildcard":                 func(c *KubernetesConfig) { c.Secrets = []string{"ci/*"} },
		"an upper-case name":         func(c *KubernetesConfig) { c.Secrets = []string{"ci/Harbor"} },
		"an address that is http":    func(c *KubernetesConfig) { c.Address = "http://k" },
		"an address with a password": func(c *KubernetesConfig) { c.Address = "https://u:p@k" },
		"no client":                  func(c *KubernetesConfig) { c.Client = nil },
	} {
		cfg := base
		mutate(&cfg)
		if _, err := NewKubernetesReader(cfg); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := NewKubernetesReader(KubernetesConfig{Secrets: []string{"ci/harbor"}, Client: loopbackClient(t)}); err != nil {
		t.Errorf("the in-cluster defaults: %v", err)
	}
}

// A store entry of kind kubernetes needs its Secrets, takes no field of another kind, and reaches a private API only through allow_networks.
func TestAKubernetesStoreEntryIsOpenedByItsFile(t *testing.T) {
	f := &fakeKube{secrets: map[string]map[string]string{"ci/harbor": {"password": "test-only-not-a-secret"}}}
	srv := httptest.NewTLSServer(f)
	t.Cleanup(srv.Close)
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pemOf(t, srv), 0o600); err != nil {
		t.Fatal(err)
	}
	tok := tokenFile(t, "test-only-service-account-token")
	write := func(extra string) string {
		body := `{"stores":[{"name":"kube","kind":"kubernetes","address":"` + srv.URL + `","ca_file":"` + ca + `","token_file":"` + tok + `","secrets":["ci/harbor"]` + extra + `}]}`
		return writeConfig(t, 0o600, body)
	}
	opts := StoreOptions{Clock: clock.NewFake(time.Now())}
	closed, err := LoadStores(write(""), opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = closed["kube"].Read(t.Context(), "ci/harbor", "password"); !sameCause(err, ErrReaderUnavailable) {
		t.Fatalf("a loopback API with no allow list: %v", err)
	}
	open, err := LoadStores(write(`,"allow_networks":["127.0.0.0/8"]`), opts)
	if err != nil {
		t.Fatal(err)
	}
	if v, rerr := open["kube"].Read(t.Context(), "ci/harbor", "password"); rerr != nil || v != "test-only-not-a-secret" {
		t.Fatalf("with its network listed: %q, %v", v, rerr)
	}
	// With no address and no ca_file the store is the in-cluster one, trusted by the Pod's own authority file.
	podStore := `{"stores":[{"name":"k","kind":"kubernetes","token_file":"` + tok + `","secrets":["ci/harbor"]}]}`
	if _, err = LoadStores(writeConfig(t, 0o600, podStore), StoreOptions{Clock: opts.Clock, kubeCA: filepath.Join(t.TempDir(), "no-such-ca.pem")}); !errors.Is(err, ErrConfig) {
		t.Fatalf("the Pod's authority file is missing: %v", err)
	}
	opts.kubeCA = ca
	if _, err = LoadStores(writeConfig(t, 0o600, podStore), opts); err != nil {
		t.Fatalf("the in-cluster store: %v", err)
	}
	for name, body := range map[string]string{
		"no list":           `{"stores":[{"name":"k","kind":"kubernetes"}]}`,
		"a vault field":     `{"stores":[{"name":"k","kind":"kubernetes","secrets":["ci/harbor"],"role":"ci"}]}`,
		"a list on a vault": `{"stores":[{"name":"k","kind":"vault","address":"https://v","role":"ci","secrets":["ci/harbor"]}]}`,
		"a bad entry":       `{"stores":[{"name":"k","kind":"kubernetes","secrets":["nonsense"]}]}`,
	} {
		if _, err := LoadStores(writeConfig(t, 0o600, body), opts); !errors.Is(err, ErrConfig) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// pemOf is the certificate of a test TLS server, as a store's ca_file holds it.
func pemOf(t *testing.T, srv *httptest.Server) []byte {
	t.Helper()
	return pemEncode(srv.Certificate().Raw)
}
