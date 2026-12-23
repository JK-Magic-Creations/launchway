// Package awsauth gets the AWS credentials of the role the program runs as, so that no access key is saved anywhere: a web identity
// token (EKS with IAM roles for service accounts), the credentials endpoint of EKS Pod Identity, or the instance profile of an EC2
// machine (instance metadata, version 2 only). It is the one place that does so, for the server and for the Station, with no cloud SDK.
//
// Credentials are kept in memory and asked for again before they end. No value of them is ever in an error or a log: an answer of a
// credential service is never quoted.
package awsauth

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/sigv4"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

// The errors of a Source.
var (
	ErrConfig      = errors.New("awsauth: a bad configuration")
	ErrUnavailable = errors.New("awsauth: the AWS credentials of the role could not be had")
)

// The kinds of identity, as Kind names them.
const (
	WebIdentity = "web identity"
	PodIdentity = "pod identity"
	Instance    = "instance profile"
)

const (
	// refreshBefore is how long before their end credentials are asked for again. The services give new ones at least five minutes before.
	refreshBefore = 10 * time.Minute
	// askAgain is the least time between two asks while the old credentials still work, and failPause the least after an ask
	// that left none that do.
	askAgain  = time.Minute
	failPause = 5 * time.Second
	// askFor bounds one ask, whoever waits for it.
	askFor = 3 * timeout
	// longest is the longest credentials are trusted, whatever end an answer names.
	longest = 12 * time.Hour
	// timeout bounds each request: the metadata services are on the machine, the token service is near.
	timeout = 5 * time.Second
	// maxAnswer and maxToken bound what is read from a service and from a token file.
	maxAnswer = 64 << 10
	maxToken  = 64 << 10

	instanceEndpoint = "http://169.254.169.254"
)

// podAddresses are the addresses the credentials endpoint of a pod or a task may have over plain HTTP.
func podAddresses() []netip.Addr {
	return []netip.Addr{netip.MustParseAddr("169.254.170.23"), netip.MustParseAddr("fd00:ec2::23"), netip.MustParseAddr("169.254.170.2")}
}

// Config says which identity the program has. Env fills it from the variables AWS sets; nothing else here reads the environment.
type Config struct {
	Clock clock.Clock
	// Region is the region of the token service of a web identity; it is required for one.
	Region string
	// WebIdentityTokenFile and RoleARN are set together by EKS for a service account with a role.
	WebIdentityTokenFile, RoleARN, SessionName string
	// ContainerURI and ContainerTokenFile are set by EKS Pod Identity (and ECS).
	ContainerURI, ContainerTokenFile, ContainerToken string
	// Instance allows the machine's instance profile when there is no web identity and no pod endpoint. It is never taken unasked:
	// in a pod it is the node's role.
	Instance bool
	// STSEndpoint and InstanceEndpoint replace the AWS addresses, and Allowed the private ranges they may be in: a private endpoint, or a test.
	STSEndpoint, InstanceEndpoint string
	Allowed                       []netip.Prefix
}

// Env is the Config that the variables AWS sets describe. get is the process's os.Getenv.
func Env(get func(string) string, clk clock.Clock) Config {
	region := get("AWS_REGION")
	if region == "" {
		region = get("AWS_DEFAULT_REGION")
	}
	uri := get("AWS_CONTAINER_CREDENTIALS_FULL_URI")
	if uri == "" {
		if rel := get("AWS_CONTAINER_CREDENTIALS_RELATIVE_URI"); rel != "" {
			uri = "http://169.254.170.2" + rel
		}
	}
	return Config{Clock: clk, Region: region, WebIdentityTokenFile: get("AWS_WEB_IDENTITY_TOKEN_FILE"), RoleARN: get("AWS_ROLE_ARN"),
		SessionName: get("AWS_ROLE_SESSION_NAME"), ContainerURI: uri, ContainerTokenFile: get("AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE"),
		ContainerToken: get("AWS_CONTAINER_AUTHORIZATION_TOKEN")}
}

// Source gives the current credentials of the role. It is safe for use by several goroutines.
type Source struct {
	cfg    Config
	client *httpclient.Client
	kind   string

	start func() *ask // makes one ask, under the context New was given

	mu      sync.Mutex
	creds   sigv4.Credentials
	expires time.Time
	notTill time.Time // no new ask before this
	failed  error     // why the last ask that left no credentials failed
	asking  *ask      // the one ask under way, or nil
}

// ask is one request for new credentials, which any number of callers wait for.
type ask struct {
	done chan struct{}
	task *spawn.Task
}

