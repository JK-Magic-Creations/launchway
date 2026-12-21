package kubernetes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// The cluster pulls an image, and the Station never does: Pull asks the image's registry for the digest its tag names. The registry's
// answer is the manifest, whose SHA-256 is the digest, so the digest is computed from the bytes the registry gave, and checked against
// the registry's own header when it sends one. Only anonymous access is used: a registry that asks for a login is an error.

// errNotHTTPS says a registry or token service would be reached over a scheme other than https. errUntrusted says a registry names a
// token service the Station does not trust for it. Both are wrapped in ErrPull.
var (
	errNotHTTPS  = errors.New("only https is used for a registry and its token service")
	errUntrusted = errors.New("the Station does not trust that token service for the registry")
)

// maxManifest bounds the manifest read: a manifest or an index is far smaller.
const maxManifest = 4 << 20

// manifestAccept asks for the manifest types a registry may hold for a tag: an index for multi-platform images, or one manifest.
const manifestAccept = "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, " +
	"application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json"

// ErrRegistryUnreachable says the registry could not be asked for the digest of a tag, and what to do about it: the Station's own traffic
// rule may not reach the registry. It is wrapped in ErrPull.
var ErrRegistryUnreachable = errors.New("the Station could not ask the registry for the digest of the image's tag: name the step image by digest, or allow the Station to reach the registry")

// ErrRegistryLogin says the registry asks for a login and gives no anonymous token: it has no challenge the Station can answer, its token
// service answered 401 or 403, or it answered the manifest request with 401 or 403 after an anonymous token. Naming the image by digest
// avoids it: the Station then asks the registry for nothing (Pull returns the digest given), and the cluster pulls the image with its own
// credentials. Any other answer of a token service (429, 5xx) is not a login and stays a plain fault. It is wrapped in ErrPull.
var ErrRegistryLogin = errors.New("the registry asks for a login the Station does not have: the step image needs a registry the Station may read anonymously (a credential for the Station's registry reads is planned); an image named by digest needs no read")

// pullFault is the error of a registry that could not be asked, or that refuses to be asked without a login.
func pullFault(image string, err error) error {
	if errors.Is(err, ErrRegistryLogin) {
		return fmt.Errorf("%w: %s: %w", ErrPull, image, err)
	}
	return fmt.Errorf("%w: %s: %w: %w", ErrPull, image, ErrRegistryUnreachable, err)
}

// Pull returns the digest of the image's manifest, as "sha256:" and the hash. An image given with a digest is that digest.
func (e *Executor) Pull(ctx context.Context, image string) (string, error) {
	name, ref, err := splitImage(image)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(ref, "sha256:") {
		return ref, nil
	}
	host, repo := registryName(name)
	base := e.registryBase(host)
	if !strings.HasPrefix(base, "https://") {
		return "", fmt.Errorf("%w: %s: %w", ErrPull, image, errNotHTTPS)
	}
	token, err := e.anonymousToken(ctx, base, repo)
	if err != nil {
		return "", pullFault(image, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v2/"+repo+"/manifests/"+url.PathEscape(ref), nil)
	if err != nil {
		return "", fmt.Errorf("%w: %s: %w", ErrPull, image, err)
	}
	req.Header.Set("Accept", manifestAccept)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.registry.Do(ctx, req)
	if err != nil {
		return "", pullFault(image, err)
	}
	body, err := readBounded(resp)
	if err != nil {
		return "", fmt.Errorf("%w: %s: %w", ErrPull, image, err)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", fmt.Errorf("%w: %s: %w: the registry answered %s", ErrPull, image, ErrRegistryLogin, resp.Status)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w: %s: the registry answered %s", ErrPull, image, resp.Status)
	}
	digest := "sha256:" + sha256Hex(string(body))
	if said := resp.Header.Get("Docker-Content-Digest"); said != "" && said != digest {
		return "", fmt.Errorf("%w: %s: the registry's digest %s is not the manifest's %s", ErrPull, image, said, digest)
	}
	return digest, nil
}

// readBounded reads the body of a response that is at most maxManifest long.
func readBounded(resp *http.Response) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxManifest+1))
	cerr := resp.Body.Close()
	if err != nil {
		return nil, errors.Join(fmt.Errorf("reading the registry's answer: %w", err), cerr)
	}
	if len(body) > maxManifest {
		return nil, errors.Join(errors.New("the manifest is larger than the registry may send"), cerr)
	}
	return body, cerr
}

// anonymousToken returns the token the registry gives without a login for the repository, or "" when it asks for none. A registry that
// asks for a login and gives no anonymous token is an error.
func (e *Executor) anonymousToken(ctx context.Context, base, repo string) (string, error) {
	challenge, asked, err := e.versionCheck(ctx, base)
	if err != nil || !asked {
		return "", err
	}
	params := bearerParams(challenge)
	if params["realm"] == "" {
		return "", ErrRegistryLogin
	}
	reg, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	return e.fetchToken(ctx, params, repo, reg.Host)
}

