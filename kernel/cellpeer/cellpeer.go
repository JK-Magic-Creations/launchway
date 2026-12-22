package cellpeer

import (
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

// Label is the label the cell's peer secrets are derived for (access.Service.PeerSecrets).
const Label = "cell peers"

// serverName is the name every answering server's certificate is made for, after the version of the key: the asking side requires it whatever address the operator
// gave, so no certificate depends on the address.
const serverName = "cell-peer.launchway.internal"

// dialTime is how long a connection to a peer may take to open: peers are on one network.
const dialTime = 500 * time.Millisecond

// ErrNoSecret is an identity asked for with no secret.
var ErrNoSecret = errors.New("cellpeer: there is no peer secret")

// Identity is what one server shows to its peers and accepts from them.
type Identity struct {
	// servers and clients are the authorities of the answering and of the asking side, one for each accepted version of the key.
	servers, clients *x509.CertPool
	server, client   []tls.Certificate
	// name is the name this server asks of the one it calls.
	name string
}

// New makes the identity from the cell's peer secrets, newest first: the current version of the key and the one before it. A server
// accepts a peer under any of them. While the servers change over to a new version some have it and some do not, and each still
// shows what the other accepts: an asking server offers its certificates newest first and the other names the authorities it has,
// and it asks for the name of its own newest version, which an answering server has a certificate for under that version or the one
// before.
func New(secrets []crypt.Derived) (*Identity, error) {
	if len(secrets) == 0 {
		return nil, ErrNoSecret
	}
	id := &Identity{servers: x509.NewCertPool(), clients: x509.NewCertPool(), name: versionName(secrets[0].Version)}
	for _, secret := range secrets {
		v := secret.Version
		server, err := side(secret, "server", id.servers, x509.ExtKeyUsageServerAuth, versionName(v), versionName(v+1))
		if err != nil {
			return nil, err
		}
		client, err := side(secret, "client", id.clients, x509.ExtKeyUsageClientAuth, versionName(v))
		if err != nil {
			return nil, err
		}
		id.server, id.client = append(id.server, server), append(id.client, client)
	}
	return id, nil
}

func versionName(v uint32) string { return "v" + strconv.FormatUint(uint64(v), 10) + "." + serverName }

// side adds the authority of one side under one secret to pool and makes this process's certificate under it for names.
func side(secret crypt.Derived, of string, pool *x509.CertPool, use x509.ExtKeyUsage, names ...string) (tls.Certificate, error) {
	ca, key, err := authority(secret, of)
	if err != nil {
		return tls.Certificate{}, err
	}
	pool.AddCert(ca)
	return leaf(ca, key, use, names)
}

// The life of the certificates. They end with the key they are made from, not with a date: a key that is no longer accepted is what
// takes a certificate away.
func life() (from, to time.Time) {
	return time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2200, 1, 1, 0, 0, 0, 0, time.UTC)
}

// authority is the certificate authority of one side under one secret. Every server that has the secret makes the same one.
func authority(secret crypt.Derived, side string) (*x509.Certificate, ed25519.PrivateKey, error) {
	seed, err := hkdf.Key(sha256.New, secret.Secret[:], nil, "launchway/cellpeer/v1/"+side, ed25519.SeedSize)
	if err != nil {
		return nil, nil, err
	}
	key := ed25519.NewKeyFromSeed(seed)
	clear(seed)
	from, to := life()
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "launchway cell peers: " + side + " " + strconv.FormatUint(uint64(secret.Version), 10)},
		NotBefore: from, NotAfter: to, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		return nil, nil, fmt.Errorf("cellpeer: make the authority: %w", err)
	}
	ca, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, fmt.Errorf("cellpeer: read the authority: %w", err)
	}
	return ca, key, nil
}

// leaf is a certificate of this process, with a key of its own, signed by the authority.
func leaf(ca *x509.Certificate, caKey ed25519.PrivateKey, use x509.ExtKeyUsage, names []string) (tls.Certificate, error) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return tls.Certificate{}, err
	}
	from, to := life()
	tmpl := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: serverName}, DNSNames: names,
		NotBefore: from, NotAfter: to, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{use},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, pub, caKey)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("cellpeer: make the certificate: %w", err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

// ServerTLS is the TLS of the listener that answers peers: TLS 1.3, and no connection without a certificate of an asking peer.
func (id *Identity) ServerTLS() *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13, Certificates: id.server,
		ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: id.clients,
	}
}

// Client is the client that asks peers, at an address the operator set: it talks only to a server that proves the cell's key, and
// each of its calls ends after timeout. The address may be private or loopback; a link-local one (the cloud's metadata) stays
// refused.
func (id *Identity) Client(timeout time.Duration) (*http.Client, error) {
	options := []httpclient.Option{
		httpclient.WithPeer(id.servers, id.client, id.name, dialTime),
		httpclient.WithMaxRedirects(0),
	}
	for _, p := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "127.0.0.0/8", "::1/128", "fc00::/7"} {
		options = append(options, httpclient.WithAllowedRange(httpclient.Range{Name: "cell peers", Prefix: netip.MustParsePrefix(p)}))
	}
	c, err := httpclient.New(timeout, options...)
	if err != nil {
		return nil, err
	}
	return c.HTTPClient(), nil
}
