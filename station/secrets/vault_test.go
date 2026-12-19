package secrets

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

// fakeVault answers the parts of Vault's HTTP API the reader uses. Its secrets are at the paths of a KV engine of either version.
type fakeVault struct {
	mu      sync.Mutex
	logins  int
	reads   int
	lease   int64
	valid   string // the token the engine accepts; "" accepts any
	status  int    // a status to answer every secret read with, when not 0
	headers http.Header
	loginIn map[string]string
	paths   []string      // the escaped path of every secret read
	gate    chan struct{} // when set, a login waits until it is closed
}

// sameCause says the error is exactly the cause: nothing is wrapped around it, so no text of the store's answer is in it.
func sameCause(err, cause error) bool { return errors.Is(err, cause) && errors.Unwrap(err) == nil }

const vaultMarker = "test-only-vault-text-that-must-not-leak"

func (f *fakeVault) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if f.gate != nil && strings.HasSuffix(r.URL.Path, "/login") {
		<-f.gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case strings.HasSuffix(r.URL.Path, "/login"):
		f.logins++
		f.loginIn = map[string]string{}
		if err := json.NewDecoder(r.Body).Decode(&f.loginIn); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		serve(w, http.StatusOK, `{"auth":{"client_token":"test-only-token-`+itoa(f.logins)+`","lease_duration":`+itoa64(f.lease)+`}}`)
	case r.URL.Path == "/v1/secret/data/apps/harbor": // KV v2
		f.read(w, r, `{"data":{"data":{"password":"test-only-not-a-secret","count":3}}}`)
	case r.URL.Path == "/v1/kv1/apps/harbor": // KV v1
		f.read(w, r, `{"data":{"password":"test-only-not-a-secret","count":3}}`)
	default:
		f.reads++
		f.paths = append(f.paths, r.URL.EscapedPath())
		serve(w, http.StatusNotFound, `{"errors":["`+vaultMarker+`"]}`)
	}
}

func (f *fakeVault) read(w http.ResponseWriter, r *http.Request, body string) {
	f.reads++
	f.paths = append(f.paths, r.URL.EscapedPath())
	f.headers = r.Header.Clone()
	switch {
	case f.status != 0:
		serve(w, f.status, `{"errors":["`+vaultMarker+`"]}`)
	case f.valid != "" && r.Header.Get("X-Vault-Token") != f.valid:
		serve(w, http.StatusForbidden, `{"errors":["`+vaultMarker+`"]}`)
	default:
		serve(w, http.StatusOK, body)
	}
}

func serve(w http.ResponseWriter, status int, body string) {
	w.WriteHeader(status)
	if _, err := w.Write([]byte(body)); err != nil {
		return
	}
}

func itoa(n int) string     { return strconv.Itoa(n) }
func itoa64(n int64) string { return strconv.FormatInt(n, 10) }