// tokenServiceAllowed says whether a registry at the host may send the Station to the token service at the host: the registry's own host,
// or a pair the Station trusts, built in or configured.
func (e *Executor) tokenServiceAllowed(registry, token string) bool {
	if token == registry {
		return true
	}
	for _, ts := range append(builtinTokenServices(), e.cfg.TokenServices...) {
		if ts.Registry == registry && ts.AuthHost == token {
			return true
		}
	}
	return false
}

// versionCheck asks the registry for its version. It returns the challenge of a registry that asks for a login, and whether it did.
func (e *Executor) versionCheck(ctx context.Context, base string) (string, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v2/", nil)
	if err != nil {
		return "", false, err
	}
	resp, err := e.registry.Do(ctx, req)
	if err != nil {
		return "", false, fmt.Errorf("the registry: %w", err)
	}
	_, copyErr := io.Copy(io.Discard, resp.Body)
	if cerr := resp.Body.Close(); copyErr == nil {
		copyErr = cerr
	}
	if copyErr != nil {
		return "", false, fmt.Errorf("the registry's version check: %w", copyErr)
	}
	switch resp.StatusCode {
	case http.StatusOK:
		return "", false, nil
	case http.StatusUnauthorized:
		return resp.Header.Get("WWW-Authenticate"), true, nil
	default:
		return "", false, fmt.Errorf("the registry answered %s to its version check", resp.Status)
	}
}

// fetchToken asks the token service the challenge names for a token that reads the repository. The token service must be reached over
// https, and be a host the Station trusts for the registry at the host registry.
func (e *Executor) fetchToken(ctx context.Context, params map[string]string, repo, registry string) (string, error) {
	tokenURL, err := url.Parse(params["realm"])
	if err != nil {
		return "", fmt.Errorf("the registry's token realm: %w", err)
	}
	if tokenURL.Scheme != "https" {
		return "", fmt.Errorf("the token service %s: %w", tokenURL.Host, errNotHTTPS)
	}
	if !e.tokenServiceAllowed(registry, tokenURL.Host) {
		return "", fmt.Errorf("the token service %s for registry %s: %w", tokenURL.Host, registry, errUntrusted)
	}
	q := tokenURL.Query()
	if s := params["service"]; s != "" {
		q.Set("service", s)
	}
	q.Set("scope", "repository:"+repo+":pull")
	tokenURL.RawQuery = q.Encode()
	treq, err := http.NewRequestWithContext(ctx, http.MethodGet, tokenURL.String(), nil)
	if err != nil {
		return "", err
	}
	tresp, err := e.registry.Do(ctx, treq)
	if err != nil {
		return "", fmt.Errorf("the registry's token: %w", err)
	}
	if tresp.StatusCode != http.StatusOK {
		if err := tresp.Body.Close(); err != nil {
			return "", err
		}
		if tresp.StatusCode == http.StatusUnauthorized || tresp.StatusCode == http.StatusForbidden {
			return "", fmt.Errorf("%w: the token service answered %s", ErrRegistryLogin, tresp.Status)
		}
		return "", fmt.Errorf("the token service answered %s", tresp.Status)
	}
	var tok struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	derr := json.NewDecoder(io.LimitReader(tresp.Body, 64<<10)).Decode(&tok)
	if cerr := tresp.Body.Close(); derr == nil && cerr != nil {
		derr = cerr
	}
	if derr != nil {
		return "", fmt.Errorf("the registry's token: %w", derr)
	}
	if tok.Token != "" {
		return tok.Token, nil
	}
	return tok.AccessToken, nil
}

// bearerParams reads the parameters of a Bearer challenge: realm="...",service="...". Other schemes give none.
func bearerParams(challenge string) map[string]string {
	out := map[string]string{}
	rest, ok := strings.CutPrefix(challenge, "Bearer ")
	if !ok {
		return out
	}
	for _, part := range strings.Split(rest, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok {
			out[k] = strings.Trim(v, `"`)
		}
	}
	return out
}

// registryName returns the host of an image's registry and the repository within it. An image with no registry named is a Docker Hub
// image, and a single-name Docker Hub image is in the library.
func registryName(name string) (host, repo string) {
	first, rest, ok := strings.Cut(name, "/")
	if !ok || (!strings.ContainsAny(first, ".:") && first != "localhost") {
		if !ok {
			rest = "library/" + name
		} else {
			rest = name
		}
		return "registry-1.docker.io", rest
	}
	if first == "docker.io" {
		return "registry-1.docker.io", rest
	}
	return first, rest
}

// splitImage cuts a reference into its name and its tag or digest. A reference with neither is the tag latest.
func splitImage(image string) (name, ref string, err error) {
	if image == "" || strings.ContainsAny(image, " \t\n") {
		return "", "", fmt.Errorf("%w: the image is a reference", ErrPull)
	}
	if n, d, ok := strings.Cut(image, "@"); ok {
		return n, d, nil
	}
	slash := strings.LastIndex(image, "/")
	if colon := strings.LastIndex(image, ":"); colon > slash {
		return image[:colon], image[colon+1:], nil
	}
	return image, "latest", nil
}
