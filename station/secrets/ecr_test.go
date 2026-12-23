package secrets_test

import (
	"context"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/sigv4"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

// ecrStandIn answers ecr:GetAuthorizationToken to a request the role's keys signed, and to nothing else.
func ecrStandIn(t *testing.T, creds sigv4.Credentials, at time.Time, status *int) *httptest.Server {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		again := r.Clone(r.Context())
		again.URL.Scheme, again.URL.Host, again.Header = "https", r.Host, http.Header{}
		for _, name := range []string{"Content-Type", "X-Amz-Target"} {
			again.Header.Set(name, r.Header.Get(name))
		}
		sigv4.Signer{Creds: creds, Region: "us-east-2", Service: "ecr"}.Sign(again, sigv4.HexSHA256(body), at)
		if r.Header.Get("Authorization") != again.Header.Get("Authorization") || r.Header.Get("X-Amz-Target") != "AmazonEC2ContainerRegistry_V20150921.GetAuthorizationToken" || *status != 0 {
			http.Error(w, "made-up-secret-in-an-answer", max(*status, http.StatusForbidden))
			return
		}
		token := base64.StdEncoding.EncodeToString([]byte("AWS:registry-password"))
		if _, err := io.WriteString(w, `{"authorizationData":[{"authorizationToken":"`+token+`","proxyEndpoint":"https://123456789012.dkr.ecr.us-east-2.amazonaws.com"}]}`); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestAnECRStoreGivesAStepItsRegistrySignIn(t *testing.T) {
	creds := sigv4.Credentials{AccessKeyID: "ASIAEXAMPLE", SecretAccessKey: "role-secret", SessionToken: "role-session"}
	at := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	status := 0
	server := ecrStandIn(t, creds, at, &status)
	dir := t.TempDir()
	ca := filepath.Join(dir, "ca.pem")
	file := filepath.Join(dir, "stores.json")
	err := errors.Join(
		os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0o600),
		os.WriteFile(file, []byte(`{"stores":[{"name":"ecr","kind":"ecr","region":"us-east-2","endpoint":"`+server.URL+`","ca_file":"`+ca+`","allow_networks":["127.0.0.0/8"]}]}`), 0o600),
	)
	if err != nil {
		t.Fatal(err)
	}
	stores, err := secrets.LoadStores(file, secrets.StoreOptions{Clock: clock.NewFake(at), AWS: func(bool) (secrets.AWSCredentials, error) {
		return func(context.Context) (sigv4.Credentials, error) { return creds, nil }, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	ceilingFile := filepath.Join(dir, "ceiling.json")
	if werr := os.WriteFile(ceilingFile, []byte(`{"rules":[{"stores":["ecr"],"keys":["*"],"uses":["env","git"],"hosts":["*"]}]}`), 0o600); werr != nil {
		t.Fatal(werr)
	}
	ceiling, err := secrets.LoadCeiling(ceilingFile)
	if err != nil {
		t.Fatal(err)
	}
	layer := secrets.NewLayer(stores, ceiling)
	if !layer.UsesCloudIdentity() {
		t.Error("an ecr store is a cloud identity")
	}
	ask := func(key, event string) (secrets.Grant, error) {
		return layer.Resolve(t.Context(), secrets.Request{Ref: secrets.Ref{Store: "ecr", Key: key}, Use: secrets.UseEnv, Repository: "app", Event: event})
	}
	grant, err := ask("login", "push")
	if err != nil {
		t.Fatal(err)
	}
	auth := base64.StdEncoding.EncodeToString([]byte("AWS:registry-password"))
	if grant.Files["config.json"] != `{"auths":{"123456789012.dkr.ecr.us-east-2.amazonaws.com":{"auth":"`+auth+`"}}}` ||
		grant.Files["registry"] != "123456789012.dkr.ecr.us-east-2.amazonaws.com\n" || grant.Value != "" || !slices.Equal(grant.Masks, []string{"registry-password", auth}) {
		t.Errorf("files %v, masks %d", grant.Files, len(grant.Masks))
	}
	for name, c := range map[string]struct {
		key, event string
		want       error
	}{
		"another key":            {"admin", "push", secrets.ErrEnvOnly},
		"a pull request":         {"login", "pull_request", secrets.ErrEvent},
		"a run of unknown cause": {"login", "", secrets.ErrEvent},
	} {
		if _, err := ask(c.key, c.event); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	status = http.StatusInternalServerError
	if _, err := ask("login", "manual"); !errors.Is(err, secrets.ErrUnavailable) || errors.Unwrap(err) != nil {
		t.Errorf("a service that refuses: %v", err)
	}
}