// New checks the Config and picks the identity: a web identity, then a pod's credentials endpoint, then, when the Config allows it,
// the instance profile. Half a set of variables is refused, so a mistake never ends in another identity. It asks nothing yet. New
// credentials are asked for under ctx, which lasts as long as the Source is used, not under the context of whoever wants them first:
// others wait for the same ask.
func New(ctx context.Context, cfg Config) (*Source, error) {
	if cfg.Clock == nil {
		return nil, fmt.Errorf("%w: a clock", ErrConfig)
	}
	kind, allowed, err := pick(cfg)
	if err != nil {
		return nil, err
	}
	s := &Source{cfg: cfg, kind: kind}
	s.start = s.starter(ctx)
	opts := []httpclient.Option{httpclient.WithMaxRedirects(0)}
	for i, p := range allowed {
		opts = append(opts, httpclient.WithAllowedRange(httpclient.Range{Name: fmt.Sprintf("aws-identity-%d", i+1), Prefix: p}))
	}
	client, err := httpclient.New(timeout, opts...)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrConfig, err)
	}
	s.client = client
	return s, nil
}

// pick says which identity the Config gives, and the addresses beside its own that asking for it needs.
func pick(cfg Config) (kind string, allowed []netip.Prefix, err error) {
	allowed = append([]netip.Prefix(nil), cfg.Allowed...)
	switch {
	case (cfg.WebIdentityTokenFile == "") != (cfg.RoleARN == ""):
		return "", nil, fmt.Errorf("%w: AWS_WEB_IDENTITY_TOKEN_FILE and AWS_ROLE_ARN are set together or not at all", ErrConfig)
	case cfg.ContainerURI == "" && (cfg.ContainerTokenFile != "" || cfg.ContainerToken != ""):
		return "", nil, fmt.Errorf("%w: a pod authorization token is set and AWS_CONTAINER_CREDENTIALS_FULL_URI is not", ErrConfig)
	case cfg.WebIdentityTokenFile != "":
		if cfg.Region == "" && cfg.STSEndpoint == "" {
			return "", nil, fmt.Errorf("%w: a web identity token needs AWS_REGION", ErrConfig)
		}
		if strings.ContainsFunc(cfg.Region, notInARegion) {
			return "", nil, fmt.Errorf("%w: the region has lower-case letters, digits and '-'", ErrConfig)
		}
		return WebIdentity, allowed, nil
	case cfg.ContainerURI != "":
		addr, err := checkContainerURI(cfg.ContainerURI)
		if err != nil {
			return "", nil, err
		}
		allowed = append(allowed, netip.PrefixFrom(addr, addr.BitLen()))
		return PodIdentity, allowed, nil
	case !cfg.Instance:
		return "", nil, fmt.Errorf("%w: there is no web identity token and no pod credentials endpoint, and the machine's instance profile was not asked for", ErrConfig)
	default:
		allowed = append(allowed, netip.MustParsePrefix("169.254.169.254/32"), netip.MustParsePrefix("fd00:ec2::254/128"))
		return Instance, allowed, nil
	}
}

