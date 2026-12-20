package git

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// certPEM is a self-signed certificate authority, made for the test.
func certPEM(t *testing.T) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "a private authority"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func writeMode(t *testing.T, dir, name string, body []byte, mode os.FileMode) string {
	t.Helper()
	p := filepath.Join(dir, name)
	// The file is made as tight as the tests' hygiene wants and then given the mode the test names, which may be looser.
	if err := os.WriteFile(p, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	return p
}

// The bundle Git is given holds the system's authorities and the owner's, and nothing less: a file another user can read, a file with no
// certificate in it and a name that is no file are refused.
func TestTrustBundleAddsTheOwnersAuthoritiesToTheSystemsAndRefusesWhatItCannotTrust(t *testing.T) {
	dir := t.TempDir()
	own := certPEM(t)
	good := writeMode(t, dir, "ca.pem", own, 0o600)
	out, err := TrustBundle(good, dir)
	if errors.Is(err, ErrNoSystemBundle) {
		t.Fatal("this machine has no system bundle of certificate authorities; the tests need one")
	}
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(out)
	if err != nil || !strings.Contains(string(got), strings.TrimSpace(string(own))) || len(got) <= len(own) {
		t.Fatalf("the bundle holds the owner's certificate and the system's: %d bytes, %v", len(got), err)
	}
	if info, serr := os.Stat(out); serr != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the bundle's mode: %v %v", info, serr)
	}
	for name, p := range map[string]string{
		"a file another user can read": writeMode(t, dir, "open.pem", own, 0o644),
		"a file with no certificate":   writeMode(t, dir, "empty.pem", []byte("not a certificate\n"), 0o600),
		"a name that is no file":       filepath.Join(dir, "missing.pem"),
		"a directory":                  dir,
	} {
		if _, err := TrustBundle(p, dir); !errors.Is(err, ErrCAFile) {
			t.Errorf("%s: %v, want ErrCAFile", name, err)
		}
	}
}

// With a bundle in the Config, Git is told to verify against it, in the environment of every command; with none it is told nothing.
func TestAClientWithABundleTellsGitToVerifyAgainstIt(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"})
	target := newTarget(t)
	for _, bundle := range []string{"", "/var/empty/bundle.pem"} {
		rec := &recorder{next: execRunner{}}
		c, err := New(t.Context(), Config{Runner: versioned{next: rec}, Program: testGit, Scratch: t.TempDir(), AllowLocal: true, CAFile: bundle})
		if err != nil {
			t.Fatal(err)
		}
		if err = c.Mirror(t.Context(), Source{URL: fileURL(origin)}, Source{URL: fileURL(target)}, MirrorOptions{Prefixes: []string{"refs/heads/"}}); err != nil {
			t.Fatal(err)
		}
		saw := false
		rec.mu.Lock()
		for _, cmd := range rec.cmds {
			keyed := slices.ContainsFunc(cmd.Env, func(e string) bool {
				return strings.HasPrefix(e, "GIT_CONFIG_KEY_") && strings.HasSuffix(e, "=http.sslCAInfo")
			})
			valued := slices.ContainsFunc(cmd.Env, func(e string) bool {
				return bundle != "" && strings.HasPrefix(e, "GIT_CONFIG_VALUE_") && strings.HasSuffix(e, "="+bundle)
			})
			saw = saw || keyed && valued
		}
		rec.mu.Unlock()
		if saw != (bundle != "") {
			t.Errorf("with bundle %q: git was told to verify against a bundle: %v", bundle, saw)
		}
	}
}
