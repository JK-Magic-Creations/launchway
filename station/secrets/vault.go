package secrets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

// DefaultJWTFile is where Kubernetes mounts a pod's service account token.
const DefaultJWTFile = "/var/run/secrets/kubernetes.io/serviceaccount/token"

// vaultTimeout bounds every request to the store.
const vaultTimeout = 10 * time.Second

// maxVaultAnswer bounds what is read of one answer.
const maxVaultAnswer = 1 << 20

// errForbidden is a 403 from the store, before the login is made again.
var errForbidden = errors.New("secrets: forbidden")

// Lookup reads one variable of the Station program's own environment. It is handed in by the program, which is the one place that
// reads the environment, so a reader is tested without one.
type Lookup func(name string) (string, bool)

// VaultLogin says how a Vault reader proves who it is. Exactly one way is set.
type VaultLogin struct {
	// TokenFile is a file that holds a token (preferred: an environment leaks into child processes and crash reports).
	TokenFile string
	// TokenEnv is a variable of the Station's own environment that holds a token.
	TokenEnv string
	// Role logs in with the Kubernetes auth method as this role, with the service account token in JWTFile.
	Role, JWTFile string
	// RoleIDFile and SecretIDFile log in with AppRole: files that hold the role id and the secret id.
	RoleIDFile, SecretIDFile string
	// AuthPath is where the Kubernetes or AppRole method is mounted; the default is kubernetes or approle.
	AuthPath string
}

// VaultConfig is one HashiCorp Vault (or OpenBao) store.
type VaultConfig struct {
	// Address is the http or https address, without a path.
	Address string
	// Mount is the key-value engine's mount (default secret) and KVVersion is 1 or 2 (default 2).
	Mount     string
	KVVersion int
	Namespace string
	Login     VaultLogin
	// Client makes every request: it holds the Station's egress guard and the certificate authority of a private Vault.
	Client *httpclient.Client
	Lookup Lookup
	Clock  clock.Clock
}

// VaultReader reads one field of a secret of a Vault key-value engine. It logs in when it first needs a token and keeps the token in
// memory until shortly before it expires; a 403 forgets the token and tries once more. A value is never cached, and nothing the store
// says reaches the caller: only that the secret is not found or the store is not available.
type VaultReader struct {
	cfg VaultConfig

	// loginMu makes the logins of the store one at a time: reads that need a token together wait for one login and share its token.
	loginMu sync.Mutex

	mu      sync.Mutex
	token   string
	expires time.Time // zero: the token does not expire
	issued  time.Time // when the token was obtained
}

// freshToken is how long a token that was just obtained is trusted to be a good one: a store that refuses it within this time is
// refusing the read by policy, and logging in again would only multiply logins for a Station that asks for what it may not read.
const freshToken = time.Minute

// NewVaultReader checks the settings and makes the reader. It does not contact the store.
func NewVaultReader(cfg VaultConfig) (*VaultReader, error) {
	u, err := url.Parse(cfg.Address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return nil, errors.New("the address is not an http or https address of a host")
	}
	cfg.Address = strings.TrimRight(cfg.Address, "/")
	cfg.Mount = strings.Trim(cfg.Mount, "/")
	if cfg.Mount == "" {
		cfg.Mount = "secret"
	}
	if cfg.KVVersion == 0 {
		cfg.KVVersion = 2
	}
	if cfg.KVVersion != 1 && cfg.KVVersion != 2 {
		return nil, errors.New("kv_version is 1 or 2")
	}
	if !cleanPath(cfg.Mount) {
		return nil, errors.New("mount is a path such as secret")
	}
	if cfg.Client == nil || cfg.Clock == nil {
		return nil, errors.New("a reader needs an HTTP client and a clock")
	}
	if cfg.Login, err = checkLogin(cfg.Login, cfg.Lookup); err != nil {
		return nil, err
	}
	return &VaultReader{cfg: cfg}, nil
}