// notInARegion says that a letter is in no AWS region's name, which becomes part of the token service's host name.
func notInARegion(r rune) bool { return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' }

// checkContainerURI allows the pod's credentials endpoint over plain HTTP at the pod's own addresses and nowhere else, so the pod's
// token never leaves the machine, and returns that address. EKS and ECS use no other.
func checkContainerURI(raw string) (netip.Addr, error) {
	u, err := url.Parse(raw)
	if err == nil && u.User == nil && u.Scheme == "http" {
		if addr, aerr := netip.ParseAddr(u.Hostname()); aerr == nil && (addr.IsLoopback() || slices.Contains(podAddresses(), addr)) {
			return addr, nil
		}
	}
	return netip.Addr{}, fmt.Errorf("%w: the pod's credentials endpoint is http at the pod identity address", ErrConfig)
}

// Kind says which identity the Source uses.
func (s *Source) Kind() string { return s.kind }

// String names the Source and nothing it holds.
func (s *Source) String() string { return "AWS identity: " + s.kind }

// Credentials are the current credentials. Near their end new ones are asked for beside the callers, who go on with the old ones
// while those work. With none that work, a caller waits for the one ask under way, for as long as its own context lasts.
func (s *Source) Credentials(ctx context.Context) (sigv4.Credentials, error) {
	s.mu.Lock()
	now := s.cfg.Clock.Now()
	live := now.Before(s.expires)
	if live && now.Before(s.expires.Add(-refreshBefore)) {
		defer s.mu.Unlock()
		return s.creds, nil
	}
	if s.asking == nil && !now.Before(s.notTill) {
		s.asking = s.start()
	}
	a, creds, failed := s.asking, s.creds, s.failed
	s.mu.Unlock()
	switch {
	case live:
		return creds, nil
	case a == nil:
		return sigv4.Credentials{}, failed
	}
	select {
	case <-a.done:
	case <-ctx.Done():
		return sigv4.Credentials{}, ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.cfg.Clock.Now().Before(s.expires) {
		if s.failed == nil {
			return sigv4.Credentials{}, fmt.Errorf("%w (%s): the ask did not finish", ErrUnavailable, s.kind)
		}
		return sigv4.Credentials{}, s.failed
	}
	return s.creds, nil
}

// starter gives the function that makes one ask, under life.
func (s *Source) starter(life context.Context) func() *ask {
	return func() *ask {
		a := &ask{done: make(chan struct{})}
		a.task = spawn.Go(life, "aws credentials", func(c context.Context) error {
			// Cleared however the ask ends, a panic included, so the next caller asks again.
			defer func() {
				s.mu.Lock()
				s.asking = nil
				s.mu.Unlock()
				close(a.done)
			}()
			within, cancel := context.WithTimeout(c, askFor)
			defer cancel()
			creds, expires, err := s.fetch(within)
			s.mu.Lock()
			defer s.mu.Unlock()
			now := s.cfg.Clock.Now()
			if err == nil && !expires.After(now) {
				err = errors.New("they have ended already")
			}
			if err != nil {
				s.failed = fmt.Errorf("%w (%s): %w", ErrUnavailable, s.kind, err)
				s.notTill = now.Add(failPause)
				if now.Before(s.expires) {
					s.notTill = now.Add(askAgain)
				}
				return s.failed
			}
			if most := now.Add(longest); expires.After(most) {
				expires = most
			}
			creds.Expires = expires
			s.creds, s.expires, s.failed, s.notTill = creds, expires, nil, now.Add(askAgain)
			return nil
		})
		return a
	}
}

func (s *Source) fetch(ctx context.Context) (sigv4.Credentials, time.Time, error) {
	switch s.kind {
	case WebIdentity:
		return s.webIdentity(ctx)
	case PodIdentity:
		return s.podIdentity(ctx)
	default:
		return s.instance(ctx)
	}
}

// send makes one request and returns the body of a 200. A refusal gives its status and nothing of its body.
func (s *Source) send(ctx context.Context, method, target string, header map[string]string, body string) ([]byte, int, error) {
	var rd io.Reader = http.NoBody
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return nil, 0, errors.New("the request could not be made")
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := s.client.Do(ctx, req)
	if err != nil {
		return nil, 0, err
	}
	raw, rerr := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err := errors.Join(rerr, resp.Body.Close()); err != nil {
		return nil, resp.StatusCode, err
	}
	if len(raw) > maxAnswer {
		return nil, resp.StatusCode, errors.New("the answer is too large")
	}
	return raw, resp.StatusCode, nil
}

// temporary is the answer of the instance metadata and of a pod's credentials endpoint.
type temporary struct {
	Code            string
	AccessKeyID     string `json:"AccessKeyId"`
	SecretAccessKey string
	Token           string
	Expiration      time.Time
}

func readTemporary(raw []byte) (sigv4.Credentials, time.Time, error) {
	var t temporary
	if err := json.Unmarshal(raw, &t); err != nil || t.AccessKeyID == "" || t.SecretAccessKey == "" || t.Token == "" || t.Expiration.IsZero() ||
		t.Code != "" && t.Code != "Success" {
		return sigv4.Credentials{}, time.Time{}, errors.New("the answer holds no credentials")
	}
	return sigv4.Credentials{AccessKeyID: t.AccessKeyID, SecretAccessKey: t.SecretAccessKey, SessionToken: t.Token}, t.Expiration, nil
}

// instance asks the instance metadata service, with a session token (version 2); version 1 is never used.
func (s *Source) instance(ctx context.Context) (none sigv4.Credentials, end time.Time, err error) {
	base := s.cfg.InstanceEndpoint
	if base == "" {
		base = instanceEndpoint
	}
	token, status, err := s.send(ctx, http.MethodPut, base+"/latest/api/token", map[string]string{"X-Aws-Ec2-Metadata-Token-Ttl-Seconds": "21600"}, "")
	if err != nil || status != http.StatusOK {
		return none, end, fmt.Errorf("the instance metadata gave no session token (status %d): on a machine in a container it needs a response hop limit of 2: %w", status, orRefused(err))
	}
	header := map[string]string{"X-Aws-Ec2-Metadata-Token": string(token)}
	roles := base + "/latest/meta-data/iam/security-credentials/"
	names, status, err := s.send(ctx, http.MethodGet, roles, header, "")
	name, _, _ := strings.Cut(strings.TrimSpace(string(names)), "\n")
	if err != nil || status != http.StatusOK || name == "" {
		return none, end, fmt.Errorf("the machine has no instance profile (status %d): %w", status, orRefused(err))
	}
	raw, status, err := s.send(ctx, http.MethodGet, roles+url.PathEscape(name), header, "")
	if err != nil || status != http.StatusOK {
		return none, end, fmt.Errorf("the instance metadata gave no credentials (status %d): %w", status, orRefused(err))
	}
	return readTemporary(raw)
}

var errRefused = errors.New("refused")

func orRefused(err error) error {
	if err != nil {
		return err
	}
	return errRefused
}

// podIdentity asks the pod's credentials endpoint with the pod's token, which is read each time: it is rotated.
func (s *Source) podIdentity(ctx context.Context) (none sigv4.Credentials, end time.Time, err error) {
	token := s.cfg.ContainerToken
	if s.cfg.ContainerTokenFile != "" {
		if token, err = readToken(s.cfg.ContainerTokenFile); err != nil {
			return none, end, err
		}
	}
	header := map[string]string{}
	if token != "" {
		header["Authorization"] = token
	}
	raw, status, err := s.send(ctx, http.MethodGet, s.cfg.ContainerURI, header, "")
	if err != nil || status != http.StatusOK {
		return none, end, fmt.Errorf("the pod's credentials endpoint gave none (status %d): %w", status, orRefused(err))
	}
	return readTemporary(raw)
}

// readToken reads a token from its file through the file's directory: a link is followed within it, as a projected token's is, and
// nowhere else.
func readToken(path string) (string, error) {
	dir, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return "", fmt.Errorf("the token file: %w", err)
	}
	f, err := dir.Open(filepath.Base(path))
	if err != nil {
		return "", fmt.Errorf("the token file: %w", errors.Join(err, dir.Close()))
	}
	raw, rerr := io.ReadAll(io.LimitReader(f, maxToken+1))
	if err := errors.Join(rerr, f.Close(), dir.Close()); err != nil {
		return "", fmt.Errorf("the token file: %w", err)
	}
	token := strings.TrimSpace(string(raw))
	if token == "" || len(raw) > maxToken || strings.ContainsAny(token, "\r\n") {
		return "", errors.New("the token file holds no token")
	}
	return token, nil
}

// webIdentity exchanges the service account's token for the role's credentials (AssumeRoleWithWebIdentity), a request that is not signed.
func (s *Source) webIdentity(ctx context.Context) (none sigv4.Credentials, end time.Time, err error) {
	token, err := readToken(s.cfg.WebIdentityTokenFile)
	if err != nil {
		return none, end, err
	}
	endpoint := s.cfg.STSEndpoint
	if endpoint == "" {
		endpoint = "https://sts." + s.cfg.Region + ".amazonaws.com"
		if strings.HasPrefix(s.cfg.Region, "cn-") {
			endpoint += ".cn"
		}
	}
	name := s.cfg.SessionName
	if name == "" {
		name = "launchway"
	}
	form := url.Values{"Action": {"AssumeRoleWithWebIdentity"}, "Version": {"2011-06-15"}, "RoleArn": {s.cfg.RoleARN},
		"RoleSessionName": {name}, "WebIdentityToken": {token}}
	raw, status, err := s.send(ctx, http.MethodPost, endpoint+"/", map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, form.Encode())
	if err != nil {
		return none, end, fmt.Errorf("the token service: %w", err)
	}
	if status != http.StatusOK {
		var refusal struct {
			Code string `xml:"Error>Code"`
		}
		if xerr := xml.Unmarshal(raw, &refusal); xerr != nil || !plainCode(refusal.Code) {
			refusal.Code = "no code"
		}
		return none, end, fmt.Errorf("the token service refused the role (status %d, %s): check the role's trust policy", status, refusal.Code)
	}
	var answer struct {
		ID      string    `xml:"AssumeRoleWithWebIdentityResult>Credentials>AccessKeyId"`
		Secret  string    `xml:"AssumeRoleWithWebIdentityResult>Credentials>SecretAccessKey"`
		Session string    `xml:"AssumeRoleWithWebIdentityResult>Credentials>SessionToken"`
		Ends    time.Time `xml:"AssumeRoleWithWebIdentityResult>Credentials>Expiration"`
	}
	if xerr := xml.Unmarshal(raw, &answer); xerr != nil || answer.ID == "" || answer.Secret == "" || answer.Session == "" || answer.Ends.IsZero() {
		return none, end, errors.New("the token service's answer holds no credentials")
	}
	return sigv4.Credentials{AccessKeyID: answer.ID, SecretAccessKey: answer.Secret, SessionToken: answer.Session}, answer.Ends, nil
}

// plainCode says whether a service's error code is a word, so it can be quoted.
func plainCode(code string) bool {
	return code != "" && len(code) <= 64 && !strings.ContainsFunc(code, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && r != '.'
	})
}
