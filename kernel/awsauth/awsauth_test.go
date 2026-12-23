package awsauth_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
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
		awsauth.Instance:    {Clock: fake.clock, Instance: true, InstanceEndpoint: server.URL, Allowed: loopback},
		awsauth.PodIdentity: {Clock: fake.clock, ContainerURI: server.URL + "/v1/credentials", ContainerTokenFile: token},
		awsauth.WebIdentity: {Clock: fake.clock, WebIdentityTokenFile: token, RoleARN: "arn:aws:iam::123456789012:role/r", Region: "eu-west-1", STSEndpoint: server.URL, Allowed: loopback},
	}
}

func TestEachIdentityIsRefreshedBeforeItEnds(t *testing.T) {
	for _, kind := range []string{awsauth.Instance, awsauth.PodIdentity, awsauth.WebIdentity} {
		t.Run(kind, func(t *testing.T) {
			fake := &aws{clock: clock.NewFake(start)}
			source, err := awsauth.New(t.Context(), configs(t, fake)[kind])
			if err != nil {
				t.Fatal(err)
			}
			if source.Kind() != kind {
				t.Fatalf("kind %q", source.Kind())
			}
			want := func(after time.Duration, key string) {
				t.Helper()
				fake.clock.Advance(after)
				within, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				got, err := source.Credentials(t.Context())
				// New ones are asked for beside the callers: the old ones are handed out until they are in.
				for err == nil && got.AccessKeyID != key && within.Err() == nil {
					runtime.Gosched()
					got, err = source.Credentials(t.Context())
				}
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
			if !errors.Is(err, awsauth.ErrUnavailable) || strings.Contains(testlib.ErrorText(err)+source.String(), secret) || strings.Contains(testlib.ErrorText(err), "POD-TOKEN") {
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
		"nothing set takes no identity":   {nil, ""},
		"the instance profile, asked for": {map[string]string{"INSTANCE": "1"}, awsauth.Instance},
		"a role and no token":             {map[string]string{"AWS_ROLE_ARN": "arn", "INSTANCE": "1"}, ""},
		"a pod token and no address":      {map[string]string{"AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE": "/t", "INSTANCE": "1"}, ""},
		"https to a public host":          {map[string]string{"AWS_CONTAINER_CREDENTIALS_FULL_URI": "https://example.com/creds"}, ""},
		"web identity first": {map[string]string{"AWS_WEB_IDENTITY_TOKEN_FILE": "/t", "AWS_ROLE_ARN": "arn", "AWS_REGION": "eu-west-1",
			"AWS_CONTAINER_CREDENTIALS_FULL_URI": "http://169.254.170.23/v1/credentials"}, awsauth.WebIdentity},
		"pod identity":                    {map[string]string{"AWS_CONTAINER_CREDENTIALS_FULL_URI": "http://169.254.170.23/v1/credentials"}, awsauth.PodIdentity},
		"a token sent to another host":    {map[string]string{"AWS_CONTAINER_CREDENTIALS_FULL_URI": "http://example.com/creds"}, ""},
		"a web identity with no role":     {map[string]string{"AWS_WEB_IDENTITY_TOKEN_FILE": "/t", "AWS_REGION": "eu-west-1"}, ""},
		"a region that would name a host": {map[string]string{"AWS_WEB_IDENTITY_TOKEN_FILE": "/t", "AWS_ROLE_ARN": "arn", "AWS_REGION": "x.evil.test/"}, ""},
	} {
		cfg := awsauth.Env(func(k string) string { return c.env[k] }, clock.NewFake(start))
		cfg.Instance = c.env["INSTANCE"] != ""
		source, err := awsauth.New(t.Context(), cfg)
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

// While the old credentials work nobody waits for new ones, however long the service takes; after their end a caller waits for them
// only as long as its own context lasts, and the service is asked once for all of them.
func TestNobodyWaitsBehindAnotherForCredentials(t *testing.T) {
	fake := &aws{clock: clock.NewFake(start)}
	var hang sync.Mutex
	asked := make(chan struct{}, 100)
	held := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if held {
			asked <- struct{}{}
			hang.Lock()
			hang.Unlock()
		}
		fake.ServeHTTP(w, r)
	}))
	defer server.Close()
	source, err := awsauth.New(t.Context(), awsauth.Config{Clock: fake.clock, ContainerURI: server.URL + "/v1/credentials"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = source.Credentials(t.Context()); err != nil {
		t.Fatal(err)
	}
	hang.Lock()
	held = true
	release := sync.OnceFunc(hang.Unlock)
	defer release()
	get := func(ctx context.Context) <-chan error {
		done := make(chan error, 1)
		go func() {
			_, gerr := source.Credentials(ctx)
			done <- gerr
		}()
		return done
	}
	within, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	fake.clock.Advance(55 * time.Minute)
	for range 5 {
		select {
		case gerr := <-get(t.Context()):
			if gerr != nil {
				t.Fatal(gerr)
			}
		case <-within.Done():
			t.Fatal("a caller with working credentials waited for new ones")
		}
	}
	fake.clock.Advance(10 * time.Minute)
	gone, stop := context.WithCancel(t.Context())
	first := get(t.Context())
	stop()
	select {
	case gerr := <-get(gone):
		if !errors.Is(gerr, context.Canceled) {
			t.Errorf("a caller that gave up: %v", gerr)
		}
	case <-within.Done():
		t.Fatal("a caller that gave up waited behind another")
	}
	release()
	if gerr := <-first; gerr != nil {
		t.Fatal(gerr)
	}
	if n := len(asked); n != 1 {
		t.Errorf("the service was asked %d times for them, want 1", n)
	}
}

// onceBroken is a clock whose second reading, which is the ask's own, panics.
type onceBroken struct {
	clock.Clock
	reads *atomic.Int32
}

func (c onceBroken) Now() time.Time {
	if c.reads.Add(1) == 2 {
		panic("broken")
	}
	return c.Clock.Now()
}

// An ask that ends in a panic is over: the next caller asks again instead of waiting on it for ever.
func TestAnAskThatPanickedIsAskedAgain(t *testing.T) {
	fake := &aws{clock: clock.NewFake(start)}
	cfg := configs(t, fake)[awsauth.PodIdentity]
	cfg.Clock = onceBroken{fake.clock, new(atomic.Int32)}
	source, err := awsauth.New(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := source.Credentials(t.Context()); !errors.Is(err, awsauth.ErrUnavailable) {
		t.Fatalf("the first ask: %v", err)
	}
	if got, err := source.Credentials(t.Context()); err != nil || got.AccessKeyID != "KEY2" {
		t.Fatalf("the next ask: %q, %v", got.AccessKeyID, err)
	}
}