// checkLogin holds the login to exactly one way, and gives the defaults of the method.
func checkLogin(l VaultLogin, lookup Lookup) (VaultLogin, error) {
	ways := 0
	for _, set := range []bool{l.TokenFile != "", l.TokenEnv != "", l.Role != "", l.RoleIDFile != "" || l.SecretIDFile != ""} {
		if set {
			ways++
		}
	}
	switch {
	case ways != 1:
		return l, errors.New("give exactly one way to log in: token_file, token_env, role (Kubernetes) or role_id_file with secret_id_file (AppRole)")
	case l.TokenEnv != "" && lookup == nil:
		return l, errors.New("token_env needs the Station's environment")
	case (l.RoleIDFile == "") != (l.SecretIDFile == ""):
		return l, errors.New("AppRole needs both role_id_file and secret_id_file")
	}
	if l.Role != "" && l.JWTFile == "" {
		l.JWTFile = DefaultJWTFile
	}
	if l.AuthPath == "" {
		l.AuthPath = "kubernetes"
		if l.RoleIDFile != "" {
			l.AuthPath = "approle"
		}
	}
	l.AuthPath = strings.Trim(l.AuthPath, "/")
	if !cleanPath(l.AuthPath) {
		return l, errors.New("auth_path is a path such as kubernetes")
	}
	return l, nil
}

// Read returns the field of the secret at key. A field is required: a secret of this store holds several.
func (v *VaultReader) Read(ctx context.Context, key, field string) (string, error) {
	if field == "" || !cleanPath(key) {
		return "", ErrReaderNotFound
	}
	tok, err := v.loginToken(ctx)
	if err != nil {
		return "", err
	}
	val, err := v.read(ctx, tok, key, field)
	if errors.Is(err, errForbidden) && v.young(tok) {
		return "", ErrReaderNotFound // refused by policy, not by an old token: nothing to renew
	}
	if errors.Is(err, errForbidden) {
		// The token may have expired or been revoked: log in again, once.
		v.forget(tok)
		if tok, err = v.loginToken(ctx); err != nil {
			return "", err
		}
		val, err = v.read(ctx, tok, key, field)
	}
	if errors.Is(err, errForbidden) {
		return "", ErrReaderNotFound
	}
	return val, err
}

func (v *VaultReader) read(ctx context.Context, tok, key, field string) (string, error) {
	path := "/v1/" + escapePath(v.cfg.Mount) + "/" + escapePath(key)
	if v.cfg.KVVersion == 2 {
		path = "/v1/" + escapePath(v.cfg.Mount) + "/data/" + escapePath(key)
	}
	var body struct {
		Data map[string]any `json:"data"`
	}
	var v2 struct {
		Data struct {
			Data map[string]any `json:"data"`
		} `json:"data"`
	}
	var out any = &body
	if v.cfg.KVVersion == 2 {
		out = &v2
	}
	status, err := v.do(ctx, http.MethodGet, path, tok, nil, out)
	switch {
	case err != nil:
		return "", err
	case status == http.StatusForbidden:
		return "", errForbidden
	case status == http.StatusNotFound:
		return "", ErrReaderNotFound
	}
	fields := body.Data
	if v.cfg.KVVersion == 2 {
		fields = v2.Data.Data
	}
	raw, ok := fields[field]
	if !ok {
		return "", ErrReaderNotFound
	}
	if s, isText := raw.(string); isText {
		return s, nil
	}
	b, merr := json.Marshal(raw) // a number, a boolean or an object, as JSON
	if merr != nil {
		return "", ErrReaderNotFound
	}
	return string(b), nil
}

// loginToken returns the cached token, or logs in for a new one. Only one login runs at a time: a read that finds the token missing
// waits for the login in progress and takes its token.
func (v *VaultReader) loginToken(ctx context.Context) (string, error) {
	if tok, ok := v.cached(); ok {
		return tok, nil
	}
	v.loginMu.Lock()
	defer v.loginMu.Unlock()
	if tok, ok := v.cached(); ok {
		return tok, nil
	}
	tok, ttl, err := v.login(ctx)
	if err != nil {
		return "", err
	}
	now := v.cfg.Clock.Now()
	v.mu.Lock()
	v.token, v.expires, v.issued = tok, time.Time{}, now
	if ttl > 0 {
		// Renew a little early, so a token never expires mid-request.
		v.expires = now.Add(ttl - ttl/10)
	}
	v.mu.Unlock()
	return tok, nil
}

// cached is the token in memory, when it has not expired.
func (v *VaultReader) cached() (string, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.token != "" && (v.expires.IsZero() || v.cfg.Clock.Now().Before(v.expires)) {
		return v.token, true
	}
	return "", false
}

// young says whether tok is the token in memory and was obtained less than freshToken ago.
func (v *VaultReader) young(tok string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.token == tok && v.cfg.Clock.Since(v.issued) < freshToken
}

// forget drops tok from the cache, unless another read already replaced it.
func (v *VaultReader) forget(tok string) {
	v.mu.Lock()
	if v.token == tok {
		v.token = ""
	}
	v.mu.Unlock()
}

