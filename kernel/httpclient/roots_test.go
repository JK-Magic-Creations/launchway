package httpclient_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

// authority is a certificate authority the test makes for itself, and a server certificate it signed for the loopback address.
type authority struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

// newAuthority makes a certificate authority with the name given.
func newAuthority(t *testing.T, name string) authority {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: name},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return authority{cert: cert, key: key}
}

// pemOf is the PEM text of the authority's certificate.
func (a authority) pemOf() []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: a.cert.Raw})
}

// serve starts a TLS server on the loopback address whose certificate a is signed by authority.
func serve(t *testing.T, signer authority) *httptest.Server {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, signer.cert, &key.PublicKey, signer.key)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if _, err := w.Write([]byte("ok")); err != nil {
			t.Errorf("write: %v", err)
		}
	}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

// getOnce asks a server for its page with the client and reports the error, closing the body when there is one.
func getOnce(t *testing.T, c *httpclient.Client, url string) error {
	t.Helper()
	resp, err := c.Get(t.Context(), url)
	if err != nil {
		return err
	}
	closeBody(t, resp)
	return nil
}

func TestAServerWithAnotherAuthorityIsRefusedWithoutTheRoots(t *testing.T) {
	private := newAuthority(t, "private test authority")
	srv := serve(t, private)
	c := newClient(t, time.Minute)
	err := getOnce(t, c, srv.URL)
	var unknown x509.UnknownAuthorityError
	if !errors.As(err, &unknown) {
		t.Fatalf("a server of an authority the client does not trust: %v, want an unknown authority", err)
	}
}

func TestAServerOfTheExtraRootsAuthorityIsAccepted(t *testing.T) {
	private := newAuthority(t, "private test authority")
	srv := serve(t, private)
	c := newClient(t, time.Minute, httpclient.WithExtraRoots(private.pemOf()))
	if err := getOnce(t, c, srv.URL); err != nil {
		t.Fatalf("a server of the authority given as extra roots: %v", err)
	}
}

func TestTheExtraRootsOfAnotherAuthorityDoNotVouchForTheServer(t *testing.T) {
	private := newAuthority(t, "private test authority")
	other := newAuthority(t, "another test authority")
	srv := serve(t, private)
	c := newClient(t, time.Minute, httpclient.WithExtraRoots(other.pemOf()))
	if err := getOnce(t, c, srv.URL); err == nil {
		t.Fatal("a server certificate that another authority signed was accepted")
	}
}

func TestAMalformedPEMIsRefusedWhenTheClientIsMade(t *testing.T) {
	for _, text := range [][]byte{nil, []byte("not a certificate"), []byte("-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n")} {
		_, err := httpclient.New(time.Minute, httpclient.WithExtraRoots(text))
		if !errors.Is(err, httpclient.ErrBadOption) {
			t.Errorf("a client with roots %q: %v, want ErrBadOption", text, err)
		}
	}
}
