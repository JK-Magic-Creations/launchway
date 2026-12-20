package gitssh

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/crypto/ssh"
)

// ErrHostKey is wrapped by every refusal of a host key file.
var ErrHostKey = errors.New("gitssh: the host key is not usable")

// LoadHostKeys reads the private keys of the server from a file. The file must exist, be a regular file and not be readable, writable
// or runnable by every user of the machine (a mode with any bit of "other" set is refused): a host key anyone can read is no proof of
// who the server is. With generate set, and only then, a file that does not exist is made, holding a new Ed25519 key that only its
// owner can read; this is for a development server, and a server in production is given its key, so that it keeps the same one
// across restarts and replicas, and a client that has trusted it is never told it changed. The file holds one key, or several, one
// after the other, each in PEM form (OpenSSH, PKCS#8, PKCS#1 or SEC1), at most one of each type: a server that has presented an
// Ed25519, an ECDSA and an RSA key keeps all three, so that a client that trusted any of them still finds it.
func LoadHostKeys(path string, generate bool) ([]ssh.Signer, error) {
	if path == "" {
		return nil, fmt.Errorf("%w: no file is named", ErrHostKey)
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) && generate {
		if err = generateHostKey(path); err != nil {
			return nil, err
		}
		info, err = os.Stat(path)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrHostKey, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %s is not a file", ErrHostKey, path)
	}
	if info.Mode().Perm()&0o007 != 0 {
		return nil, fmt.Errorf("%w: %s can be read by every user of this machine (mode %o); make it readable by its owner and group only", ErrHostKey, path, info.Mode().Perm())
	}
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrHostKey, err)
	}
	var signers []ssh.Signer
	seen := map[string]bool{}
	for rest := data; ; {
		block, remaining, berr := nextPEMBlock(rest, path)
		if berr != nil {
			return nil, berr
		}
		if block == nil {
			break
		}
		rest = remaining
		signer, perr := ssh.ParsePrivateKey(pem.EncodeToMemory(block))
		if perr != nil {
			// The text of the parser may quote nothing of the key, and is kept short of it anyway.
			return nil, fmt.Errorf("%w: %s holds a private key this server cannot read (a key with a passphrase is not read)", ErrHostKey, path)
		}
		kind := signer.PublicKey().Type()
		if seen[kind] {
			return nil, fmt.Errorf("%w: %s holds two keys of type %s; a server presents one of each type", ErrHostKey, path, kind)
		}
		seen[kind] = true
		signers = append(signers, signer)
	}
	if len(signers) == 0 {
		return nil, fmt.Errorf("%w: %s holds no private key this server can read (a key with a passphrase is not read)", ErrHostKey, path)
	}
	return signers, nil
}

// Fingerprint is the SHA256 fingerprint of the server's key, in the form a client shows when it asks whether to trust a host.
func Fingerprint(signer ssh.Signer) string { return ssh.FingerprintSHA256(signer.PublicKey()) }

// Fingerprints are those of every key, in order.
func Fingerprints(signers []ssh.Signer) []string {
	out := make([]string, 0, len(signers))
	for _, s := range signers {
		out = append(out, Fingerprint(s))
	}
	return out
}

func generateHostKey(path string) error {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrHostKey, err)
	}
	block, err := ssh.MarshalPrivateKey(private, "")
	if err != nil {
		return fmt.Errorf("%w: %w", ErrHostKey, err)
	}
	f, err := os.OpenFile(filepath.Clean(path), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrHostKey, err)
	}
	if _, err = f.Write(pem.EncodeToMemory(block)); err != nil {
		return errors.Join(fmt.Errorf("%w: %w", ErrHostKey, err), f.Close())
	}
	return f.Close()
}

// nextPEMBlock reads the next PEM block of a host key file, and none (nil) at its end. Bytes between the blocks, or after the last, that
// are no PEM block would be skipped, and a key behind them never read: the file is refused instead.
func nextPEMBlock(rest []byte, path string) (*pem.Block, []byte, error) {
	rest = bytes.TrimSpace(rest)
	if len(rest) == 0 {
		return nil, nil, nil
	}
	if !bytes.HasPrefix(rest, []byte("-----BEGIN ")) {
		return nil, nil, fmt.Errorf("%w: %s holds text that is not a PEM block, which a server does not skip over", ErrHostKey, path)
	}
	block, remaining := pem.Decode(rest)
	if block == nil {
		return nil, nil, fmt.Errorf("%w: %s holds a PEM block that is cut short or not well formed", ErrHostKey, path)
	}
	return block, remaining, nil
}