// login returns a token and how long it lasts (zero: unknown or for ever). A file that cannot be read, or is empty, is a store that
// is not available: the operator's setting is wrong, and a retry after it is fixed may work.
func (v *VaultReader) login(ctx context.Context) (string, time.Duration, error) {
	l := v.cfg.Login
	switch {
	case l.TokenEnv != "":
		tok, _ := v.cfg.Lookup(l.TokenEnv)
		return nonEmpty(strings.TrimSpace(tok), 0)
	case l.TokenFile != "":
		return fileValue(l.TokenFile, 0)
	case l.Role != "":
		jwt, _, err := fileValue(l.JWTFile, 0)
		if err != nil {
			return "", 0, err
		}
		return v.exchange(ctx, map[string]string{"role": l.Role, "jwt": jwt})
	}
	id, _, err := fileValue(l.RoleIDFile, 0)
	if err != nil {
		return "", 0, err
	}
	secret, _, err := fileValue(l.SecretIDFile, 0)
	if err != nil {
		return "", 0, err
	}
	return v.exchange(ctx, map[string]string{"role_id": id, "secret_id": secret})
}

// exchange logs in with the method's answer.
func (v *VaultReader) exchange(ctx context.Context, in map[string]string) (string, time.Duration, error) {
	req, err := json.Marshal(in)
	if err != nil {
		return "", 0, ErrReaderUnavailable
	}
	defer clear(req)
	var body struct {
		Auth struct {
			ClientToken   string `json:"client_token"`
			LeaseDuration int64  `json:"lease_duration"` // seconds
		} `json:"auth"`
	}
	status, err := v.do(ctx, http.MethodPost, "/v1/auth/"+escapePath(v.cfg.Login.AuthPath)+"/login", "", req, &body)
	switch {
	case err != nil:
		return "", 0, err
	case status == http.StatusForbidden, status == http.StatusNotFound, body.Auth.ClientToken == "":
		return "", 0, ErrReaderNotFound
	}
	return body.Auth.ClientToken, time.Duration(body.Auth.LeaseDuration) * time.Second, nil
}

// nonEmpty is a token that must not be empty.
func nonEmpty(tok string, ttl time.Duration) (string, time.Duration, error) {
	if tok == "" {
		return "", 0, ErrReaderUnavailable
	}
	return tok, ttl, nil
}

// fileValue reads a small file of the operator's, trimmed.
func fileValue(path string, ttl time.Duration) (string, time.Duration, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return "", 0, ErrReaderUnavailable
	}
	b, err := io.ReadAll(io.LimitReader(f, 64<<10))
	if cerr := f.Close(); err != nil || cerr != nil {
		clear(b)
		return "", 0, ErrReaderUnavailable
	}
	defer clear(b)
	return nonEmpty(strings.TrimSpace(string(b)), ttl)
}

// do sends one request. It returns the status for 200, 403 and 404, ErrReaderUnavailable when trying again may help (no answer, 429,
// 5xx, which includes a sealed store) and ErrReaderNotFound for any other answer. A 200 body is decoded into out. Nothing of the
// store's answer is kept in an error.
func (v *VaultReader) do(ctx context.Context, method, path, tok string, in []byte, out any) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, vaultTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, v.cfg.Address+path, bytes.NewReader(in))
	if err != nil {
		return 0, ErrReaderNotFound
	}
	if tok != "" {
		req.Header.Set("X-Vault-Token", tok)
	}
	if v.cfg.Namespace != "" {
		req.Header.Set("X-Vault-Namespace", v.cfg.Namespace)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := v.cfg.Client.Do(ctx, req)
	if err != nil {
		return 0, ErrReaderUnavailable
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxVaultAnswer))
	if cerr := resp.Body.Close(); err != nil || cerr != nil {
		return 0, ErrReaderUnavailable
	}
	defer clear(b)
	switch {
	case resp.StatusCode == http.StatusOK:
		if json.Unmarshal(b, out) != nil {
			return 0, ErrReaderUnavailable
		}
		return resp.StatusCode, nil
	case resp.StatusCode == http.StatusForbidden, resp.StatusCode == http.StatusNotFound:
		return resp.StatusCode, nil
	case resp.StatusCode == http.StatusTooManyRequests, resp.StatusCode >= 500:
		return 0, ErrReaderUnavailable
	}
	return 0, ErrReaderNotFound
}

// cleanPath reports whether p is a relative slash-separated path with no empty, "." or ".." parts.
func cleanPath(p string) bool {
	if p == "" {
		return false
	}
	for _, part := range strings.Split(p, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}
