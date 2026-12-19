package secrets

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

// DefaultKubernetesAddress is the in-cluster address of the API server, and DefaultKubernetesCAFile is the authority that signs it,
// which Kubernetes mounts into every pod beside the service account token (DefaultJWTFile).
const (
	DefaultKubernetesAddress = "https://kubernetes.default.svc"
	DefaultKubernetesCAFile  = "/var/run/secrets/kubernetes.io/serviceaccount/ca.crt"
)

// kubeName is a namespace or a Secret name (a DNS subdomain); kubeDataKey is a key of a Secret's data.
var (
	kubeName    = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]{0,251}[a-z0-9])?$`)
	kubeDataKey = regexp.MustCompile(`^[-._a-zA-Z0-9]{1,253}$`)
)

// KubernetesConfig is one store that reads the data of Kubernetes Secrets through the cluster's API, with the pod's own service
// account token. Secrets is the whole list the store will ever read, each "namespace/name": an entry not on it is not found, without
// the API being asked, so the RBAC role of the service account and this list narrow each other.
type KubernetesConfig struct {
	// Address of the API server (default DefaultKubernetesAddress).
	Address string
	// TokenFile holds the service account token (default DefaultJWTFile). It is read at every request, since Kubernetes rotates it.
	TokenFile string
	Secrets   []string
	// Client makes every request: it has the Station's egress guard and the API server's certificate authority.
	Client *httpclient.Client
}

// KubernetesReader reads one data key of a Kubernetes Secret. The key it is asked for is "namespace/name" and the field is the data
// key. Nothing the API says reaches the caller, only that the value is not found or the API is not available.
type KubernetesReader struct {
	cfg     KubernetesConfig
	allowed map[string]bool
}

// NewKubernetesReader checks the settings and makes the reader. It does not contact the API.
func NewKubernetesReader(cfg KubernetesConfig) (*KubernetesReader, error) {
	if cfg.Address == "" {
		cfg.Address = DefaultKubernetesAddress
	}
	u, err := url.Parse(cfg.Address)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, errors.New("the address is not an https address of a host")
	}
	cfg.Address = strings.TrimRight(cfg.Address, "/")
	if cfg.TokenFile == "" {
		cfg.TokenFile = DefaultJWTFile
	}
	if cfg.Client == nil {
		return nil, errors.New("a reader needs an HTTP client")
	}
	if len(cfg.Secrets) == 0 {
		return nil, errors.New("secrets names the Secrets this store may read, as namespace/name")
	}
	allowed := make(map[string]bool, len(cfg.Secrets))
	for _, e := range cfg.Secrets {
		if _, _, ok := splitSecret(e); !ok {
			return nil, errors.New("secrets holds an entry that is not namespace/name of a Secret")
		}
		allowed[e] = true
	}
	return &KubernetesReader{cfg: cfg, allowed: allowed}, nil
}

// splitSecret splits "namespace/name" and checks both parts.
func splitSecret(key string) (ns, name string, ok bool) {
	ns, name, ok = strings.Cut(key, "/")
	return ns, name, ok && kubeName.MatchString(ns) && kubeName.MatchString(name)
}

// Read gives one data key of a Secret on the store's list.
func (k *KubernetesReader) Read(ctx context.Context, key, field string) (string, error) {
	ns, name, ok := splitSecret(key)
	if !ok || !k.allowed[key] || !kubeDataKey.MatchString(field) {
		return "", ErrReaderNotFound
	}
	token, _, err := fileValue(k.cfg.TokenFile, 0)
	if err != nil {
		return "", err
	}
	defer func() { token = "" }()
	b, status, err := k.get(ctx, "/api/v1/namespaces/"+url.PathEscape(ns)+"/secrets/"+url.PathEscape(name), token)
	if err != nil {
		return "", err
	}
	defer clear(b)
	if status != http.StatusOK {
		return "", ErrReaderNotFound
	}
	var doc struct {
		Data map[string]string `json:"data"`
	}
	if json.Unmarshal(b, &doc) != nil {
		return "", ErrReaderUnavailable
	}
	enc, ok := doc.Data[field]
	if !ok {
		return "", ErrReaderNotFound
	}
	v, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return "", ErrReaderUnavailable
	}
	defer clear(v)
	return string(v), nil
}

// get makes one request and gives the body and status of the answers that can be used: 200, and the refusals (401, 403, 404) that all
// mean "not for this Station". Everything else the API says is a store that is not available or a request that is not right.
func (k *KubernetesReader) get(ctx context.Context, path, token string) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, vaultTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, k.cfg.Address+path, nil)
	if err != nil {
		return nil, 0, ErrReaderNotFound
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	resp, err := k.cfg.Client.Do(ctx, req)
	if err != nil {
		return nil, 0, ErrReaderUnavailable
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxVaultAnswer))
	if cerr := resp.Body.Close(); err != nil || cerr != nil {
		clear(b)
		return nil, 0, ErrReaderUnavailable
	}
	switch {
	case resp.StatusCode == http.StatusOK:
		return b, resp.StatusCode, nil
	case slices.Contains([]int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound}, resp.StatusCode):
		clear(b)
		return nil, resp.StatusCode, nil
	case resp.StatusCode == http.StatusTooManyRequests, resp.StatusCode >= 500:
		clear(b)
		return nil, 0, ErrReaderUnavailable
	}
	clear(b)
	return nil, 0, ErrReaderNotFound
}
