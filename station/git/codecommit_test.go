package git

import (
	"context"
	"crypto/hmac"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/sigv4"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
)

var roleCreds = sigv4.Credentials{AccessKeyID: "ASIAEXAMPLE", SecretAccessKey: "role-secret-key", SessionToken: "role+session/token="}

// codeCommitStandIn serves one repository over TLS the way CodeCommit does: it takes only the Git credential that the role's keys sign
// for this host, this path and a time near now.
func codeCommitStandIn(t *testing.T, bare string) *httptest.Server {
	t.Helper()
	backend := &cgi.Handler{Path: testGit, Args: []string{"http-backend"}, Env: []string{"GIT_PROJECT_ROOT=" + filepath.Dir(bare), "GIT_HTTP_EXPORT_ALL=1"}}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, ok := r.BasicAuth()
		key, token, _ := strings.Cut(user, "%")
		stamp, signature, _ := strings.Cut(password, "Z")
		at, err := time.Parse("20060102T150405", stamp)
		host, _, serr := net.SplitHostPort(r.Host)
		if !ok || err != nil || serr != nil || time.Since(at).Abs() > 15*time.Minute || key != roleCreds.AccessKeyID || token != roleCreds.SessionToken {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		canonical := "GIT\n/v1/repos/app\n\nhost:" + host + "\n\nhost\n"
		toSign := "AWS4-HMAC-SHA256\n" + stamp + "\n" + stamp[:8] + "/us-east-2/codecommit/aws4_request\n" + sigv4.HexSHA256([]byte(canonical))
		if !hmac.Equal([]byte(signature), []byte(sigv4.Signing(roleCreds.SecretAccessKey, stamp[:8], "us-east-2", "codecommit", toSign))) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		r.URL.Path = "/" + filepath.Base(bare) + strings.TrimPrefix(r.URL.Path, "/v1/repos/app")
		backend.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return server
}

// codeCommitClient is a client whose one store is a codecommit store at the stand-in, loaded from a store file as a Station loads it.
func codeCommitClient(t *testing.T, server *httptest.Server) *Client {
	t.Helper()
	dir := t.TempDir()
	endpoint := strings.TrimPrefix(server.URL, "https://")
	file := filepath.Join(dir, "stores.json")
	if err := os.WriteFile(file, []byte(`{"stores":[{"name":"aws","kind":"codecommit","region":"us-east-2","endpoint":"`+endpoint+`"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ca := filepath.Join(dir, "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	stores, err := secrets.LoadStores(file, secrets.StoreOptions{Clock: clock.NewFake(time.Now()), AWS: func(bool) (secrets.AWSCredentials, error) {
		return func(context.Context) (sigv4.Credentials, error) { return roleCreds, nil }, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := New(context.Background(), Config{Runner: versioned{next: execRunner{}}, Program: testGit, Scratch: t.TempDir(), Secrets: secrets.NewLayer(stores, wideCeiling(t)), CAFile: ca, AllowLocal: true})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestACodeCommitRepositoryIsClonedWithTheStationsRole(t *testing.T) {
	bare := newOrigin(t, map[string]string{"README.md": "made-up\n"})
	server := codeCommitStandIn(t, bare)
	c := codeCommitClient(t, server)
	address := server.URL + "/v1/repos/app"
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	auth := Auth{Credential: "aws:app", Hosts: []string{u.Host + u.Path}}
	dir := filepath.Join(t.TempDir(), "work")
	if _, err = c.Clone(t.Context(), Source{URL: address, Auth: auth}, dir, Checkout{}); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, filepath.Join(dir, "README.md")); got != "made-up\n" {
		t.Errorf("cloned %q", got)
	}
	// The key names the repository, so the role cannot be turned on another one through the same reference.
	auth.Credential = "aws:other"
	if _, err = c.Clone(t.Context(), Source{URL: address, Auth: auth}, filepath.Join(t.TempDir(), "work"), Checkout{}); err == nil {
		t.Error("a reference to another repository signed for this one")
	}
}
