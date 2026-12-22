package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// backup-mac prints the HMAC-SHA-256 of a file under a key derived from the backup passphrase. The backup scripts keep it beside the
// checksums of a set, so a set whose files and checksums were both rewritten without the passphrase is refused. It is a command of this
// program and not a line of a script because a script can only hand a derived key to openssl as an argument, which every process on
// the machine can read; here the passphrase is read from its file and the key never leaves the process.
//
//	server backup-mac -key-file file -file file

// errBackupMacUsage: the command line of backup-mac is not one the server reads.
var errBackupMacUsage = errors.New("usage: server backup-mac -key-file file -file file")

// errBackupKey: the passphrase file does not hold a passphrase the scripts would accept.
var errBackupKey = errors.New("server: the backup's passphrase file must hold one line of 32 to 1000 printable ASCII characters")

const (
	// backupMacSalt separates this key from every other key made from the passphrase (the dump's encryption takes a random salt).
	backupMacSalt = "launchway-backup-sums-v1"
	// backupMacIterations is the cost of the derivation, the same as the encryption's.
	backupMacIterations = 200_000
	// The bounds of a passphrase, the same as the scripts' (check_passphrase in scripts/backup/lib.sh).
	backupKeyMin, backupKeyMax = 32, 1000
)

// readPassphrase reads the passphrase as openssl does: the one line of the file, without its newline and otherwise untouched.
func readPassphrase(path string) ([]byte, error) {
	// readSecret refuses a file that others can read.
	if _, err := readSecret(path); err != nil {
		return nil, err
	}
	text, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	pass := bytes.TrimSuffix(text, []byte("\n"))
	if len(pass) < backupKeyMin || len(pass) > backupKeyMax {
		return nil, errBackupKey
	}
	for _, c := range pass {
		if c < ' ' || c > '~' {
			return nil, errBackupKey
		}
	}
	return pass, nil
}

func backupMac(args []string, out, errOut io.Writer) int {
	var keyFile, file string
	fs := flag.NewFlagSet("server backup-mac", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&keyFile, "key-file", "", "the file that holds the backup passphrase, readable by its owner only")
	fs.StringVar(&file, "file", "", "the file to authenticate")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || keyFile == "" || file == "" {
		return fail(errOut, "server: backup-mac", errBackupMacUsage)
	}
	sum, err := macFile(keyFile, file)
	if err != nil {
		return fail(errOut, "server: backup-mac", err)
	}
	if _, err = fmt.Fprintln(out, sum); err != nil {
		return 1
	}
	return 0
}

func macFile(keyFile, file string) (sum string, err error) {
	pass, err := readPassphrase(keyFile)
	if err != nil {
		return "", err
	}
	defer clear(pass)
	key, err := pbkdf2.Key(sha256.New, string(pass), []byte(backupMacSalt), backupMacIterations, sha256.Size)
	if err != nil {
		return "", fmt.Errorf("derive the key: %w", err)
	}
	defer clear(key)
	f, err := os.Open(filepath.Clean(file))
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	h := hmac.New(sha256.New, key)
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
