package git

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// The system bundles of certificate authorities Git (through curl) reads when it is given no file of its own, in the order they are tried.
func systemBundles() []string {
	return []string{"/etc/ssl/certs/ca-certificates.crt", "/etc/pki/tls/certs/ca-bundle.crt", "/etc/ssl/ca-bundle.pem", "/etc/ssl/cert.pem"}
}

// Errors of the trust a Station's Git has.
var (
	// ErrCAFile is a file of certificate authorities that cannot be used: another user can read it or write it, it is not a file, or it
	// holds no certificate.
	ErrCAFile = errors.New("git: the file of certificate authorities cannot be used")
	// ErrNoSystemBundle is a machine where the bundle of the system's certificate authorities was not found, so none can be added to it.
	ErrNoSystemBundle = errors.New("git: the system's certificate authorities were not found, so the file cannot be added to them")
)

// TrustBundle makes the file Git is given to verify HTTPS servers with (Config.CAFile): the system's certificate authorities and the ones
// in extra, a PEM file of the Station's owner, written to dir. There is no way to verify less: the system's roots stay, and a file that
// holds no certificate is refused rather than ignored. extra must be a regular file that only its owner can read or write.
func TrustBundle(extra, dir string) (path string, err error) {
	// The file is opened through the root of its own directory: the name cannot leave it, and nothing is followed out of it.
	from, err := os.OpenRoot(filepath.Dir(extra))
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrCAFile, err)
	}
	defer func() { err = errors.Join(err, from.Close()) }()
	name := filepath.Base(extra)
	info, err := from.Lstat(name)
	switch {
	case err != nil:
		return "", fmt.Errorf("%w: %w", ErrCAFile, err)
	case !info.Mode().IsRegular():
		return "", fmt.Errorf("%w: it is not a regular file", ErrCAFile)
	case info.Mode().Perm()&0o077 != 0:
		return "", fmt.Errorf("%w: another user can read or write it; make it readable by its owner only (chmod 600)", ErrCAFile)
	}
	own, err := from.ReadFile(name)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrCAFile, err)
	}
	if !holdsCertificate(own) {
		return "", fmt.Errorf("%w: it holds no certificate", ErrCAFile)
	}
	var system []byte
	for _, p := range systemBundles() {
		if b, rerr := readIn(p); rerr == nil && holdsCertificate(b) {
			system = b
			break
		}
	}
	if system == nil {
		return "", ErrNoSystemBundle
	}
	to, err := os.OpenRoot(dir)
	if err != nil {
		return "", fmt.Errorf("git: writing the bundle of certificate authorities: %w", err)
	}
	defer func() { err = errors.Join(err, to.Close()) }()
	const bundle = "git-ca-bundle.pem"
	body := append(append(append([]byte{}, system...), '\n'), own...)
	if err = to.WriteFile(bundle, body, 0o600); err != nil {
		return "", fmt.Errorf("git: writing the bundle of certificate authorities: %w", err)
	}
	return filepath.Join(dir, bundle), nil
}

// readIn reads a file by its cleaned absolute path: the system's bundles are links out of their directory, which a root would refuse.
func readIn(path string) ([]byte, error) {
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("git: %q is not an absolute path", path)
	}
	return os.ReadFile(filepath.Clean(path))
}

func holdsCertificate(b []byte) bool {
	for {
		var block *pem.Block
		block, b = pem.Decode(b)
		if block == nil {
			return false
		}
		if block.Type == "CERTIFICATE" {
			_, err := x509.ParseCertificate(block.Bytes)
			return err == nil
		}
	}
}
