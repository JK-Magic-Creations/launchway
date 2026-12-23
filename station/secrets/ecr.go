package secrets

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/sigv4"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

// A store of kind ecr holds no secret. It asks AWS for a sign-in to the private registries of the role the Station runs as, afresh for
// each step, and gives it to the step as files: config.json in the form docker, buildah, crane, skopeo and helm read, and registry, the
// host to push to. The sign-in works for every repository the role may use for up to 12 hours, so the role is the limit of what a step
// can do with it; a run that neither a push nor a person started gets none.

// Refusals of an ecr store.
const (
	// ErrEnvOnly means an ecr store was asked for something other than the files of a step, under its one key.
	ErrEnvOnly Refusal = "secrets: an ecr store gives a step its registry sign-in, as a secret of the step with the key login"
	// ErrEvent means the run was started by something that is given no registry sign-in.
	ErrEvent Refusal = "secrets: an ecr store gives a sign-in only to a run that a push or a person started"
)

const (
	ecrKey     = "login"
	ecrTimeout = 15 * time.Second
	ecrAnswer  = 64 << 10
)

// filesMaker is a reader that gives a step files made for that one step.
type filesMaker interface {
	makeFiles(ctx context.Context, req Request) (files map[string]string, masks []string, err error)
}

type ecrStore struct {
	region, address string
	credentials     AWSCredentials
	client          *httpclient.Client
	clock           clock.Clock
}

func newECR(region, endpoint string, credentials AWSCredentials, client *httpclient.Client, clk clock.Clock) (*ecrStore, error) {
	if !awsRegion.MatchString(region) {
		return nil, errors.New("a store of kind ecr needs a region such as us-east-2")
	}
	if endpoint == "" {
		endpoint = "https://api.ecr." + region + awsDomain(region)
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || strings.Trim(u.Path, "/") != "" {
		return nil, errors.New("endpoint is an https address with no path")
	}
	return &ecrStore{region: region, address: "https://" + u.Host + "/", credentials: credentials, client: client, clock: clk}, nil
}

// Read refuses: there is no stored value.
func (*ecrStore) Read(context.Context, string, string) (string, error) { return "", ErrEnvOnly }

func (s *ecrStore) makeFiles(ctx context.Context, req Request) (map[string]string, []string, error) {
	if req.Use != UseEnv || req.Ref.Key != ecrKey || req.Ref.Field != "" {
		return nil, nil, ErrEnvOnly
	}
	if req.Event != "push" && req.Event != "manual" {
		return nil, nil, ErrEvent
	}
	host, password, auth, err := s.signIn(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrReaderUnavailable, err)
	}
	config, err := json.Marshal(map[string]any{"auths": map[string]any{host: map[string]string{"auth": auth}}})
	if err != nil {
		return nil, nil, err
	}
	return map[string]string{"config.json": string(config), "registry": host + "\n"}, []string{password, auth}, nil
}

// signIn is ecr:GetAuthorizationToken. Nothing of the service's answer is put into an error.
func (s *ecrStore) signIn(ctx context.Context) (host, password, auth string, err error) {
	creds, err := s.credentials(ctx)
	if err != nil {
		return "", "", "", err
	}
	const body = "{}"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.address, strings.NewReader(body))
	if err != nil {
		return "", "", "", err
	}
	req.Header.Set("Content-Type", "application/x-amz-json-1.1")
	req.Header.Set("X-Amz-Target", "AmazonEC2ContainerRegistry_V20150921.GetAuthorizationToken")
	sigv4.Signer{Creds: creds, Region: s.region, Service: "ecr"}.Sign(req, sigv4.HexSHA256([]byte(body)), s.clock.Now())
	resp, err := s.client.Do(ctx, req)
	if err != nil {
		return "", "", "", fmt.Errorf("asking the registry service: %w", err)
	}
	raw, rerr := io.ReadAll(io.LimitReader(resp.Body, ecrAnswer))
	if ended := errors.Join(rerr, resp.Body.Close()); ended != nil {
		return "", "", "", ended
	}
	if resp.StatusCode != http.StatusOK {
		return "", "", "", fmt.Errorf("the registry service answered %d", resp.StatusCode)
	}
	var out struct {
		Data []struct {
			Token    string `json:"authorizationToken"`
			Endpoint string `json:"proxyEndpoint"`
		} `json:"authorizationData"`
	}
	bad := errors.New("the registry service's answer is not a sign-in")
	if json.Unmarshal(raw, &out) != nil || len(out.Data) != 1 {
		return "", "", "", bad
	}
	plain, err := base64.StdEncoding.DecodeString(out.Data[0].Token)
	if err != nil {
		return "", "", "", bad
	}
	_, password, ok := strings.Cut(string(plain), ":")
	u, err := url.Parse(out.Data[0].Endpoint)
	if !ok || password == "" || err != nil || u.Host == "" {
		return "", "", "", bad
	}
	return u.Host, password, out.Data[0].Token, nil
}
