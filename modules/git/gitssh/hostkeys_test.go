package gitssh

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// pkcs8 is a private key in the PKCS#8 PEM form a database export holds.
func pkcs8(t *testing.T, key any) []byte {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

func TestAFileOfSeveralHostKeysGivesAllOfThemAndNoTypeTwice(t *testing.T) {
	ec, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rs, err := rsa.GenerateKey(rand.Reader, 3072)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	all := filepath.Join(dir, "all")
	if perr := os.WriteFile(all, bytes.Join([][]byte{openssh(t), pkcs8(t, ec), pkcs8(t, rs)}, nil), 0o600); perr != nil {
		t.Fatal(perr)
	}
	signers, err := LoadHostKeys(all, false)
	if err != nil || len(signers) != 3 {
		t.Fatalf("three keys: %d, %v", len(signers), err)
	}
	if got := signers[1].PublicKey().Type(); got != ssh.KeyAlgoECDSA256 {
		t.Errorf("the second key is %s", got)
	}

	// The server presents each of them: a client that trusted only the RSA key sees that one.
	r := newRig(t, func(c *Config) { c.HostKeys = signers })
	for _, s := range signers {
		var seen string
		c, derr := ssh.Dial("tcp", r.addr, &ssh.ClientConfig{User: "git", Auth: []ssh.AuthMethod{ssh.PublicKeys(r.client)},
			HostKeyAlgorithms: []string{s.PublicKey().Type()}, Timeout: 5 * time.Second,
			HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error { seen = ssh.FingerprintSHA256(k); return nil }})
		if derr != nil {
			t.Fatalf("dial: %v", derr)
		}
		closeIt(t, c)
		if seen != Fingerprint(s) {
			t.Errorf("a client that asks for %s was shown %q, want %s", s.PublicKey().Type(), seen, Fingerprint(s))
		}
	}

	two := filepath.Join(dir, "two")
	if perr := os.WriteFile(two, bytes.Join([][]byte{openssh(t), pkcs8(t, mustEd(t))}, nil), 0o600); perr != nil {
		t.Fatal(perr)
	}
	if _, err = LoadHostKeys(two, false); err == nil || !errors.Is(err, ErrHostKey) {
		t.Errorf("two keys of one type: %v", err)
	}
}

func mustEd(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// openssh is a new Ed25519 key in the OpenSSH PEM form.
func openssh(t *testing.T) []byte {
	t.Helper()
	block, err := ssh.MarshalPrivateKey(mustEd(t), "")
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(block)
}

// Bytes in the file that are no PEM block are not skipped over: a key behind them would never be read, and the server would present
// fewer keys than the file seems to hold.
func TestAHostKeyFileWithTextThatIsNoKeyIsRefused(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string][]byte{
		"text after the key":  append(openssh(t), []byte("this is not a key\n")...),
		"text before the key": append([]byte("this is not a key\n"), openssh(t)...),
		"a block cut short":   append(openssh(t), []byte("-----BEGIN PRIVATE KEY-----\nAAAA\n")...),
	} {
		path := filepath.Join(dir, "k")
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadHostKeys(path, false); !errors.Is(err, ErrHostKey) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