// loopbackClient is a client that may reach the test server on the loopback address, which the guard otherwise refuses.
func loopbackClient(t *testing.T) *httpclient.Client {
	t.Helper()
	c, err := httpclient.New(5*time.Second,
		httpclient.WithAllowedRange(httpclient.Range{Name: "test", Prefix: netip.MustParsePrefix("127.0.0.0/8")}),
		httpclient.WithAllowedRange(httpclient.Range{Name: "test6", Prefix: netip.MustParsePrefix("::1/128")}))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func tokenFile(t *testing.T, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(p, []byte(text+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func vaultReader(t *testing.T, f *fakeVault, mutate func(*VaultConfig)) (*VaultReader, *clock.Fake) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	cfg := VaultConfig{Address: srv.URL, Client: loopbackClient(t), Clock: clk, Login: VaultLogin{TokenFile: tokenFile(t, "test-only-token-file")}}
	if mutate != nil {
		mutate(&cfg)
	}
	r, err := NewVaultReader(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return r, clk
}

func TestKVv1AndKVv2ReadTheSameField(t *testing.T) {
	f := &fakeVault{}
	for name, mutate := range map[string]func(*VaultConfig){
		"v2 by default":    nil,
		"v2 by its number": func(c *VaultConfig) { c.KVVersion = 2 },
		"v1":               func(c *VaultConfig) { c.KVVersion, c.Mount = 1, "kv1" },
	} {
		r, _ := vaultReader(t, f, mutate)
		if v, err := r.Read(t.Context(), "apps/harbor", "password"); err != nil || v != "test-only-not-a-secret" {
			t.Errorf("%s: %q, %v", name, v, err)
		}
		if v, err := r.Read(t.Context(), "apps/harbor", "count"); err != nil || v != "3" {
			t.Errorf("%s: a number is read as JSON text: %q, %v", name, v, err)
		}
	}
}

func TestATokenFileLogsInWithItsTokenAndTheNamespaceIsSent(t *testing.T) {
	f := &fakeVault{valid: "test-only-token-file"}
	r, _ := vaultReader(t, f, func(c *VaultConfig) { c.Namespace = "team-a" })
	if _, err := r.Read(t.Context(), "apps/harbor", "password"); err != nil {
		t.Fatal(err)
	}
	if f.logins != 0 || f.headers.Get("X-Vault-Namespace") != "team-a" {
		t.Fatalf("a token file needs no login call (%d) and the namespace is sent (%q)", f.logins, f.headers.Get("X-Vault-Namespace"))
	}
}

func TestATokenEnvIsReadFromTheStationsOwnEnvironment(t *testing.T) {
	f := &fakeVault{valid: "test-only-token-env"}
	r, _ := vaultReader(t, f, func(c *VaultConfig) {
		c.Login = VaultLogin{TokenEnv: "VAULT_TOKEN"}
		c.Lookup = func(name string) (string, bool) { return "test-only-token-env", name == "VAULT_TOKEN" }
	})
	if _, err := r.Read(t.Context(), "apps/harbor", "password"); err != nil {
		t.Fatal(err)
	}
	empty, _ := vaultReader(t, f, func(c *VaultConfig) {
		c.Login = VaultLogin{TokenEnv: "VAULT_TOKEN"}
		c.Lookup = func(string) (string, bool) { return " ", true }
	})
	if _, err := empty.Read(t.Context(), "apps/harbor", "password"); !sameCause(err, ErrReaderUnavailable) {
		t.Fatalf("an empty token variable: %v", err)
	}
}

func TestKubernetesLoginSendsTheRoleAndTheServiceAccountTokenAndKeepsTheToken(t *testing.T) {
	f := &fakeVault{valid: "test-only-token-1", lease: 3600}
	jwt := tokenFile(t, "test-only-jwt")
	r, _ := vaultReader(t, f, func(c *VaultConfig) { c.Login = VaultLogin{Role: "ci", JWTFile: jwt} })
	for range 3 {
		if _, err := r.Read(t.Context(), "apps/harbor", "password"); err != nil {
			t.Fatal(err)
		}
	}
	if f.logins != 1 || f.loginIn["role"] != "ci" || f.loginIn["jwt"] != "test-only-jwt" {
		t.Fatalf("logins %d, sent %v: one login for three reads, with the role and the token", f.logins, f.loginIn)
	}
}

func TestAppRoleLogsInAndRenewsWhenTheLeaseIsNearlyOut(t *testing.T) {
	f := &fakeVault{lease: 100}
	id, secret := tokenFile(t, "test-only-role-id"), tokenFile(t, "test-only-secret-id")
	r, clk := vaultReader(t, f, func(c *VaultConfig) { c.Login = VaultLogin{RoleIDFile: id, SecretIDFile: secret} })
	read := func() {
		t.Helper()
		if _, err := r.Read(t.Context(), "apps/harbor", "password"); err != nil {
			t.Fatal(err)
		}
	}
	read()
	if f.loginIn["role_id"] != "test-only-role-id" || f.loginIn["secret_id"] != "test-only-secret-id" {
		t.Fatalf("AppRole sent %v", f.loginIn)
	}
	clk.Advance(80 * time.Second)
	read()
	if f.logins != 1 {
		t.Fatalf("a token with a lease left is kept: %d logins", f.logins)
	}
	clk.Advance(15 * time.Second) // 90 of 100 seconds is where it is renewed
	read()
	if f.logins != 2 {
		t.Fatalf("a token near its end is renewed: %d logins", f.logins)
	}
}

func TestA403OfAnOldTokenForgetsTheLoginAndRetriesOnce(t *testing.T) {
	f := &fakeVault{lease: 36000}
	jwt := tokenFile(t, "test-only-jwt")
	r, clk := vaultReader(t, f, func(c *VaultConfig) { c.Login = VaultLogin{Role: "ci", JWTFile: jwt} })
	if _, err := r.Read(t.Context(), "apps/harbor", "password"); err != nil {
		t.Fatal(err)
	}
	clk.Advance(2 * time.Minute) // the first token is no longer young, and the store now refuses it
	f.mu.Lock()
	f.valid = "test-only-token-2"
	f.mu.Unlock()
	if v, err := r.Read(t.Context(), "apps/harbor", "password"); err != nil || v != "test-only-not-a-secret" {
		t.Fatalf("after one refusal: %q, %v", v, err)
	}
	if f.logins != 2 || f.reads != 3 {
		t.Fatalf("%d logins and %d reads, want 2 and 3", f.logins, f.reads)
	}
	f.mu.Lock()
	f.valid = "never"
	f.mu.Unlock()
	clk.Advance(2 * time.Minute)
	if _, err := r.Read(t.Context(), "apps/harbor", "password"); !sameCause(err, ErrReaderNotFound) {
		t.Fatalf("a token that is refused twice: %v", err)
	}
	if f.logins != 3 {
		t.Fatalf("one retry only: %d logins", f.logins)
	}
}

// A token that was just obtained and is refused is refused by policy: the Station does not log in again for it.
func TestA403OfAFreshTokenIsAnAnswerNotAReasonToLogInAgain(t *testing.T) {
	f := &fakeVault{lease: 36000, valid: "never"}
	jwt := tokenFile(t, "test-only-jwt")
	r, clk := vaultReader(t, f, func(c *VaultConfig) { c.Login = VaultLogin{Role: "ci", JWTFile: jwt} })
	for range 3 {
		if _, err := r.Read(t.Context(), "apps/harbor", "password"); !sameCause(err, ErrReaderNotFound) {
			t.Fatalf("a read denied by policy: %v", err)
		}
		clk.Advance(10 * time.Second)
	}
	if f.logins != 1 {
		t.Fatalf("%d logins for reads denied by policy, want 1", f.logins)
	}
}

func TestManyReadsDeniedByPolicyCauseAtMostOneLogin(t *testing.T) {
	const readers = 30
	f := &fakeVault{lease: 36000, valid: "never", gate: make(chan struct{})}
	jwt := tokenFile(t, "test-only-jwt")
	r, _ := vaultReader(t, f, func(c *VaultConfig) { c.Login = VaultLogin{Role: "ci", JWTFile: jwt} })
	var started, done sync.WaitGroup
	started.Add(readers)
	done.Add(readers)
	errs := make(chan error, readers)
	for range readers {
		go func() {
			defer done.Done()
			started.Done()
			_, err := r.Read(t.Context(), "apps/harbor", "password")
			errs <- err
		}()
	}
	started.Wait()
	for range 200 {
		runtime.Gosched() // let every reader reach the login that is held open
	}
	close(f.gate)
	done.Wait()
	close(errs)
	for err := range errs {
		if !sameCause(err, ErrReaderNotFound) {
			t.Fatalf("a read denied by policy: %v", err)
		}
	}
	if f.logins != 1 {
		t.Fatalf("%d logins for %d reads, want 1", f.logins, readers)
	}
}

// %2e%2e is not a dot segment: it is a name, sent as that name and never decoded into a path that climbs.
func TestAnEncodedDotSegmentStaysLiteral(t *testing.T) {
	f := &fakeVault{}
	r, _ := vaultReader(t, f, nil)
	if _, err := r.Read(t.Context(), "%2e%2e/harbor", "password"); !sameCause(err, ErrReaderNotFound) {
		t.Fatalf("an encoded dot segment: %v", err)
	}
	if len(f.paths) != 1 || !strings.Contains(f.paths[0], "%252e%252e") || strings.Contains(f.paths[0], "%2e%2e") {
		t.Fatalf("the name was sent as %v, want its percent signs escaped", f.paths)
	}
}

// A store is asked at one address: it never follows a redirect, not even to the same host on another port.
func TestAVaultStoreNeverFollowsARedirect(t *testing.T) {
	var elsewhereHits int
	var mu sync.Mutex
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		elsewhereHits++
		mu.Unlock()
		serve(w, http.StatusOK, `{"data":{"data":{"password":"test-only-not-a-secret"}}}`)
	}))
	t.Cleanup(elsewhere.Close)
	redirecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", elsewhere.URL+"/v1/secret/data/apps/harbor")
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	t.Cleanup(redirecting.Close)
	dir := t.TempDir()
	p := filepath.Join(dir, "stores.json")
	body := `{"stores":[{"name":"vault","kind":"vault","address":"` + redirecting.URL + `","token_file":"` + tokenFile(t, "test-only-token-file") + `","allow_networks":["127.0.0.0/8"]}]}`
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	stores, err := LoadStores(p, StoreOptions{Clock: clock.NewFake(time.Now())})
	if err != nil {
		t.Fatal(err)
	}
	if v, err := stores["vault"].Read(t.Context(), "apps/harbor", "password"); err == nil || v != "" {
		t.Fatalf("a redirect was followed: %q, %v", v, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if elsewhereHits != 0 {
		t.Fatalf("the redirect target was asked %d times", elsewhereHits)
	}
}

func TestASealedVaultIsUnavailableNotNotFoundAndNothingItSaysIsKept(t *testing.T) {
	for status, want := range map[int]error{
		http.StatusServiceUnavailable: ErrReaderUnavailable, http.StatusInternalServerError: ErrReaderUnavailable,
		http.StatusTooManyRequests: ErrReaderUnavailable, http.StatusNotFound: ErrReaderNotFound, http.StatusBadRequest: ErrReaderNotFound,
	} {
		r, _ := vaultReader(t, &fakeVault{status: status}, nil)
		_, err := r.Read(t.Context(), "apps/harbor", "password")
		if !sameCause(err, want) {
			t.Errorf("status %d: %v, want exactly %v (no text of the store's answer)", status, err, want)
		}
	}
}

func TestAnAnswerThatIsNotJSONIsUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { serve(w, http.StatusOK, "not json") }))
	t.Cleanup(srv.Close)
	r, err := NewVaultReader(VaultConfig{Address: srv.URL, Client: loopbackClient(t), Clock: clock.NewFake(time.Now()), Login: VaultLogin{TokenFile: tokenFile(t, "test-only-token-file")}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Read(t.Context(), "apps/harbor", "password"); !sameCause(err, ErrReaderUnavailable) {
		t.Fatalf("a body that is not JSON: %v", err)
	}
}

func TestAMissingFieldAKeyThatClimbsAndNoFieldAreNotFound(t *testing.T) {
	f := &fakeVault{}
	r, _ := vaultReader(t, f, nil)
	for _, c := range [][2]string{{"apps/harbor", ""}, {"../x", "password"}, {"apps//harbor", "password"}, {"", "password"}} {
		if _, err := r.Read(t.Context(), c[0], c[1]); !sameCause(err, ErrReaderNotFound) {
			t.Errorf("%v: %v", c, err)
		}
	}
	if f.reads != 0 || f.logins != 0 {
		t.Errorf("a key or field that cannot be right reached the store: %d reads, %d logins", f.reads, f.logins)
	}
	if _, err := r.Read(t.Context(), "apps/harbor", "nothing"); !sameCause(err, ErrReaderNotFound) {
		t.Errorf("a field that is not there: %v", err)
	}
}

func TestAVaultOnAPrivateAddressNeedsTheAllowListOfItsStore(t *testing.T) {
	srv := httptest.NewServer(&fakeVault{})
	t.Cleanup(srv.Close)
	tok := tokenFile(t, "test-only-token-file")
	dir := t.TempDir()
	write := func(extra string) string {
		p := filepath.Join(dir, "stores.json")
		body := `{"stores":[{"name":"vault","kind":"vault","address":"` + srv.URL + `","token_file":"` + tok + `"` + extra + `}]}`
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	opts := StoreOptions{Clock: clock.NewFake(time.Now())}
	closed, err := LoadStores(write(""), opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = closed["vault"].Read(t.Context(), "apps/harbor", "password"); !sameCause(err, ErrReaderUnavailable) {
		t.Fatalf("a loopback address with no allow list: %v", err)
	}
	open, err := LoadStores(write(`,"allow_networks":["127.0.0.0/8"]`), opts)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := open["vault"].Read(t.Context(), "apps/harbor", "password"); err != nil || v != "test-only-not-a-secret" {
		t.Fatalf("a loopback address with its network listed: %q, %v", v, err)
	}
}

func TestAVaultStoreWithTheWrongSettingsIsRefused(t *testing.T) {
	tok := tokenFile(t, "test-only-token-file")
	base := VaultConfig{Address: "https://vault.example.invalid", Client: loopbackClient(t), Clock: clock.NewFake(time.Now())}
	for name, mutate := range map[string]func(*VaultConfig){
		"no way to log in":                    func(*VaultConfig) {},
		"two ways":                            func(c *VaultConfig) { c.Login = VaultLogin{TokenFile: tok, Role: "ci"} },
		"half an AppRole":                     func(c *VaultConfig) { c.Login = VaultLogin{RoleIDFile: tok} },
		"a token variable and no environment": func(c *VaultConfig) { c.Login = VaultLogin{TokenEnv: "T"} },
		"an address that is not http":         func(c *VaultConfig) { c.Login = VaultLogin{TokenFile: tok}; c.Address = "ftp://v" },
		"an address with a password":          func(c *VaultConfig) { c.Login = VaultLogin{TokenFile: tok}; c.Address = "https://u:p@v" },
		"a kv version of 3":                   func(c *VaultConfig) { c.Login = VaultLogin{TokenFile: tok}; c.KVVersion = 3 },
		"a mount that climbs":                 func(c *VaultConfig) { c.Login = VaultLogin{TokenFile: tok}; c.Mount = "../x" },
		"no client":                           func(c *VaultConfig) { c.Login = VaultLogin{TokenFile: tok}; c.Client = nil },
	} {
		cfg := base
		mutate(&cfg)
		if _, err := NewVaultReader(cfg); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestAFileThatCannotBeReadIsAnUnavailableStore(t *testing.T) {
	r, _ := vaultReader(t, &fakeVault{}, func(c *VaultConfig) { c.Login = VaultLogin{TokenFile: filepath.Join(t.TempDir(), "missing")} })
	if _, err := r.Read(t.Context(), "apps/harbor", "password"); !sameCause(err, ErrReaderUnavailable) {
		t.Fatalf("a missing token file: %v", err)
	}
}
