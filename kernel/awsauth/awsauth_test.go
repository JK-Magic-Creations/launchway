package awsauth_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/awsauth"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

const secret = "SECRET-never-shown"

var start = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// aws is a fake of the three credential services. Each answer's key id counts the answers.
type aws struct {
	mu      sync.Mutex
	clock   *clock.Fake
	answers int
	down    bool
	seen    []string
}

func (a *aws) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return
	}
	a.seen = append(a.seen, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization")+" "+string(body))
	if a.down {
		http.Error(w, secret, http.StatusInternalServerError)
		return
	}
	ends := a.clock.Now().Add(time.Hour).Format(time.RFC3339)
	key := fmt.Sprintf("KEY%d", a.answers+1)
	out := ""
	switch r.URL.Path {
	case "/latest/api/token":
		if r.Method != http.MethodPut || r.Header.Get("X-Aws-Ec2-Metadata-Token-Ttl-Seconds") == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		out = "session"
	case "/latest/meta-data/iam/security-credentials/":
		if r.Header.Get("X-Aws-Ec2-Metadata-Token") != "session" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		out = "station-role\n"
	case "/latest/meta-data/iam/security-credentials/station-role", "/v1/credentials":
		a.answers++
		out = fmt.Sprintf(`{"Code":"Success","AccessKeyId":%q,"SecretAccessKey":%q,"Token":"T","Expiration":%q}`, key, secret, ends)
	case "/":
		a.answers++
		out = fmt.Sprintf(`<AssumeRoleWithWebIdentityResponse><AssumeRoleWithWebIdentityResult><Credentials><AccessKeyId>%s</AccessKeyId>`+
			`<SecretAccessKey>%s</SecretAccessKey><SessionToken>T</SessionToken><Expiration>%s</Expiration></Credentials></AssumeRoleWithWebIdentityResult></AssumeRoleWithWebIdentityResponse>`, key, secret, ends)
	default:
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if _, err := io.WriteString(w, out); err != nil {
		return
	}
}

// configs are the three identities, against one fake.
func configs(t *testing.T, fake *aws) map[string]awsauth.Config {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("POD-TOKEN\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loopback := []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
	return map[string]awsauth.Config{
		awsauth.Instance:    {Clock: fake.clock, InstanceEndpoint: server.URL, Allowed: loopback},
		awsauth.PodIdentity: {Clock: fake.clock, ContainerURI: server.URL + "/v1/credentials", ContainerTokenFile: token},
		awsauth.WebIdentity: {Clock: fake.clock, WebIdentityTokenFile: token, RoleARN: "arn:aws:iam::123456789012:role/r", Region: "eu-west-1", STSEndpoint: server.URL, Allowed: loopback},
	}
}

func TestEachIdentityIsRefreshedBeforeItEnds(t *testing.T) {
	for _, kind := range []string{awsauth.Instance, awsauth.PodIdentity, awsauth.WebIdentity} {
		t.Run(kind, func(t *testing.T) {
			fake := &aws{clock: clock.NewFake(start)}
			source, err := awsauth.New(configs(t, fake)[kind])
			if err != nil {
				t.Fatal(err)
			}
			if source.Kind() != kind {
				t.Fatalf("kind %q", source.Kind())
			}
			want := func(after time.Duration, key string) {
				t.Helper()
				fake.clock.Advance(after)
				got, err := source.Credentials(t.Context())
				if err != nil || got.AccessKeyID != key || got.SecretAccessKey != secret || got.SessionToken != "T" {
					t.Fatalf("after %s: key %q (%v), want %q", after, got.AccessKeyID, err, key)
				}
			}
			want(0, "KEY1")
			want(49*time.Minute, "KEY1")
			want(2*time.Minute, "KEY2") // nine minutes before the end
			fake.mu.Lock()
			fake.down = true
			fake.mu.Unlock()
			want(55*time.Minute, "KEY2") // the service is down and the old ones still work
			fake.clock.Advance(10 * time.Minute)
			_, err = source.Credentials(t.Context())
			if !errors.Is(err, awsauth.ErrUnavailable) || strings.Contains(fmt.Sprint(err, source), secret) || strings.Contains(fmt.Sprint(err), "POD-TOKEN") {
				t.Fatalf("after their end: %v", err)
			}
		})
	}
}

func TestTheIdentityIsPickedFromTheEnvironment(t *testing.T) {
	for name, c := range map[string]struct {
		env  map[string]string
		kind string
	}{
		"nothing set": {nil, awsauth.Instance},
		"web identity first": {map[string]string{"AWS_WEB_IDENTITY_TOKEN_FILE": "/t", "AWS_ROLE_ARN": "arn", "AWS_REGION": "eu-west-1",
			"AWS_CONTAINER_CREDENTIALS_FULL_URI": "http://169.254.170.23/v1/credentials"}, awsauth.WebIdentity},
		"pod identity":                     {map[string]string{"AWS_CONTAINER_CREDENTIALS_FULL_URI": "http://169.254.170.23/v1/credentials"}, awsauth.PodIdentity},
		"a token sent to another host":     {map[string]string{"AWS_CONTAINER_CREDENTIALS_FULL_URI": "http://example.com/creds"}, ""},
		"a web identity with no role":      {map[string]string{"AWS_WEB_IDENTITY_TOKEN_FILE": "/t", "AWS_REGION": "eu-west-1"}, ""},
		"a region that would name a host":  {map[string]string{"AWS_WEB_IDENTITY_TOKEN_FILE": "/t", "AWS_ROLE_ARN": "arn", "AWS_REGION": "x.evil.test/"}, ""},
		"the metadata in a pod is refused": {map[string]string{"NO_INSTANCE": "1"}, ""},
	} {
		cfg := awsauth.Env(func(k string) string { return c.env[k] }, clock.Real())
		cfg.NoInstance = c.env["NO_INSTANCE"] != ""
		source, err := awsauth.New(cfg)
		switch {
		case c.kind == "":
			if !errors.Is(err, awsauth.ErrConfig) {
				t.Errorf("%s: %v, want ErrConfig", name, err)
			}
		case err != nil || source.Kind() != c.kind:
			t.Errorf("%s: %v, %v, want %s", name, source, err, c.kind)
		}
	}
}
